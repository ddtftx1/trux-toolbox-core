// list_test.go 覆盖归档条目枚举 List（SPEC AR-06 冲突扫描的前置数据）。
package archive

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestListZip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "list.zip")
	gbkName, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("中文名.txt"))
	if err != nil {
		t.Fatalf("GBK 编码测试文件名失败: %v", err)
	}
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "hello.txt", "hello", 0)
		fh := &zip.FileHeader{Name: string(gbkName), Method: zip.Store, NonUTF8: true}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatalf("创建 GBK 条目失败: %v", err)
		}
		if _, err := w.Write([]byte("内容")); err != nil {
			t.Fatalf("写入 GBK 条目失败: %v", err)
		}
		addZipDir(t, zw, "dir/")
		// 只有目录权限位、名字不带 "/" 的目录条目也要规范成 "noSlashDir/"。
		dirHeader := &zip.FileHeader{Name: "noSlashDir", Method: zip.Store}
		dirHeader.SetMode(os.ModeDir | 0o755)
		if _, err := zw.CreateHeader(dirHeader); err != nil {
			t.Fatalf("创建无斜杠目录条目失败: %v", err)
		}
		addZipFile(t, zw, "dir/nested.txt", "nested", 0)
	})

	// 前置断言：GBK 条目确实未置 0x800 且名字不是合法 UTF-8，否则覆盖不到 AR-03。
	r, err := zip.OpenReader(src)
	if err != nil {
		t.Fatalf("打开测试 zip 失败: %v", err)
	}
	if r.File[1].Flags&zipUTF8Flag != 0 || utf8.ValidString(r.File[1].Name) {
		r.Close()
		t.Fatalf("测试 zip 的 GBK 条目条件不成立，无法覆盖 AR-03")
	}
	r.Close()

	got, err := List(context.Background(), src)
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	want := []string{"hello.txt", "中文名.txt", "dir/", "noSlashDir/", "dir/nested.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %v, want %v", got, want)
	}
}

func TestListTarGz(t *testing.T) {
	t.Parallel()
	tarPath, err := exec.LookPath("tar")
	if err != nil {
		t.Skip("环境缺少 tar，跳过 tar.gz 条目枚举测试")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "list.tar.gz")
	payload := filepath.Join(dir, "payload")
	if err := os.MkdirAll(filepath.Join(payload, "sub"), 0o755); err != nil {
		t.Fatalf("创建 payload 目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(payload, "hello.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("写入 payload 文件失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(payload, "sub", "中文.txt"), []byte("内容"), 0o644); err != nil {
		t.Fatalf("写入 payload 中文文件失败: %v", err)
	}
	cmd := exec.Command(tarPath, "-czf", src, "-C", payload, "hello.txt", "sub/中文.txt")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("构造 tar.gz 失败: %v (%s)", err, out)
	}

	got, err := List(context.Background(), src)
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	want := map[string]bool{"hello.txt": true, "sub/中文.txt": true}
	if len(got) != len(want) {
		t.Fatalf("List = %v, want 2 个条目", got)
	}
	for _, name := range got {
		if !want[name] {
			t.Fatalf("List 返回意外条目 %q（全部: %v）", name, got)
		}
	}
}

func TestListMissingTool(t *testing.T) {
	// 替换包级 lookPath，不能与其它用例并行。
	orig := lookPath
	lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { lookPath = orig })

	dir := t.TempDir()
	cases := []struct {
		archive string
		tool    string
		pkg     string
	}{
		{"demo.7z", "7zz", "7zip"},
		{"demo.rar", "unrar", "unrar"},
		{"demo.tar.gz", "tar", "tar"},
	}
	for _, tc := range cases {
		t.Run(tc.archive, func(t *testing.T) {
			got, err := List(context.Background(), filepath.Join(dir, tc.archive))
			if err == nil {
				t.Fatalf("缺少 %s 时未返回错误（got=%v）", tc.tool, got)
			}
			var missing ErrToolMissing
			if !errors.As(err, &missing) {
				t.Fatalf("错误类型 = %T, want ErrToolMissing: %v", err, err)
			}
			if missing.Tool != tc.tool || missing.Pkg != tc.pkg {
				t.Fatalf("ErrToolMissing = {%q,%q}, want {%q,%q}", missing.Tool, missing.Pkg, tc.tool, tc.pkg)
			}
			if got != nil {
				t.Fatalf("缺工具时返回条目 = %v, want nil", got)
			}
		})
	}
}

