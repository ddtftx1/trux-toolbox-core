// compress_test.go 覆盖压缩后端（Compress）：zip 原生 roundtrip、7z/tar.gz 真实
// 工具、rar 缺工具与命令拼接、ctx 取消、目标冲突拒绝、符号链接跳过与临时文件清理。
package archive

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeCompressFile 写测试文件并显式 chmod（避免 umask 影响权限断言）。
func writeCompressFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod 失败: %v", err)
	}
}

// writeCompressDir 创建目录并显式 chmod。
func writeCompressDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatalf("chmod 目录失败: %v", err)
	}
}

// assertNoTempLeft 断言目标临时文件不存在。
func assertNoTempLeft(t *testing.T, dst string) {
	t.Helper()
	if _, err := os.Lstat(dst + compressTempSuffix); !os.IsNotExist(err) {
		t.Fatalf("临时文件残留: %s (%v)", dst+compressTempSuffix, err)
	}
}

// readCompressFile 读取文件内容。
func readCompressFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(data)
}

func TestCompressZipRoundTrip(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := filepath.Join(base, "project")
	writeCompressDir(t, filepath.Join(src, "sub"))
	writeCompressDir(t, filepath.Join(src, "empty"))
	writeCompressFile(t, filepath.Join(src, "a.txt"), "alpha", 0o640)
	writeCompressFile(t, filepath.Join(src, "sub", "b.txt"), "beta", 0o600)

	dst := filepath.Join(base, "project.zip")
	var progresses [][2]int
	var logs []string
	err := Compress(context.Background(), []string{src}, dst, Options{
		Progress: func(done, total int) { progresses = append(progresses, [2]int{done, total}) },
		Log:      func(line string) { logs = append(logs, line) },
	})
	if err != nil {
		t.Fatalf("Compress 失败: %v", err)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("目标文件不存在: %v", err)
	}
	assertNoTempLeft(t, dst)

	entries, err := ListEntries(context.Background(), dst)
	if err != nil {
		t.Fatalf("ListEntries 失败: %v", err)
	}
	got := map[string]bool{}
	for _, entry := range entries {
		got[entry.Name] = entry.IsDir
		if strings.HasPrefix(entry.Name, "/") || strings.Contains(entry.Name, "..") {
			t.Fatalf("归档内出现绝对路径/越界路径: %q", entry.Name)
		}
	}
	want := map[string]bool{
		"project":           true,
		"project/a.txt":     false,
		"project/empty":     true,
		"project/sub":       true,
		"project/sub/b.txt": false,
	}
	if len(got) != len(want) {
		t.Fatalf("条目 = %+v, want %+v", got, want)
	}
	for name, isDir := range want {
		dir, ok := got[name]
		if !ok {
			t.Fatalf("缺少条目 %q（全部: %+v）", name, got)
		}
		if dir != isDir {
			t.Fatalf("条目 %q IsDir = %v, want %v", name, dir, isDir)
		}
	}

	// 进度：按文件条目数（2 个文件）；末次 done==total。
	if len(progresses) == 0 {
		t.Fatal("缺少进度回调")
	}
	first, last := progresses[0], progresses[len(progresses)-1]
	if first != [2]int{0, 2} {
		t.Fatalf("首次进度 = %v, want [0 2]", first)
	}
	if last != [2]int{2, 2} {
		t.Fatalf("末次进度 = %v, want [2 2]", last)
	}

	// 解压 roundtrip：内容与权限。
	out := filepath.Join(base, "out")
	if err := Extract(context.Background(), dst, out, nil); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	if content := readCompressFile(t, filepath.Join(out, "project", "a.txt")); content != "alpha" {
		t.Fatalf("a.txt = %q", content)
	}
	if content := readCompressFile(t, filepath.Join(out, "project", "sub", "b.txt")); content != "beta" {
		t.Fatalf("b.txt = %q", content)
	}
	for rel, mode := range map[string]os.FileMode{"project/a.txt": 0o640, "project/sub/b.txt": 0o600} {
		info, statErr := os.Stat(filepath.Join(out, rel))
		if statErr != nil {
			t.Fatalf("stat %s 失败: %v", rel, statErr)
		}
		if gotMode := info.Mode().Perm(); gotMode != mode {
			t.Fatalf("%s 权限 = %o, want %o", rel, gotMode, mode)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "project", "empty")); err != nil {
		t.Fatalf("空目录未保留: %v", err)
	}
	_ = logs
}

