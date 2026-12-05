//go:build unix

// zip_mode_unix_test.go 覆盖 BUG-017：zip 解压出的文件权限不得被进程 umask 削减。
package archive

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestExtractZipRespectsModeUnderUmask 在 umask 077 下解压：
// 归档未给权限位（mode=0）的文件必须落为 0644（默认值），目录 0755，
// 显式 0755 的可执行文件也必须保留执行位（不能被 umask 削成 0700）。
//
// 不用 t.Parallel：syscall.Umask 是进程级状态。
func TestExtractZipRespectsModeUnderUmask(t *testing.T) {
	oldUmask := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(oldUmask) })

	dir := t.TempDir()
	src := filepath.Join(dir, "umask.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		// mode=0：期望默认 0644。
		addZipFile(t, zw, "default.txt", "hello", 0)
		// 显式执行位：期望 0755，不因 umask 077 变成 0700。
		addZipFile(t, zw, "run.sh", "#!/bin/sh\n", 0o755)
		addZipDir(t, zw, "sub/")
	})

	dst := filepath.Join(dir, "out")
	if err := ExtractZip(context.Background(), src, dst, nil); err != nil {
		t.Fatalf("ExtractZip 失败: %v", err)
	}

	cases := []struct {
		rel  string
		want os.FileMode
	}{
		{"default.txt", 0o644},
		{"run.sh", 0o755},
		{"sub", 0o755},
	}
	for _, tc := range cases {
		info, err := os.Stat(filepath.Join(dst, tc.rel))
		if err != nil {
			t.Fatalf("stat %s 失败: %v", tc.rel, err)
		}
		if got := info.Mode().Perm(); got != tc.want {
			t.Fatalf("%s 权限 = %o, want %o（umask 077 不得削减归档权限）", tc.rel, got, tc.want)
		}
	}
}