func TestListToolExitError(t *testing.T) {
	falsePath, err := exec.LookPath("false")
	if err != nil {
		t.Skip("环境缺少 false 命令，跳过工具失败路径测试")
	}
	orig := lookPath
	lookPath = func(string) (string, error) { return falsePath, nil }
	t.Cleanup(func() { lookPath = orig })

	dir := t.TempDir()
	got, err := List(context.Background(), filepath.Join(dir, "demo.7z"))
	if err == nil {
		t.Fatalf("工具退出码非 0 时未返回错误（got=%v）", got)
	}
	var missing ErrToolMissing
	if errors.As(err, &missing) {
		t.Fatalf("工具存在但执行失败，不应返回 ErrToolMissing: %v", err)
	}
	if !strings.Contains(err.Error(), tool7z) {
		t.Fatalf("错误信息未包含工具名 7zz: %v", err)
	}
}

func TestListUnsupportedFormat(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	got, err := List(context.Background(), filepath.Join(dir, "note.txt"))
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("错误 = %v, want ErrUnsupportedFormat", err)
	}
	if got != nil {
		t.Fatalf("不支持格式时返回条目 = %v, want nil", got)
	}
}

func TestListHonorsContext(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "ctx.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "a.txt", "a", 0)
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := List(ctx, src); !errors.Is(err, context.Canceled) {
		t.Fatalf("错误 = %v, want context.Canceled", err)
	}
}

func TestParseSevenZPaths(t *testing.T) {
	t.Parallel()
	// 模拟 7zz l -slt 的真实输出结构：第一块是归档自身，之后才是条目。
	lines := []string{
		"7-Zip (z) 24.09 (arm64) : Copyright (c) 1999-2024 Igor Pavlov",
		"",
		"Scanning the drive for archives:",
		"1 file, 1234 bytes (2 KiB)",
		"",
		"Listing archive: /tmp/demo.7z",
		"",
		"--",
		"Path = /tmp/demo.7z",
		"Type = 7z",
		"Physical Size = 1234",
		"Headers Size = 200",
		"Method = LZMA2",
		"Solid = -",
		"Blocks = 1",
		"",
		"----------",
		"Path = docs",
		"Size = 0",
		"Attributes = D_ drwxr-xr-x",
		"",
		"Path = docs/a.txt",
		"Size = 5",
		"",
		"Path = 中文.txt",
		"Size = 3",
	}
	want := []string{"docs", "docs/a.txt", "中文.txt"}
	if got := parseSevenZPaths(lines); !reflect.DeepEqual(got, want) {
		t.Fatalf("parseSevenZPaths = %v, want %v", got, want)
	}

	// 空归档：只有归档自身一行，结果应为空。
	empty := parseSevenZPaths([]string{"Path = /tmp/empty.7z", "Type = 7z"})
	if len(empty) != 0 {
		t.Fatalf("空归档解析结果 = %v, want 空", empty)
	}
}

func TestSplitLines(t *testing.T) {
	t.Parallel()
	got := splitLines("a\r\nb\n\nc\n")
	want := []string{"a", "b", "c"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitLines = %v, want %v", got, want)
	}
}

