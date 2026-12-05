// capability_test.go 覆盖 manifest.capabilities 的解析校验与融合能力聚合（PK-23）。
package packs

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// capabilityPackSpec 描述一个待写入的测试包：目录名 + capabilities。
type capabilityPackSpec struct {
	dirName string
	order   int
	caps    []Capability
}

// scanCapabilityPacks 在临时目录写入若干带 capabilities 的包并返回 Scan 结果。
func scanCapabilityPacks(t *testing.T, specs []capabilityPackSpec) ([]Package, []ScanError) {
	t.Helper()

	root := t.TempDir()
	for _, spec := range specs {
		fields := validManifestFields(spec.dirName)
		if spec.order != 0 {
			fields["order"] = spec.order
		}
		if spec.caps != nil {
			fields["capabilities"] = spec.caps
		}
		pkgDir := writeManifest(t, root, spec.dirName, fields)
		writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")
	}
	return Scan(root)
}

// TestCapabilitiesLegacyManifest 保证没有 capabilities 的旧 manifest 行为完全不变。
func TestCapabilitiesLegacyManifest(t *testing.T) {
	root := t.TempDir()
	pkgDir := writeManifest(t, root, "legacy", validManifestFields("legacy"))
	writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

	packages, scanErrs := Scan(root)
	if len(scanErrs) != 0 {
		t.Fatalf("旧 manifest 不应产生 ScanError：%v", scanErrs)
	}
	if len(packages) != 1 {
		t.Fatalf("期望 1 个包，得到 %d", len(packages))
	}
	if len(packages[0].Capabilities) != 0 {
		t.Errorf("Capabilities = %v，期望空", packages[0].Capabilities)
	}
	if got := ArchiveFormatProviders(packages, capabilityOpUnpack); len(got) != 0 {
		t.Errorf("无 capabilities 时格式聚合应为空，得到 %v", got)
	}
	if got := HashAlgoProviders(packages); len(got) != 0 {
		t.Errorf("无 capabilities 时算法聚合应为空，得到 %v", got)
	}
	if _, ok := StorageProvider(packages); ok {
		t.Error("无 capabilities 时不应有 storage provider")
	}
}

