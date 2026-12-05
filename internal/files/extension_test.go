// extension_test.go 覆盖 CHG-005「扩展…」入口与 K-EXT 扩展包选择屏：
// 条件菜单项、空位跳过、窄屏单列、排序、Esc 返回菜单与调用上下文。
package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// extPkg 构造测试用扩展包。
func extPkg(name, display string, order int, accepts []string, kind string) packs.Package {
	return packs.Package{Manifest: packs.Manifest{
		Name:        name,
		Display:     display,
		Order:       order,
		Accepts:     accepts,
		AcceptsKind: kind,
	}}
}

// extCall 记录 RunExtension 的入参。
type extCall struct {
	called   bool
	pkg      packs.Package
	dir      string
	selected []string
	multi    bool
}

// newExtModel 构造带扩展包的模型。
func newExtModel(t *testing.T, dir string, pkgs []packs.Package, runner func(packs.Package, string, []string, bool) tea.Cmd) (*Model, *extCall) {
	t.Helper()
	call := &extCall{}
	if runner == nil {
		runner = func(pkg packs.Package, dir string, selected []string, multi bool) tea.Cmd {
			call.called = true
			call.pkg = pkg
			call.dir = dir
			call.selected = selected
			call.multi = multi
			return nil
		}
	}
	model := New(Options{
		StartDir:     dir,
		Extensions:   pkgs,
		RunExtension: runner,
		LookPath:     func(string) (string, error) { return "", os.ErrNotExist },
	})
	return model, call
}

// menuActionKinds 返回菜单行优先的动作序列。
func menuActionKinds(model *Model) []actionKind {
	kinds := make([]actionKind, 0, 12)
	for _, cell := range model.menu.cells() {
		kinds = append(kinds, cell.item.kind)
	}
	return kinds
}

// findMenuCell 返回菜单中指定动作的单元。
func findMenuCell(model *Model, kind actionKind) (actionCell, bool) {
	for _, cell := range model.menu.cells() {
		if cell.item.kind == kind {
			return cell, true
		}
	}
	return actionCell{}, false
}

// TestExtensionMenuShowsForMatching 验证匹配包存在时第 6 行左格出现「扩展…」。
func TestExtensionMenuShowsForMatching(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.foo")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model, _ := newExtModel(t, root, []packs.Package{
		extPkg("foo-tool", "Foo 工具", 10, []string{".foo"}, "file"),
	}, nil)
	model.cursor = 1
	openActionMenuFor(t, model)
	cell, ok := findMenuCell(model, actionExtension)
	if !ok {
		t.Fatalf("匹配包应显示「扩展…」项")
	}
	if cell.row != 5 || cell.col != 0 {
		t.Fatalf("扩展项位置 = (%d,%d), want (5,0)", cell.row, cell.col)
	}
	if len(model.menu.cells()) != 11 {
		t.Fatalf("菜单项数 = %d, want 11（10 + 扩展）", len(model.menu.cells()))
	}
}

// TestExtensionMenuHiddenNoMatch 验证无 accepts 匹配时不显示扩展项（PK-09）。
func TestExtensionMenuHiddenNoMatch(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.foo"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model, _ := newExtModel(t, root, []packs.Package{
		extPkg("bar-tool", "Bar 工具", 10, []string{".bar"}, "file"),
	}, nil)
	model.cursor = 1
	openActionMenuFor(t, model)
	if _, ok := findMenuCell(model, actionExtension); ok {
		t.Fatalf("无匹配包时不应显示扩展项")
	}
	if got := len(model.menu.cells()); got != 10 {
		t.Fatalf("菜单项数 = %d, want 10", got)
	}
}

// TestExtensionMenuHiddenForParent 验证 ../ 上永不显示扩展项（FM-07）。
func TestExtensionMenuHiddenForParent(t *testing.T) {
	model, _ := newExtModel(t, t.TempDir(), []packs.Package{
		extPkg("dir-tool", "目录工具", 10, []string{".foo"}, "dir"),
	}, nil)
	model.cursor = 0
	openActionMenuFor(t, model)
	if _, ok := findMenuCell(model, actionExtension); ok {
		t.Fatalf("../ 上不应显示扩展项")
	}
	if got := len(model.menu.cells()); got != 5 {
		t.Fatalf("../ 菜单项数 = %d, want 5", got)
	}
}

