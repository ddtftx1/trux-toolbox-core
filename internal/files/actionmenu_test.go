// actionmenu_test.go 覆盖 v0.2 双击空格操作菜单：2 列网格导航、越界不绕回、
// 窄屏单列、快捷键屏蔽与动作分派（FM-07/FM-09, K-FM-02）。
package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// openFileMenuModel 构造带一个文件的模型并打开文件项操作菜单。
func openFileMenuModel(t *testing.T) *Model {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, root)
	model.cursor = 1
	model.openActionMenu()
	if model.menu == nil {
		t.Fatalf("openActionMenu 应打开菜单")
	}
	return model
}

// selectedAction 返回菜单当前选中项的动作类型。
func selectedAction(t *testing.T, model *Model) actionKind {
	t.Helper()
	item, ok := model.menu.selected()
	if !ok {
		t.Fatalf("菜单应有选中项")
	}
	return item.kind
}

// pressMenu 给菜单发一个按键。
func pressMenu(model *Model, msg tea.KeyMsg) {
	update(model, msg)
}

// TestActionMenuFileGridNavigation 验证文件项 2 列网格导航与越界不绕回（K-FM-02）。
func TestActionMenuFileGridNavigation(t *testing.T) {
	model := openFileMenuModel(t)
	model.menu = nil
	openActionMenuFor(t, model)
	if got := selectedAction(t, model); got != actionOpen {
		t.Fatalf("初始选中 = %v, want actionOpen", got)
	}
	// 上/左越界不动。
	pressMenu(model, keyUp)
	pressMenu(model, keyLeft)
	if got := selectedAction(t, model); got != actionOpen {
		t.Fatalf("左上越界不应移动，got %v", got)
	}
	// 右移一列 → 详情。
	pressMenu(model, keyRight)
	if got := selectedAction(t, model); got != actionDetail {
		t.Fatalf("右移后 = %v, want actionDetail", got)
	}
	// 再右越界不动。
	pressMenu(model, keyRight)
	if got := selectedAction(t, model); got != actionDetail {
		t.Fatalf("右列越界不应移动，got %v", got)
	}
	// 下移一行 → 剪切（第 2 行右列）。
	pressMenu(model, keyDown)
	if got := selectedAction(t, model); got != actionCut {
		t.Fatalf("下移后 = %v, want actionCut", got)
	}
	// 左移一列 → 复制。
	pressMenu(model, keyLeft)
	if got := selectedAction(t, model); got != actionCopy {
		t.Fatalf("左移后 = %v, want actionCopy", got)
	}
	// 一路上移到行边界后不再移动。
	for i := 0; i < 3; i++ {
		pressMenu(model, keyUp)
	}
	if got := selectedAction(t, model); got != actionOpen {
		t.Fatalf("上行到首行即止，got %v", got)
	}
	// 菜单仍打开。
	if model.menu == nil {
		t.Fatalf("导航不应关闭菜单")
	}
}

// TestActionMenuParentGridNavigation 验证 ../ 菜单 2 列 × 3 行，末行右列缺项时不右移。
func TestActionMenuParentGridNavigation(t *testing.T) {
	root := t.TempDir()
	model := newTestModel(t, root)
	model.cursor = 0
	openActionMenuFor(t, model)
	if model.menu == nil {
		t.Fatalf("../ 上也应能打开操作菜单")
	}
	cells := model.menu.cells()
	if len(cells) != 5 {
		t.Fatalf("../ 菜单项数 = %d, want 5", len(cells))
	}
	if got := selectedAction(t, model); got != actionPaste {
		t.Fatalf("初始选中 = %v, want actionPaste", got)
	}
	// 移到末行左列「排序」。
	pressMenu(model, keyDown) // 多选
	pressMenu(model, keyDown) // 排序
	if got := selectedAction(t, model); got != actionSort {
		t.Fatalf("末行选中 = %v, want actionSort", got)
	}
	// 末行只有左列，→ 不移动。
	pressMenu(model, keyRight)
	if got := selectedAction(t, model); got != actionSort {
		t.Fatalf("末行右列缺项时不应右移，got %v", got)
	}
	// ↓ 越界不动。
	pressMenu(model, keyDown)
	if got := selectedAction(t, model); got != actionSort {
		t.Fatalf("末行 ↓ 不应移动，got %v", got)
	}
	// 回第一行左列。
	pressMenu(model, keyUp)
	pressMenu(model, keyUp)
	if got := selectedAction(t, model); got != actionPaste {
		t.Fatalf("回到首行 = %v, want actionPaste", got)
	}
	// 首行右列存在：→ 新建。
	pressMenu(model, keyRight)
	if got := selectedAction(t, model); got != actionNew {
		t.Fatalf("首行右移 = %v, want actionNew", got)
	}
}

