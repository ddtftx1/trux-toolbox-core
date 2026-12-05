// vf_test.go 覆盖校验文件模块（内置 SHA-256 单算法路径）：选择方式导航、路径校验、
// 期望值输入与非法值、已知 "abc" 的 SHA-256 匹配/不匹配、picker 选中、重新输入、
// 中断、40 列渲染与复制实际哈希。多算法/附加包融合用例见 algo_test.go。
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

// knownABC 是字符串 "abc" 的标准 SHA-256（用于匹配断言）。
const knownABC = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"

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

// newTestModel 构造内置 SHA-256 单算法模块：HomeDir 指向给定目录，外部命令缺失。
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

// chooseFileViaInput 通过手打路径选中文件，并停在期望值输入屏（单算法）。
func chooseFileViaInput(t *testing.T, model *Model, path string) {
	t.Helper()
	openInput(t, model)
	model.input.SetValue(path)
	if cmd := update(model, keyEnter); cmd != nil {
		t.Fatalf("合法路径不应直接开始计算，应先进入期望值输入屏")
	}
	if model.screen != screenExpected {
		t.Fatalf("选完文件应进入期望值屏，screen=%v", model.screen)
	}
}

// submitExpected 在期望值屏填值并提交，返回开始计算的命令。
func submitExpected(t *testing.T, model *Model, expected string) tea.Cmd {
	t.Helper()
	if model.screen != screenExpected {
		t.Fatalf("当前不在期望值屏，screen=%v", model.screen)
	}
	model.expectedInput.SetValue(expected)
	cmd := update(model, keyEnter)
	if cmd == nil {
		t.Fatalf("合法期望值应开始校验，notice=%q", model.notice)
	}
	if model.screen != screenProgress {
		t.Fatalf("提交合法期望值后应进入进度屏，screen=%v", model.screen)
	}
	return cmd
}

// checkToResult 通过输入路径 + 期望值跑完一次校验并停在结果页。
func checkToResult(t *testing.T, model *Model, path, expected string) {
	t.Helper()
	chooseFileViaInput(t, model, path)
	drive(t, model, submitExpected(t, model, expected))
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

// TestInputPathValidation 验证空/不存在/目录三类非法路径红字提示且不跳转（VF-02），
// 合法路径进入期望值屏。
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
	// ~ 展开后合法 → 期望值屏（不直接计算）。
	path, _ := writeTestFile(t, home, "a.txt", "hello")
	model.input.SetValue("~/a.txt")
	if cmd := update(model, keyEnter); cmd != nil {
		t.Fatalf("合法路径不应直接开始计算")
	}
	if model.screen != screenExpected || model.path != path {
		t.Fatalf("合法路径应进入期望值屏，screen=%v path=%q", model.screen, model.path)
	}
	if model.Context() != contextExpected {
		t.Fatalf("期望值屏 Context = %q", model.Context())
	}
}

// TestKnownSHA256Match 验证已知 "abc" 的 SHA-256 匹配通过（大小写均可）。
func TestKnownSHA256Match(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	for _, expected := range []string{knownABC, strings.ToUpper(knownABC)} {
		model := newTestModel(t, home)
		checkToResult(t, model, path, expected)
		if model.result.status != resultOK {
			t.Fatalf("结果状态 = %v, want OK（errText=%q）", model.result.status, model.result.errText)
		}
		if !model.result.match {
			t.Fatalf("期望 %q 应匹配成功", expected)
		}
		if model.result.actual != knownABC {
			t.Fatalf("实际 SHA-256 = %q, want %q", model.result.actual, knownABC)
		}
		view := stripANSI(model.View())
		for _, field := range []string{fieldAlgorithm, fieldExpected, fieldActual} {
			if !strings.Contains(view, field) {
				t.Fatalf("结果页缺少字段 %q:\n%s", field, view)
			}
		}
		if !strings.Contains(view, fieldAlgorithm+builtinAlgoName) {
			t.Fatalf("结果页应显示算法 %q:\n%s", builtinAlgoName, view)
		}
		if !strings.Contains(view, fieldConclusion+statusMatch) {
			t.Fatalf("结论应为「%s」:\n%s", statusMatch, view)
		}
	}
}

