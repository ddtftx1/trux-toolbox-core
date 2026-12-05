// m2_io_test.go 覆盖 files-io 修复项：位置屏符号链接、解压取消/4GB 确认/完成计数、
// 预览目录拒绝与日志净化、编辑器引号解析、SHA-256 输入首尾空格。
package files

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// ---------- 位置屏：符号链接 ----------

// TestLocationStorageSymlinkAvailable 验证 termux-setup-storage 形式的
// 「~/storage/shared 是符号链接」被判定为可用并可进入（FM-11/P1）。
func TestLocationStorageSymlinkAvailable(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, "shared-target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("创建目标目录失败: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(home, "storage"), 0o755); err != nil {
		t.Fatalf("创建 storage 目录失败: %v", err)
	}
	link := filepath.Join(home, "storage", "shared")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("当前文件系统不支持符号链接: %v", err)
	}
	model := newTestModel(t, t.TempDir())
	model.home = home
	model.openLocation()
	if !model.location.items[1].available {
		t.Fatalf("~/storage/shared 符号链接应判定为可用，实际不可用（reason=%q）", model.location.items[1].reason)
	}
	model.location.cursor = 1
	update(model, keyEnter)
	if model.screen != screenList {
		t.Fatalf("可用 storage 符号链接 Enter 后应回列表，screen=%v", model.screen)
	}
	if model.dir != link {
		t.Fatalf("进入目录 = %q, want %q", model.dir, link)
	}
}

// TestLocationStorageDanglingSymlinkUnavailable 验证悬空符号链接与指向文件的
// 符号链接仍判为不可用（不得把已断开的链接当成授权存储）。
func TestLocationStorageDanglingSymlinkUnavailable(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "storage"), 0o755); err != nil {
		t.Fatalf("创建 storage 目录失败: %v", err)
	}
	dangling := filepath.Join(home, "storage", "downloads")
	if err := os.Symlink(filepath.Join(home, "not-created"), dangling); err != nil {
		t.Skipf("当前文件系统不支持符号链接: %v", err)
	}
	fileTarget := filepath.Join(home, "a.txt")
	if err := os.WriteFile(fileTarget, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	fileLink := filepath.Join(home, "storage", "dcim")
	if err := os.Symlink(fileTarget, fileLink); err != nil {
		t.Skipf("当前文件系统不支持符号链接: %v", err)
	}
	model := newTestModel(t, t.TempDir())
	model.home = home
	model.openLocation()
	for _, index := range []int{2, 3} {
		item := model.location.items[index]
		if item.available {
			t.Fatalf("%q 不应可用（悬空/指向文件）", item.label)
		}
		if item.reason != locUnauthorizedReason {
			t.Fatalf("%q 原因 = %q, want %q", item.label, item.reason, locUnauthorizedReason)
		}
	}
	model.location.cursor = 2
	update(model, keyEnter)
	if model.screen != screenLocation {
		t.Fatalf("悬空符号链接 Enter 不应跳转，screen=%v", model.screen)
	}
}

// ---------- 解压 UI ----------

// stubArchiveIO 临时替换条目枚举与解压函数，测试结束恢复。
func stubArchiveIO(t *testing.T, entries []archive.Entry, extract func(context.Context, string, string, archive.Options) error) {
	t.Helper()
	origList, origExtract := listArchiveEntries, extractArchive
	listArchiveEntries = func(context.Context, string) ([]archive.Entry, error) { return entries, nil }
	extractArchive = extract
	t.Cleanup(func() {
		listArchiveEntries = origList
		extractArchive = origExtract
	})
}

