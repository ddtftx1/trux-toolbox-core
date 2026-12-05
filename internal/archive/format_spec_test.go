// format_spec_test.go 覆盖 M8 动态格式表：内置表、op 过滤与最长后缀匹配。
package archive

import (
	"reflect"
	"testing"
)

func TestBuiltinFormats(t *testing.T) {
	t.Parallel()
	unpack := BuiltinFormats(FormatOpUnpack)
	wantUnpack := []string{"zip", "7z", "tar.gz", "rar"}
	if len(unpack) != len(wantUnpack) {
		t.Fatalf("解压内置格式数 = %d, want %d: %+v", len(unpack), len(wantUnpack), unpack)
	}
	for index, want := range wantUnpack {
		if unpack[index].Name != want || unpack[index].Owner != "" || unpack[index].Kind != FormatOpUnpack {
			t.Fatalf("解压内置格式[%d] = %+v", index, unpack[index])
		}
	}
	pack := BuiltinFormats(FormatOpPack)
	wantPack := []string{"zip", "7z", "tar.gz"}
	if len(pack) != len(wantPack) {
		t.Fatalf("压缩内置格式数 = %d, want %d: %+v", len(pack), len(wantPack), pack)
	}
	for index, want := range wantPack {
		if pack[index].Name != want || pack[index].Kind != FormatOpPack {
			t.Fatalf("压缩内置格式[%d] = %+v", index, pack[index])
		}
	}
	for _, spec := range pack {
		if spec.Name == "rar" {
			t.Fatal("压缩内置格式不得包含 rar（AR-07）")
		}
	}
	if got := BuiltinFormats("unknown"); got != nil {
		t.Fatalf("未知 op 应返回 nil，得到 %+v", got)
	}
	// 返回值是副本：修改不影响内置表。
	unpack[0].Name = "changed"
	if BuiltinFormats(FormatOpUnpack)[0].Name != "zip" {
		t.Fatal("BuiltinFormats 返回值必须是副本")
	}
}

func TestDetectFormatSpecBuiltin(t *testing.T) {
	t.Parallel()
	cases := []struct{ path, name string }{
		{"a.zip", "zip"},
		{"A.ZIP", "zip"},
		{"/tmp/a.7z", "7z"},
		{"a.rar", "rar"},
		{"a.tar.gz", "tar.gz"},
		{"a.TAR.GZ", "tar.gz"},
		{"a.tgz", "tar.gz"},
	}
	for _, tc := range cases {
		spec, ok := DetectFormatSpec(tc.path, nil)
		if !ok || spec.Name != tc.name || spec.Owner != "" {
			t.Fatalf("DetectFormatSpec(%q) = (%+v,%v), want %s/内置", tc.path, spec, ok, tc.name)
		}
	}
	for _, path := range []string{"a.txt", "a.tar.zst", "noext", ""} {
		if spec, ok := DetectFormatSpec(path, nil); ok {
			t.Fatalf("DetectFormatSpec(%q) 不应匹配内置格式: %+v", path, spec)
		}
	}
}

func TestDetectFormatSpecLongestSuffix(t *testing.T) {
	t.Parallel()
	extra := []FormatSpec{
		{Name: "tar.zst", Exts: []string{".tar.zst"}, Owner: "plugin-files", Kind: FormatOpUnpack},
		{Name: "zst", Exts: []string{".zst"}, Owner: "plugin-files", Kind: FormatOpUnpack},
		{Name: "tar.bz2", Exts: []string{".tar.bz2"}, Owner: "plugin-files", Kind: FormatOpUnpack},
		{Name: "bz2", Exts: []string{".bz2"}, Owner: "plugin-files", Kind: FormatOpUnpack},
		{Name: "gz", Exts: []string{".gz"}, Owner: "plugin-files", Kind: FormatOpUnpack},
	}
	cases := []struct{ path, name string }{
		{"a.tar.zst", "tar.zst"},
		{"A.TAR.ZST", "tar.zst"},
		{"a.zst", "zst"},
		{"a.tar.bz2", "tar.bz2"},
		{"a.bz2", "bz2"},
		{"a.gz", "gz"},
	}
	for _, tc := range cases {
		spec, ok := DetectFormatSpec(tc.path, extra)
		if !ok || spec.Name != tc.name {
			t.Fatalf("DetectFormatSpec(%q) = (%+v,%v), want %s", tc.path, spec, ok, tc.name)
		}
		if spec.Owner != "plugin-files" {
			t.Fatalf("%q Owner = %q, want plugin-files", tc.path, spec.Owner)
		}
	}
	// 内置格式优先于附加包同后缀（附加包不得声明 AR-01 内置格式）。
	shadow := []FormatSpec{{Name: "evil-zip", Exts: []string{".zip"}, Owner: "evil"}}
	if spec, ok := DetectFormatSpec("a.zip", shadow); !ok || spec.Name != "zip" || spec.Owner != "" {
		t.Fatalf("内置格式应优先: %+v", spec)
	}
	// 内置 .tar.gz 比附加包 .gz 长，仍命中内置。
	if spec, ok := DetectFormatSpec("a.tar.gz", extra); !ok || spec.Name != "tar.gz" || spec.Owner != "" {
		t.Fatalf(".tar.gz 应命中内置 tar.gz: %+v", spec)
	}
}

func TestDetectFormatSpecExtraCopy(t *testing.T) {
	t.Parallel()
	extra := []FormatSpec{{Name: "x", Exts: []string{".x"}, Owner: "p", Kind: FormatOpUnpack}}
	spec, ok := DetectFormatSpec("a.x", extra)
	if !ok {
		t.Fatal("应匹配 .x")
	}
	spec.Exts[0] = ".changed"
	if !reflect.DeepEqual(extra[0].Exts, []string{".x"}) {
		t.Fatalf("DetectFormatSpec 返回的 Exts 必须是副本: %+v", extra[0])
	}
}

// TestDetectFormatUnchanged 动态格式新增不得改变旧 DetectFormat 语义（AR-01）。
func TestDetectFormatUnchanged(t *testing.T) {
	t.Parallel()
	if got := DetectFormat("a.tar.zst"); got != Unknown {
		t.Fatalf("旧 DetectFormat 对 .tar.zst 应为 Unknown（动态格式走 DetectFormatSpec），得到 %v", got)
	}
	if got := DetectFormat("a.zip"); got != Zip {
		t.Fatalf("旧 DetectFormat(a.zip) = %v", got)
	}
}
