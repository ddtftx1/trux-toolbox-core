// packs_test.go 覆盖附加包接入：extra_menu 独立栏目、accepts 扩展接线、
// packs.json 启停过滤、菜单调用 context.source=menu 与文件管理器 source=fm（PK-08/09/19/20）。
package app

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

// writePack 在 packsDir/name 下写一个最小可扫描附加包（旧测试夹具，无额外 manifest 字段）。
func writePack(t *testing.T, packsDir, name, display, entry, body string, requires []string) string {
	t.Helper()
	manifest := `{"schema":1,"name":"` + name + `","display":"` + display + `","version":"0.1.0","entry":"` + entry + `","args":[],"timeout_sec":30,"order":100,"requires":` + mustJSON(t, requires) + `}`
	return writePackRaw(t, packsDir, name, manifest, entry, body)
}

// writePackRaw 写入指定目录名/清单原文的可执行附加包。
func writePackRaw(t *testing.T, packsDir, dirName, manifest, entry, body string) string {
	t.Helper()
	dir := filepath.Join(packsDir, dirName)
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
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

// writePackFields 用字段表写一个附加包（entry 固定为 bin/run），便于构造
// extra_menu/accepts/summary/requires 等新字段。
func writePackFields(t *testing.T, packsDir, dirName string, fields map[string]any) string {
	t.Helper()
	manifest := map[string]any{
		"schema":      1,
		"name":        dirName,
		"display":     dirName,
		"version":     "0.1.0",
		"entry":       "bin/run",
		"args":        []string{},
		"timeout_sec": 30,
		"order":       100,
		"requires":    []string{},
	}
	for key, value := range fields {
		manifest[key] = value
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return writePackRaw(t, packsDir, dirName, string(encoded), "bin/run", "#!/bin/sh\nexit 0\n")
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

// packRequestCapture 捕获 startPack 构造出的 Request（通过替换 newPackCommand）。
type packRequestCapture struct {
	req *packs.Request
}

// capturePackRequest 替换 newPackCommand，返回捕获器（测试结束自动还原）。
func capturePackRequest(t *testing.T) *packRequestCapture {
	t.Helper()
	capture := &packRequestCapture{}
	original := newPackCommand
	t.Cleanup(func() { newPackCommand = original })
	newPackCommand = func(_ context.Context, _ packs.Package, req packs.Request, _, _ io.Writer) (*exec.Cmd, error) {
		captured := req
		capture.req = &captured
		return exec.Command("true"), nil
	}
	return capture
}

// TestExtraMenuPackBecomesLevelOneCategory 锁定 PK-08：extra_menu 包是一级栏目，
// 栏内只有它自己一个二级项。
func TestExtraMenuPackBecomesLevelOneCategory(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "hello", map[string]any{
		"display":    "示例附加包",
		"extra_menu": true,
	})
	m.packsDir = dir
	m.refreshPacks()

	if m.menu.count() != 5 {
		t.Fatalf("一级条目数 = %d, 期望 5（4 栏目 + 1 附加包栏目）", m.menu.count())
	}
	last := m.menu.entries[m.menu.count()-1]
	if last.pack != nil {
		t.Fatalf("附加包不应再平铺为一级项: %#v", last)
	}
	if last.label != "示例附加包" || len(last.items) != 1 {
		t.Fatalf("附加包栏目结构错误: %#v", last)
	}
	if last.items[0].pack == nil || last.items[0].label != "示例附加包" {
		t.Fatalf("附加包栏目二级项错误: %#v", last.items[0])
	}
}

// TestExtraMenuPackMenuOrder 锁定 PK-08：一级栏目按 order 升序。
func TestExtraMenuPackMenuOrder(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "second", map[string]any{"display": "包B", "extra_menu": true, "order": 200})
	writePackFields(t, dir, "first", map[string]any{"display": "包A", "extra_menu": true, "order": 100})
	m.packsDir = dir
	m.refreshPacks()

	if m.menu.count() != 6 {
		t.Fatalf("一级条目数 = %d, 期望 6", m.menu.count())
	}
	if got := m.menu.entries[4].label; got != "包A" {
		t.Fatalf("order=100 的包应在前，实际 %q", got)
	}
	if got := m.menu.entries[5].label; got != "包B" {
		t.Fatalf("order=200 的包应在后，实际 %q", got)
	}
}

// TestCorruptPackStateWarningInRoot 锁定 packs.json 损坏时 UI 有提示（A-11）。
func TestCorruptPackStateWarningInRoot(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	if err := os.WriteFile(filepath.Join(m.configDir, packStateFileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.packsDir = t.TempDir()
	m.refreshPacks()
	if !strings.Contains(m.notice, "附加包状态") {
		t.Fatalf("packs.json 损坏应显示降级提示: %q", m.notice)
	}
}

// TestNonExtraMenuPackOnlyInExtensions 锁定 extra_menu=false 的包不进菜单，
// accepts 非空时进入文件管理器「扩展…」。
func TestNonExtraMenuPackOnlyInExtensions(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "apk-tool", map[string]any{
		"display": "APK 工具",
		"accepts": []string{".apk"},
	})
	m.packsDir = dir
	m.refreshPacks()

	if m.menu.count() != 4 {
		t.Fatalf("extra_menu=false 不应进菜单，一级条目数 = %d", m.menu.count())
	}
	if len(m.extensions) != 1 || m.extensions[0].Name != "apk-tool" {
		t.Fatalf("accepts 包应进入 Extensions: %#v", m.extensions)
	}
}

// TestDisabledPackNotInMenuOrExtensions 锁定 packs.json：停用包不进菜单/扩展。
func TestDisabledPackNotInMenuOrExtensions(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "both", map[string]any{
		"display":    "双入口包",
		"extra_menu": true,
		"accepts":    []string{".txt"},
	})
	m.packsDir = dir
	m.refreshPacks()
	if m.menu.count() != 5 || len(m.extensions) != 1 {
		t.Fatalf("启用时应进菜单与扩展: entries=%d ext=%d", m.menu.count(), len(m.extensions))
	}

	if err := savePackState(m.configDir, map[string]bool{"both": true}); err != nil {
		t.Fatal(err)
	}
	m.refreshPacks()
	if m.menu.count() != 4 {
		t.Fatalf("停用包不应进菜单，一级条目数 = %d", m.menu.count())
	}
	if len(m.extensions) != 0 {
		t.Fatalf("停用包不应进扩展: %#v", m.extensions)
	}
}

// TestUnavailableExtraMenuPackShowsDisabledCategory 锁定不可用包：一级 * + 原因 + Enter 提示。
func TestUnavailableExtraMenuPackShowsDisabledCategory(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "needy", map[string]any{
		"display":    "缺工具包",
		"extra_menu": true,
		"requires":   []string{"trux-nonexistent-cmd"},
	})
	m.packsDir = dir
	m.refreshPacks()

	last := m.menu.entries[m.menu.count()-1]
	if last.disabled == "" {
		t.Fatal("requires 缺失的 extra_menu 包应标记不可用")
	}
	view := plain(m.View())
	if !strings.Contains(view, "* 缺工具包") || !strings.Contains(view, "trux-nonexistent-cmd") {
		t.Fatalf("一级菜单应显示 * 前缀与原因: %q", view)
	}
	m.menu.catCursor = m.menu.count() - 1
	next, _ := update(t, m, key(tea.KeyEnter))
	if !strings.Contains(next.notice, "trux-nonexistent-cmd") {
		t.Fatalf("Enter 不可用栏目应提示原因: %q", next.notice)
	}
}

