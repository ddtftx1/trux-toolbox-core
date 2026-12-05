// preview_test.go 覆盖预览服务器的随机端口重试与关闭后的端口释放（PV-03/PV-04）。
package files

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestPreviewPortRetry 验证前 3 次监听失败后第 4 次成功，且端口都在 127.0.0.1:8000-65535（PV-03）。
func TestPreviewPortRetry(t *testing.T) {
	var (
		mu       sync.Mutex
		attempts int
		addrs    []string
	)
	listen := func(network, addr string) (net.Listener, error) {
		mu.Lock()
		attempts++
		current := attempts
		addrs = append(addrs, addr)
		mu.Unlock()
		if current <= 3 {
			return nil, errors.New("address already in use")
		}
		// 第 4 次让内核分配一个可用端口，保证测试稳定。
		return net.Listen("tcp", "127.0.0.1:0")
	}
	listener, err := startPreviewListener(listen)
	if err != nil {
		t.Fatalf("startPreviewListener 失败: %v", err)
	}
	defer listener.Close()
	mu.Lock()
	calls := attempts
	recorded := append([]string(nil), addrs...)
	mu.Unlock()
	if calls != 4 {
		t.Fatalf("监听尝试次数 = %d, want 4", calls)
	}
	for _, addr := range recorded {
		host, portText, splitErr := net.SplitHostPort(addr)
		if splitErr != nil {
			t.Fatalf("监听地址 %q 非法: %v", addr, splitErr)
		}
		if host != previewHost {
			t.Fatalf("监听地址 %q 应只绑定 %s（PV-03）", addr, previewHost)
		}
		port, convErr := strconv.Atoi(portText)
		if convErr != nil || port < previewPortMin || port > previewPortMax {
			t.Fatalf("端口 %q 不在 %d-%d 范围", portText, previewPortMin, previewPortMax)
		}
	}
	// 最终监听可用：起一个真实 HTTP 服务并请求一次。
	server := newPreviewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "preview-ok")
	}))
	go func() { _ = server.Serve(listener) }()
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get("http://" + listener.Addr().String() + "/")
	if err != nil {
		t.Fatalf("请求预览服务器失败: %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("读取响应失败: %v", err)
	}
	if string(body) != "preview-ok" {
		t.Fatalf("响应 = %q, want preview-ok", string(body))
	}
	_ = server.Close()
}

// TestPreviewPortRetryExhausted 验证连续失败 10 次后返回错误。
func TestPreviewPortRetryExhausted(t *testing.T) {
	attempts := 0
	listen := func(string, string) (net.Listener, error) {
		attempts++
		return nil, errors.New("busy")
	}
	if _, err := startPreviewListener(listen); err == nil {
		t.Fatalf("全部失败时应返回错误")
	}
	if attempts != previewPortAttempts {
		t.Fatalf("重试次数 = %d, want %d", attempts, previewPortAttempts)
	}
}

// TestPreviewShutdown 验证 Shutdown 后同一端口可立即重新监听（PV-04）。
func TestPreviewShutdown(t *testing.T) {
	listener, err := startPreviewListener(net.Listen)
	if err != nil {
		t.Fatalf("startPreviewListener 失败: %v", err)
	}
	addr := listener.Addr().String()
	logs := newPreviewLog(previewLogCapacity)
	server := newPreviewServer(newPreviewHandler(t.TempDir(), logs))
	go func() { _ = server.Serve(listener) }()
	if err := shutdownPreviewServer(server, listener); err != nil {
		t.Fatalf("Shutdown 失败: %v", err)
	}
	// 端口必须已释放，可立刻重新监听（不残留）。
	relisten, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("Shutdown 后端口 %s 仍被占用: %v", addr, err)
	}
	_ = relisten.Close()
}

