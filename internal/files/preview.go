// preview.go 实现网页类文件的本地预览服务器（PV-01..PV-05）：
// 只监听 127.0.0.1 的随机端口、日志环形缓冲、关闭/继续按钮与 termux-open 拉起浏览器。
//
// 服务器是本进程内的 http.Server；Esc/关闭/Ctrl+C/模块 Close 都会 Shutdown，
// 保证端口释放（PV-04）。
package files

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

const (
	// previewPortMin / previewPortMax 是允许的随机端口范围（PV-03）。
	previewPortMin = 8000
	previewPortMax = 65535
	// previewPortAttempts 是端口被占用时的最大重试次数（PV-03）。
	previewPortAttempts = 10
	// previewLogCapacity 是日志环形缓冲行数（PV-02）。
	previewLogCapacity = 100
	// previewTickInterval 是日志刷新节流间隔。
	previewTickInterval = 300 * time.Millisecond
	// previewShutdownTimeout 是 http.Server.Shutdown 的超时。
	previewShutdownTimeout = 2 * time.Second
)

// previewListenFunc 是创建监听的函数，测试可注入（PV-03）。
type previewListenFunc func(network, addr string) (net.Listener, error)

// previewState 是一次预览会话的界面与运行时状态。
type previewState struct {
	file     string
	listener net.Listener
	server   *http.Server
	logs     *previewLog
	url      string
	// focus 是底部按钮焦点：0=关闭，1=继续。
	focus   int
	notice  string
	tickSeq int
}

// previewTickMsg 触发一次日志重绘。
type previewTickMsg struct {
	seq int
}

// previewOpenFinishedMsg 是 termux-open 退出后的回调消息。
type previewOpenFinishedMsg struct {
	err error
}

// previewLog 是并发安全的日志环形缓冲。
type previewLog struct {
	mu       sync.Mutex
	capacity int
	lines    []string
}

// newPreviewLog 创建容量为 capacity 的日志缓冲。
func newPreviewLog(capacity int) *previewLog {
	if capacity <= 0 {
		capacity = previewLogCapacity
	}
	return &previewLog{capacity: capacity}
}

// add 追加一行带时间戳的日志，超出容量时淘汰最旧行。
//
// 日志内容来自文件路径/HTTP 请求路径等外部输入：入库前统一 ui.Sanitize，
// 并按 previewLogLineLimit 截断单行，避免 ANSI 注入或超长行刷屏（A-11）。
func (l *previewLog) add(line string) {
	if l == nil {
		return
	}
	line = ui.TruncateEllipsis(ui.Sanitize(line), previewLogLineLimit)
	if line == "" {
		return
	}
	stamp := time.Now().Format(previewLogTimeFormat)
	entry := "[" + stamp + "] " + line
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, entry)
	if len(l.lines) > l.capacity {
		l.lines = append([]string(nil), l.lines[len(l.lines)-l.capacity:]...)
	}
}

// tail 返回最近 n 行日志的副本。
func (l *previewLog) tail(n int) []string {
	if l == nil || n <= 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	start := len(l.lines) - n
	if start < 0 {
		start = 0
	}
	return append([]string(nil), l.lines[start:]...)
}

// randomPreviewPort 返回 [previewPortMin, previewPortMax] 内的随机端口（PV-03）。
func randomPreviewPort() int {
	span := int64(previewPortMax - previewPortMin + 1)
	n, err := rand.Int(rand.Reader, big.NewInt(span))
	if err != nil {
		return previewPortMin
	}
	return previewPortMin + int(n.Int64())
}

