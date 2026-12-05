// fusion_test.go 覆盖 M8 融合接线（PK-23 / MM-01a）：
// 启用包汇总、融合包不进主菜单/扩展、storage 条件入口与 argv/context、
// VF/XD 注入 HashPacks/ArchivePacks。
package app

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/vf"
	"github.com/ddtftx1/trux-toolbox-core/internal/xd"
)

// storageCapability 构造 storage 能力声明。
func storageCapability() []map[string]any {
	return []map[string]any{{"kind": "storage"}}
}

// fileCategoryItems 返回当前一级「文件」栏目的二级项。
func fileCategoryItems(t *testing.T, m Model) []menuItem {
	t.Helper()
	for _, entry := range m.menu.entries {
		if entry.pack == nil && entry.label == menuCategoryFiles {
			return entry.items
		}
	}
	t.Fatalf("一级菜单里没有「%s」栏目: %#v", menuCategoryFiles, m.menu.entries)
	return nil
}

// TestStorageEntryConditional 锁定 MM-01a：有 storage 能力包才在「文件」末尾出现「本地存储」。
func TestStorageEntryConditional(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m.packsDir = t.TempDir()
	m.refreshPacks()
	for _, item := range fileCategoryItems(t, m) {
		if item.label == menuLocalStorage {
			t.Fatal("无 storage 能力包时不应出现「本地存储」")
		}
	}

	dir := t.TempDir()
	writePackFields(t, dir, "storage-pack", map[string]any{
		"display":      "存储包",
		"capabilities": storageCapability(),
	})
	m.packsDir = dir
	m.refreshPacks()

	items := fileCategoryItems(t, m)
	if len(items) != 4 {
		t.Fatalf("文件栏目二级项数 = %d, 期望 4（含本地存储）", len(items))
	}
	last := items[len(items)-1]
	if last.label != menuLocalStorage || !last.storage || last.pack == nil {
		t.Fatalf("「本地存储」项结构错误: %#v", last)
	}
	if m.menu.count() != 4 {
		t.Fatalf("融合包不得出现在一级，一级条目数 = %d", m.menu.count())
	}
	if len(m.extensions) != 0 {
		t.Fatalf("融合包不得进入「扩展…」: %#v", m.extensions)
	}
	if len(m.enabledPacks) != 1 || m.enabledPacks[0].Name != "storage-pack" {
		t.Fatalf("enabledPacks = %#v", m.enabledPacks)
	}
}

// TestStorageEntryHiddenWhenDisabled 停用 storage 包后入口整项消失（PN-05/MM-01a）。
func TestStorageEntryHiddenWhenDisabled(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "storage-pack", map[string]any{
		"display":      "存储包",
		"capabilities": storageCapability(),
	})
	m.packsDir = dir
	m.refreshPacks()
	if len(fileCategoryItems(t, m)) != 4 {
		t.Fatal("启用时应出现本地存储")
	}
	if err := savePackState(m.configDir, map[string]bool{"storage-pack": true}); err != nil {
		t.Fatal(err)
	}
	m.refreshPacks()
	for _, item := range fileCategoryItems(t, m) {
		if item.label == menuLocalStorage {
			t.Fatal("停用 storage 包后不应出现「本地存储」")
		}
	}
	if len(m.enabledPacks) != 0 {
		t.Fatalf("停用包不应进入 enabledPacks: %#v", m.enabledPacks)
	}
}

// TestStorageClickArgvAndContext 锁定 storage 调用：argv=["--op","storage"]、
// context.source=menu / action=storage / selected 空，退出后停留在文件栏目（MM-01a）。
func TestStorageClickArgvAndContext(t *testing.T) {
	capture := capturePackRequest(t)
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "storage-pack", map[string]any{
		"display":      "存储包",
		"capabilities": storageCapability(),
	})
	m.packsDir = dir
	m.refreshPacks()

	m.menu.level = menuLevelCategory
	m.menu.catCursor = 0 // 文件
	m, _ = update(t, m, key(tea.KeyEnter))
	items := m.menu.currentItems()
	if m.menu.level != menuLevelItem || len(items) != 4 {
		t.Fatalf("进入文件栏目失败: level=%d items=%d", m.menu.level, len(items))
	}
	m.menu.itemCursor = len(items) - 1
	m, _ = update(t, m, key(tea.KeyEnter))

	if capture.req == nil {
		t.Fatal("未构造 storage 调用 Request")
	}
	wantArgv := []string{"--op", "storage"}
	if len(capture.req.Argv) != len(wantArgv) {
		t.Fatalf("argv = %#v, 期望 %#v", capture.req.Argv, wantArgv)
	}
	for i := range wantArgv {
		if capture.req.Argv[i] != wantArgv[i] {
			t.Fatalf("argv = %#v, 期望 %#v", capture.req.Argv, wantArgv)
		}
	}
	if capture.req.Context == nil {
		t.Fatal("storage 调用必须带 context")
	}
	if capture.req.Context.Source != packs.InvokeSourceMenu {
		t.Fatalf("context.source = %q, 期望 %q", capture.req.Context.Source, packs.InvokeSourceMenu)
	}
	if capture.req.Context.Action != "storage" {
		t.Fatalf("context.action = %q, 期望 storage", capture.req.Context.Action)
	}
	if len(capture.req.Context.Selected) != 0 || capture.req.Context.Dir != "" {
		t.Fatalf("storage context 不应带 dir/selected: %#v", capture.req.Context)
	}
	if m.module != nil {
		t.Fatalf("storage 调用不应进入模块: %v", m.module)
	}
	if m.menu.level != menuLevelItem {
		t.Fatalf("storage 退出后应停留在文件栏目，level=%d", m.menu.level)
	}
}