// TestScanExtractConflictsUsesListEntries 验证冲突扫描按结构化 IsDir 跳过目录、
// 按规范化名去重并统计文件条目数；ctx 取消时立即返回（AR-06/U-05）。
func TestScanExtractConflictsUsesListEntries(t *testing.T) {
	dst := t.TempDir()
	if err := os.WriteFile(filepath.Join(dst, "a.txt"), []byte("old"), 0o644); err != nil {
		t.Fatalf("预置冲突文件失败: %v", err)
	}
	entries := []archive.Entry{
		{Name: "a.txt"},
		{Name: "sub/b.txt"},
		{Name: "docs", IsDir: true},
		{Name: "a.txt"}, // 重复条目只计一次
		{Name: "../escape"},
	}
	conflicts, fileCount, err := scanExtractConflicts(context.Background(), dst, entries)
	if err != nil {
		t.Fatalf("scanExtractConflicts 失败: %v", err)
	}
	if fileCount != 2 {
		t.Fatalf("文件条目数 = %d, want 2（目录/越界/重复不计）", fileCount)
	}
	if len(conflicts) != 1 || conflicts[0] != "a.txt" {
		t.Fatalf("冲突列表 = %v, want [a.txt]", conflicts)
	}
	// 扫描本身不能写文件。
	if _, err := os.Lstat(filepath.Join(dst, "sub")); !os.IsNotExist(err) {
		t.Fatalf("冲突扫描不应创建文件")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := scanExtractConflicts(ctx, dst, entries); !errors.Is(err, context.Canceled) {
		t.Fatalf("已取消时 err = %v, want context.Canceled", err)
	}
}

// TestExtractZipBombConfirmRetry 验证 zip 超限首次返回 ErrZipBomb 时弹
// 「解压后超过 4GB」确认，确认后带 AllowOverLimit 重试并完成（AR-06）。
func TestExtractZipBombConfirmRetry(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "demo.zip")
	if err := os.WriteFile(zipPath, []byte("zip"), 0o644); err != nil {
		t.Fatalf("写入 zip 占位文件失败: %v", err)
	}
	var allowCalls []bool
	stubArchiveIO(t, []archive.Entry{{Name: "a.txt"}}, func(_ context.Context, _, dst string, opts archive.Options) error {
		allowCalls = append(allowCalls, opts.AllowOverLimit)
		if !opts.AllowOverLimit {
			return archive.ErrZipBomb
		}
		return os.WriteFile(filepath.Join(dst, "a.txt"), []byte("ok"), 0o644)
	})
	model := newTestModel(t, root)
	cmd := model.startExtract(zipPath)
	drain(t, model, cmd)
	if model.modal == nil || model.modal.kind != modalExtractOverwrite {
		t.Fatalf("超限时应弹确认弹窗，modal=%+v", model.modal)
	}
	if model.modal.title != extractZipBombTitle {
		t.Fatalf("弹窗标题 = %q, want %q", model.modal.title, extractZipBombTitle)
	}
	if body := strings.Join(model.modal.body, "\n"); !strings.Contains(body, "4GB") {
		t.Fatalf("弹窗正文 = %q，应说明 4GB 安全阈值", body)
	}
	if len(allowCalls) != 1 || allowCalls[0] {
		t.Fatalf("首次解压不应 AllowOverLimit，实际 %v", allowCalls)
	}
	cmd = update(model, runeKey("y"))
	drain(t, model, cmd)
	if len(allowCalls) != 2 || !allowCalls[1] {
		t.Fatalf("确认后应以 AllowOverLimit 重试，实际 %v", allowCalls)
	}
	if data, err := os.ReadFile(filepath.Join(root, "a.txt")); err != nil || string(data) != "ok" {
		t.Fatalf("确认后应完成解压，data=%q err=%v", data, err)
	}
	if model.modal != nil || model.screen != screenList {
		t.Fatalf("完成后应清弹窗回列表，screen=%v modal=%+v", model.screen, model.modal)
	}
	if !strings.Contains(model.notice, "已解压 1 个文件") {
		t.Fatalf("完成提示 = %q", model.notice)
	}
}

// TestExtractZipBombCancelNoWrite 验证超限确认选「否」时不写任何文件。
func TestExtractZipBombCancelNoWrite(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "demo.zip")
	if err := os.WriteFile(zipPath, []byte("zip"), 0o644); err != nil {
		t.Fatalf("写入 zip 占位文件失败: %v", err)
	}
	stubArchiveIO(t, []archive.Entry{{Name: "a.txt"}}, func(context.Context, string, string, archive.Options) error {
		return archive.ErrZipBomb
	})
	model := newTestModel(t, root)
	drain(t, model, model.startExtract(zipPath))
	if model.modal == nil || model.modal.kind != modalExtractOverwrite {
		t.Fatalf("超限时应弹确认弹窗")
	}
	drain(t, model, update(model, runeKey("n")))
	if model.modal != nil {
		t.Fatalf("取消后弹窗应关闭")
	}
	if model.screen != screenList {
		t.Fatalf("取消后应回列表，screen=%v", model.screen)
	}
	if _, err := os.Lstat(filepath.Join(root, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("取消后不应写入任何文件")
	}
	if !strings.Contains(model.notice, "已取消解压") {
		t.Fatalf("取消提示 = %q", model.notice)
	}
}