// TestExtensionMenuHiddenNilRunner 验证 RunExtension 为 nil 时不显示扩展项。
func TestExtensionMenuHiddenNilRunner(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.foo"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := New(Options{
		StartDir:   root,
		Extensions: []packs.Package{extPkg("foo-tool", "Foo 工具", 10, []string{".foo"}, "file")},
		LookPath:   func(string) (string, error) { return "", os.ErrNotExist },
	})
	model.cursor = 1
	openActionMenuFor(t, model)
	if _, ok := findMenuCell(model, actionExtension); ok {
		t.Fatalf("RunExtension 为 nil 时不应显示扩展项")
	}
}

// TestExtensionMenuRow6Navigation 验证第 6 行空位不可选中、上下跳过空位。
func TestExtensionMenuRow6Navigation(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.foo"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model, _ := newExtModel(t, root, []packs.Package{
		extPkg("foo-tool", "Foo 工具", 10, []string{".foo"}, "file"),
	}, nil)
	model.cursor = 1
	openActionMenuFor(t, model)
	// 从「排序」（第 5 行右列）按 ↓：第 6 行右列为空位，不移动。
	cell, _ := findMenuCell(model, actionSort)
	model.menu.setFlatIndex(cell.flat)
	pressMenu(model, keyDown)
	if got := selectedAction(t, model); got != actionSort {
		t.Fatalf("第 6 行右列为空时 ↓ 应不动，got %v", got)
	}
	// 从「位置」（第 5 行左列）按 ↓：进入扩展。
	cell, _ = findMenuCell(model, actionLocation)
	model.menu.setFlatIndex(cell.flat)
	pressMenu(model, keyDown)
	if got := selectedAction(t, model); got != actionExtension {
		t.Fatalf("↓ 应到达扩展项，got %v", got)
	}
	// 扩展项右侧为空：→ 不移动。
	pressMenu(model, keyRight)
	if got := selectedAction(t, model); got != actionExtension {
		t.Fatalf("扩展项 → 应不动，got %v", got)
	}
	// ↓ 越界不移动（菜单不绕回）。
	pressMenu(model, keyDown)
	if got := selectedAction(t, model); got != actionExtension {
		t.Fatalf("扩展项 ↓ 应不动，got %v", got)
	}
	// ↑ 回到「位置」。
	pressMenu(model, keyUp)
	if got := selectedAction(t, model); got != actionLocation {
		t.Fatalf("扩展项 ↑ 应回到位置，got %v", got)
	}
}

// TestExtensionMenuNarrowNoEmptyRow 验证窄屏单列时右列空位不占行。
func TestExtensionMenuNarrowNoEmptyRow(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.foo"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model, _ := newExtModel(t, root, []packs.Package{
		extPkg("foo-tool", "Foo 工具", 10, []string{".foo"}, "file"),
	}, nil)
	model.cursor = 1
	model.width = 39
	openActionMenuFor(t, model)
	kinds := menuActionKinds(model)
	if len(kinds) != 11 {
		t.Fatalf("窄屏菜单项数 = %d, want 11（空位不占行）", len(kinds))
	}
	if kinds[len(kinds)-1] != actionExtension {
		t.Fatalf("窄屏最后一项应为扩展，实际 %v", kinds[len(kinds)-1])
	}
	if kinds[len(kinds)-2] != actionSort {
		t.Fatalf("扩展前一项应为排序，实际 %v", kinds[len(kinds)-2])
	}
	// 从排序 ↓ 直接到扩展（中间无空行）。
	cell, _ := findMenuCell(model, actionSort)
	model.menu.setFlatIndex(cell.flat)
	pressMenu(model, keyDown)
	if got := selectedAction(t, model); got != actionExtension {
		t.Fatalf("窄屏 ↓ 应直接到扩展，got %v", got)
	}
}

// TestExtensionMenuDirPackage 验证 accepts_kind=dir 的包只匹配目录条目。
func TestExtensionMenuDirPackage(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "photos.foo"), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	model, _ := newExtModel(t, root, []packs.Package{
		extPkg("dir-tool", "目录工具", 10, []string{".foo"}, "dir"),
	}, nil)
	model.cursor = 1
	openActionMenuFor(t, model)
	if _, ok := findMenuCell(model, actionExtension); !ok {
		t.Fatalf("目录包应匹配目录条目并显示扩展项")
	}
}

// openExtensionScreenFor 打开文件条目的扩展包选择屏。
func openExtensionScreenFor(t *testing.T, model *Model) {
	t.Helper()
	entry, ok := model.currentEntry()
	if !ok {
		t.Fatalf("cursor 不是文件条目")
	}
	model.openExtensionsScreen(entry)
	if model.screen != screenExtensions || model.extension == nil {
		t.Fatalf("应进入扩展包选择屏，screen=%v", model.screen)
	}
}