// TestFusionPackNotInMenuOrExtensions 锁定 PK-23：融合包只在附加包管理可见，不进一级/扩展。
func TestFusionPackNotInMenuOrExtensions(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "archive-ext", map[string]any{
		"display":      "归档扩展",
		"capabilities": []map[string]any{{"kind": "archive", "ops": []string{"unpack"}, "formats": []string{".tar.zst"}}},
	})
	writePackFields(t, dir, "hash-ext", map[string]any{
		"display":      "哈希扩展",
		"capabilities": []map[string]any{{"kind": "hash", "algos": []string{"MD5"}}},
	})
	m.packsDir = dir
	m.refreshPacks()

	if m.menu.count() != 4 {
		t.Fatalf("融合包不得出现在一级，一级条目数 = %d", m.menu.count())
	}
	if len(m.extensions) != 0 {
		t.Fatalf("融合包 accepts=[] 不得进入「扩展…」: %#v", m.extensions)
	}
	if len(m.enabledPacks) != 2 {
		t.Fatalf("enabledPacks 应包含全部启用包: %#v", m.enabledPacks)
	}
}

// TestMisdeclaredFusionPackStillHidden 防御性锁定：即使融合包误声明 extra_menu/accepts，
// 也不得出现在一级或「扩展…」（MM-01/PK-23）。
func TestMisdeclaredFusionPackStillHidden(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "storage-pack", map[string]any{
		"display":      "存储包",
		"extra_menu":   true,
		"accepts":      []string{".foo"},
		"capabilities": storageCapability(),
	})
	m.packsDir = dir
	m.refreshPacks()

	if m.menu.count() != 4 {
		t.Fatalf("storage 包不得出现在一级，一级条目数 = %d", m.menu.count())
	}
	if len(m.extensions) != 0 {
		t.Fatalf("storage 包不得进入「扩展…」: %#v", m.extensions)
	}
}

// TestVFXDReceiveEnabledPacks 锁定 vf/xd 构造时拿到的是停用过滤后的 enabledPacks。
func TestVFXDReceiveEnabledPacks(t *testing.T) {
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "hash-ext", map[string]any{
		"capabilities": []map[string]any{{"kind": "hash", "algos": []string{"MD5"}}},
	})
	writePackFields(t, dir, "archive-ext", map[string]any{
		"capabilities": []map[string]any{{"kind": "archive", "ops": []string{"pack"}, "formats": []string{".tar.zst"}}},
	})
	writePackFields(t, dir, "disabled-ext", map[string]any{
		"capabilities": []map[string]any{{"kind": "hash", "algos": []string{"SHA-1"}}},
	})
	m.packsDir = dir
	if err := savePackState(m.configDir, map[string]bool{"disabled-ext": true}); err != nil {
		t.Fatal(err)
	}
	m.refreshPacks()

	type vfCapture struct{ opts vf.Options }
	type xdCapture struct{ opts xd.Options }
	vfCap := &vfCapture{}
	xdCap := &xdCapture{}
	origVF, origXD := newVFModule, newXDModule
	t.Cleanup(func() {
		newVFModule, newXDModule = origVF, origXD
	})
	newVFModule = func(opts vf.Options) ui.Module {
		vfCap.opts = opts
		return &fakeModule{}
	}
	newXDModule = func(opts xd.Options) ui.Module {
		xdCap.opts = opts
		return &fakeModule{}
	}

	if _, ok, _ := m.newModule(moduleVF); !ok {
		t.Fatal("vf 模块未接线")
	}
	if _, ok, _ := m.newModule(moduleXD); !ok {
		t.Fatal("xd 模块未接线")
	}

	wantNames := []string{"archive-ext", "hash-ext"}
	assertPacks := func(label string, got []packs.Package) {
		t.Helper()
		if len(got) != len(wantNames) {
			t.Fatalf("%s 收到 %d 个包, 期望 %d: %#v", label, len(got), len(wantNames), got)
		}
		for i := range wantNames {
			if got[i].Name != wantNames[i] {
				t.Fatalf("%s[%d] = %q, 期望 %q", label, i, got[i].Name, wantNames[i])
			}
		}
	}
	assertPacks("HashPacks", vfCap.opts.HashPacks)
	assertPacks("ArchivePacks", xdCap.opts.ArchivePacks)
	if vfCap.opts.HashPacks == nil {
		t.Fatal("HashPacks 不应为 nil")
	}
	if xdCap.opts.ArchivePacks == nil {
		t.Fatal("ArchivePacks 不应为 nil")
	}
}