// startPreviewListener 在 127.0.0.1 上尝试随机端口，失败最多重试 previewPortAttempts 次。
//
// listen 为 nil 时使用 net.Listen；测试可注入前几次失败、随后成功的实现。
func startPreviewListener(listen previewListenFunc) (net.Listener, error) {
	if listen == nil {
		listen = net.Listen
	}
	var lastErr error
	for attempt := 0; attempt < previewPortAttempts; attempt++ {
		addr := net.JoinHostPort(previewHost, strconv.Itoa(randomPreviewPort()))
		listener, err := listen("tcp", addr)
		if err == nil {
			return listener, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// newPreviewServer 创建只服务给定 handler 的 http.Server。
func newPreviewServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
}

// shutdownPreviewServer 在超时内关闭服务器，并显式关闭监听器以立即释放端口（PV-04）。
//
// 显式 Close 是必要的：Serve 尚未登记监听器时 Shutdown 不会关闭它，服务端的监听
// 协程也可能刚启动；两步都做保证「再次进入能复用端口」。
func shutdownPreviewServer(server *http.Server, listener net.Listener) error {
	var firstErr error
	if server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), previewShutdownTimeout)
		err := server.Shutdown(ctx)
		cancel()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = server.Close()
			firstErr = err
		}
	}
	if listener != nil {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// previewStatusWriter 记录响应状态码，供访问日志使用。
type previewStatusWriter struct {
	http.ResponseWriter
	status int
}

// WriteHeader 记录状态码后转发。
func (w *previewStatusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Write 在未显式 WriteHeader 时补记 200。
func (w *previewStatusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

// newPreviewHandler 返回「静态文件 + 访问日志」的 handler。
//
// 只服务 dir 内真实存在的文件：目录列表（含 "/" 与 "dir/"）一律 404，
// 避免把整个目录内容暴露给本机任意进程（PV-01）。相对资源（css/js/图片）
// 仍是普通文件，可正常访问；符号链接只有在解析后仍位于 dir 内时才服务。
func newPreviewHandler(dir string, logs *previewLog) http.Handler {
	root := filepath.Clean(dir)
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := &previewStatusWriter{ResponseWriter: w}
		target, ok := previewFileTarget(dir, root, r.URL.Path)
		if !ok {
			http.NotFound(recorder, r)
		} else {
			servePreviewFile(recorder, r, target)
		}
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		logs.add(fmt.Sprintf(previewRequestLogFmt, r.Method, ui.Sanitize(r.URL.Path), status))
	})
}

// servePreviewFile 返回文件内容（支持 Range/Last-Modified/HEAD）。
//
// 不用 http.FileServer：它会把 "/index.html" 重定向到 "./"（即 "/"），
// 而目录路径按 PV-01 必须 404，会导致名为 index.html 的网页无法预览。
func servePreviewFile(w http.ResponseWriter, r *http.Request, target string) {
	file, err := os.Open(target)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, filepath.Base(target), info.ModTime(), file)
}

// previewFileTarget 返回请求路径对应的 dir 内真实文件；目录/不存在/越界返回 false。
//
// 目录（包含 "/"、以 "/" 结尾的路径）与不存在的路径都返回 false，
// 因此预览服务器不会输出目录列表。
func previewFileTarget(dir, root, urlPath string) (string, bool) {
	if urlPath == "" || urlPath == "/" || strings.HasSuffix(urlPath, "/") {
		return "", false
	}
	clean := path.Clean("/" + urlPath)
	if clean == "/" || clean == "." {
		return "", false
	}
	target := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || filepath.IsAbs(rel) || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return target, true
}

// previewURL 返回浏览器访问地址：http://127.0.0.1:<port>/<文件名>。
func previewURL(addr, name string) string {
	return "http://" + addr + "/" + urlPathEscape(name)
}

// urlPathEscape 转义 URL 路径段（避免空格、# 等破坏地址）。
func urlPathEscape(value string) string {
	return (&urlEscaper{}).escape(value)
}

// urlEscaper 是零依赖的路径段转义器，仅处理会影响 URL 结构的字符。
type urlEscaper struct{}

// escape 按 RFC 3986 对路径段做百分号转义。
func (*urlEscaper) escape(value string) string {
	const hexDigits = "0123456789ABCDEF"
	var builder []byte
	for i := 0; i < len(value); i++ {
		b := value[i]
		if isURLPathSafe(b) {
			builder = append(builder, b)
			continue
		}
		builder = append(builder, '%', hexDigits[b>>4], hexDigits[b&0x0f])
	}
	return string(builder)
}

// isURLPathSafe 报告字节是否可原样出现在 URL 路径段中。
func isURLPathSafe(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		return true
	case b == '-', b == '_', b == '.', b == '~':
		return true
	default:
		return false
	}
}

// startPreview 启动预览服务器并进入预览屏（PV-01/PV-03）。
func (m *Model) startPreview(entry DirEntry) tea.Cmd {
	// FM-18：SAF 下预览不可用（灰显入口已拦截，这里兜底）。
	if fsys, err := m.fsForPath(entry.Path); err != nil || fsys.Scheme() != vfs.SchemeOS {
		m.setNotice(safReasonPreview)
		return nil
	}
	listen := m.opts.Listen
	if listen == nil {
		listen = net.Listen
	}
	listener, err := startPreviewListener(listen)
	if err != nil {
		m.setNotice(previewStartFailedNotice(err))
		return nil
	}
	logs := newPreviewLog(previewLogCapacity)
	logs.add(fmt.Sprintf(previewServingLogFmt, entry.Path))
	logs.add(fmt.Sprintf(previewListeningLogFmt, listener.Addr().String()))
	server := newPreviewServer(newPreviewHandler(filepath.Dir(entry.Path), logs))
	preview := &previewState{
		file:     entry.Path,
		listener: listener,
		server:   server,
		logs:     logs,
		url:      previewURL(listener.Addr().String(), filepath.Base(entry.Path)),
		focus:    1,
	}
	m.preview = preview
	m.screen = screenPreview
	m.clearNotice()
	go func() {
		serveErr := server.Serve(listener)
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			logs.add(fmt.Sprintf(previewServerErrLogFmt, serveErr))
		}
	}()
	commands := []tea.Cmd{m.previewTickCmd()}
	if openCmd := m.openBrowserCmd(preview.url); openCmd != nil {
		commands = append(commands, openCmd)
	}
	return tea.Batch(commands...)
}