// TestExtensionScreenTitleOrderAndEsc 验证扩展屏标题、order 排序与 Esc 回菜单（K-EXT）。
func TestExtensionScreenTitleOrderAndEsc(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.foo")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model, _ := newExtModel(t, root, []packs.Package{
		extPkg("z-late", "Z 后", 30, []string{".foo"}, "file"),
		extPkg("a-early", "A 先", 10, []string{".foo"}, "file"),
		extPkg("m-mid", "M 中", 20, []string{".foo"}, "file"),
	}, nil)
	model.cursor = 1
	openExtensionScreenFor(t, model)
	if got := model.Context(); got != "扩展 note.foo" {
		t.Fatalf("Context = %q, want 扩展 note.foo", got)
	}
	hints := model.Hints()
	if len(hints) != 3 || hints[0].Keys != "↑↓" || hints[1].Keys != "⏎" || hints[2].Keys != "esc" {
		t.Fatalf("K-EXT 底栏 = %+v", hints)
	}
	rows := model.extensionRows(80, 10)
	joined := rowsJoined(rows)
	first := strings.Index(joined, "A 先")
	second := strings.Index(joined, "M 中")
	third := strings.Index(joined, "Z 后")
	if first < 0 || second < 0 || third < 0 || !(first < second && second < third) {
		t.Fatalf("扩展包应按 order 排序，实际: %q", joined)
	}
	// ←→ 不做事。
	update(model, keyRight)
	update(model, keyLeft)
	if model.extension.cursor != 0 {
		t.Fatalf("←→ 不应移动光标，cursor=%d", model.extension.cursor)
	}
	// Esc 返回操作菜单（而不是列表）。
	update(model, keyEsc)
	if model.screen != screenList {
		t.Fatalf("Esc 后应回列表，screen=%v", model.screen)
	}
	if model.menu == nil {
		t.Fatalf("Esc 后应重新打开操作菜单")
	}
	if _, ok := findMenuCell(model, actionExtension); !ok {
		t.Fatalf("返回的操作菜单应仍含扩展项")
	}
}

// TestExtensionRunSingle 验证单文件 Enter 回调收到 dir/selected/multi（K-EXT）。
func TestExtensionRunSingle(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.foo")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model, call := newExtModel(t, root, []packs.Package{
		extPkg("foo-tool", "Foo 工具", 10, []string{".foo"}, "file"),
	}, nil)
	model.cursor = 1
	openExtensionScreenFor(t, model)
	update(model, keyEnter)
	if !call.called {
		t.Fatalf("Enter 应调用 RunExtension")
	}
	if call.dir != root {
		t.Fatalf("dir = %q, want %q", call.dir, root)
	}
	if call.multi {
		t.Fatalf("单文件模式 multi 应为 false")
	}
	if len(call.selected) != 1 || call.selected[0] != path {
		t.Fatalf("selected = %v, want [%s]", call.selected, path)
	}
	if call.pkg.Name != "foo-tool" {
		t.Fatalf("pkg = %q, want foo-tool", call.pkg.Name)
	}
	// K-EXT：调用后返回文件管理器列表，不是本屏。
	if model.screen != screenList || model.extension != nil {
		t.Fatalf("调用后应回列表，screen=%v extension=%v", model.screen, model.extension)
	}
}

// TestExtensionRunMulti 验证多选 3 项时回调收到排序后的全部绝对路径。
func TestExtensionRunMulti(t *testing.T) {
	root := t.TempDir()
	paths := []string{
		filepath.Join(root, "b.foo"),
		filepath.Join(root, "a.foo"),
		filepath.Join(root, "c.foo"),
	}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("写入文件失败: %v", err)
		}
	}
	model, call := newExtModel(t, root, []packs.Package{
		extPkg("foo-tool", "Foo 工具", 10, []string{".foo"}, "file"),
	}, nil)
	model.multi = true
	model.selected = map[string]bool{paths[0]: true, paths[1]: true, paths[2]: true}
	model.cursor = 1
	openExtensionScreenFor(t, model)
	update(model, keyEnter)
	if !call.called {
		t.Fatalf("Enter 应调用 RunExtension")
	}
	if !call.multi {
		t.Fatalf("多选模式 multi 应为 true")
	}
	want := []string{paths[1], paths[0], paths[2]} // a, b, c
	if len(call.selected) != len(want) {
		t.Fatalf("selected = %v, want %v", call.selected, want)
	}
	for index := range want {
		if call.selected[index] != want[index] {
			t.Fatalf("selected = %v, want %v（应排序稳定）", call.selected, want)
		}
	}
	if model.screen != screenList {
		t.Fatalf("调用后应回列表，screen=%v", model.screen)
	}
}