// TestCapabilitiesAggregate 覆盖合法三 kind 的聚合内容与顺序（按 pkg 顺序 / ext 顺序）。
func TestCapabilitiesAggregate(t *testing.T) {
	specs := []capabilityPackSpec{
		{
			// order 10：先出现。
			dirName: "fmt-b",
			order:   10,
			caps: []Capability{
				{Kind: capabilityKindArchive, Ops: []string{capabilityOpUnpack}, Formats: []string{".xz"}},
				{Kind: capabilityKindHash, Algos: []string{"SHA-512"}},
				{Kind: capabilityKindStorage},
			},
		},
		{
			// order 100：后出现。
			dirName: "fmt-a",
			order:   100,
			caps: []Capability{
				{
					Kind:    capabilityKindArchive,
					Ops:     []string{capabilityOpUnpack, capabilityOpPack},
					Formats: []string{".tar.zst", ".tbz2", ".gz"},
				},
				{Kind: capabilityKindHash, Algos: []string{"MD5", "SHA-1"}},
			},
		},
	}
	packages, scanErrs := scanCapabilityPacks(t, specs)
	if len(scanErrs) != 0 {
		t.Fatalf("合法 capabilities 不应产生 ScanError：%v", scanErrs)
	}
	if len(packages) != 2 {
		t.Fatalf("期望 2 个包，得到 %d", len(packages))
	}

	// Scan 已按 order 排序：fmt-b(10) 在 fmt-a(100) 前。
	if packages[0].Name != "fmt-b" || packages[1].Name != "fmt-a" {
		t.Fatalf("扫描顺序异常：%q, %q", packages[0].Name, packages[1].Name)
	}

	unpack := ArchiveFormatProviders(packages, capabilityOpUnpack)
	wantUnpack := []FormatProvider{
		{Pack: "fmt-b", Entry: packages[0].EntryPath(), Ext: ".xz"},
		{Pack: "fmt-a", Entry: packages[1].EntryPath(), Ext: ".tar.zst"},
		{Pack: "fmt-a", Entry: packages[1].EntryPath(), Ext: ".tbz2"},
		{Pack: "fmt-a", Entry: packages[1].EntryPath(), Ext: ".gz"},
	}
	if !reflect.DeepEqual(unpack, wantUnpack) {
		t.Errorf("unpack providers = %+v，期望 %+v", unpack, wantUnpack)
	}
	for _, provider := range unpack {
		if !filepath.IsAbs(provider.Entry) {
			t.Errorf("Entry 必须是绝对路径：%q", provider.Entry)
		}
		if filepath.Base(provider.Entry) != "hello" {
			t.Errorf("Entry 应指向 entry 文件：%q", provider.Entry)
		}
	}

	pack := ArchiveFormatProviders(packages, capabilityOpPack)
	wantPack := []FormatProvider{
		{Pack: "fmt-a", Entry: packages[1].EntryPath(), Ext: ".tar.zst"},
		{Pack: "fmt-a", Entry: packages[1].EntryPath(), Ext: ".tbz2"},
		{Pack: "fmt-a", Entry: packages[1].EntryPath(), Ext: ".gz"},
	}
	if !reflect.DeepEqual(pack, wantPack) {
		t.Errorf("pack providers = %+v，期望 %+v", pack, wantPack)
	}

	// 聚合顺序完全跟随传入的 pkgs 顺序（调用方负责按需排序）。
	reversed := ArchiveFormatProviders([]Package{packages[1], packages[0]}, capabilityOpUnpack)
	if len(reversed) != len(wantUnpack) {
		t.Fatalf("反序输入条数 = %d，期望 %d", len(reversed), len(wantUnpack))
	}
	if reversed[0].Pack != "fmt-a" || reversed[len(reversed)-1].Pack != "fmt-b" {
		t.Errorf("聚合顺序应跟随输入顺序，得到 %+v", reversed)
	}

	algos := HashAlgoProviders(packages)
	wantAlgos := []AlgoProvider{
		{Pack: "fmt-b", Entry: packages[0].EntryPath(), Algo: "SHA-512"},
		{Pack: "fmt-a", Entry: packages[1].EntryPath(), Algo: "MD5"},
		{Pack: "fmt-a", Entry: packages[1].EntryPath(), Algo: "SHA-1"},
	}
	if !reflect.DeepEqual(algos, wantAlgos) {
		t.Errorf("算法 providers = %+v，期望 %+v", algos, wantAlgos)
	}

	storage, ok := StorageProvider(packages)
	if !ok {
		t.Fatal("应找到 storage provider")
	}
	if storage.Name != "fmt-b" {
		t.Errorf("StorageProvider = %q，期望第一个有 storage 能力的 fmt-b", storage.Name)
	}
}