// TestActionMenuNarrowSingleColumn 验证 <40 列时退化为单列、行优先展开（K-FM-02）。
func TestActionMenuNarrowSingleColumn(t *testing.T) {
	model := openFileMenuModel(t)
	model.width = 39
	// 行优先顺序：打开 详情 复制 剪切 粘贴 删除 重命名 多选 位置 排序。
	want := []actionKind{
		actionOpen, actionDetail, actionCopy, actionCut, actionPaste,
		actionDelete, actionRename, actionMulti, actionLocation, actionSort,
	}
	for index, kind := range want {
		if got := selectedAction(t, model); got != kind {
			t.Fatalf("第 %d 项 = %v, want %v", index, got, kind)
		}
		if index == len(want)-1 {
			break
		}
		pressMenu(model, keyDown)
	}
	// 单列模式左右不做事。
	pressMenu(model, keyRight)
	pressMenu(model, keyLeft)
	if got := selectedAction(t, model); got != actionSort {
		t.Fatalf("单列模式左右不应移动，got %v", got)
	}
	// 末尾再 ↓ 不移动。
	pressMenu(model, keyDown)
	if got := selectedAction(t, model); got != actionSort {
		t.Fatalf("单列末尾 ↓ 不应移动，got %v", got)
	}
}

// TestActionMenuBlocksAccelerators 验证菜单打开时屏蔽 ctrl+c/x/v/s 等加速键（K-FM-02）。
func TestActionMenuBlocksAccelerators(t *testing.T) {
	model := openFileMenuModel(t)
	update(model, tea.KeyMsg{Type: tea.KeyCtrlC})
	update(model, tea.KeyMsg{Type: tea.KeyCtrlX})
	update(model, tea.KeyMsg{Type: tea.KeyCtrlV})
	update(model, runeKey("s"))
	if model.clipboard != nil {
		t.Fatalf("菜单打开时 Ctrl+C/X 不应标记剪贴板")
	}
	if model.op != nil {
		t.Fatalf("菜单打开时 Ctrl+V 不应启动粘贴")
	}
	if model.screen != screenList {
		t.Fatalf("菜单打开时 s 不应打开排序屏，screen=%v", model.screen)
	}
	if model.menu == nil {
		t.Fatalf("屏蔽加速键后菜单应保持打开")
	}
	// Esc 关闭菜单。
	update(model, keyEsc)
	if model.menu != nil {
		t.Fatalf("Esc 应关闭操作菜单")
	}
	// 关闭后加速键恢复。
	update(model, tea.KeyMsg{Type: tea.KeyCtrlC})
	if model.clipboard == nil {
		t.Fatalf("菜单关闭后 Ctrl+C 应恢复复制标记")
	}
}

// TestActionMenuQCloses 验证 q 关闭菜单（K-FM-02）。
func TestActionMenuQCloses(t *testing.T) {
	model := openFileMenuModel(t)
	update(model, runeKey("q"))
	if model.menu != nil {
		t.Fatalf("q 应关闭操作菜单")
	}
	if model.screen != screenList {
		t.Fatalf("q 关闭菜单后应留在列表")
	}
}