// openBrowserCmd 用 termux-open 打开预览地址；TUI 通过 tea.ExecProcess 挂起（PV-05）。
func (m *Model) openBrowserCmd(targetURL string) tea.Cmd {
	lookPath := m.lookPath()
	binary, err := lookPath(termuxOpenTool)
	if err != nil {
		if m.preview != nil {
			m.preview.logs.add(previewMissingToolLog)
			m.preview.notice = missingToolNotice(termuxOpenTool, termuxAPIPackage)
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	command := exec.CommandContext(ctx, binary, targetURL)
	return tea.ExecProcess(command, func(err error) tea.Msg {
		cancel()
		return previewOpenFinishedMsg{err: err}
	})
}

// handlePreviewKey 处理预览屏按键（PV-02）。
func (m *Model) handlePreviewKey(msg tea.KeyMsg) tea.Cmd {
	preview := m.preview
	if preview == nil {
		m.screen = screenList
		return nil
	}
	switch msg.String() {
	case "esc", "ctrl+c":
		m.shutdownPreview()
		m.screen = screenList
		m.loadDir()
	case "left":
		preview.focus = wrapIndex(preview.focus-1, 2)
	case "right":
		preview.focus = wrapIndex(preview.focus+1, 2)
	case "enter":
		if wrapIndex(preview.focus, 2) == 0 {
			m.shutdownPreview()
			m.screen = screenList
			m.loadDir()
		}
	}
	return nil
}

// handlePreviewTick 在预览屏期间保持日志刷新。
func (m *Model) handlePreviewTick(msg previewTickMsg) tea.Cmd {
	if m.preview == nil || m.screen != screenPreview || msg.seq != m.preview.tickSeq {
		return nil
	}
	return m.previewTickCmd()
}

// previewTickCmd 生成下一次日志刷新命令。
func (m *Model) previewTickCmd() tea.Cmd {
	if m.preview == nil {
		return nil
	}
	m.preview.tickSeq++
	seq := m.preview.tickSeq
	return tea.Tick(previewTickInterval, func(time.Time) tea.Msg {
		return previewTickMsg{seq: seq}
	})
}

// handlePreviewOpenFinished 处理 termux-open 退出（PV-05）。
func (m *Model) handlePreviewOpenFinished(msg previewOpenFinishedMsg) {
	if m.preview == nil {
		return
	}
	if msg.err != nil {
		m.preview.logs.add(fmt.Sprintf(previewOpenFailedFmt, msg.err))
		m.preview.notice = previewOpenFailedNotice(msg.err)
		return
	}
	m.preview.logs.add(previewBrowserOpened)
}

// shutdownPreview 关闭服务器并释放端口（PV-04）；可重复调用。
//
// 关闭失败不能静默（A-11）：写入预览日志，并在列表底栏给出红色提示。
func (m *Model) shutdownPreview() {
	preview := m.preview
	if preview == nil {
		return
	}
	m.preview = nil
	if err := shutdownPreviewServer(preview.server, preview.listener); err != nil {
		preview.logs.add(previewShutdownFailedText(err))
		m.setNotice(previewShutdownFailedText(err))
	}
}

// Close 释放模块持有的后台资源（预览服务器）；主程序退出前可调用（PV-04）。
func (m *Model) Close() {
	m.shutdownPreview()
}

// previewRows 渲染预览屏：上半日志、下半「关闭服务器？」按钮（PV-02）。
func (m *Model) previewRows(width, height int) []viewRow {
	if height <= 0 {
		return nil
	}
	rows := blankRows(height)
	preview := m.preview
	if preview == nil {
		return rows
	}
	reserved := 1
	noticeRows := 0
	if preview.notice != "" {
		reserved++
		noticeRows = 1
	}
	logArea := height - reserved
	if logArea < 0 {
		logArea = 0
	}
	tail := preview.logs.tail(logArea)
	start := logArea - len(tail)
	if start < 0 {
		start = 0
	}
	for i, line := range tail {
		rows[start+i] = viewRow{text: padDisplay(line, width), kind: rowFaint}
	}
	index := logArea
	if noticeRows == 1 && index < height-1 {
		rows[index] = viewRow{text: padDisplay(preview.notice, width), kind: rowError}
		index++
	}
	prompt := previewPromptText
	buttonWidth := width - ui.Width(prompt) - 2
	if buttonWidth < 10 {
		buttonWidth = width
	}
	buttons := renderChoiceRow([]string{btnShutDown, btnContinue}, preview.focus, true, buttonWidth)
	rows[height-1] = viewRow{text: padDisplay(prompt+"  "+buttons, width)}
	return rows
}