// TestSHA256Mismatch 验证期望值与实际值不一致时显示「不匹配」。
func TestSHA256Mismatch(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	model := newTestModel(t, home)
	wrong := strings.Repeat("0", sha256HexLength)
	checkToResult(t, model, path, wrong)
	if model.result.status != resultOK {
		t.Fatalf("结果状态 = %v, want OK", model.result.status)
	}
	if model.result.match {
		t.Fatalf("错误期望值不应匹配成功")
	}
	if model.result.actual != knownABC {
		t.Fatalf("实际 SHA-256 = %q, want %q", model.result.actual, knownABC)
	}
	view := stripANSI(model.View())
	if !strings.Contains(view, fieldConclusion+statusMismatch) {
		t.Fatalf("结论应为「%s」:\n%s", statusMismatch, view)
	}
}

// TestExpectedInputValidation 验证空/长度/非 hex 的期望值红字提示且不跳转。
func TestExpectedInputValidation(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "a.txt", "validation")
	model := newTestModel(t, home)
	chooseFileViaInput(t, model, path)

	// 空输入。
	update(model, keyEnter)
	if !model.noticeError || !strings.Contains(model.notice, expectedEmptyNotice(builtinAlgoName)) {
		t.Fatalf("空期望值提示 = %q (err=%v)", model.notice, model.noticeError)
	}
	if model.screen != screenExpected {
		t.Fatalf("空期望值不应跳转，screen=%v", model.screen)
	}
	// 非法值：长度/字符。
	for _, invalid := range []string{
		"abc",
		strings.Repeat("a", sha256HexLength-1),
		strings.Repeat("a", sha256HexLength+1),
		strings.Repeat("z", sha256HexLength),
	} {
		model.expectedInput.SetValue(invalid)
		update(model, keyEnter)
		if !strings.Contains(model.notice, expectedInvalidNotice(builtinAlgoName, sha256HexLength)) ||
			model.screen != screenExpected {
			t.Fatalf("非法期望值 %q 提示 = %q screen=%v", invalid, model.notice, model.screen)
		}
	}
	// Esc 回方式屏。
	update(model, keyEsc)
	if model.screen != screenChoice {
		t.Fatalf("期望值屏 Esc 应回方式屏，screen=%v", model.screen)
	}
}

// TestExpectedPasteWhitespaceCleaning 验证粘贴带来的空格/换行/制表符被清洗后仍能校验。
func TestExpectedPasteWhitespaceCleaning(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	model := newTestModel(t, home)
	chooseFileViaInput(t, model, path)
	pasted := "  " + knownABC[:16] + " \n " + knownABC[16:32] + "\t" + knownABC[32:48] + "\r\n" + knownABC[48:] + "  "
	update(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(pasted), Paste: true})
	cmd := update(model, keyEnter)
	if cmd == nil {
		t.Fatalf("清洗空白后粘贴值应合法，notice=%q", model.notice)
	}
	if model.screen != screenProgress {
		t.Fatalf("合法粘贴值应进入进度屏，screen=%v", model.screen)
	}
	drive(t, model, cmd)
	if !model.result.match {
		t.Fatalf("粘贴清洗后应匹配成功，actual=%q", model.result.actual)
	}
}

// TestPickerSelectThenExpected 验证 picker 选中文件后进入期望值屏（而不是直接算）。
func TestPickerSelectThenExpected(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "picked.txt", "abc")
	model := newTestModel(t, home)
	// 选择方式 → 用文件管理器选择。
	update(model, keyDown)
	update(model, keyEnter)
	if model.screen != screenPicker || model.picker == nil {
		t.Fatalf("应进入选择模式，screen=%v", model.screen)
	}
	if got, want := model.Context(), selectContext(home); got != want {
		t.Fatalf("选择模式 Context = %q, want %q", got, want)
	}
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
	if next != nil {
		t.Fatalf("选中文件不应直接开始计算")
	}
	if model.screen != screenExpected || model.picker != nil {
		t.Fatalf("选中后应进入期望值屏，screen=%v picker=%v", model.screen, model.picker)
	}
	drive(t, model, submitExpected(t, model, knownABC))
	if !model.result.match {
		t.Fatalf("picker 选中后校验应匹配")
	}
}

