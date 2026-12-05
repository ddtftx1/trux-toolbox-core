// matches_test.go 覆盖 Package.MatchesEntry 的扩展名与 accepts_kind 匹配规则（PK-09）。
package packs

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestMatchesEntry(t *testing.T) {
	cases := []struct {
		name    string
		entry   string
		isDir   bool
		accepts []string
		kind    string
		want    bool
	}{
		{name: "基本匹配", entry: "app.apk", accepts: []string{".apk"}, want: true},
		{name: "多处声明逐个列出", entry: "app.apks", accepts: []string{".apk", ".apks"}, want: true},
		{name: "文件名扩展名大写仍匹配", entry: "APP.APK", accepts: []string{".apk"}, want: true},
		{name: "只取最后一段扩展名", entry: "a.tar.gz", accepts: []string{".gz"}, want: true},
		{name: "多段扩展名不匹配 .tar.gz", entry: "a.tar.gz", accepts: []string{".tar.gz"}, want: false},
		{name: "无扩展名 README", entry: "README", accepts: []string{".apk"}, want: false},
		{name: "无扩展名 Makefile", entry: "Makefile", accepts: []string{".mk"}, want: false},
		{name: "隐藏文件 .env 视为无扩展名", entry: ".env", accepts: []string{".env"}, want: false},
		{name: "普通 x.env 可匹配 .env", entry: "x.env", accepts: []string{".env"}, want: true},
		{name: "以点结尾无扩展名", entry: "a.", accepts: []string{".apk"}, want: false},
		{name: "完整路径取最后一段", entry: "/sdcard/Download/a.APK", accepts: []string{".apk"}, want: true},
		{name: "通配符不支持", entry: "app.apk", accepts: []string{".ap*"}, want: false},
		{name: "Accepts 为空不匹配", entry: "app.apk", accepts: nil, want: false},
		{name: "缺省 kind 为 file", entry: "app.apk", accepts: []string{".apk"}, kind: "", want: true},
		{name: "文件包不匹配目录", entry: "app.apk", isDir: true, accepts: []string{".apk"}, kind: acceptsKindFile, want: false},
		{name: "目录包匹配目录", entry: "app.apk", isDir: true, accepts: []string{".apk"}, kind: acceptsKindDir, want: true},
		{name: "目录包不匹配普通文件", entry: "app.apk", isDir: false, accepts: []string{".apk"}, kind: acceptsKindDir, want: false},
		{name: "目录名无扩展名不匹配", entry: "Download", isDir: true, accepts: []string{".apk"}, kind: acceptsKindDir, want: false},
		{name: "未声明 kind 时目录也不匹配", entry: "app.apk", isDir: true, accepts: []string{".apk"}, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pkg := Package{Manifest: Manifest{Accepts: tc.accepts, AcceptsKind: tc.kind}}
			if got := pkg.MatchesEntry(tc.entry, tc.isDir); got != tc.want {
				t.Errorf("MatchesEntry(%q, isDir=%v) = %v，期望 %v", tc.entry, tc.isDir, got, tc.want)
			}
		})
	}
}

// TestLastLowerExtension 直接覆盖扩展名提取的边界（隐藏文件、尾点、无点）。
func TestLastLowerExtension(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "普通", in: "a.APK", want: ".apk"},
		{name: "多段", in: "a.tar.gz", want: ".gz"},
		{name: "无扩展名", in: "README", want: ""},
		{name: "隐藏文件", in: ".env", want: ""},
		{name: "尾点", in: "a.", want: ""},
		{name: "带目录", in: "/sdcard/a.APK", want: ".apk"},
		{name: "目录带尾斜杠", in: "/sdcard/a.apk/", want: ".apk"},
		{name: "空串", in: "", want: ""},
		{name: "只有点", in: ".", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := lastLowerExtension(tc.in); got != tc.want {
				t.Errorf("lastLowerExtension(%q) = %q，期望 %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestMatchesEntryFromScan 保证扫描出来的包直接具备正确的匹配能力。
func TestMatchesEntryFromScan(t *testing.T) {
	root := t.TempDir()
	fields := validManifestFields("apk-tool")
	fields["accepts"] = []string{".apk"}
	fields["accepts_kind"] = acceptsKindDir
	pkgDir := writeManifest(t, root, "apk-tool", fields)
	writeExecFile(t, filepath.Join(pkgDir, "bin", "hello"), "#!/bin/sh\nexit 0\n")

	packages, scanErrs := Scan(root)
	if len(scanErrs) != 0 || len(packages) != 1 {
		t.Fatalf("期望 1 包 / 0 错误，得到 %d / %d：%v", len(packages), len(scanErrs), scanErrs)
	}
	pkg := packages[0]
	if !reflect.DeepEqual(pkg.Accepts, []string{".apk"}) {
		t.Errorf("Accepts = %v，期望 [.apk]", pkg.Accepts)
	}
	if !pkg.MatchesEntry("xxx.apk", true) {
		t.Error("accepts_kind=dir 应匹配 xxx.apk 目录")
	}
	if pkg.MatchesEntry("xxx.apk", false) {
		t.Error("accepts_kind=dir 不应匹配普通文件")
	}
}