func TestFirstLine(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"", ""},
		{"   \n", ""},
		{"ERROR: bad archive\nnext line", "ERROR: bad archive"},
		{"single line", "single line"},
	}
	for _, tc := range cases {
		if got := firstLine(tc.in); got != tc.want {
			t.Fatalf("firstLine(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestNormalizeEntryName 覆盖 ListEntries 的路径规范化规则。
func TestNormalizeEntryName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"ok.txt", "ok.txt", true},
		{"./ok.txt", "ok.txt", true},
		{"/abs/ok.txt", "abs/ok.txt", true},
		{"a//b/./c.txt", "a/b/c.txt", true},
		{"dir/", "dir", true},
		{"./dir/", "dir", true},
		{"../evil.txt", "", false},
		{"a/../../evil.txt", "", false},
		{".", "", false},
		{"/", "", false},
		{"", "", false},
		{"nul\x00name", "", false},
		{"a\\b.txt", "a\\b.txt", true},
	}
	for _, tc := range cases {
		got, ok := normalizeEntryName(tc.in)
		if ok != tc.wantOK || got != tc.want {
			t.Fatalf("normalizeEntryName(%q) = (%q,%v), want (%q,%v)", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

// TestListEntriesZip 覆盖 zip 的结构化条目：目录标记、GBK 解码、符号链接/越界剔除。
func TestListEntriesZip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "entries.zip")
	gbkName, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("中文名.txt"))
	if err != nil {
		t.Fatalf("GBK 编码失败: %v", err)
	}
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "hello.txt", "hello", 0)
		addZipFile(t, zw, "nested/file.txt", "x", 0)
		addZipDir(t, zw, "nested/")
		noSlash := &zip.FileHeader{Name: "noSlashDir", Method: zip.Store}
		noSlash.SetMode(os.ModeDir | 0o755)
		if _, err := zw.CreateHeader(noSlash); err != nil {
			t.Fatal(err)
		}
		gbkHeader := &zip.FileHeader{Name: string(gbkName), Method: zip.Store, NonUTF8: true}
		w, err := zw.CreateHeader(gbkHeader)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("内容"))
		link := &zip.FileHeader{Name: "link", Method: zip.Store}
		link.SetMode(os.ModeSymlink | 0o777)
		lw, err := zw.CreateHeader(link)
		if err != nil {
			t.Fatal(err)
		}
		lw.Write([]byte("/etc/passwd"))
		addZipFile(t, zw, "../evil.txt", "x", 0)
		addZipFile(t, zw, "nul\x00byte.txt", "x", 0)
	})
	entries, err := ListEntries(context.Background(), src)
	if err != nil {
		t.Fatalf("ListEntries 失败: %v", err)
	}
	want := map[string]bool{
		"hello.txt":       false,
		"nested":          true,
		"nested/file.txt": false,
		"noSlashDir":      true,
		"中文名.txt":         false,
	}
	if len(entries) != len(want) {
		t.Fatalf("条目数 = %d, want %d: %+v", len(entries), len(want), entries)
	}
	for _, entry := range entries {
		isDir, ok := want[entry.Name]
		if !ok {
			t.Fatalf("意外条目 %+v（全部: %+v）", entry, entries)
		}
		if entry.IsDir != isDir {
			t.Fatalf("条目 %q IsDir = %v, want %v", entry.Name, entry.IsDir, isDir)
		}
	}
}