// TestCompressZipSingleFile 单文件源保留 basename，不写绝对路径。
func TestCompressZipSingleFile(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := filepath.Join(base, "note.txt")
	writeCompressFile(t, src, "hello", 0o644)
	dst := filepath.Join(base, "one.zip")
	if err := Compress(context.Background(), []string{src}, dst, Options{}); err != nil {
		t.Fatalf("Compress 失败: %v", err)
	}
	entries, err := ListEntries(context.Background(), dst)
	if err != nil {
		t.Fatalf("ListEntries 失败: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "note.txt" || entries[0].IsDir {
		t.Fatalf("条目 = %+v, want 单文件 note.txt", entries)
	}
	out := filepath.Join(base, "out")
	if err := Extract(context.Background(), dst, out, nil); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	if content := readCompressFile(t, filepath.Join(out, "note.txt")); content != "hello" {
		t.Fatalf("内容 = %q", content)
	}
}

// TestCompressZipSkipsSymlinks 符号链接条目必须跳过并写日志（A-11）。
func TestCompressZipSkipsSymlinks(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := filepath.Join(base, "withlinks")
	writeCompressDir(t, src)
	writeCompressFile(t, filepath.Join(src, "real.txt"), "real", 0o644)
	writeCompressDir(t, filepath.Join(src, "sub"))
	if err := os.Symlink(filepath.Join(src, "real.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Skipf("环境不支持符号链接: %v", err)
	}
	if err := os.Symlink(filepath.Join(src, "sub"), filepath.Join(src, "dirlink")); err != nil {
		t.Skipf("环境不支持符号链接: %v", err)
	}
	dst := filepath.Join(base, "links.zip")
	var logs []string
	if err := Compress(context.Background(), []string{src}, dst, Options{Log: func(line string) { logs = append(logs, line) }}); err != nil {
		t.Fatalf("Compress 失败: %v", err)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "已跳过符号链接") {
		t.Fatalf("缺少符号链接跳过日志: %v", logs)
	}
	entries, err := ListEntries(context.Background(), dst)
	if err != nil {
		t.Fatalf("ListEntries 失败: %v", err)
	}
	for _, entry := range entries {
		if entry.Name == "withlinks/link.txt" || entry.Name == "withlinks/dirlink" {
			t.Fatalf("符号链接被写入归档: %+v", entries)
		}
	}
}

// TestCompressZipMultipleSourcesCommonBase 多个源用最近公共祖先做 base，保留层级。
func TestCompressZipMultipleSourcesCommonBase(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	first := filepath.Join(base, "a", "f1.txt")
	second := filepath.Join(base, "b", "f2.txt")
	writeCompressFile(t, first, "one", 0o644)
	writeCompressFile(t, second, "two", 0o644)
	dst := filepath.Join(base, "multi.zip")
	if err := Compress(context.Background(), []string{first, second}, dst, Options{}); err != nil {
		t.Fatalf("Compress 失败: %v", err)
	}
	entries, err := ListEntries(context.Background(), dst)
	if err != nil {
		t.Fatalf("ListEntries 失败: %v", err)
	}
	got := map[string]bool{}
	for _, entry := range entries {
		got[entry.Name] = entry.IsDir
	}
	if len(got) != 2 || got["a/f1.txt"] || got["b/f2.txt"] {
		t.Fatalf("条目 = %+v, want a/f1.txt 与 b/f2.txt（均非目录）", got)
	}
	out := filepath.Join(base, "out")
	if err := Extract(context.Background(), dst, out, nil); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	if content := readCompressFile(t, filepath.Join(out, "a", "f1.txt")); content != "one" {
		t.Fatalf("a/f1.txt = %q", content)
	}
	if content := readCompressFile(t, filepath.Join(out, "b", "f2.txt")); content != "two" {
		t.Fatalf("b/f2.txt = %q", content)
	}
}

func TestCompressTarGzRoundTrip(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("环境缺少 tar，跳过 tar.gz 压缩测试")
	}
	base := t.TempDir()
	src := filepath.Join(base, "tree")
	writeCompressDir(t, filepath.Join(src, "sub"))
	writeCompressFile(t, filepath.Join(src, "hello.txt"), "hello tar", 0o644)
	writeCompressFile(t, filepath.Join(src, "sub", "中文.txt"), "内容", 0o644)

	dst := filepath.Join(base, "tree.tar.gz")
	if err := Compress(context.Background(), []string{src}, dst, Options{}); err != nil {
		t.Fatalf("Compress 失败: %v", err)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("目标文件不存在: %v", err)
	}
	assertNoTempLeft(t, dst)

	out := filepath.Join(base, "out")
	if err := Extract(context.Background(), dst, out, nil); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	if content := readCompressFile(t, filepath.Join(out, "tree", "hello.txt")); content != "hello tar" {
		t.Fatalf("hello.txt = %q", content)
	}
	if content := readCompressFile(t, filepath.Join(out, "tree", "sub", "中文.txt")); content != "内容" {
		t.Fatalf("中文.txt = %q", content)
	}
}

func TestCompressSevenZRoundTrip(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("7zz"); err != nil {
		t.Skip("环境缺少 7zz，跳过 7z 压缩测试")
	}
	base := t.TempDir()
	src := filepath.Join(base, "seven")
	writeCompressDir(t, filepath.Join(src, "dir"))
	writeCompressFile(t, filepath.Join(src, "dir", "a.txt"), "seven-z", 0o644)
	writeCompressFile(t, filepath.Join(src, "b.txt"), "bee", 0o644)

	dst := filepath.Join(base, "seven.7z")
	var progresses [][2]int
	if err := Compress(context.Background(), []string{src}, dst, Options{
		Progress: func(done, total int) { progresses = append(progresses, [2]int{done, total}) },
	}); err != nil {
		t.Fatalf("Compress 失败: %v", err)
	}
	assertNoTempLeft(t, dst)
	if len(progresses) != 1 || progresses[0] != [2]int{0, 0} {
		t.Fatalf("外部工具进度 = %v, want 一次 [0 0]（未知）", progresses)
	}
	out := filepath.Join(base, "out")
	if err := Extract(context.Background(), dst, out, nil); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	if content := readCompressFile(t, filepath.Join(out, "seven", "dir", "a.txt")); content != "seven-z" {
		t.Fatalf("a.txt = %q", content)
	}
	if content := readCompressFile(t, filepath.Join(out, "seven", "b.txt")); content != "bee" {
		t.Fatalf("b.txt = %q", content)
	}
}

// TestCompressExternalMissingTools 外部工具缺失返回 ErrToolMissing；
// rar 额外说明「unrar 只能解压，创建 rar 需要 rar 命令」。
func TestCompressExternalMissingTools(t *testing.T) {
	orig := lookPath
	lookPath = func(name string) (string, error) {
		switch name {
		case tool7z, toolTar, toolRar:
			return "", exec.ErrNotFound
		}
		return orig(name)
	}
	t.Cleanup(func() { lookPath = orig })

	base := t.TempDir()
	src := filepath.Join(base, "f.txt")
	writeCompressFile(t, src, "x", 0o644)
	cases := []struct {
		dst  string
		tool string
		pkg  string
	}{
		{"a.7z", "7zz", "7zip"},
		{"a.tar.gz", "tar", "tar"},
		{"a.rar", "rar", "rar"},
	}
	for _, tc := range cases {
		dst := filepath.Join(base, tc.dst)
		err := Compress(context.Background(), []string{src}, dst, Options{})
		if err == nil {
			t.Fatalf("%s：缺少工具时应返回错误", tc.dst)
		}
		var missing ErrToolMissing
		if !errors.As(err, &missing) {
			t.Fatalf("%s：错误类型 = %T, want ErrToolMissing: %v", tc.dst, err, err)
		}
		if missing.Tool != tc.tool || missing.Pkg != tc.pkg {
			t.Fatalf("%s：ErrToolMissing = {%q,%q}, want {%q,%q}", tc.dst, missing.Tool, missing.Pkg, tc.tool, tc.pkg)
		}
		if tc.tool == toolRar && !strings.Contains(err.Error(), "unrar 只能解压，创建 rar 需要 rar 命令") {
			t.Fatalf("rar 缺失文案未说明 unrar 限制: %v", err)
		}
		if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
			t.Fatalf("%s：失败时不应留下目标文件", tc.dst)
		}
		assertNoTempLeft(t, dst)
	}
}