// TestExtractCancelBeforeWriteDoesNotPrompt 验证在条目枚举阶段按 Ctrl+C 后：
// 不再弹覆盖确认、不调用解压器，并提示「未写入任何文件」（U-05）。
func TestExtractCancelBeforeWriteDoesNotPrompt(t *testing.T) {
	root := t.TempDir()
	listStarted := make(chan struct{})
	release := make(chan struct{})
	origList, origExtract := listArchiveEntries, extractArchive
	listArchiveEntries = func(context.Context, string) ([]archive.Entry, error) {
		close(listStarted)
		<-release
		return []archive.Entry{{Name: "a.txt"}}, nil
	}
	extracted := false
	extractArchive = func(context.Context, string, string, archive.Options) error {
		extracted = true
		return nil
	}
	t.Cleanup(func() {
		listArchiveEntries = origList
		extractArchive = origExtract
	})
	model := newTestModel(t, root)
	cmd := model.startExtract(filepath.Join(root, "demo.zip"))
	<-listStarted
	model.cancelOp()
	close(release)
	drain(t, model, cmd)
	if model.modal != nil {
		t.Fatalf("已取消后不应再弹确认弹窗，modal=%+v", model.modal)
	}
	if extracted {
		t.Fatalf("已取消时不应调用解压器")
	}
	if model.screen != screenList || model.op != nil {
		t.Fatalf("取消后应回列表并清理任务，screen=%v op=%v", model.screen, model.op)
	}
	if !strings.Contains(model.notice, "未写入任何文件") {
		t.Fatalf("取消提示 = %q，应说明未写入任何文件", model.notice)
	}
}

// TestExtractCancelDuringExtractShowsPartial 验证已开始写文件后取消仍提示
// 「部分文件已解压」。
func TestExtractCancelDuringExtractShowsPartial(t *testing.T) {
	root := t.TempDir()
	extractStarted := make(chan struct{})
	stubArchiveIO(t, []archive.Entry{{Name: "a.txt"}}, func(ctx context.Context, _, _ string, _ archive.Options) error {
		close(extractStarted)
		<-ctx.Done()
		return ctx.Err()
	})
	model := newTestModel(t, root)
	cmd := model.startExtract(filepath.Join(root, "demo.zip"))
	<-extractStarted
	model.cancelOp()
	drain(t, model, cmd)
	if model.notice != noticeExtractCanceled {
		t.Fatalf("提示 = %q, want %q", model.notice, noticeExtractCanceled)
	}
}

// TestHandleOpDoneClearsOverwriteModal 验证任务结束时清理残留的覆盖确认弹窗。
func TestHandleOpDoneClearsOverwriteModal(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	model.screen = screenOp
	model.op = &opState{seq: 7, kind: opExtract, returnScreen: screenList}
	model.modal = &modalState{kind: modalExtractOverwrite, replyOK: make(chan bool, 1)}
	update(model, opDoneMsg{seq: 7, canceled: true})
	if model.modal != nil {
		t.Fatalf("op 结束后不应残留覆盖确认弹窗")
	}
	if model.op != nil {
		t.Fatalf("op 结束后应清理任务状态")
	}
}

// ---------- 预览服务器 ----------

// TestPreviewHandlerRejectsDirectoryListing 验证 "/" 与目录路径返回 404，
// 而文件（含子目录里的相对资源）仍可访问（PV-01/PV-02）。
func TestPreviewHandlerRejectsDirectoryListing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>idx</html>"), 0o644); err != nil {
		t.Fatalf("写入 index 失败: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatalf("创建子目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatalf("写入资源文件失败: %v", err)
	}
	logs := newPreviewLog(previewLogCapacity)
	server := httptest.NewServer(newPreviewHandler(dir, logs))
	defer server.Close()

	status := func(requestPath string) int {
		t.Helper()
		response, err := server.Client().Get(server.URL + requestPath)
		if err != nil {
			t.Fatalf("请求 %s 失败: %v", requestPath, err)
		}
		defer response.Body.Close()
		return response.StatusCode
	}
	if got := status("/"); got != http.StatusNotFound {
		t.Fatalf("GET / = %d, want 404（禁止目录列表）", got)
	}
	if got := status("/assets/"); got != http.StatusNotFound {
		t.Fatalf("GET /assets/ = %d, want 404（禁止目录列表）", got)
	}
	if got := status("/index.html"); got != http.StatusOK {
		t.Fatalf("GET /index.html = %d, want 200", got)
	}
	if got := status("/assets/app.css"); got != http.StatusOK {
		t.Fatalf("GET /assets/app.css = %d, want 200", got)
	}
	if joined := strings.Join(logs.tail(previewLogCapacity), "\n"); !strings.Contains(joined, "GET / 404") {
		t.Fatalf("访问日志应记录目录请求 404，实际 %q", joined)
	}
}