// TestCapabilityValidation 覆盖非法 capability 的「整项跳过 + 记 ScanError + 不阻断包」。
func TestCapabilityValidation(t *testing.T) {
	validArchive := Capability{
		Kind:    capabilityKindArchive,
		Ops:     []string{capabilityOpUnpack},
		Formats: []string{".tar.zst"},
	}

	cases := []struct {
		name         string
		bad          Capability
		wantFragment string
	}{
		{
			name:         "未知 kind",
			bad:          Capability{Kind: "cloud"},
			wantFragment: "kind",
		},
		{
			name:         "archive 非法 op",
			bad:          Capability{Kind: capabilityKindArchive, Ops: []string{"extract"}},
			wantFragment: "unpack/pack",
		},
		{
			name:         "formats 无点",
			bad:          Capability{Kind: capabilityKindArchive, Ops: []string{capabilityOpUnpack}, Formats: []string{"zst"}},
			wantFragment: "formats",
		},
		{
			name:         "formats 仅一个点",
			bad:          Capability{Kind: capabilityKindArchive, Ops: []string{capabilityOpUnpack}, Formats: []string{"."}},
			wantFragment: "formats",
		},
		{
			name:         "formats 大写",
			bad:          Capability{Kind: capabilityKindArchive, Ops: []string{capabilityOpUnpack}, Formats: []string{".ZST"}},
			wantFragment: "formats",
		},
		{
			name:         "formats 内置 .zip",
			bad:          Capability{Kind: capabilityKindArchive, Ops: []string{capabilityOpUnpack}, Formats: []string{".zip"}},
			wantFragment: "内置",
		},
		{
			name:         "formats 内置 .tar.gz",
			bad:          Capability{Kind: capabilityKindArchive, Ops: []string{capabilityOpUnpack}, Formats: []string{".tar.gz"}},
			wantFragment: "内置",
		},
		{
			name:         "formats 内置别名 .tgz",
			bad:          Capability{Kind: capabilityKindArchive, Ops: []string{capabilityOpUnpack}, Formats: []string{".tgz"}},
			wantFragment: "内置",
		},
		{
			name:         "algos 含 SHA-256",
			bad:          Capability{Kind: capabilityKindHash, Algos: []string{"MD5", "SHA-256"}},
			wantFragment: "SHA-256",
		},
		{
			name:         "algos 小写 sha-256 也拒绝",
			bad:          Capability{Kind: capabilityKindHash, Algos: []string{"sha-256"}},
			wantFragment: "SHA-256",
		},
		{
			name:         "storage 带 ops",
			bad:          Capability{Kind: capabilityKindStorage, Ops: []string{capabilityOpUnpack}},
			wantFragment: "storage",
		},
		{
			name:         "storage 带 algos",
			bad:          Capability{Kind: capabilityKindStorage, Algos: []string{"MD5"}},
			wantFragment: "storage",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			specs := []capabilityPackSpec{
				{dirName: "cap-pack", caps: []Capability{tc.bad, validArchive}},
			}
			packages, scanErrs := scanCapabilityPacks(t, specs)

			if len(packages) != 1 {
				t.Fatalf("非法 capability 不应阻断包，得到 %d 个包", len(packages))
			}
			if len(scanErrs) != 1 {
				t.Fatalf("期望 1 个 ScanError，得到 %d：%v", len(scanErrs), scanErrs)
			}
			if !strings.Contains(scanErrs[0].Reason, tc.wantFragment) {
				t.Errorf("Reason = %q，应包含 %q", scanErrs[0].Reason, tc.wantFragment)
			}
			if scanErrs[0].Name != "cap-pack" {
				t.Errorf("ScanError.Name = %q，期望 cap-pack", scanErrs[0].Name)
			}
			// 非法项被丢弃，合法项保留并参与聚合。
			if got := packages[0].Capabilities; len(got) != 1 || got[0].Kind != capabilityKindArchive {
				t.Errorf("Capabilities = %+v，期望只保留合法 archive 项", got)
			}
			if got := ArchiveFormatProviders(packages, capabilityOpUnpack); len(got) != 1 || got[0].Ext != ".tar.zst" {
				t.Errorf("合法 capability 应仍被聚合，得到 %+v", got)
			}
		})
	}
}

// TestCapabilityMultipleInvalid 覆盖多项非法 capability 各自记错、包仍有效。
func TestCapabilityMultipleInvalid(t *testing.T) {
	specs := []capabilityPackSpec{
		{
			dirName: "multi-bad",
			caps: []Capability{
				{Kind: "cloud"},
				{Kind: capabilityKindArchive, Ops: []string{"extract"}},
			},
		},
	}
	packages, scanErrs := scanCapabilityPacks(t, specs)
	if len(packages) != 1 {
		t.Fatalf("包应仍然有效，得到 %d 个", len(packages))
	}
	if len(scanErrs) != 2 {
		t.Fatalf("两个非法项应产生 2 个 ScanError，得到 %d：%v", len(scanErrs), scanErrs)
	}
	if len(packages[0].Capabilities) != 0 {
		t.Errorf("Capabilities = %+v，期望空", packages[0].Capabilities)
	}
	if got := ArchiveFormatProviders(packages, capabilityOpUnpack); len(got) != 0 {
		t.Errorf("无合法 archive 能力时聚合应为空，得到 %+v", got)
	}
}

// TestStorageProviderNone 覆盖没有 storage 能力时返回 false。
func TestStorageProviderNone(t *testing.T) {
	specs := []capabilityPackSpec{
		{dirName: "hash-only", caps: []Capability{{Kind: capabilityKindHash, Algos: []string{"MD5"}}}},
	}
	packages, scanErrs := scanCapabilityPacks(t, specs)
	if len(scanErrs) != 0 {
		t.Fatalf("不应有 ScanError：%v", scanErrs)
	}
	if _, ok := StorageProvider(packages); ok {
		t.Error("没有 storage capability 时 StorageProvider 应返回 false")
	}
	if _, ok := StorageProvider(nil); ok {
		t.Error("空列表时 StorageProvider 应返回 false")
	}
}
