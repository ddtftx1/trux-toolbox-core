// view_test.go 验证各屏 View() 的尺寸契约：恰好 height 行、每行显示宽度 ≤ width
// （ui.Module 契约，U-03）。
package files

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// ansiPattern 匹配 ANSI 颜色转义序列（用于按显示宽度校验样式化文本）。
var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

// stripANSI 去掉 ANSI 转义序列。
func stripANSI(text string) string {
	return ansiPattern.ReplaceAllString(text, "")
}

// assertViewSize 校验 View 行数与显示宽度。
func assertViewSize(t *testing.T, model *Model, width, height int) {
	t.Helper()
	model.width, model.height = width, height
	lines := strings.Split(model.View(), "\n")
	if len(lines) != height {
		t.Fatalf("width=%d height=%d: 行数 = %d, want %d", width, height, len(lines), height)
	}
	for index, line := range lines {
		plain := stripANSI(line)
		if got := ui.Width(plain); got > width {
			t.Fatalf("width=%d row=%d 显示宽度 %d 超宽: %q", width, index, got, plain)
		}
	}
}

// TestViewDimensions 遍历所有屏幕与弹窗、多档尺寸，验证尺寸契约。
func TestViewDimensions(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"中文文件名很长的测试文件.txt": "hello",
		"sub/a.txt":   "x",
		"data.bin":    "y",
		"archive.zip": "z",
		"page.html":   "h",
		"dump.tar.gz": "t",
	})
	model := newTestModel(t, root)
	sizes := [][2]int{
		{20, 3}, {40, 5}, {45, 10}, {59, 12}, {60, 12}, {79, 15}, {80, 24}, {100, 30}, {120, 8},
	}
	for _, size := range sizes {
		width, height := size[0], size[1]
		assertViewSize(t, model, width, height)
	}
	// 操作菜单（文件项 2 列 / ../ 项 2 列、窄屏单列）。
	model.cursor = 1
	model.openActionMenu()
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.menu = nil
	model.cursor = 0
	model.openActionMenu()
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.menu = nil
	model.cursor = 1
	// 详情页（目录扫描中）。
	model.cursor = 1
	update(model, openDetailForTest(t, model))
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	if model.detail != nil && model.detail.scan != nil && model.detail.scan.running {
		model.detail.scan.cancel()
		update(model, keyEsc)
	}
	// 排序屏。
	model.openSort()
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.closeSort()
	// 位置屏。
	model.home = t.TempDir()
	model.openLocation()
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.location = nil
	model.screen = screenList
	// 预览屏。
	model.preview = &previewState{file: filepath.Join(root, "a.html"), logs: newPreviewLog(previewLogCapacity), focus: 1}
	model.screen = screenPreview
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.preview = nil
	model.screen = screenList
	// 编辑器缺失提示屏。
	model.editorMissing = &editorMissingState{editor: defaultEditorName, pkg: defaultEditorName}
	model.screen = screenEditorMissing
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.editorMissing = nil
	model.screen = screenList
	// 长任务屏（含解压日志）。
	model.screen = screenOp
	model.op = &opState{title: opPasteTitle, totalBytes: 1000, doneBytes: 500, totalItems: 10, doneItems: 5, phase: 3}
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.op = &opState{
		kind:       opExtract,
		title:      opExtractTitle,
		logs:       []string{"[12:00:00] listening", "[12:00:01] extracting file with a very long name.txt"},
		doneItems:  3,
		totalItems: 10,
	}
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.op = nil
	model.screen = screenList
	// 各类弹窗。
	model.multi = false
	model.openDeleteConfirm(3)
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.modal = nil
	model.openInputModal(inputRename, modalRenameTitle, "abc.txt")
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.modal = nil
	model.modal = &modalState{kind: modalNewChoice, title: modalNewTitle}
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	// M2 弹窗：解压确认、网页选择、覆盖确认。
	model.modal = &modalState{kind: modalArchive, title: extractPromptText("一个非常长的中文归档文件名 demo.tar.gz")}
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.modal = &modalState{kind: modalWeb, title: webOpenTitle("demo.html")}
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
	model.modal = &modalState{
		kind:  modalExtractOverwrite,
		title: modalConflictTitle,
		body:  extractConflictLinesM2([]string{"a.txt", "sub/b.txt"}),
	}
	for _, size := range sizes {
		assertViewSize(t, model, size[0], size[1])
	}
}

// TestViewWindowSizeMsg 验证 WindowSizeMsg 直接驱动 View 尺寸。
func TestViewWindowSizeMsg(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	_, _ = model.Update(tea.WindowSizeMsg{Width: 45, Height: 20})
	lines := strings.Split(model.View(), "\n")
	if len(lines) != 20 {
		t.Fatalf("行数 = %d, want 20", len(lines))
	}
	for _, line := range lines {
		if ui.Width(stripANSI(line)) > 45 {
			t.Fatalf("行宽超限: %q", stripANSI(line))
		}
	}
}

// TestActionMenuRenderWidths 验证操作菜单在宽屏 2 列、窄屏单列时都
// 不超出终端宽，且当前项可见（FM-07/K-FM-02）。
func TestActionMenuRenderWidths(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	for _, width := range []int{20, 30, 39, 40, 45, 60, 80} {
		for cursor := 0; cursor <= 1; cursor++ {
			model := newTestModel(t, root)
			model.width, model.height = width, 20
			model.cursor = cursor
			model.openActionMenu()
			rows := model.actionMenuRows(width, 20)
			for _, row := range rows {
				plain := stripANSI(renderRow(row))
				if ui.Width(plain) > width {
					t.Fatalf("width=%d cursor=%d 菜单行超宽 %d: %q", width, cursor, ui.Width(plain), plain)
				}
			}
			// 当前项标记可见（> 前缀）。
			rendered := ""
			for _, row := range rows {
				rendered += stripANSI(renderRow(row)) + "\n"
			}
			item, ok := model.menu.selected()
			if !ok {
				t.Fatalf("菜单应始终有选中项")
			}
			if !strings.Contains(rendered, item.label) {
				t.Fatalf("width=%d cursor=%d 当前项 %q 不可见: %q", width, cursor, item.label, rendered)
			}
			model.menu = nil
		}
	}
}

// TestViewEmptyDirectory 验证空目录也能正常渲染。
func TestViewEmptyDirectory(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	for _, size := range [][2]int{{20, 3}, {45, 10}, {80, 24}} {
		assertViewSize(t, model, size[0], size[1])
	}
}