// TestPreviewHandlerRejectsSymlinkEscape 验证指向目录外的符号链接不被服务。
func TestPreviewHandlerRejectsSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatalf("写入目录外文件失败: %v", err)
	}
	link := filepath.Join(dir, "secret.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("当前文件系统不支持符号链接: %v", err)
	}
	server := httptest.NewServer(newPreviewHandler(dir, newPreviewLog(previewLogCapacity)))
	defer server.Close()
	response, err := server.Client().Get(server.URL + "/secret.txt")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("目录外符号链接 = %d, want 404", response.StatusCode)
	}
}

// TestPreviewLogSanitizesAndLimits 验证日志入库前去掉控制字符/换行并限制单行长度。
func TestPreviewLogSanitizesAndLimits(t *testing.T) {
	logs := newPreviewLog(previewLogCapacity)
	logs.add("\x1b[31m红色\x1b[0m\n第二行" + strings.Repeat("x", previewLogLineLimit*2))
	tail := logs.tail(1)
	if len(tail) != 1 {
		t.Fatalf("日志行数 = %d, want 1", len(tail))
	}
	line := tail[0]
	if strings.ContainsRune(line, 0x1b) {
		t.Fatalf("日志仍含 ESC: %q", line)
	}
	if strings.Contains(line, "\n") {
		t.Fatalf("日志仍含换行: %q", line)
	}
	if width := ui.Width(line); width > previewLogLineLimit+16 {
		t.Fatalf("日志宽度 = %d，未限制单行长度", width)
	}
}

// TestPreviewHandlerSanitizesRequestLog 验证 URL 里的控制字符不会进入日志。
func TestPreviewHandlerSanitizesRequestLog(t *testing.T) {
	dir := t.TempDir()
	logs := newPreviewLog(previewLogCapacity)
	server := httptest.NewServer(newPreviewHandler(dir, logs))
	defer server.Close()
	response, err := server.Client().Get(server.URL + "/bad%1B%5B31m.html")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("不存在路径 = %d, want 404", response.StatusCode)
	}
	joined := strings.Join(logs.tail(previewLogCapacity), "\n")
	if strings.ContainsRune(joined, 0x1b) {
		t.Fatalf("请求日志含 ESC: %q", joined)
	}
}

// failingCloseListener 让 Close 返回错误（模拟端口释放失败）。
type failingCloseListener struct {
	net.Listener
}

// Close 先关闭真实监听器，再返回错误供测试断言。
func (l *failingCloseListener) Close() error {
	_ = l.Listener.Close()
	return errors.New("close failed")
}

// TestPreviewShutdownFailureReported 验证关闭服务器失败时不静默（A-11）：
// 预览 notice/日志都要说明。
func TestPreviewShutdownFailureReported(t *testing.T) {
	logs := newPreviewLog(previewLogCapacity)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	model := newTestModel(t, t.TempDir())
	model.preview = &previewState{
		server:   newPreviewServer(http.NotFoundHandler()),
		listener: &failingCloseListener{Listener: listener},
		logs:     logs,
	}
	model.screen = screenPreview
	model.shutdownPreview()
	if model.preview != nil {
		t.Fatalf("关闭后 preview 应清空")
	}
	if !strings.Contains(model.notice, "关闭预览服务器失败") {
		t.Fatalf("notice = %q，应说明关闭失败", model.notice)
	}
	if joined := strings.Join(logs.tail(previewLogCapacity), "\n"); !strings.Contains(joined, "关闭预览服务器失败") {
		t.Fatalf("日志 = %q，应记录关闭失败", joined)
	}
}

