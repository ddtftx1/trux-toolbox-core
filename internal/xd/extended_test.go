// extended_test.go 覆盖 SPEC AR-09：主包不支持的扩展归档格式提示屏与按钮动作。
package xd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddtftx1/trux-toolbox-core/internal/files"
)

// writeUnknownArchive 在 dir 下创建指定文件名的普通文件并返回路径。
func writeUnknownArchive(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatalf("写测试文件失败: %v", err)
	}
	return path
}

// TestExtendedArchiveSuffixTable 覆盖代表后缀（含大小写）。
func TestExtendedArchiveSuffixTable(t *testing.T) {
	cases := map[string]string{
		"/tmp/a.tar.bz2": ".tar.bz2",
		"/tmp/a.tbz2":    ".tbz2",
		"/tmp/a.tar.xz":  ".tar.xz",
		"/tmp/a.txz":     ".txz",
		"/tmp/a.tar.zst": ".tar.zst",
		"/tmp/a.tzst":    ".tzst",
		"/tmp/a.gz":      ".gz",
		"/tmp/a.bz2":     ".bz2",
		"/tmp/a.xz":      ".xz",
		"/tmp/a.zst":     ".zst",
		"/tmp/a.lz4":     ".lz4",
		"/tmp/a.cab":     ".cab",
		"/tmp/a.iso":     ".iso",
		"/tmp/a.deb":     ".deb",
		"/tmp/A.TAR.ZST": ".tar.zst",
	}
	for path, want := range cases {
		got, ok := extendedArchiveSuffix(path)
		if !ok || got != want {
			t.Fatalf("extendedArchiveSuffix(%q) = (%q,%v)，期望 (%q,true)", path, got, ok, want)
		}
	}
	for _, path := range []string{"/tmp/a.zip", "/tmp/a.7z", "/tmp/a.rar", "/tmp/a.tar.gz", "/tmp/a.txt", "/tmp/nofmt"} {
		if _, ok := extendedArchiveSuffix(path); ok {
			t.Fatalf("%q 不应被识别为扩展包归档", path)
		}
	}
}

// TestExtendedFormatScreenRendered 选择扩展归档后显示 AR-09 提示屏与三个按钮。
func TestExtendedFormatScreenRendered(t *testing.T) {
	dir := t.TempDir()
	m := newTestModel(t, 40, 12)
	path := writeUnknownArchive(t, dir, "demo.tar.zst")
	next := submitArchivePath(t, m, path)
	if next.screen != screenExtendedFormat {
		t.Fatalf("扩展归档 screen = %v，期望扩展格式提示屏", next.screen)
	}
	if next.extendedSuffix != ".tar.zst" {
		t.Fatalf("extendedSuffix = %q", next.extendedSuffix)
	}
	view := next.View()
	for _, want := range []string{extendedTitle, "该格式需要「文件扩展」附加包", btnOpenPackMgr, btnChangeFile, btnBack, ".tar.zst"} {
		if !strings.Contains(view, want) {
			t.Fatalf("扩展提示屏缺少 %q：\n%s", want, view)
		}
	}
	if strings.Contains(view, "不是主包支持") {
		t.Fatalf("扩展格式不应显示「不是主包支持」文案：\n%s", view)
	}
}