// TestPreviewStartAndEsc 验证网页 Enter 弹窗→启动服务器→Esc 关闭并释放端口（PV-01/PV-04）。
func TestPreviewStartAndEsc(t *testing.T) {
	root := t.TempDir()
	page := filepath.Join(root, "demo.html")
	if err := os.WriteFile(page, []byte("<html>hi</html>"), 0o644); err != nil {
		t.Fatalf("写入网页文件失败: %v", err)
	}
	listen := func(string, string) (net.Listener, error) {
		return net.Listen("tcp", "127.0.0.1:0")
	}
	model := New(Options{
		StartDir: root,
		Listen:   listen,
		// 模拟 termux-open 未安装：不应崩溃，只在预览屏说明（A-11）。
		LookPath: func(string) (string, error) { return "", os.ErrNotExist },
	})
	model.cursor = entryIndex(model, "demo.html")
	update(model, keyEnter)
	if model.modal == nil || model.modal.kind != modalWeb {
		t.Fatalf("网页 Enter 应弹出预览选择弹窗")
	}
	cmd := update(model, keyEnter)
	if model.screen != screenPreview || model.preview == nil {
		t.Fatalf("启动服务器后应进入预览屏，screen=%v", model.screen)
	}
	if cmd == nil {
		t.Fatalf("启动预览应返回刷新命令")
	}
	if !strings.Contains(model.preview.notice, "termux-open") {
		t.Fatalf("缺少 termux-open 应在预览屏说明，notice=%q", model.preview.notice)
	}
	addr := model.preview.listener.Addr().String()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(2 * time.Second)
	var body []byte
	for time.Now().Before(deadline) {
		response, err := client.Get("http://" + addr + "/demo.html")
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		body, _ = io.ReadAll(response.Body)
		_ = response.Body.Close()
		break
	}
	if !strings.Contains(string(body), "hi") {
		t.Fatalf("预览服务器未正确返回网页内容: %q", string(body))
	}
	// Esc 关闭服务器并回列表。
	update(model, keyEsc)
	if model.preview != nil || model.screen != screenList {
		t.Fatalf("Esc 后应关闭服务器并回列表，screen=%v preview=%v", model.screen, model.preview)
	}
	relisten, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("Esc 关闭后端口 %s 未释放: %v", addr, err)
	}
	_ = relisten.Close()
}

// TestPreviewStartFailure 验证监听全部失败时在列表红字说明、不崩溃（A-11）。
func TestPreviewStartFailure(t *testing.T) {
	root := t.TempDir()
	page := filepath.Join(root, "demo.html")
	if err := os.WriteFile(page, []byte("<html>hi</html>"), 0o644); err != nil {
		t.Fatalf("写入网页文件失败: %v", err)
	}
	model := New(Options{
		StartDir: root,
		Listen: func(string, string) (net.Listener, error) {
			return nil, errors.New("no port")
		},
		LookPath: func(string) (string, error) { return "", os.ErrNotExist },
	})
	model.cursor = entryIndex(model, "demo.html")
	update(model, keyEnter)
	update(model, keyEnter)
	if model.screen != screenList || model.preview != nil {
		t.Fatalf("监听失败应留在列表，screen=%v", model.screen)
	}
	if !strings.Contains(model.notice, "预览服务器启动失败") {
		t.Fatalf("启动失败应在界面说明，notice=%q", model.notice)
	}
}

// TestPreviewLogRing 验证日志环形缓冲只保留最近 100 行（PV-02）。
func TestPreviewLogRing(t *testing.T) {
	logs := newPreviewLog(previewLogCapacity)
	for i := 0; i < previewLogCapacity+50; i++ {
		logs.add(fmt.Sprintf("line-%03d", i))
	}
	tail := logs.tail(previewLogCapacity)
	if len(tail) != previewLogCapacity {
		t.Fatalf("日志行数 = %d, want %d", len(tail), previewLogCapacity)
	}
	if !strings.HasSuffix(tail[len(tail)-1], "line-149") {
		t.Fatalf("最后一行 = %q, want line-149", tail[len(tail)-1])
	}
	if !strings.HasSuffix(tail[0], "line-050") {
		t.Fatalf("首行 = %q, want line-050", tail[0])
	}
}

// TestPreviewHandlerLogsRequests 验证访问日志包含方法、路径与状态码。
func TestPreviewHandlerLogsRequests(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "demo.html"), []byte("<html>hi</html>"), 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	logs := newPreviewLog(previewLogCapacity)
	server := newPreviewServer(newPreviewHandler(dir, logs))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = shutdownPreviewServer(server, listener) }()
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get("http://" + listener.Addr().String() + "/demo.html")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	_ = response.Body.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(strings.Join(logs.tail(previewLogCapacity), "\n"), "GET /demo.html 200") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("访问日志未记录 GET /demo.html 200: %v", logs.tail(previewLogCapacity))
}