// TestCompressRarCommand 用假 rar 脚本验证命令参数与 cwd（无需真 rar）。
func TestCompressRarCommand(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "file.txt")
	writeCompressFile(t, src, "payload", 0o644)
	logPath := filepath.Join(t.TempDir(), "rar-args.log")
	script := filepath.Join(t.TempDir(), "rar")
	body := fmt.Sprintf("#!/bin/sh\npwd > '%s'\nprintf '%%s\\n' \"$@\" >> '%s'\n: > \"$4\"\n", logPath, logPath)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("写假 rar 脚本失败: %v", err)
	}
	orig := lookPath
	lookPath = func(name string) (string, error) {
		if name == toolRar {
			return script, nil
		}
		return orig(name)
	}
	t.Cleanup(func() { lookPath = orig })

	dst := filepath.Join(base, "out.rar")
	if err := Compress(context.Background(), []string{src}, dst, Options{}); err != nil {
		t.Fatalf("Compress 失败: %v", err)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("目标文件不存在: %v", err)
	}
	assertNoTempLeft(t, dst)

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("读取假 rar 参数日志失败: %v", err)
	}
	lines := splitLines(string(data))
	if len(lines) < 2 {
		t.Fatalf("假 rar 未记录参数: %v", lines)
	}
	if lines[0] != base {
		t.Fatalf("rar cwd = %q, want base %q", lines[0], base)
	}
	args := lines[1:]
	wantPrefix := []string{"a", "-y", "-r"}
	if len(args) != len(wantPrefix)+2 {
		t.Fatalf("rar 参数 = %v", args)
	}
	for i, want := range wantPrefix {
		if args[i] != want {
			t.Fatalf("rar 参数[%d] = %q, want %q（全部: %v）", i, args[i], want, args)
		}
	}
	if !strings.HasSuffix(args[3], compressTempSuffix) {
		t.Fatalf("rar 归档临时路径 = %q, 应以 %q 结尾", args[3], compressTempSuffix)
	}
	if args[4] != "file.txt" {
		t.Fatalf("rar 相对源名 = %q, want file.txt", args[4])
	}
}

