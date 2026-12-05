// osfs_test.go 覆盖 OSFS 与 os.* 的等价行为：列举/状态/读写/建目录/删除。
package vfs

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile 写测试文件。
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
}

func TestOSFSSchemeAndCapabilities(t *testing.T) {
	t.Parallel()
	fs := NewOSFS()
	if fs.Scheme() != SchemeOS {
		t.Fatalf("Scheme = %v", fs.Scheme())
	}
	caps := fs.Capabilities()
	if !caps.Preview || !caps.Rename || !caps.Chmod || !caps.Symlink {
		t.Fatalf("OSFS Capabilities 应全 true，得到 %+v", caps)
	}
}

func TestOSFSListAndStat(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "hello")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkSupported := true
	if err := os.Symlink("a.txt", filepath.Join(dir, "link")); err != nil {
		symlinkSupported = false
	}
	fs := NewOSFS()
	entries, err := fs.List(context.Background(), dir)
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	byName := map[string]Entry{}
	for _, entry := range entries {
		byName[entry.Name] = entry
	}
	file, ok := byName["a.txt"]
	if !ok || file.Dir || file.Size != 5 {
		t.Fatalf("a.txt 条目 = %+v", file)
	}
	sub, ok := byName["sub"]
	if !ok || !sub.Dir {
		t.Fatalf("sub 条目 = %+v", sub)
	}
	if symlinkSupported {
		link, ok := byName["link"]
		if !ok {
			t.Fatalf("link 条目缺失: %+v", entries)
		}
		if link.Mode&os.ModeSymlink == 0 || link.Link != "a.txt" || link.Dir {
			t.Fatalf("link 条目 = %+v", link)
		}
	}

	stat, err := fs.Stat(context.Background(), filepath.Join(dir, "a.txt"))
	if err != nil || stat.Name != "a.txt" || stat.Size != 5 || stat.Dir {
		t.Fatalf("Stat(a.txt) = %+v, err=%v", stat, err)
	}
	statDir, err := fs.Stat(context.Background(), filepath.Join(dir, "sub"))
	if err != nil || !statDir.Dir {
		t.Fatalf("Stat(sub) = %+v, err=%v", statDir, err)
	}
	if _, err := fs.Stat(context.Background(), filepath.Join(dir, "missing")); err == nil {
		t.Fatal("Stat 不存在的路径应报错")
	}
}

func TestOSFSReadWriteCreateMkdirRemove(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fs := NewOSFS()
	ctx := context.Background()

	path := filepath.Join(dir, "write.txt")
	if err := fs.WriteFile(ctx, path, []byte("data")); err != nil {
		t.Fatalf("WriteFile 失败: %v", err)
	}
	if data, err := fs.ReadFile(ctx, path); err != nil || string(data) != "data" {
		t.Fatalf("ReadFile = %q, %v", data, err)
	}

	createPath := filepath.Join(dir, "create.txt")
	writer, err := fs.Create(ctx, createPath)
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if _, err := writer.Write([]byte("created")); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}
	if data, err := fs.ReadFile(ctx, createPath); err != nil || string(data) != "created" {
		t.Fatalf("Create 内容 = %q, %v", data, err)
	}

	// OpenRead 流式读取。
	reader, err := fs.OpenRead(ctx, path)
	if err != nil {
		t.Fatalf("OpenRead 失败: %v", err)
	}
	data, err := io.ReadAll(reader)
	if closeErr := reader.Close(); closeErr != nil {
		t.Fatalf("Close 失败: %v", closeErr)
	}
	if err != nil || string(data) != "data" {
		t.Fatalf("OpenRead = %q, %v", data, err)
	}

	nested := filepath.Join(dir, "a", "b", "c")
	if err := fs.Mkdir(ctx, nested); err != nil {
		t.Fatalf("Mkdir 失败: %v", err)
	}
	if info, err := os.Stat(nested); err != nil || !info.IsDir() {
		t.Fatalf("Mkdir 未创建目录: %v", err)
	}

	if err := fs.Remove(ctx, path, false); err != nil {
		t.Fatalf("Remove 文件失败: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Remove 后文件仍存在: %v", err)
	}
	if err := fs.Remove(ctx, filepath.Join(dir, "a"), true); err != nil {
		t.Fatalf("Remove 递归失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); !os.IsNotExist(err) {
		t.Fatalf("递归 Remove 后目录仍存在: %v", err)
	}
	if err := fs.Remove(ctx, filepath.Join(dir, "missing"), false); err == nil {
		t.Fatal("Remove 不存在的路径应报错")
	}
	if err := fs.WriteFile(ctx, filepath.Join(dir, "x.txt"), []byte(strings.Repeat("x", 10))); err != nil {
		t.Fatalf("WriteFile 失败: %v", err)
	}
}