// TestReinputFlow 验证结果页「重新输入」回到期望值屏、文件不变，并可改成正确值重算。
func TestReinputFlow(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	model := newTestModel(t, home)
	wrong := strings.Repeat("0", sha256HexLength)
	checkToResult(t, model, path, wrong)
	if model.result.match {
		t.Fatalf("前置条件：错误值不应匹配")
	}
	// 结果页按钮：0=复制哈希，1=重新输入，2=返回。
	update(model, keyRight)
	if model.buttons.Cursor() != resultBtnReinput {
		t.Fatalf("按钮光标 = %d, want %d", model.buttons.Cursor(), resultBtnReinput)
	}
	update(model, keyEnter)
	if model.screen != screenExpected {
		t.Fatalf("重新输入应回期望值屏，screen=%v", model.screen)
	}
	if model.path != path {
		t.Fatalf("重新输入后文件应不变，path=%q want %q", model.path, path)
	}
	if got := model.expectedInput.Value(); got != wrong {
		t.Fatalf("重新输入应回填上次期望值，got=%q", got)
	}
	model.expectedInput.SetValue(knownABC)
	drive(t, model, submitExpected(t, model, knownABC))
	if !model.result.match {
		t.Fatalf("改为正确期望值后应匹配成功")
	}
}

// TestHashCancelStaysOnResult 验证 Ctrl+C/Esc 中断后停留结果页并显示「已中断」（VF-05）。
func TestHashCancelStaysOnResult(t *testing.T) {
	cases := []struct {
		name string
		key  tea.KeyMsg
	}{
		{"ctrl+c", keyCtrlC},
		{"esc", keyEsc},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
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
			chooseFileViaInput(t, model, path)
			cmd := submitExpected(t, model, knownABC)
			<-started
			if next := update(model, test.key); next != nil {
				t.Fatalf("中断只应发取消信号，不应立即返回新命令")
			}
			drive(t, model, cmd)
			if model.screen != screenResult {
				t.Fatalf("中断后应停留结果页，screen=%v", model.screen)
			}
			if model.result.status != resultInterrupted {
				t.Fatalf("结果状态 = %v, want interrupted", model.result.status)
			}
			view := stripANSI(model.View())
			if !strings.Contains(view, fieldConclusion+statusInterrupted) {
				t.Fatalf("结果页结论应为「已中断」:\n%s", view)
			}
			if !strings.Contains(view, interruptedActual) {
				t.Fatalf("结果页实际值应显示「%s」", interruptedActual)
			}
			assertScreen(t, model, 40, 20)
		})
	}
}

// TestResultWidth40AndHashNotTruncated 验证 40 列下不折行且期望/实际 64 字符哈希完整（VF-04）。
func TestResultWidth40AndHashNotTruncated(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "long-name-文件.txt", "hash folding check")
	model := newTestModel(t, home)
	checkToResult(t, model, path, knownABC)
	assertScreen(t, model, 40, 20)
	view := stripANSI(model.View())
	for _, field := range []string{fieldAlgorithm, fieldFile, fieldSize, fieldExpected, fieldActual, fieldElapsed, fieldConclusion} {
		if !strings.Contains(view, field) {
			t.Fatalf("结果页缺少字段 %q:\n%s", field, view)
		}
	}
	compact := compactView(model)
	if !strings.Contains(compact, knownABC) {
		t.Fatalf("40 列下期望哈希被截断/丢失，expected=%q\n%s", knownABC, view)
	}
	sum := sha256.Sum256([]byte("hash folding check"))
	actual := hex.EncodeToString(sum[:])
	if !strings.Contains(compact, actual) {
		t.Fatalf("40 列下实际哈希被截断/丢失，actual=%q\n%s", actual, view)
	}
	if !strings.Contains(view, fieldConclusion+statusMismatch) {
		t.Fatalf("结论字段应显示「不匹配」")
	}
}

// TestClipboardMissingDegradation 验证缺 termux-clipboard-set 时降级提示且实际哈希仍在屏幕上（VF-04）。
func TestClipboardMissingDegradation(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	model := newTestModel(t, home)
	checkToResult(t, model, path, knownABC)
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
	if compact := compactView(model); !strings.Contains(compact, knownABC) {
		t.Fatalf("降级后完整实际哈希应仍在屏幕上")
	}
}

