// vf_test.go 覆盖校验文件模块：选择方式导航、路径校验、文件管理器选择/取消、
// SHA-256 标准值、中断、结果页 40 列宽度与哈希不截断、剪贴板缺失降级。
package vf

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/files"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 常用按键消息。
var (
	keyUp    = tea.KeyMsg{Type: tea.KeyUp}
	keyDown  = tea.KeyMsg{Type: tea.KeyDown}
	keyLeft  = tea.KeyMsg{Type: tea.KeyLeft}
	keyRight = tea.KeyMsg{Type: tea.KeyRight}
	keyEnter = tea.KeyMsg{Type: tea.KeyEnter}
	keyEsc   = tea.KeyMsg{Type: tea.KeyEsc}
	keyCtrlC = tea.KeyMsg{Type: tea.KeyCtrlC}
)

// ansiPattern 匹配 ANSI 颜色转义序列（按显示宽度校验时先剥离）。
var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

// stripANSI 去掉 ANSI 转义序列。
func stripANSI(text string) string {
	return ansiPattern.ReplaceAllString(text, "")
}

// update 执行一次 Update 并只取命令。
func update(model *Model, msg tea.Msg) tea.Cmd {
	_, cmd := model.Update(msg)
	return cmd
}

// newTestModel 构造测试用模块：HomeDir 指向给定目录，外部命令默认缺失。
func newTestModel(t *testing.T, home string) *Model {
	t.Helper()
	lookPath := func(string) (string, error) { return "", os.ErrNotExist }
	model := New(Options{
		HomeDir:  home,
		LookPath: lookPath,
		PickerOptions: files.Options{
			StartDir: home,
			LookPath: lookPath,
		},
	})
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	return model
}

// writeTestFile 在 home 下写入测试文件并返回路径与内容的 SHA-256。
func writeTestFile(t *testing.T, home, name, content string) (string, string) {
	t.Helper()
	path := filepath.Join(home, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	sum := sha256.Sum256([]byte(content))
	return path, hex.EncodeToString(sum[:])
}

// drive 执行异步命令并喂回消息，直到没有后续命令（5s 上限）。
func drive(t *testing.T, model *Model, cmd tea.Cmd) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for cmd != nil {
		if time.Now().After(deadline) {
			t.Fatal("等待异步消息超时")
		}
		result := make(chan tea.Msg, 1)
		go func(run tea.Cmd) { result <- run() }(cmd)
		select {
		case msg := <-result:
			_, cmd = model.Update(msg)
		case <-time.After(2 * time.Second):
			t.Fatal("等待异步消息超时")
		}
	}
}

// openInput 进入「输入路径…」屏。
func openInput(t *testing.T, model *Model) {
	t.Helper()
	update(model, keyEnter)
	if model.screen != screenInput {
		t.Fatalf("应进入输入路径屏，screen=%v", model.screen)
	}
}

// submitInputPath 在输入屏提交路径并返回开始校验的命令。
func submitInputPath(t *testing.T, model *Model, path string) tea.Cmd {
	t.Helper()
	openInput(t, model)
	model.input.SetValue(path)
	cmd := update(model, keyEnter)
	if cmd == nil {
		t.Fatalf("合法路径应开始校验，notice=%q", model.notice)
	}
	if model.screen != screenProgress {
		t.Fatalf("提交后应进入进度屏，screen=%v", model.screen)
	}
	return cmd
}

// checkToResult 通过输入路径跑完一次校验并停在结果页。
func checkToResult(t *testing.T, model *Model, path string) {
	t.Helper()
	drive(t, model, submitInputPath(t, model, path))
	if model.screen != screenResult {
		t.Fatalf("校验结束应进入结果页，screen=%v", model.screen)
	}
}

