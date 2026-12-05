// lookpath_test.go 覆盖安全 LookPath 的路径查找、执行位判断与相对 PATH 语义。
package executil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeTool 在 dir 下写一个带执行位的脚本文件。
func writeTool(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("写测试可执行文件失败: %v", err)
	}
	return path
}

// withWorkDir 切换进程工作目录并在测试结束恢复（相对 PATH 语义需要）。
func withWorkDir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Fatalf("恢复工作目录失败: %v", err)
		}
	})
}

func TestLookPathExplicitPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := writeTool(t, dir, "run.sh")
	got, err := LookPath(script)
	if err != nil || got != script {
		t.Fatalf("LookPath(%q) = %q, %v", script, got, err)
	}
	if err := os.Chmod(script, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LookPath(script); err == nil {
		t.Fatal("无执行位应返回错误")
	}
}

func TestLookPathSearchPath(t *testing.T) {
	dir := t.TempDir()
	tool := writeTool(t, dir, "tool")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	got, err := LookPath("tool")
	if err != nil || got != tool {
		t.Fatalf("LookPath(tool) = %q, %v", got, err)
	}
	if _, err := LookPath("tool-not-exist-xyz"); err == nil {
		t.Fatal("不存在的命令应返回错误")
	}
}

func TestLookPathRejectsDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := LookPath(dir); err == nil {
		t.Fatal("目录不应被当作可执行文件")
	}
	if !strings.Contains(ErrNotFound.Error(), "PATH") {
		t.Fatal("ErrNotFound 文案应提到 PATH")
	}
}

// TestLookPathEmptyPathElement 验证 PATH 中的空元素按 "." 处理（Unix shell 语义），
// 且返回绝对路径而非裸相对名。
func TestLookPathEmptyPathElement(t *testing.T) {
	dir := t.TempDir()
	writeTool(t, dir, "mytool")
	withWorkDir(t, dir)
	t.Setenv("PATH", ""+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	got, err := LookPath("mytool")
	if err != nil {
		t.Fatalf("PATH 空元素应等价于 \".\": %v", err)
	}
	if !filepath.IsAbs(got) {
		t.Fatalf("PATH 搜索结果必须是绝对路径，得到 %q", got)
	}
	if got != filepath.Join(dir, "mytool") {
		t.Fatalf("LookPath = %q, 期望 %q", got, filepath.Join(dir, "mytool"))
	}
}

// TestLookPathRelativePathElement 验证相对 PATH 元素同样返回绝对路径
// （不能把裸相对名交给 exec.Command，否则会重新触发标准库 LookPath）。
func TestLookPathRelativePathElement(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTool(t, filepath.Join(dir, "bin"), "reltool")
	withWorkDir(t, dir)
	t.Setenv("PATH", "bin")
	got, err := LookPath("reltool")
	if err != nil {
		t.Fatalf("相对 PATH 元素应能找到: %v", err)
	}
	if !filepath.IsAbs(got) {
		t.Fatalf("PATH 搜索结果必须是绝对路径，得到 %q", got)
	}
	if got != filepath.Join(dir, "bin", "reltool") {
		t.Fatalf("LookPath = %q", got)
	}
}

// TestLookPathSkipsNonExecutableAndDirectories 验证 PATH 条目里不可执行的文件与目录被跳过。
func TestLookPathSkipsNonExecutableAndDirectories(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "tool")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LookPath(bad); err == nil {
		t.Fatal("无执行位文件应报错")
	}
	if _, err := LookPath(dir); err == nil {
		t.Fatal("目录应报错")
	}
}

// TestLookPathFollowsSymlink 验证符号链接指向可执行文件时可被找到（与 os.Stat 语义一致）。
func TestLookPathFollowsSymlink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	real := writeTool(t, dir, "real")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("环境不支持符号链接: %v", err)
	}
	got, err := LookPath(link)
	if err != nil || got != link {
		t.Fatalf("LookPath(symlink) = %q, %v", got, err)
	}
}

// TestLookPathDanglingSymlink 断开的符号链接应报错。
func TestLookPathDanglingSymlink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	link := filepath.Join(dir, "dangling")
	if err := os.Symlink(filepath.Join(dir, "missing"), link); err != nil {
		t.Skipf("环境不支持符号链接: %v", err)
	}
	if _, err := LookPath(link); err == nil {
		t.Fatal("断链应报错")
	}
}

// TestLookPathRelativeExplicitPath 显式相对路径（含分隔符）原样返回，与 stdlib 一致。
func TestLookPathRelativeExplicitPath(t *testing.T) {
	dir := t.TempDir()
	writeTool(t, dir, "tool")
	withWorkDir(t, dir)
	got, err := LookPath("./tool")
	if err != nil || got != "./tool" {
		t.Fatalf("LookPath(./tool) = %q, %v", got, err)
	}
}

// TestLookPathMatchesStdlibExecutability 与标准库对普通文件的判定保持一致（存在/不存在）。
func TestLookPathMatchesStdlibExecutability(t *testing.T) {
	dir := t.TempDir()
	tool := writeTool(t, dir, "tool")
	t.Setenv("PATH", dir)
	if _, err := LookPath("tool"); err != nil {
		t.Fatalf("自定义 LookPath 找不到: %v", err)
	}
	if _, err := exec.LookPath("tool"); err != nil {
		t.Fatalf("stdlib LookPath 找不到: %v", err)
	}
	if tool != filepath.Join(dir, "tool") {
		t.Fatalf("测试路径异常: %q", tool)
	}
}
