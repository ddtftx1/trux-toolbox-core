// scan_test.go 覆盖目录扫描、计数与取消（FD-02）。
package files

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestScanContextCancel 验证取消后 100ms 内返回 context.Canceled（U-05）。
func TestScanContextCancel(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 200; i++ {
		path := filepath.Join(dir, fmt.Sprintf("file-%03d.txt", i))
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("创建测试文件失败: %v", err)
		}
	}
	t.Run("cancel before scan", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		start := time.Now()
		_, err := ScanDir(ctx, dir, nil)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
			t.Fatalf("取消后耗时 %v, want <= 100ms", elapsed)
		}
	})
	t.Run("cancel during first progress", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		start := time.Now()
		_, err := ScanDir(ctx, dir, func(ScanProgress) { cancel() })
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
			t.Fatalf("取消后耗时 %v, want <= 100ms", elapsed)
		}
	})
}

// TestScanDirCounts 验证条目数与累计字节数（不含根目录本身）。
func TestScanDirCounts(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatalf("创建子目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("12345"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "b.txt"), []byte("123"), 0o644); err != nil {
		t.Fatalf("写入子文件失败: %v", err)
	}
	progress, err := ScanDir(context.Background(), root, nil)
	if err != nil {
		t.Fatalf("ScanDir 失败: %v", err)
	}
	if progress.Count != 3 {
		t.Fatalf("条目数 = %d, want 3", progress.Count)
	}
	if progress.Bytes != 8 {
		t.Fatalf("累计字节 = %d, want 8", progress.Bytes)
	}
}

// TestCountEntries 验证删除确认所需的条目计数（FM-09）。
func TestCountEntries(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "dir", "nested"), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(root, "dir", name), []byte("x"), 0o644); err != nil {
			t.Fatalf("写入文件失败: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "dir", "nested", "c"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入嵌套文件失败: %v", err)
	}
	count, err := CountEntries(context.Background(), filepath.Join(root, "dir"))
	if err != nil {
		t.Fatalf("CountEntries 失败: %v", err)
	}
	// dir 下有 a、b、nested、nested/c 共 4 项（不含 dir 自身）。
	if count != 4 {
		t.Fatalf("条目数 = %d, want 4", count)
	}
	fileCount, err := CountEntries(context.Background(), filepath.Join(root, "dir", "a"))
	if err != nil {
		t.Fatalf("CountEntries(file) 失败: %v", err)
	}
	if fileCount != 1 {
		t.Fatalf("文件条目数 = %d, want 1", fileCount)
	}
}

// TestScanDirPermissionSkipped 验证权限错误被跳过而不是中断扫描（FD-02）。
func TestScanDirPermissionSkipped(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 下无法构造权限不足场景")
	}
	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(locked, "secret"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatalf("修改权限失败: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	progress, err := ScanDir(context.Background(), root, nil)
	if err != nil {
		t.Fatalf("扫描不应因权限失败而中断: %v", err)
	}
	if progress.Skipped == 0 {
		t.Fatalf("应记录被跳过的条目，实际 Skipped=0")
	}
}