// assertScreen 校验恰好 height 行、每行显示宽度不超过 width（U-03）。
func assertScreen(t *testing.T, model *Model, width, height int) {
	t.Helper()
	model.Update(tea.WindowSizeMsg{Width: width, Height: height})
	lines := strings.Split(model.View(), "\n")
	if len(lines) != height {
		t.Fatalf("行数 = %d, want %d", len(lines), height)
	}
	for index, line := range lines {
		plain := stripANSI(line)
		if got := ui.Width(plain); got > width {
			t.Fatalf("width=%d row=%d 显示宽度 %d 超宽: %q", width, index, got, plain)
		}
	}
}

// compactView 返回去掉换行与空白的 View（用于断言哈希完整、未被截断）。
func compactView(model *Model) string {
	plain := stripANSI(model.View())
	return strings.Join(strings.Fields(plain), "")
}

// TestChoiceNavigation 验证选择方式屏 ↑↓ 导航、Enter 分流与 Esc 回主菜单（K-VF-01）。
func TestChoiceNavigation(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	if model.screen != screenChoice {
		t.Fatalf("初始屏幕应为选择方式屏，screen=%v", model.screen)
	}
	assertScreen(t, model, 40, 12)
	if view := stripANSI(model.View()); !strings.Contains(view, choiceTitle) || !strings.Contains(view, choiceSubtitle) {
		t.Fatalf("选择方式屏应显示标题/副标题:\n%s", view)
	}
	if model.Context() != contextChoice {
		t.Fatalf("Context = %q, want %q", model.Context(), contextChoice)
	}
	update(model, keyDown)
	if model.choiceCursor != 1 {
		t.Fatalf("↓ 后光标 = %d, want 1", model.choiceCursor)
	}
	update(model, keyDown)
	update(model, keyDown)
	if model.choiceCursor != choiceItemCount-1 {
		t.Fatalf("光标应停在末项，实际 %d", model.choiceCursor)
	}
	update(model, keyUp)
	if model.choiceCursor != choiceItemCount-2 {
		t.Fatalf("↑ 后光标 = %d", model.choiceCursor)
	}
	// Esc → 主菜单。
	cmd := update(model, keyEsc)
	if cmd == nil {
		t.Fatalf("Esc 应返回主菜单命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("Esc 应发送 BackToMenuMsg")
	}
	// 「取消」Enter → 主菜单。
	model.choiceCursor = int(choiceItemCancel)
	cmd = update(model, keyEnter)
	if cmd == nil {
		t.Fatalf("取消应返回主菜单命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("取消应发送 BackToMenuMsg")
	}
	// 「输入路径…」Enter → 输入屏。
	model.choiceCursor = int(choiceItemInput)
	update(model, keyEnter)
	if model.screen != screenInput {
		t.Fatalf("Enter 应进入输入屏，screen=%v", model.screen)
	}
	assertScreen(t, model, 40, 12)
	if model.Context() != contextInput {
		t.Fatalf("输入屏 Context = %q", model.Context())
	}
}

// TestInputPathValidation 验证空/不存在/目录三类非法路径红字提示且不跳转（VF-02）。
func TestInputPathValidation(t *testing.T) {
	home := t.TempDir()
	model := newTestModel(t, home)
	openInput(t, model)
	// 空路径。
	update(model, keyEnter)
	if !model.noticeError || !strings.Contains(model.notice, "请输入") {
		t.Fatalf("空路径提示 = %q (err=%v)", model.notice, model.noticeError)
	}
	if model.screen != screenInput {
		t.Fatalf("非法路径不应跳转，screen=%v", model.screen)
	}
	// 不存在。
	model.input.SetValue(filepath.Join(home, "nope.txt"))
	update(model, keyEnter)
	if !strings.Contains(model.notice, noticePathNotExist) || model.screen != screenInput {
		t.Fatalf("不存在路径提示 = %q screen=%v", model.notice, model.screen)
	}
	// 目录。
	model.input.SetValue(home)
	update(model, keyEnter)
	if !strings.Contains(model.notice, noticePathIsDir) || model.screen != screenInput {
		t.Fatalf("目录提示 = %q screen=%v", model.notice, model.screen)
	}
	// ~ 展开后合法。
	path, _ := writeTestFile(t, home, "a.txt", "hello")
	model.input.SetValue("~/a.txt")
	cmd := update(model, keyEnter)
	if cmd == nil || model.screen != screenProgress {
		t.Fatalf("~/ 展开路径应开始校验，notice=%q screen=%v", model.notice, model.screen)
	}
	drive(t, model, cmd)
	if model.screen != screenResult || model.path != path {
		t.Fatalf("校验后应到结果页，path=%q", model.path)
	}
}

// TestHashMatchesStdlib 验证结果与标准库 SHA-256 一致，并验证再校验一次（VF-03/VF-06）。
func TestHashMatchesStdlib(t *testing.T) {
	home := t.TempDir()
	path, want := writeTestFile(t, home, "data.bin", "trux toolbox vf test")
	model := newTestModel(t, home)
	checkToResult(t, model, path)
	if model.result.status != resultOK {
		t.Fatalf("结果状态 = %v, want OK（errText=%q）", model.result.status, model.result.errText)
	}
	if model.result.hash != want {
		t.Fatalf("SHA-256 = %q, want %q", model.result.hash, want)
	}
	if model.size != int64(len("trux toolbox vf test")) {
		t.Fatalf("大小 = %d", model.size)
	}
	if model.result.elapsed < 0 {
		t.Fatalf("耗时 = %v", model.result.elapsed)
	}
	// 再校验一次：按钮 1 → 重新进入进度屏并回到结果页。
	update(model, keyRight)
	if model.buttons.Cursor() != resultBtnRecheck {
		t.Fatalf("按钮光标 = %d, want %d", model.buttons.Cursor(), resultBtnRecheck)
	}
	drive(t, model, update(model, keyEnter))
	if model.screen != screenResult || model.result.hash != want {
		t.Fatalf("再校验一次失败，screen=%v hash=%q", model.screen, model.result.hash)
	}
}

// TestPickerSelectAndCancel 验证文件管理器选择模式选中文件（K-VF-03）。
func TestPickerSelectAndCancel(t *testing.T) {
	home := t.TempDir()
	path, want := writeTestFile(t, home, "picked.txt", "picked-content")
	model := newTestModel(t, home)
	// 选择方式 → 用文件管理器选择。
	update(model, keyDown)
	update(model, keyEnter)
	if model.screen != screenPicker || model.picker == nil {
		t.Fatalf("应进入选择模式，screen=%v", model.screen)
	}
	if got, wantContext := model.Context(), selectContext(home); got != wantContext {
		t.Fatalf("选择模式 Context = %q, want %q", got, wantContext)
	}
	if len(model.Hints()) == 0 {
		t.Fatalf("选择模式应有底栏提示")
	}
	assertScreen(t, model, 40, 12)
	// 首行是 ../，↓ 到 picked.txt，Enter 选中。
	update(model, keyDown)
	cmd := update(model, keyEnter)
	if cmd == nil {
		t.Fatalf("文件上 Enter 应返回选中消息")
	}
	msg := cmd()
	selected, ok := msg.(files.SelectedMsg)
	if !ok || selected.Path != path {
		t.Fatalf("选中消息 = %#v, want path %q", msg, path)
	}
	_, next := model.Update(selected)
	drive(t, model, next)
	if model.screen != screenResult || model.result.hash != want {
		t.Fatalf("选中后应完成校验，screen=%v hash=%q", model.screen, model.result.hash)
	}
}

// TestPickerCancelReturnsChoice 验证选择模式 Esc 取消回方式屏（K-VF-03）。
func TestPickerCancelReturnsChoice(t *testing.T) {
	home := t.TempDir()
	model := newTestModel(t, home)
	update(model, keyDown)
	update(model, keyEnter)
	if model.screen != screenPicker {
		t.Fatalf("应进入选择模式")
	}
	cmd := update(model, keyEsc)
	if cmd == nil {
		t.Fatalf("选择模式 Esc 应返回取消消息")
	}
	msg := cmd()
	if _, ok := msg.(files.SelectCanceledMsg); !ok {
		t.Fatalf("Esc 消息 = %#v, want SelectCanceledMsg", msg)
	}
	model.Update(msg)
	if model.screen != screenChoice || model.picker != nil {
		t.Fatalf("取消后应回方式屏，screen=%v picker=%v", model.screen, model.picker)
	}
}

// TestHashCancelStaysOnResult 验证 Ctrl+C 中断后停留结果页并显示「已中断」（VF-05）。
func TestHashCancelStaysOnResult(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "big.bin", "x")
	orig := hashFile
	t.Cleanup(func() { hashFile = orig })
	started := make(chan struct{})
	hashFile = func(ctx context.Context, _ string, _ func(int64, int64)) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	}
	model := newTestModel(t, home)
	cmd := submitInputPath(t, model, path)
	<-started
	if next := update(model, keyCtrlC); next != nil {
		// 取消只发信号，不应立刻切换屏幕。
		t.Fatalf("Ctrl+C 不应直接返回新命令")
	}
	drive(t, model, cmd)
	if model.screen != screenResult {
		t.Fatalf("中断后应停留结果页，screen=%v", model.screen)
	}
	if model.result.status != resultInterrupted {
		t.Fatalf("结果状态 = %v, want interrupted", model.result.status)
	}
	if view := stripANSI(model.View()); !strings.Contains(view, statusInterrupted) {
		t.Fatalf("结果页应显示「%s」，实际:\n%s", statusInterrupted, view)
	}
	assertScreen(t, model, 40, 20)
}