// TestListEntriesTarGz 用系统 tar 现造 tar.gz，验证目录类型与中文名。
func TestListEntriesTarGz(t *testing.T) {
	t.Parallel()
	tarPath, err := exec.LookPath("tar")
	if err != nil {
		t.Skip("环境缺少 tar，跳过 tar.gz 条目枚举测试")
	}
	base := t.TempDir()
	payload := filepath.Join(base, "payload")
	if err := os.MkdirAll(filepath.Join(payload, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payload, "dir", "文件.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payload, "a b.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(base, "list.tar.gz")
	cmd := exec.Command(tarPath, "-czf", src, "-C", payload, "dir", "a b.txt")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("构造 tar.gz 失败: %v (%s)", err, out)
	}
	entries, err := ListEntries(context.Background(), src)
	if err != nil {
		t.Fatalf("ListEntries 失败: %v", err)
	}
	got := map[string]bool{}
	for _, entry := range entries {
		got[entry.Name] = entry.IsDir
	}
	want := map[string]bool{"dir": true, "dir/文件.txt": false, "a b.txt": false}
	if len(got) != len(want) {
		t.Fatalf("条目 = %+v, want %+v", got, want)
	}
	for name, isDir := range want {
		gotDir, ok := got[name]
		if !ok {
			t.Fatalf("缺少条目 %q（全部: %+v）", name, got)
		}
		if gotDir != isDir {
			t.Fatalf("条目 %q IsDir = %v, want %v", name, gotDir, isDir)
		}
	}
}

// TestListEntriesSevenZ 用真实 7zz 现造归档（环境无 7zz 时跳过）。
func TestListEntriesSevenZ(t *testing.T) {
	t.Parallel()
	bin, err := exec.LookPath("7zz")
	if err != nil {
		t.Skip("环境缺少 7zz，跳过 7z 条目枚举测试")
	}
	base := t.TempDir()
	srcDir := filepath.Join(base, "src")
	if err := os.MkdirAll(filepath.Join(srcDir, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "dir", "文件.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "plain.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	arc := filepath.Join(base, "list.7z")
	cmd := exec.Command(bin, "a", arc, "dir", "plain.txt")
	cmd.Dir = srcDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("本环境 7zz 无法创建归档，跳过: %v (%s)", err, out)
	}
	entries, err := ListEntries(context.Background(), arc)
	if err != nil {
		t.Fatalf("ListEntries 失败: %v", err)
	}
	got := map[string]bool{}
	for _, entry := range entries {
		got[entry.Name] = entry.IsDir
	}
	want := map[string]bool{"dir": true, "dir/文件.txt": false, "plain.txt": false}
	if len(got) != len(want) {
		t.Fatalf("条目 = %+v, want %+v", got, want)
	}
	for name, isDir := range want {
		gotDir, ok := got[name]
		if !ok {
			t.Fatalf("缺少条目 %q（全部: %+v）", name, got)
		}
		if gotDir != isDir {
			t.Fatalf("条目 %q IsDir = %v, want %v", name, gotDir, isDir)
		}
	}
}

// TestParseSevenZEntries 覆盖多卷头块 + Folder/Attributes 目录标记的解析。
func TestParseSevenZEntries(t *testing.T) {
	t.Parallel()
	lines := []string{
		"",
		"7-Zip (z) 26.04 (arm64) : Copyright (c) 1999-2026 Igor Pavlov",
		"",
		"Listing archive: multi.7z.001",
		"",
		"--",
		"Path = multi.7z.001",
		"Type = Split",
		"Volumes = 8",
		"----",
		"Path = multi.7z",
		"Size = 15211",
		"--",
		"Path = multi.7z",
		"Type = 7z",
		"Headers Size = 207",
		"",
		"----------",
		"Path = dir",
		"Folder = +",
		"Size = 0",
		"",
		"Path = dir/a.txt",
		"Size = 5",
		"Attributes = A -rw-r--r--",
		"",
		"Path = legacyDir",
		"Size = 0",
		"Attributes = D drwxr-xr-x",
		"",
		"Path = ../evil.txt",
		"Size = 1",
	}
	entries := parseSevenZEntries(lines)
	got := map[string]bool{}
	for _, entry := range entries {
		got[entry.Name] = entry.IsDir
	}
	want := map[string]bool{"dir": true, "dir/a.txt": false, "legacyDir": true}
	if len(got) != len(want) {
		t.Fatalf("条目 = %+v, want %+v", got, want)
	}
	for name, isDir := range want {
		gotDir, ok := got[name]
		if !ok {
			t.Fatalf("缺少条目 %q（全部: %+v）", name, got)
		}
		if gotDir != isDir {
			t.Fatalf("条目 %q IsDir = %v, want %v", name, gotDir, isDir)
		}
	}
}

// TestParseSevenZEntriesWithoutSeparator 非标准输出（无条目块分隔线）时丢弃头部
// 的归档自身 Path，不得把归档文件当条目返回。
func TestParseSevenZEntriesWithoutSeparator(t *testing.T) {
	t.Parallel()
	entries := parseSevenZEntries([]string{
		"Path = demo.7z",
		"Type = 7z",
		"",
		"Path = a.txt",
		"Size = 1",
	})
	if len(entries) != 1 || entries[0].Name != "a.txt" {
		t.Fatalf("entries = %+v, want 仅 a.txt", entries)
	}
}

// TestParseTarVerboseEntries 覆盖 tar -tvf 行解析：目录/符号链接/空格名/绝对路径。
func TestParseTarVerboseEntries(t *testing.T) {
	t.Parallel()
	lines := []string{
		"-rw-r--r-- root/root         1 2026-12-05 05:16 a b.txt",
		"drwxr-xr-x root/root         0 2026-12-05 05:16 dir/",
		"drwxr-xr-x root/root         0 2026-12-05 05:16 dirnoslash",
		"lrwxrwxrwx root/root         0 2026-12-05 05:16 link.txt -> a b.txt",
		"-rw-r--r-- root/root         1 2026-12-05 05:16 ./-lead.txt",
		"-rw-r--r-- 0/0               1 1970-01-01 00:00 /tmp/evil.txt",
		"-rw-r--r-- root/root         1 2026-12-05 05:16 ../evil2.txt",
		"hrw-r--r-- root/root         1 2026-12-05 05:16 hardlink.txt link to a b.txt",
		"not a tar line",
	}
	entries := parseTarVerboseEntries(lines)
	got := map[string]bool{}
	for _, entry := range entries {
		got[entry.Name] = entry.IsDir
	}
	want := map[string]bool{
		"a b.txt":      false,
		"dir":          true,
		"dirnoslash":   true,
		"link.txt":     false,
		"-lead.txt":    false,
		"tmp/evil.txt": false,
		"hardlink.txt": false,
	}
	if len(got) != len(want) {
		t.Fatalf("条目 = %+v, want %+v", got, want)
	}
	for name, isDir := range want {
		gotDir, ok := got[name]
		if !ok {
			t.Fatalf("缺少条目 %q（全部: %+v）", name, got)
		}
		if gotDir != isDir {
			t.Fatalf("条目 %q IsDir = %v, want %v", name, gotDir, isDir)
		}
	}
}

// TestParseRarBareEntries 覆盖 rar 裸列表解析（目录按尾斜杠近似）。
func TestParseRarBareEntries(t *testing.T) {
	t.Parallel()
	entries := parseRarBareEntries([]string{"dir/", "中文.txt", "../evil.txt"})
	if len(entries) != 2 {
		t.Fatalf("条目 = %+v", entries)
	}
	if entries[0].Name != "dir" || !entries[0].IsDir {
		t.Fatalf("目录条目 = %+v", entries[0])
	}
	if entries[1].Name != "中文.txt" || entries[1].IsDir {
		t.Fatalf("文件条目 = %+v", entries[1])
	}
}

// TestListEntriesMissingTool 缺工具时返回 ErrToolMissing。
func TestListEntriesMissingTool(t *testing.T) {
	orig := lookPath
	lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { lookPath = orig })

	dir := t.TempDir()
	cases := []struct {
		archive string
		tool    string
		pkg     string
	}{
		{"demo.7z", "7zz", "7zip"},
		{"demo.rar", "unrar", "unrar"},
		{"demo.tar.gz", "tar", "tar"},
	}
	for _, tc := range cases {
		got, err := ListEntries(context.Background(), filepath.Join(dir, tc.archive))
		if err == nil {
			t.Fatalf("缺少 %s 时应返回错误（got=%v）", tc.tool, got)
		}
		var missing ErrToolMissing
		if !errors.As(err, &missing) {
			t.Fatalf("错误类型 = %T, want ErrToolMissing: %v", err, err)
		}
		if missing.Tool != tc.tool || missing.Pkg != tc.pkg {
			t.Fatalf("ErrToolMissing = {%q,%q}, want {%q,%q}", missing.Tool, missing.Pkg, tc.tool, tc.pkg)
		}
	}
}

// TestListOutputTooLarge 输出超限返回结构化 ErrOutputTooLarge 而不是 OOM。
func TestListOutputTooLarge(t *testing.T) {
	origBytes, origLines := maxToolOutputBytes, maxToolOutputLines
	origLookPath := lookPath
	maxToolOutputBytes = 100
	maxToolOutputLines = 10
	t.Cleanup(func() {
		maxToolOutputBytes, maxToolOutputLines = origBytes, origLines
		lookPath = origLookPath
	})

	dir := t.TempDir()
	script := filepath.Join(dir, "noisy-tool")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ni=0\nwhile [ $i -lt 40 ]; do echo line-$i; i=$((i+1)); done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lookPath = func(string) (string, error) { return script, nil }

	_, err := List(context.Background(), filepath.Join(dir, "demo.tar.gz"))
	if err == nil {
		t.Fatal("输出超限时应返回错误")
	}
	var tooLarge ErrOutputTooLarge
	if !errors.As(err, &tooLarge) {
		t.Fatalf("错误类型 = %T, want ErrOutputTooLarge: %v", err, err)
	}
	if tooLarge.Tool != "tar" {
		t.Fatalf("ErrOutputTooLarge.Tool = %q, want tar", tooLarge.Tool)
	}
}
