// packs_test.go 覆盖附加包主菜单接入（一级末尾）与扫描失败可见性（PK-03/PK-05）。
package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

// writePack 在 packsDir/name 下写一个最小可扫描附加包。
func writePack(t *testing.T, packsDir, name, display, entry, body string, requires []string) string {
	t.Helper()
	dir := filepath.Join(packsDir, name)
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schema":1,"name":"` + name + `","display":"` + display + `","version":"0.1.0","entry":"` + entry + `","args":[],"timeout_sec":30,"order":100,"requires":` + mustJSON(t, requires) + `}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, filepath.FromSlash(entry))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// mustJSON 生成 JSON 数组字符串。
func mustJSON(t *testing.T, values []string) string {
	t.Helper()
	if values == nil {
		return "[]"
	}
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = `"` + value + `"`
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// TestPacksAppendedAfterCategories 锁定附加包追加在一级末尾（MM-01）。
func TestPacksAppendedAfterCategories(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePack(t, dir, "hello", "示例附加包", "bin/hello", "#!/bin/sh\nexit 0\n", nil)
	m.packsDir = dir
	m.refreshPacks()

	if m.menu.count() != 5 {
		t.Fatalf("一级条目数 = %d, 期望 5（4 栏目 + 1 附加包）", m.menu.count())
	}
	last := m.menu.entries[len(m.menu.entries)-1]
	if last.pack == nil {
		t.Fatalf("附加包应在一级末尾: %#v", m.menu.entries)
	}
	if last.label != "示例附加包" {
		t.Fatalf("附加包显示名 = %q", last.label)
	}
	// 一级渲染里能直接看到附加包，且排在四个栏目之后。
	view := plain(m.View())
	if !strings.Contains(view, "示例附加包") {
		t.Fatalf("一级菜单缺少附加包: %q", view)
	}
}

// TestPacksUnavailableShowsReason 锁定 U-04：* 前缀 + 宽度 ≥60 同行原因。
func TestPacksUnavailableShowsReason(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePack(t, dir, "needy", "缺工具包", "bin/needy", "#!/bin/sh\nexit 0\n", []string{"trux-nonexistent-cmd"})
	m.packsDir = dir
	m.refreshPacks()

	last := m.menu.entries[len(m.menu.entries)-1]
	if last.disabled == "" {
		t.Fatal("缺少 requires 时必须标记不可用")
	}
	view := plain(m.View())
	if !strings.Contains(view, "* 缺工具包") || !strings.Contains(view, "trux-nonexistent-cmd") {
		t.Fatalf("主菜单应显示 * 前缀与缺失原因: %q", view)
	}
}

// TestPackEntryEnterRoutesToRun 验证一级附加包项 Enter 进入 runPack（error 路径可见）。
func TestPackEntryEnterRoutesToRun(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m.menu.setPacks([]menuItem{{label: "坏包", pack: &packs.Package{}}})
	m.menu.catCursor = len(m.menu.entries) - 1
	m, _ = update(t, m, key(tea.KeyEnter))
	if m.notice == "" || !strings.HasPrefix(m.notice, noticePackRunFailedPrefix) {
		t.Fatalf("附加包启动失败应提示: %q", m.notice)
	}
}

func TestPackScanErrorsVisibleInAbout(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	bad := filepath.Join(dir, "broken")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "manifest.json"), []byte(`{"schema":2,"name":"broken"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m.packsDir = dir
	m.refreshPacks()
	if len(m.scanErrors) != 1 {
		t.Fatalf("scanErrors = %d, 期望 1", len(m.scanErrors))
	}
	m = openModule(t, m, moduleAbout)
	view := plain(m.View())
	if !strings.Contains(view, "* 已跳过 1 个附加包") {
		t.Fatalf("关于页应显示跳过数量: %q", view)
	}
}

// 确保测试夹具生成的 manifest 能被真实扫描器接受。
func TestPackFixtureScannable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePack(t, dir, "hello", "示例", "bin/hello", "#!/bin/sh\nexit 0\n", nil)
	pkgs, errs := packs.Scan(dir)
	if len(errs) != 0 || len(pkgs) != 1 {
		t.Fatalf("Scan = %d 包 / %d 错误", len(pkgs), len(errs))
	}
}