// TestClipboardCopySuccess 验证复制的是实际哈希，且走 LookPath 绝对路径（C-03/VF-04）。
func TestClipboardCopySuccess(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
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
	checkToResult(t, model, path, knownABC)
	drive(t, model, update(model, keyEnter))
	if !strings.Contains(model.notice, noticeCopied) {
		t.Fatalf("复制成功提示 = %q", model.notice)
	}
	data, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("读取剪贴板捕获文件失败: %v", err)
	}
	if string(data) != knownABC {
		t.Fatalf("剪贴板内容 = %q, want 实际哈希 %q", string(data), knownABC)
	}
}

// TestResultButtonsAndBack 验证结果页按钮切换、返回与 Esc 逐级返回（K-VF-04）。
func TestResultButtonsAndBack(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	model := newTestModel(t, home)
	checkToResult(t, model, path, knownABC)
	if model.buttons.Cursor() != resultBtnCopy {
		t.Fatalf("默认按钮 = %d, want %d", model.buttons.Cursor(), resultBtnCopy)
	}
	update(model, keyRight)
	if model.buttons.Cursor() != resultBtnReinput {
		t.Fatalf("→ 后按钮 = %d, want %d", model.buttons.Cursor(), resultBtnReinput)
	}
	update(model, keyDown)
	if model.buttons.Cursor() != resultBtnReturn {
		t.Fatalf("↓ 后按钮 = %d, want %d", model.buttons.Cursor(), resultBtnReturn)
	}
	update(model, keyRight)
	if model.buttons.Cursor() != resultBtnCopy {
		t.Fatalf("→ 应循环回首个按钮，实际 %d", model.buttons.Cursor())
	}
	update(model, keyLeft)
	if model.buttons.Cursor() != resultBtnReturn {
		t.Fatalf("← 应循环到末个按钮，实际 %d", model.buttons.Cursor())
	}
	// 返回按钮 → 方式屏。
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

// TestExpectedScreenShowsFileAndSize 验证期望值屏可见算法/文件名/大小。
func TestExpectedScreenShowsFileAndSize(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "abc.txt", "abc")
	model := newTestModel(t, home)
	chooseFileViaInput(t, model, path)
	assertScreen(t, model, 40, 20)
	view := stripANSI(model.View())
	if !strings.Contains(view, expectedTitleText(builtinAlgoName)) {
		t.Fatalf("期望值屏缺少标题:\n%s", view)
	}
	if !strings.Contains(view, fieldAlgorithm+builtinAlgoName) {
		t.Fatalf("期望值屏应显示算法:\n%s", view)
	}
	if !strings.Contains(compactView(model), filepath.Base(path)) {
		t.Fatalf("期望值屏应显示文件名 %q", filepath.Base(path))
	}
	if !strings.Contains(view, files.FormatSize(int64(len("abc")))) {
		t.Fatalf("期望值屏应显示文件大小:\n%s", view)
	}
	if len(model.Hints()) == 0 {
		t.Fatalf("期望值屏应有底栏提示")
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

// TestProgressScreenShowsExpected 验证进度屏显示算法/文件/期望值，40 列不折行（U-02/U-03）。
func TestProgressScreenShowsExpected(t *testing.T) {
	home := t.TempDir()
	path, _ := writeTestFile(t, home, "a.txt", "progress")
	model := newTestModel(t, home)
	chooseFileViaInput(t, model, path)
	model.expected = knownABC
	model.screen = screenProgress
	model.progress = progressState{read: 2, total: 4, elapsed: 120 * time.Millisecond}
	assertScreen(t, model, 40, 20)
	view := stripANSI(model.View())
	if !strings.Contains(view, progressTitleText(builtinAlgoName)) {
		t.Fatalf("进度屏缺少标题")
	}
	if !strings.Contains(view, fieldAlgorithm+builtinAlgoName) {
		t.Fatalf("进度屏应显示算法")
	}
	if !strings.Contains(compactView(model), knownABC) {
		t.Fatalf("进度屏应显示完整期望值:\n%s", view)
	}
	if model.Context() != contextProgress {
		t.Fatalf("进度屏 Context = %q", model.Context())
	}
	if len(model.Hints()) == 0 {
		t.Fatalf("进度屏应有底栏提示")
	}
}