// TestResultWidth40AndHashNotTruncated 验证 40 列下不折行且 64 字符哈希完整显示（VF-04）。
func TestResultWidth40AndHashNotTruncated(t *testing.T) {
	home := t.TempDir()
	path, want := writeTestFile(t, home, "long-name-文件.txt", "hash folding check")
	model := newTestModel(t, home)
	checkToResult(t, model, path)
	assertScreen(t, model, 40, 20)
	view := stripANSI(model.View())
	for _, field := range []string{fieldFile, fieldSize, fieldHash, fieldElapsed} {
		if !strings.Contains(view, field) {
			t.Fatalf("结果页缺少字段 %q:\n%s", field, view)
		}
	}
	if compact := compactView(model); !strings.Contains(compact, want) {
		t.Fatalf("40 列下哈希被截断/丢失，hash=%q\n%s", want, view)
	}
	// 极小高度下也优先保证 64 字符哈希完整（VF-04 不得截断）。
	assertScreen(t, model, 40, 9)
	if compact := compactView(model); !strings.Contains(compact, want) {
		t.Fatalf("小高度下哈希被截断/丢失，hash=%q", want)
	}
}

// TestClipboardMissingDegradation 验证缺 termux-clipboard-set 时降级提示且哈希仍在屏幕上（VF-04）。
func TestClipboardMissingDegradation(t *testing.T) {
	home := t.TempDir()
	path, want := writeTestFile(t, home, "a.txt", "clip")
	model := newTestModel(t, home)
	checkToResult(t, model, path)
	if model.buttons.Cursor() != resultBtnCopy {
		t.Fatalf("结果页默认应停在复制按钮")
	}
	update(model, keyEnter)
	if !strings.Contains(model.notice, "termux-api") {
		t.Fatalf("缺工具提示 = %q，应提示安装 termux-api", model.notice)
	}
	if model.screen != screenResult {
		t.Fatalf("缺工具应停留结果页，screen=%v", model.screen)
	}
	if compact := compactView(model); !strings.Contains(compact, want) {
		t.Fatalf("降级后完整哈希应仍在屏幕上")
	}
}