// ---------- 编辑器 ----------

// TestParseEditorCommandQuotes 验证 $EDITOR 的 shlex 子集解析（引号/转义）。
func TestParseEditorCommandQuotes(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		wantName string
		wantArgs []string
	}{
		{"default", "", defaultEditorName, nil},
		{"plain", "vim -u NONE", "vim", []string{"-u", "NONE"}},
		{"double quote", `vim -u "NONE"`, "vim", []string{"-u", "NONE"}},
		{"quoted path with space", `"/opt/My Editor/ed" -w`, "/opt/My Editor/ed", []string{"-w"}},
		{"single quote", `nano 'a b'`, "nano", []string{"a b"}},
		{"backslash escape", `ed a\ b`, "ed", []string{"a b"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			name, args, err := parseEditorCommand(test.value)
			if err != nil {
				t.Fatalf("parseEditorCommand(%q) 失败: %v", test.value, err)
			}
			if name != test.wantName {
				t.Fatalf("name = %q, want %q", name, test.wantName)
			}
			if strings.Join(args, "\x00") != strings.Join(test.wantArgs, "\x00") {
				t.Fatalf("args = %v, want %v", args, test.wantArgs)
			}
		})
	}
	if _, _, err := parseEditorCommand(`nano "oops`); err == nil {
		t.Fatalf("引号未闭合应返回错误")
	}
}

// TestEditorCommandQuotedPath 验证带空格的编辑器路径使用引号后可正确解析，
// 且仍以 LookPath 返回的路径执行（ED-01）。
func TestEditorCommandQuotedPath(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake editor")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("写入假编辑器失败: %v", err)
	}
	target := filepath.Join(t.TempDir(), "note.txt")
	var lookedUp []string
	lookPath := func(name string) (string, error) {
		lookedUp = append(lookedUp, name)
		return script, nil
	}
	command, err := buildEditorCommand(lookPath, `"`+script+`" -u "NONE" -w`, target)
	if err != nil {
		t.Fatalf("buildEditorCommand 失败: %v", err)
	}
	if len(lookedUp) != 1 || lookedUp[0] != script {
		t.Fatalf("LookPath 入参 = %v, want [%q]", lookedUp, script)
	}
	if command.Path != script {
		t.Fatalf("命令路径 = %q, want %q", command.Path, script)
	}
	want := []string{script, "-u", "NONE", "-w", target}
	if strings.Join(command.Args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("命令参数 = %v, want %v", command.Args, want)
	}
}

// TestOpenEditorParseFailureShowsNotice 验证 $EDITOR 引号未闭合时给出红字提示，
// 不进入空编辑器屏。
func TestOpenEditorParseFailureShowsNotice(t *testing.T) {
	t.Setenv("EDITOR", `nano "oops`)
	model := newTestModel(t, t.TempDir())
	cmd := model.openEditor(filepath.Join(t.TempDir(), "a.txt"))
	if cmd != nil {
		t.Fatalf("解析失败不应执行编辑器")
	}
	if model.screen != screenList {
		t.Fatalf("解析失败应留在列表，screen=%v", model.screen)
	}
	if !strings.Contains(model.notice, "EDITOR 解析失败") {
		t.Fatalf("notice = %q，应提示 EDITOR 解析失败", model.notice)
	}
}

// ---------- SHA-256 ----------

// TestValidateSHA256InputTrimsSpace 验证首尾空格/换行不再误判（FD-04）。
func TestValidateSHA256InputTrimsSpace(t *testing.T) {
	valid := strings.Repeat("0123456789abcdef", 4)
	for _, input := range []string{
		"  " + valid + "  ",
		"\t" + valid + "\n",
		strings.ToUpper(valid) + "  ",
	} {
		if err := ValidateSHA256Input(input); err != nil {
			t.Fatalf("ValidateSHA256Input(%q) err = %v, want nil", input, err)
		}
	}
	internalSpace := strings.Repeat("a", 31) + " " + strings.Repeat("b", 32)
	for _, input := range []string{valid[:63], internalSpace, "   "} {
		if err := ValidateSHA256Input(input); !errors.Is(err, errSHAInvalid) {
			t.Fatalf("ValidateSHA256Input(%q) err = %v, want errSHAInvalid", input, err)
		}
	}
}
