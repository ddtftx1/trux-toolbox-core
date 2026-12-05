// fusion_test.go 覆盖 M8/M9 融合接线（PK-23 / MM-01a / V-05）：
// 启用包汇总、融合包不进主菜单/扩展、files 收到 StoragePacks、
// VF/XD 注入 HashPacks/ArchivePacks。
package app

import (
	"testing"

	"github.com/ddtftx1/trux-toolbox-core/internal/files"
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

// TestStoragePackDoesNotAddMenuEntry 锁定 M9/MM-01a：storage 能力包不再出现在
// 「文件」二级菜单（入口改到文件管理器位置屏，由 files 通过 StoragePacks 实现）。
func TestStoragePackDoesNotAddMenuEntry(t *testing.T) {
	t.Parallel()
	// 无 storage 能力包时文件栏目固定 3 项。
	empty := newTestModel(t)
	empty.imeHint = false
	empty.packsDir = t.TempDir()
	empty.refreshPacks()
	if items := fileCategoryItems(t, empty); len(items) != 3 {
		t.Fatalf("无 storage 包时文件栏目二级项数 = %d, 期望 3", len(items))
	}

	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "storage-pack", map[string]any{
		"display":      "存储包",
		"capabilities": storageCapability(),
	})
	m.packsDir = dir
	m.refreshPacks()

	items := fileCategoryItems(t, m)
	want := []string{menuFileManager, menuVerifyFile, menuUncompressFile}
	if len(items) != len(want) {
		t.Fatalf("文件栏目二级项数 = %d, 期望 %d: %#v", len(items), len(want), items)
	}
	for i := range want {
		if items[i].label != want[i] {
			t.Fatalf("文件栏目第 %d 项 = %q, 期望 %q", i, items[i].label, want[i])
		}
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

// TestFilesReceivesStoragePacks 锁定进入 files 时传入 enabledPacks（V-05 入口由 files 决定）。
func TestFilesReceivesStoragePacks(t *testing.T) {
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "storage-pack", map[string]any{
		"display":      "存储包",
		"capabilities": storageCapability(),
	})
	writePackFields(t, dir, "other-pack", map[string]any{"display": "普通包"})
	writePackFields(t, dir, "disabled-pack", map[string]any{
		"display":      "停用包",
		"capabilities": storageCapability(),
	})
	m.packsDir = dir
	if err := savePackState(m.configDir, map[string]bool{"disabled-pack": true}); err != nil {
		t.Fatal(err)
	}
	m.refreshPacks()

	var captured files.Options
	orig := newFilesModule
	t.Cleanup(func() { newFilesModule = orig })
	newFilesModule = func(opts files.Options) ui.Module {
		captured = opts
		return &fakeModule{}
	}

	module, ok, _ := m.newModule(moduleFiles)
	if !ok || module == nil {
		t.Fatal("files 模块未接线")
	}
	want := []string{"other-pack", "storage-pack"}
	if len(captured.StoragePacks) != len(want) {
		t.Fatalf("StoragePacks = %#v, 期望 %v", captured.StoragePacks, want)
	}
	for i := range want {
		if captured.StoragePacks[i].Name != want[i] {
			t.Fatalf("StoragePacks[%d] = %q, 期望 %q", i, captured.StoragePacks[i].Name, want[i])
		}
	}
	if len(captured.StoragePacks) != len(m.enabledPacks) {
		t.Fatalf("StoragePacks 应等于 enabledPacks: %d vs %d", len(captured.StoragePacks), len(m.enabledPacks))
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
		t.Fatalf("融合包不得出现在一级，一级条目数 = %d", m.menu.count())
	}
	if len(m.extensions) != 0 {
		t.Fatalf("融合包不得进入「扩展…」: %#v", m.extensions)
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
}