// TestClipboardCopySuccess 验证复制走 LookPath 绝对路径并写入哈希（C-03/VF-04）。
func TestClipboardCopySuccess(t *testing.T) {
	home := t.TempDir()
	path, want := writeTestFile(t, home, "a.txt", "clipboard")
	capture := filepath.Join(home, "capture.txt")
	script := filepath.Join(home, "fake-termux-clipboard-set")
	content := "#!/bin/sh\nprintf '%s' \"$1\" > " + capture + "\n"
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("写入假剪贴板命令失败: %v", err)
	}
	model := New(Options{
		HomeDir:  home,
		LookPath: func(string) (string, error) { return script, nil },
		PickerOptions: files.Options{
			StartDir: home,
			LookPath: func(string) (string, error) { return "", os.ErrNotExist },
		},
	})
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	checkToResult(t, model, path)
	drive(t, model, update(model, keyEnter))
	if !strings.Contains(model.notice, noticeCopied) {
		t.Fatalf("复制成功提示 = %q", model.notice)
	}
	data, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("读取剪贴板捕获文件失败: %v", err)
	}
	if string(data) != want {
		t.Fatalf("剪贴板内容 = %q, want %q", string(data), want)
	}
}

// TestResultButtonsAndBack 验证结果页按钮切换、返回与 Esc 逐级返回（K-VF-04）。
func TestResultButtonsAndBack(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "a.txt", "buttons")
	model := newTestModel(t, home)
	checkToResult(t, model, path)
	// ←→ 与 ↑↓ 都能切换按钮。
	update(model, keyRight)
	update(model, keyDown)
	if model.buttons.Cursor() != resultBtnReturn {
		t.Fatalf("按钮光标 = %d, want %d", model.buttons.Cursor(), resultBtnReturn)
	}
	update(model, keyLeft)
	if model.buttons.Cursor() != resultBtnRecheck {
		t.Fatalf("← 后光标 = %d, want %d", model.buttons.Cursor(), resultBtnRecheck)
	}
	// 返回按钮 → 方式屏。
	update(model, keyRight)
	update(model, keyEnter)
	if model.screen != screenChoice {
		t.Fatalf("返回按钮应回方式屏，screen=%v", model.screen)
	}
	// Esc 在方式屏 → 主菜单。
	cmd := update(model, keyEsc)
	if cmd == nil {
		t.Fatalf("方式屏 Esc 应返回主菜单")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("应发送 BackToMenuMsg")
	}
}