// TestExtensionUnavailableListed 验证 requires 缺失的包按 U-04 列出但不可调用。
func TestExtensionUnavailableListed(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.foo"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	pkg := extPkg("foo-tool", "Foo 工具", 10, []string{".foo"}, "file")
	pkg.Unavailable = true
	pkg.Missing = []string{"7zz"}
	model, call := newExtModel(t, root, []packs.Package{pkg}, nil)
	model.cursor = 1
	openExtensionScreenFor(t, model)
	row := model.extensionRows(80, 10)[0]
	if row.kind != rowUnavailableCursor && row.kind != rowUnavailable {
		t.Fatalf("不可用包行语义 = %v, want U-04 行", row.kind)
	}
	rendered := stripANSI(renderRow(row))
	if !strings.Contains(rendered, "* ") || !strings.Contains(rendered, "缺少 7zz") {
		t.Fatalf("不可用包应显示 * 与原因: %q", rendered)
	}
	update(model, keyEnter)
	if call.called {
		t.Fatalf("不可用包 Enter 不应调用 RunExtension")
	}
	if model.screen != screenExtensions || model.extension == nil {
		t.Fatalf("不可用包 Enter 应停留本屏并提示")
	}
	if !strings.Contains(model.extension.notice, "7zz") {
		t.Fatalf("不可用提示 = %q", model.extension.notice)
	}
}

// TestExtensionRunNilSafe 验证 RunExtension 为 nil 时调用安全（不 panic、回列表）。
func TestExtensionRunNilSafe(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.foo")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := New(Options{
		StartDir:   root,
		Extensions: []packs.Package{extPkg("foo-tool", "Foo 工具", 10, []string{".foo"}, "file")},
		LookPath:   func(string) (string, error) { return "", os.ErrNotExist },
	})
	entry := DirEntry{Name: "note.foo", Path: path}
	model.extension = &extensionState{entry: entry, packages: model.matchingExtensions(entry)}
	model.screen = screenExtensions
	update(model, keyEnter)
	if model.screen != screenList || model.extension != nil {
		t.Fatalf("nil RunExtension 应安全回列表，screen=%v", model.screen)
	}
}

// TestExtensionMenuRecomputes 验证每次进入菜单/扩展屏都重新匹配（K-EXT-02）。
func TestExtensionMenuRecomputes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.foo"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model, _ := newExtModel(t, root, []packs.Package{
		extPkg("foo-tool", "Foo 工具", 10, []string{".foo"}, "file"),
	}, nil)
	model.cursor = 1
	openActionMenuFor(t, model)
	if _, ok := findMenuCell(model, actionExtension); !ok {
		t.Fatalf("首次应显示扩展项")
	}
	model.menu = nil
	// 模拟包被停用：app 传入的已启用列表不再包含它。
	model.opts.Extensions = nil
	openActionMenuFor(t, model)
	if _, ok := findMenuCell(model, actionExtension); ok {
		t.Fatalf("包停用后再次进入菜单不应显示扩展项")
	}
}

// TestExtensionScreenDimensions 验证扩展屏与菜单在 40 列等宽度下不越界（U-03/U-10）。
func TestExtensionScreenDimensions(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "一个很长的中文文件名测试.foo"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model, _ := newExtModel(t, root, []packs.Package{
		extPkg("foo-tool", "一个很长的扩展包显示名称", 10, []string{".foo"}, "file"),
	}, nil)
	model.cursor = 1
	openExtensionScreenFor(t, model)
	for _, size := range [][2]int{{40, 10}, {80, 20}, {20, 6}} {
		assertViewSize(t, model, size[0], size[1])
	}
	model.screen = screenList
	model.extension = nil
	for _, width := range []int{20, 39, 40, 80} {
		model.width = width
		model.openActionMenu()
		rows := model.actionMenuRows(width, 20)
		for _, row := range rows {
			plain := stripANSI(renderRow(row))
			if ui.Width(plain) > width {
				t.Fatalf("width=%d 菜单行超宽 %d: %q", width, ui.Width(plain), plain)
			}
		}
		if _, ok := findMenuCell(model, actionExtension); !ok {
			t.Fatalf("width=%d 菜单应含扩展项", width)
		}
		model.menu = nil
	}
}