// TestActionMenuDispatchesScreens 验证菜单动作到各屏幕/弹窗的分派（FM-09）。
func TestActionMenuDispatchesScreens(t *testing.T) {
	tests := []struct {
		name  string
		kind  actionKind
		check func(t *testing.T, model *Model)
	}{
		{"location", actionLocation, func(t *testing.T, model *Model) {
			if model.screen != screenLocation {
				t.Fatalf("screen = %v, want screenLocation", model.screen)
			}
		}},
		{"sort", actionSort, func(t *testing.T, model *Model) {
			if model.screen != screenSort {
				t.Fatalf("screen = %v, want screenSort", model.screen)
			}
		}},
		{"new on parent", actionNew, func(t *testing.T, model *Model) {
			if model.modal == nil || model.modal.kind != modalNewChoice {
				t.Fatalf("应打开新建选择弹窗")
			}
		}},
		{"multi", actionMulti, func(t *testing.T, model *Model) {
			if !model.multi {
				t.Fatalf("应进入多选模式")
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			model := openFileMenuModel(t)
			model.menu = nil
			if test.kind == actionNew {
				// 新建只在 ../ 菜单提供（FM-07）。
				model.cursor = 0
			}
			update(model, chooseMenuAction(t, model, test.kind))
			test.check(t, model)
		})
	}
}

// TestActionMenuRenameFromList 验证菜单「重命名」对列表当前项生效（FD-05）。
func TestActionMenuRenameFromList(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "old.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, root)
	model.cursor = 1
	chooseMenuAction(t, model, actionRename)
	if model.modal == nil || model.modal.kind != modalInput {
		t.Fatalf("重命名应打开输入弹窗")
	}
	if model.modal.input.Value() != "old.txt" {
		t.Fatalf("重命名输入框应回填原名，实际 %q", model.modal.input.Value())
	}
	model.modal.input.SetValue("new.txt")
	update(model, keyEnter)
	if model.modal != nil {
		t.Fatalf("合法重命名后应关闭弹窗")
	}
	if _, err := os.Lstat(filepath.Join(root, "new.txt")); err != nil {
		t.Fatalf("重命名结果不存在: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("旧文件名仍存在")
	}
}

// TestActionMenuOpenUsesEnterBehavior 验证菜单「打开」复用 Enter 分流（文本进编辑器）。
func TestActionMenuOpenUsesEnterBehavior(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, root)
	model.cursor = 1
	chooseMenuAction(t, model, actionOpen)
	// newTestModel 注入的 LookPath 恒失败：文本应进入编辑器缺失提示屏。
	if model.screen != screenEditorMissing {
		t.Fatalf("菜单「打开」应走 Enter 分流，screen=%v", model.screen)
	}
}

// TestActionMenuPasteEmptyClipboard 验证 ../ 菜单粘贴空剪贴板时的提示。
func TestActionMenuPasteEmptyClipboard(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	model.cursor = 0
	chooseMenuAction(t, model, actionPaste)
	if !strings.Contains(model.notice, "粘贴板为空") {
		t.Fatalf("空剪贴板提示 = %q", model.notice)
	}
	if model.screen != screenList {
		t.Fatalf("不应离开列表")
	}
}

// TestActionMenuTitleSanitized 验证菜单标题先净化再截断（文件名控制字符不进入终端）。
func TestActionMenuTitleSanitized(t *testing.T) {
	root := t.TempDir()
	name := "bad\x1b[31mname.txt"
	if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
		t.Fatalf("创建控制字符文件名失败: %v", err)
	}
	model := newTestModel(t, root)
	model.cursor = 1
	model.openActionMenu()
	rows := model.actionMenuRows(80, 20)
	for _, row := range rows {
		if strings.ContainsAny(row.text, "\x1b\n\r\t") {
			t.Fatalf("菜单标题/内容含控制字符: %q", row.text)
		}
	}
}