// TestExpandHome 验证 ~ 展开规则（VF-02）。
func TestExpandHome(t *testing.T) {
	home := "/home/tester"
	tests := []struct {
		input string
		want  string
	}{
		{"~", home},
		{"~/a.txt", filepath.Join(home, "a.txt")},
		{"/abs/a.txt", "/abs/a.txt"},
		{"rel/a.txt", filepath.Join(home, "rel/a.txt")},
	}
	for _, test := range tests {
		if got := expandHome(test.input, home); got != test.want {
			t.Fatalf("expandHome(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

// TestChoiceHintsAndProgressScreen 验证进度屏与提示、40 列不折行（U-02/U-03）。
func TestChoiceHintsAndProgressScreen(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "a.txt", "progress")
	model := newTestModel(t, home)
	if len(model.Hints()) == 0 {
		t.Fatalf("方式屏应有底栏提示")
	}
	openInput(t, model)
	if len(model.Hints()) == 0 {
		t.Fatalf("输入屏应有底栏提示")
	}
	// 直接构造进度屏状态，验证 40 列渲染。
	model.screen = screenProgress
	model.path = path
	model.size = 4
	model.progress = progressState{read: 2, total: 4, elapsed: 120 * time.Millisecond}
	assertScreen(t, model, 40, 20)
	if !strings.Contains(stripANSI(model.View()), progressTitle) {
		t.Fatalf("进度屏缺少标题")
	}
	if model.Context() != contextProgress {
		t.Fatalf("进度屏 Context = %q", model.Context())
	}
}