// TestExtendedFormatButtons 覆盖 ←→ 焦点循环与三个按钮动作。
func TestExtendedFormatButtons(t *testing.T) {
	dir := t.TempDir()
	path := writeUnknownArchive(t, dir, "demo.cab")
	newModel := func() *Model {
		m := newTestModel(t, 80, 24)
		next := submitArchivePath(t, m, path)
		if next.screen != screenExtendedFormat {
			t.Fatalf("未进入扩展格式屏：%v", next.screen)
		}
		return next
	}

	// 焦点：0→1→2→0（→ 循环）。
	m := newModel()
	if m.extendedFocus != 0 {
		t.Fatalf("默认焦点 = %d，期望 0", m.extendedFocus)
	}
	m, _ = update(t, m, keyRight())
	if m.extendedFocus != 1 {
		t.Fatalf("→ 后焦点 = %d，期望 1", m.extendedFocus)
	}
	m, _ = update(t, m, keyRight())
	if m.extendedFocus != 2 {
		t.Fatalf("→ 后焦点 = %d，期望 2", m.extendedFocus)
	}
	m, _ = update(t, m, keyRight())
	if m.extendedFocus != 0 {
		t.Fatalf("→ 循环后焦点 = %d，期望 0", m.extendedFocus)
	}

	// 「去附加包管理」→ OpenPackManagerMsg。
	m = newModel()
	_, cmd := update(t, m, keyEnter())
	if cmd == nil {
		t.Fatal("去附加包管理应返回命令")
	}
	msg := cmd()
	if _, ok := msg.(OpenPackManagerMsg); !ok {
		t.Fatalf("去附加包管理消息 = %T，期望 OpenPackManagerMsg", msg)
	}

	// 「换文件」→ 文件管理器选择模式（取消回方式屏）。
	m = newModel()
	m, _ = update(t, m, keyRight())
	next, _ := update(t, m, keyEnter())
	if next.screen != screenPicker || next.picker == nil {
		t.Fatalf("换文件后 screen=%v picker=%v，期望文件选择模式", next.screen, next.picker)
	}
	next, _ = update(t, next, files.SelectCanceledMsg{})
	if next.screen != screenMethod {
		t.Fatalf("换文件取消后 screen=%v，期望方式屏", next.screen)
	}

	// 「返回」→ 方式屏。
	m = newModel()
	m, _ = update(t, m, keyRight())
	m, _ = update(t, m, keyRight())
	next, _ = update(t, m, keyEnter())
	if next.screen != screenMethod {
		t.Fatalf("返回后 screen=%v，期望方式屏", next.screen)
	}

	// Esc 等同「返回」。
	m = newModel()
	next, _ = update(t, m, keyEsc())
	if next.screen != screenMethod {
		t.Fatalf("Esc 后 screen=%v，期望方式屏", next.screen)
	}
}

// TestExtendedFormatFromPicker picker 选中扩展格式文件也进入 AR-09 提示屏。
func TestExtendedFormatFromPicker(t *testing.T) {
	dir := t.TempDir()
	path := writeUnknownArchive(t, dir, "demo.tar.bz2")
	m := newTestModel(t, 80, 24)
	m.opts.PickerOptions = files.Options{StartDir: dir}
	m, _ = update(t, m, keyEnter()) // 首屏 → 方式屏
	m, _ = update(t, m, keyDown())
	m, _ = update(t, m, keyEnter()) // 文件管理器选择
	if m.screen != screenPicker {
		t.Fatalf("未进入 picker：%v", m.screen)
	}
	m, _ = update(t, m, files.SelectedMsg{Path: path})
	if m.screen != screenExtendedFormat || m.extendedSuffix != ".tar.bz2" {
		t.Fatalf("picker 选扩展归档后 screen=%v suffix=%q", m.screen, m.extendedSuffix)
	}
}

// TestUnknownNonExtendedStillUnsupported 其它未知格式仍是「不是主包支持的压缩格式」。
func TestUnknownNonExtendedStillUnsupported(t *testing.T) {
	dir := t.TempDir()
	m := newTestModel(t, 80, 24)
	path := writeUnknownArchive(t, dir, "note.txt")
	next := submitArchivePath(t, m, path)
	if next.screen != screenUnsupported {
		t.Fatalf("普通未知格式 screen = %v，期望非归档提示屏", next.screen)
	}
	if !strings.Contains(next.View(), "不是主包支持的压缩格式") {
		t.Fatalf("未知格式提示缺失：\n%s", next.View())
	}
}