// TestMenuPackCallContextSourceMenu 锁定菜单入口调用的 context.source=menu（PK-19）。
func TestMenuPackCallContextSourceMenu(t *testing.T) {
	capture := capturePackRequest(t)
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "hello", map[string]any{"display": "示例附加包", "extra_menu": true})
	m.packsDir = dir
	m.refreshPacks()

	m.menu.level = menuLevelCategory
	m.menu.catCursor = m.menu.count() - 1
	m, _ = update(t, m, key(tea.KeyEnter))
	if m.menu.level != menuLevelItem {
		t.Fatal("Enter extra_menu 栏目应进入二级")
	}
	m, _ = update(t, m, key(tea.KeyEnter))
	if capture.req == nil {
		t.Fatal("未构造附加包 Request")
	}
	if capture.req.Context == nil || capture.req.Context.Source != packs.InvokeSourceMenu {
		t.Fatalf("菜单调用 context.source = %#v, 期望 %q", capture.req.Context, packs.InvokeSourceMenu)
	}
	if capture.req.Cwd == "" {
		t.Fatal("Request.Cwd 必须为 os.Getwd()")
	}
}

// TestFilesRunExtensionContextAndKeepsModule 锁定文件管理器「扩展…」的 context
// 与 fromFiles 完成后保留模块（K-EXT/PK-19）。
func TestFilesRunExtensionContextAndKeepsModule(t *testing.T) {
	capture := capturePackRequest(t)
	m := newTestModel(t)
	m.imeHint = false
	filesModule := &fakeModule{}
	m.module = filesModule

	pkg := packs.Package{Manifest: packs.Manifest{Name: "apk-tool", Display: "APK 工具", Accepts: []string{".apk"}}}
	dir := "/sdcard/Download"
	selected := []string{"/sdcard/Download/a.apk", "/sdcard/Download/b.apk"}
	cmd := runExtensionCmd(pkg, dir, selected, true)
	if cmd == nil {
		t.Fatal("runExtensionCmd 不应返回 nil")
	}
	msg, ok := cmd().(runPackRequest)
	if !ok {
		t.Fatalf("RunExtension 应产生 runPackRequest，实际 %T", msg)
	}
	if msg.ctx.Source != packs.InvokeSourceFM || msg.ctx.Dir != dir ||
		len(msg.ctx.Selected) != 2 || !msg.ctx.Multi {
		t.Fatalf("runPackRequest context 错误: %#v", msg.ctx)
	}

	m, _ = update(t, m, msg)
	if m.module != filesModule {
		t.Fatal("发起扩展调用时不得切换/清除当前模块")
	}
	if capture.req == nil || capture.req.Context == nil {
		t.Fatal("未构造附加包 Request")
	}
	if capture.req.Context.Source != packs.InvokeSourceFM || capture.req.Context.Dir != dir ||
		len(capture.req.Context.Selected) != 2 || !capture.req.Context.Multi {
		t.Fatalf("Request.Context 错误: %#v", capture.req.Context)
	}

	m, _ = update(t, m, packDoneMsg{
		pkg:       pkg,
		stdout:    `{"schema":1,"ok":true,"exit":0}`,
		fromFiles: true,
	})
	if m.module != filesModule {
		t.Fatal("扩展返回后必须保留文件管理器模块（K-EXT）")
	}
	if m.notice != packExtensionReturned {
		t.Fatalf("扩展成功返回提示 = %q, 期望 %q", m.notice, packExtensionReturned)
	}
}

// TestPackManagerEntryExists 锁定「其他 → 附加包管理」恒存在（P-02）。
func TestPackManagerEntryExists(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m.packsDir = t.TempDir()
	m.refreshPacks()
	m = openModule(t, m, modulePackManager)
	if m.module == nil {
		t.Fatal("附加包管理模块未接线")
	}
	if got := m.module.Context(); got != menuPackManager {
		t.Fatalf("附加包管理 Context = %q", got)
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