// TestCompressRejectsBadTarget 目标在源目录内部 / 与源文件相同 / 是目录都要拒绝。
func TestCompressRejectsBadTarget(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	srcDir := filepath.Join(base, "dir")
	writeCompressDir(t, srcDir)
	writeCompressFile(t, filepath.Join(srcDir, "a.txt"), "x", 0o644)
	srcFile := filepath.Join(base, "single.txt")
	writeCompressFile(t, srcFile, "x", 0o644)
	// 与源文件相同的目标用受支持的扩展名构造，确保命中「不能与源相同」而不是格式错误。
	srcZip := filepath.Join(base, "single.zip")
	writeCompressFile(t, srcZip, "x", 0o644)

	cases := []struct {
		name     string
		sources  []string
		dst      string
		contains string
	}{
		{"目标在源目录内部", []string{srcDir}, filepath.Join(srcDir, "inside.zip"), "内部"},
		{"目标在源子目录内部", []string{srcDir}, filepath.Join(srcDir, "sub", "inside.zip"), "内部"},
		{"目标与源文件相同", []string{srcZip}, srcZip, "不能与源文件相同"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			err := Compress(context.Background(), tc.sources, tc.dst, Options{})
			if err == nil {
				t.Fatalf("应返回错误")
			}
			if !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("错误 = %v, 应包含 %q", err, tc.contains)
			}
		})
	}

	dstDir := filepath.Join(base, "out.zip")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Compress(context.Background(), []string{srcFile}, dstDir, Options{}); err == nil || !strings.Contains(err.Error(), "目录") {
		t.Fatalf("目标的目录错误 = %v, 应提示目录", err)
	}
}

