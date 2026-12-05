// xd_test.go 覆盖选择方式/输入路径/非归档提示/目标默认值/合并确认/结果动作与路径展开。
package xd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/files"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// TestMethodScreenFlow 验证方式屏：Esc 返回主菜单、Enter 进入输入屏、
// 文件管理器选择项进入选择模式、取消项返回主菜单（K-VF-01）。
func TestMethodScreenFlow(t *testing.T) {
	// 首屏动作选择：解压文件 / 压缩文件 / 取消。
	m := newTestModel(t, 40, 10)
	if m.screen != screenAction {
		t.Fatalf("初始屏幕 = %v，期望动作选择屏", m.screen)
	}
	if lines := strings.Split(m.View(), "\n"); len(lines) != 10 {
		t.Fatalf("动作屏行数 = %d，期望 10", len(lines))
	}
	actionView := m.View()
	for _, want := range []string{actionExtract, actionCompress} {
		if !strings.Contains(actionView, want) {
			t.Fatalf("动作屏缺少 %q：\n%s", want, actionView)
		}
	}

	// Esc → 返回主菜单。
	_, cmd := update(t, m, keyEsc())
	if cmd == nil {
		t.Fatal("动作屏 Esc 应返回命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("动作屏 Esc 命令 = %T，期望 ui.BackToMenuMsg", cmd())
	}

	// Enter（默认第一项「解压文件」）→ 解压方式屏。
	next, _ := update(t, m, keyEnter())
	if next.screen != screenMethod {
		t.Fatalf("进入解压后 screen = %v，期望方式屏", next.screen)
	}

	// Enter（默认第一项）→ 输入路径屏。
	next, _ = update(t, next, keyEnter())
	if next.screen != screenInput {
		t.Fatalf("Enter 第一项后 screen = %v，期望输入屏", next.screen)
	}
	// 输入屏 Esc → 回方式屏。
	next, _ = update(t, next, keyEsc())
	if next.screen != screenMethod {
		t.Fatalf("输入屏 Esc 后 screen = %v，期望方式屏", next.screen)
	}

	// ↓ 到「用文件管理器选择」→ 选择模式。
	next, _ = update(t, next, keyDown())
	next, _ = update(t, next, keyEnter())
	if next.screen != screenPicker || next.picker == nil {
		t.Fatalf("选择项后 screen=%v picker=%v，期望选择模式", next.screen, next.picker)
	}
	// 选择模式取消 → 回方式屏，不退出模块。
	next, _ = update(t, next, files.SelectCanceledMsg{})
	if next.screen != screenMethod {
		t.Fatalf("选择取消后 screen = %v，期望方式屏", next.screen)
	}

	// ↓↓ 到「取消」→ 返回主菜单。
	m = newTestModel(t, 40, 10)
	m = enterExtractMethod(t, m)
	m, _ = update(t, m, keyDown())
	m, _ = update(t, m, keyDown())
	_, cmd = update(t, m, keyEnter())
	if cmd == nil {
		t.Fatal("取消项应返回主菜单命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("取消项命令 = %T，期望 ui.BackToMenuMsg", cmd())
	}
}

// TestInputPathValidation 验证手打路径：空/不存在/目录均红字提示且不跳转；
// 非归档文件进入提示屏，提示屏可重新选择或返回方式屏（XD-03 / K-VF-02）。
func TestInputPathValidation(t *testing.T) {
	m := newTestModel(t, 80, 24)
	m = enterInputScreen(t, m)

	// 空路径。
	next, _ := update(t, m, keyEnter())
	if next.screen != screenInput || next.inputErr != errPathEmpty {
		t.Fatalf("空路径：screen=%v err=%q", next.screen, next.inputErr)
	}

	// 不存在的路径。
	next.input = ui.NewInput()
	next.input.SetValue("/definitely/not/exists/a.zip")
	next, _ = update(t, next, keyEnter())
	if next.screen != screenInput || next.inputErr != errPathNotExist {
		t.Fatalf("不存在路径：screen=%v err=%q", next.screen, next.inputErr)
	}

	// 目录。
	dir := t.TempDir()
	next.input = ui.NewInput()
	next.input.SetValue(dir)
	next, _ = update(t, next, keyEnter())
	if next.screen != screenInput || next.inputErr != errPathNotFile {
		t.Fatalf("目录：screen=%v err=%q", next.screen, next.inputErr)
	}

	// 非归档文件 → 提示屏。
	txtPath := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(txtPath, []byte("x"), 0o644); err != nil {
		t.Fatalf("写测试文件失败: %v", err)
	}
	next.input = ui.NewInput()
	next.input.SetValue(txtPath)
	next, _ = update(t, next, keyEnter())
	if next.screen != screenUnsupported {
		t.Fatalf("非归档文件 screen = %v，期望提示屏", next.screen)
	}
	if !strings.Contains(next.View(), ".zip") || !strings.Contains(next.View(), ".tar.gz") {
		t.Fatalf("提示屏应列出支持的格式：\n%s", next.View())
	}

	// 「重新选择」→ 文件管理器选择模式。
	next, _ = update(t, next, keyEnter())
	if next.screen != screenPicker || next.picker == nil {
		t.Fatalf("重新选择后 screen=%v picker=%v", next.screen, next.picker)
	}
	next, _ = update(t, next, files.SelectCanceledMsg{})

	// 「返回」→ 方式屏（不退出模块）。
	next.screen = screenUnsupported
	next.unsupportedFocus = 0
	next, _ = update(t, next, keyRight())
	next, _ = update(t, next, keyEnter())
	if next.screen != screenMethod {
		t.Fatalf("提示屏返回后 screen = %v，期望方式屏", next.screen)
	}
}

// TestDefaultTargetDir 验证默认目标目录：.tar.gz 去两段，其余去一段（XD-04）。
func TestDefaultTargetDir(t *testing.T) {
	cases := []struct{ archivePath, want string }{
		{"/tmp/pkg.zip", "/tmp/pkg"},
		{"/tmp/pkg.7z", "/tmp/pkg"},
		{"/tmp/pkg.rar", "/tmp/pkg"},
		{"/tmp/pkg.tar.gz", "/tmp/pkg"},
		{"/tmp/pkg.tgz", "/tmp/pkg"},
		{"/tmp/.zip", filepath.Join("/tmp", fallbackTargetName)},
	}
	for _, tc := range cases {
		if got := defaultTargetDir(tc.archivePath); got != tc.want {
			t.Errorf("defaultTargetDir(%q) = %q，期望 %q", tc.archivePath, got, tc.want)
		}
	}
}

// TestTargetDefaultAndMergeConfirm 验证目标屏默认值、目标已存在时的合并确认与取消回退。
func TestTargetDefaultAndMergeConfirm(t *testing.T) {
	dir := t.TempDir()
	zipPath := createTestZipFile(t, dir)
	m := newTestModel(t, 80, 24)
	m = submitArchivePath(t, m, zipPath)
	if m.screen != screenTarget {
		t.Fatalf("提交归档后 screen = %v，期望目标屏", m.screen)
	}
	wantTarget := filepath.Join(dir, "hello")
	if got := m.targetInput.Value(); got != wantTarget {
		t.Fatalf("默认目标 = %q，期望 %q", got, wantTarget)
	}

	// 目标已存在 → 合并确认；n 回目标屏；再 Enter + y 继续解压。
	if err := os.MkdirAll(wantTarget, 0o755); err != nil {
		t.Fatalf("创建已存在目标失败: %v", err)
	}
	next, _ := update(t, m, keyEnter())
	if next.screen != screenConfirmMerge {
		t.Fatalf("目标已存在后 screen = %v，期望合并确认", next.screen)
	}
	if !strings.Contains(next.View(), mergePrompt) {
		t.Fatalf("合并确认屏缺少提示：\n%s", next.View())
	}
	next, _ = update(t, next, keyRune('n'))
	if next.screen != screenTarget {
		t.Fatalf("合并取消后 screen = %v，期望目标屏", next.screen)
	}

	next, _ = update(t, next, keyEnter())
	if next.screen != screenConfirmMerge {
		t.Fatalf("再次提交目标后 screen = %v，期望合并确认", next.screen)
	}
	next, cmd := update(t, next, keyRune('y'))
	if next.screen != screenRunning {
		t.Fatalf("确认合并后 screen = %v，期望执行屏", next.screen)
	}
	// 真实 zip 解压到已存在目录（合并）。
	result := drainToResult(t, next, cmd)
	if result.result.status != resultSuccess {
		t.Fatalf("合并解压结果 = %v（err=%q），期望成功", result.result.status, result.result.errText)
	}
	if _, err := os.Stat(filepath.Join(wantTarget, "hello.txt")); err != nil {
		t.Fatalf("合并解压后目标文件缺失: %v", err)
	}
}

// TestRealZipExtractToTempDir 验证选真实 zip → 默认目标 → 解压成功（archive 原生 zip）。
func TestRealZipExtractToTempDir(t *testing.T) {
	dir := t.TempDir()
	zipPath := createTestZipFile(t, dir)
	model := newTestModel(t, 80, 24)
	model = submitArchivePath(t, model, zipPath)
	if model.screen != screenTarget {
		t.Fatalf("提交归档后 screen = %v，期望目标屏", model.screen)
	}

	model, cmd := update(t, model, keyEnter())
	if model.screen != screenRunning {
		t.Fatalf("提交目标后 screen = %v，期望执行屏", model.screen)
	}
	result := drainToResult(t, model, cmd)
	if result.result.status != resultSuccess {
		t.Fatalf("解压结果 = %v（errText=%q），期望成功", result.result.status, result.result.errText)
	}
	target := filepath.Join(dir, "hello")
	if result.result.target != target {
		t.Fatalf("结果目标 = %q，期望 %q", result.result.target, target)
	}
	data, err := os.ReadFile(filepath.Join(target, "hello.txt"))
	if err != nil {
		t.Fatalf("解压文件缺失: %v", err)
	}
	if string(data) != "hello, xd" {
		t.Fatalf("解压内容 = %q", string(data))
	}
	if result.result.entries != 1 || result.result.total != 1 {
		t.Fatalf("条目数 = %d/%d，期望 1/1", result.result.entries, result.result.total)
	}
}

// TestResultScreenActions 验证结果页按钮：返回主菜单 / 再解压一个 / Esc 回方式屏。
func TestResultScreenActions(t *testing.T) {
	newResultModel := func() *Model {
		m := newTestModel(t, 80, 24)
		m.screen = screenResult
		m.result = resultState{status: resultSuccess, target: "/tmp/x", entries: 1, total: 1}
		return m
	}

	// 默认焦点「返回」：Enter → 主菜单。
	m := newResultModel()
	_, cmd := update(t, m, keyEnter())
	if cmd == nil {
		t.Fatal("结果页返回按钮应返回命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("结果页返回命令 = %T，期望 ui.BackToMenuMsg", cmd())
	}

	// ←→ 到「再解压一个」：Enter → 方式屏。
	m = newResultModel()
	m, _ = update(t, m, keyRight())
	m, _ = update(t, m, keyEnter())
	if m.screen != screenMethod {
		t.Fatalf("再解压一个后 screen = %v，期望方式屏", m.screen)
	}
	if m.archivePath != "" || len(m.logs) != 0 {
		t.Fatalf("再解压一个应清空状态：archive=%q logs=%d", m.archivePath, len(m.logs))
	}

	// Esc → 方式屏。
	m = newResultModel()
	m, _ = update(t, m, keyEsc())
	if m.screen != screenMethod {
		t.Fatalf("结果页 Esc 后 screen = %v，期望方式屏", m.screen)
	}
}

// TestPickerSelectionAndTildeExpansion 验证选择模式返回路径、~ 展开与默认目标。
func TestPickerSelectionAndTildeExpansion(t *testing.T) {
	home := t.TempDir()
	zipPath := filepath.Join(home, "a.zip")
	writeTestZip(t, zipPath, []struct{ Name, Content string }{{Name: "x.txt", Content: "x"}})

	m := New(Options{HomeDir: home, PickerOptions: files.Options{StartDir: home}})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model := next.(*Model)
	model = enterExtractMethod(t, model)
	// 方式屏选「用文件管理器选择」。
	model, _ = update(t, model, keyDown())
	model, _ = update(t, model, keyEnter())
	if model.screen != screenPicker || model.picker == nil {
		t.Fatalf("未进入选择模式：screen=%v picker=%v", model.screen, model.picker)
	}
	model, _ = update(t, model, files.SelectedMsg{Path: zipPath})
	if model.screen != screenTarget {
		t.Fatalf("选择 zip 后 screen = %v，期望目标屏", model.screen)
	}
	if want := filepath.Join(home, "a"); model.targetInput.Value() != want {
		t.Fatalf("默认目标 = %q，期望 %q", model.targetInput.Value(), want)
	}

	// ~ 展开：输入 "~/a.zip" 应被接受并进入目标屏。
	m2 := New(Options{HomeDir: home})
	next, _ = m2.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m2 = next.(*Model)
	m2 = enterInputScreen(t, m2)
	m2 = typeText(t, m2, "~/a.zip")
	m2, _ = update(t, m2, keyEnter())
	if m2.screen != screenTarget {
		t.Fatalf("~ 路径提交后 screen = %v，期望目标屏（err=%q）", m2.screen, m2.inputErr)
	}
	if want := filepath.Join(home, "a"); m2.targetInput.Value() != want {
		t.Fatalf("~ 展开默认目标 = %q，期望 %q", m2.targetInput.Value(), want)
	}
}

// TestTargetNotDirAndEmptyErrors 验证目标路径为空/已存在非目录时的红字提示。
func TestTargetNotDirAndEmptyErrors(t *testing.T) {
	dir := t.TempDir()
	zipPath := createTestZipFile(t, dir)
	model := newTestModel(t, 80, 24)
	model = submitArchivePath(t, model, zipPath)

	// 空目标。
	model.targetInput = ui.NewInput()
	next, _ := update(t, model, keyEnter())
	if next.screen != screenTarget || next.targetErr != errTargetEmpty {
		t.Fatalf("空目标：screen=%v err=%q", next.screen, next.targetErr)
	}

	// 目标是已存在的普通文件。
	filePath := filepath.Join(dir, "occupied")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatalf("写测试文件失败: %v", err)
	}
	next.targetInput = ui.NewInput()
	next.targetInput.SetValue(filePath)
	next, _ = update(t, next, keyEnter())
	if next.screen != screenTarget || next.targetErr != errTargetNotDir {
		t.Fatalf("目标为文件：screen=%v err=%q", next.screen, next.targetErr)
	}
}