// TestCompressInvalidInputs 空源 / 源不存在 / 互相包含 / 不支持格式 / 根目录。
func TestCompressInvalidInputs(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	srcDir := filepath.Join(base, "dir")
	writeCompressDir(t, filepath.Join(srcDir, "sub"))
	writeCompressFile(t, filepath.Join(base, "f.txt"), "x", 0o644)
	dst := filepath.Join(base, "out.zip")

	if err := Compress(context.Background(), nil, dst, Options{}); err == nil || !strings.Contains(err.Error(), "没有要压缩") {
		t.Fatalf("空源错误 = %v", err)
	}
	if err := Compress(context.Background(), []string{filepath.Join(base, "missing")}, dst, Options{}); err == nil || !strings.Contains(err.Error(), "读取源文件") {
		t.Fatalf("源不存在错误 = %v", err)
	}
	if err := Compress(context.Background(), []string{srcDir, filepath.Join(srcDir, "sub")}, dst, Options{}); err == nil || !strings.Contains(err.Error(), "互相包含") {
		t.Fatalf("重叠源错误 = %v", err)
	}
	if err := Compress(context.Background(), []string{filepath.Join(base, "f.txt")}, filepath.Join(base, "out.txt"), Options{}); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("不支持格式错误 = %v, want ErrUnsupportedFormat", err)
	}
	if err := Compress(context.Background(), []string{"/"}, filepath.Join(base, "root.zip"), Options{}); err == nil || !strings.Contains(err.Error(), "根目录") {
		t.Fatalf("根目录源错误 = %v", err)
	}
}

// TestCompressCanceled 进度回调中取消 → ctx 错误、无目标文件、无临时文件残留。
func TestCompressCanceled(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := filepath.Join(base, "many")
	for i := 0; i < 5; i++ {
		writeCompressFile(t, filepath.Join(src, fmt.Sprintf("f%d.txt", i)), "x", 0o644)
	}
	dst := filepath.Join(base, "many.zip")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := Compress(ctx, []string{src}, dst, Options{Progress: func(done, total int) {
		if done == 1 {
			cancel()
		}
	}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("错误 = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
		t.Fatalf("取消后不应留下目标文件: %v", statErr)
	}
	assertNoTempLeft(t, dst)
}

// TestCompressExternalToolFailureCleanup 外部工具失败/取消后清理临时文件。
func TestCompressExternalToolFailureCleanup(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("环境缺少 tar，跳过外部工具失败清理测试")
	}
	base := t.TempDir()
	src := filepath.Join(base, "f.txt")
	writeCompressFile(t, src, "x", 0o644)
	failing := filepath.Join(t.TempDir(), "failing-tar")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\n: > \"$2\"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := lookPath
	lookPath = func(name string) (string, error) {
		if name == toolTar {
			return failing, nil
		}
		return orig(name)
	}
	t.Cleanup(func() { lookPath = orig })

	dst := filepath.Join(base, "out.tar.gz")
	err := Compress(context.Background(), []string{src}, dst, Options{})
	if err == nil || !strings.Contains(err.Error(), "tar 压缩失败") {
		t.Fatalf("错误 = %v, 应包含 tar 压缩失败", err)
	}
	assertNoTempLeft(t, dst)
	if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
		t.Fatalf("失败后不应留下目标文件: %v", statErr)
	}
}

// TestCompressExternalCancelled 外部工具执行中 ctx 取消：及时返回且清理临时文件
// （同时验证进程组取消不会因脚本的 sleep 子进程卡住）。
func TestCompressExternalCancelled(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "f.txt")
	writeCompressFile(t, src, "x", 0o644)
	slow := filepath.Join(t.TempDir(), "slow-tar")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nsleep 30\n: > \"$2\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := lookPath
	lookPath = func(name string) (string, error) {
		if name == toolTar {
			return slow, nil
		}
		return orig(name)
	}
	t.Cleanup(func() { lookPath = orig })

	dst := filepath.Join(base, "out.tar.gz")
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := Compress(ctx, []string{src}, dst, Options{})
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("错误 = %v, want context.DeadlineExceeded", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("取消耗时 %v，可能卡在孙进程管道", elapsed)
	}
	assertNoTempLeft(t, dst)
	if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
		t.Fatalf("取消后不应留下目标文件: %v", statErr)
	}
}

// TestCompressOverwriteExisting 目标已存在（普通文件）时直接覆盖。
func TestCompressOverwriteExisting(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := filepath.Join(base, "f.txt")
	writeCompressFile(t, src, "new", 0o644)
	dst := filepath.Join(base, "out.zip")
	if err := os.WriteFile(dst, []byte("old-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Compress(context.Background(), []string{src}, dst, Options{}); err != nil {
		t.Fatalf("Compress 失败: %v", err)
	}
	out := filepath.Join(base, "out")
	if err := Extract(context.Background(), dst, out, nil); err != nil {
		t.Fatalf("覆盖后的归档无法解压: %v", err)
	}
	if content := readCompressFile(t, filepath.Join(out, "f.txt")); content != "new" {
		t.Fatalf("f.txt = %q", content)
	}
}
