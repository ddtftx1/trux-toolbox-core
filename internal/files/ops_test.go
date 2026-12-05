// ops_test.go 覆盖复制目录、删除计数、重命名冲突与粘贴（FM-09）。
package files

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// writeTree 在 root 下创建一组测试文件。
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("创建目录失败: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("写入文件 %s 失败: %v", rel, err)
		}
	}
}

// TestCopyDirectory 验证目录递归复制（FM-09）。
func TestCopyDirectory(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	writeTree(t, src, map[string]string{
		"a.txt":          "alpha",
		"sub/b.txt":      "beta",
		"sub/deep/c.txt": "gamma",
	})
	dst := filepath.Join(root, "dst")
	if err := CopyPath(context.Background(), src, dst); err != nil {
		t.Fatalf("CopyPath 失败: %v", err)
	}
	for rel, want := range map[string]string{
		"a.txt":          "alpha",
		"sub/b.txt":      "beta",
		"sub/deep/c.txt": "gamma",
	} {
		data, err := os.ReadFile(filepath.Join(dst, rel))
		if err != nil {
			t.Fatalf("读取复制结果 %s 失败: %v", rel, err)
		}
		if string(data) != want {
			t.Fatalf("复制结果 %s = %q, want %q", rel, string(data), want)
		}
	}
}

// TestCopyPathCancelled 验证复制中断后清理半成品（U-05）。
func TestCopyPathCancelled(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	writeTree(t, src, map[string]string{"a.txt": "alpha"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dst := filepath.Join(root, "dst")
	err := CopyPath(ctx, src, dst)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if _, statErr := os.Lstat(dst); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("中断后不应留下半成品目录")
	}
}

// TestDeleteCountAndRemove 验证删除计数与递归删除（FM-09）。
func TestDeleteCountAndRemove(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "victim")
	writeTree(t, target, map[string]string{
		"a.txt":     "a",
		"sub/b.txt": "b",
		"sub/c.txt": "c",
	})
	count, err := CountEntries(context.Background(), target)
	if err != nil {
		t.Fatalf("CountEntries 失败: %v", err)
	}
	if count != 4 {
		t.Fatalf("条目数 = %d, want 4（3 个文件 + 1 个子目录）", count)
	}
	if err := RemovePath(context.Background(), target); err != nil {
		t.Fatalf("RemovePath 失败: %v", err)
	}
	if _, statErr := os.Lstat(target); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("删除后目录仍存在")
	}
}

// TestRenameConflict 验证同名冲突不覆盖（FD-05）。
func TestRenameConflict(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "a.txt")
	existing := filepath.Join(root, "b.txt")
	if err := os.WriteFile(source, []byte("source"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	if err := os.WriteFile(existing, []byte("existing"), 0o644); err != nil {
		t.Fatalf("写入目标文件失败: %v", err)
	}
	if _, err := RenameEntry(source, "b.txt"); !errors.Is(err, errNameConflict) {
		t.Fatalf("重命名冲突 err = %v, want errNameConflict", err)
	}
	data, err := os.ReadFile(existing)
	if err != nil {
		t.Fatalf("读取目标文件失败: %v", err)
	}
	if string(data) != "existing" {
		t.Fatalf("冲突时目标文件被覆盖: %q", string(data))
	}
	newPath, err := RenameEntry(source, "c.txt")
	if err != nil {
		t.Fatalf("正常重命名失败: %v", err)
	}
	if filepath.Base(newPath) != "c.txt" {
		t.Fatalf("新路径 = %q, want c.txt", newPath)
	}
}

// TestPasteCopyAndSkip 验证粘贴同名冲突的跳过策略（FM-09）。
func TestPasteCopyAndSkip(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("创建源目录失败: %v", err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatalf("创建目标目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("new"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dstDir, "a.txt"), []byte("old"), 0o644); err != nil {
		t.Fatalf("写入目标文件失败: %v", err)
	}
	asked := 0
	result, err := Paste(context.Background(), []string{filepath.Join(srcDir, "a.txt")}, dstDir, false, nil,
		func(name string) (ConflictChoice, bool, error) {
			asked++
			return ConflictSkip, false, nil
		})
	if err != nil {
		t.Fatalf("Paste 失败: %v", err)
	}
	if asked != 1 {
		t.Fatalf("冲突询问次数 = %d, want 1", asked)
	}
	if result.Skipped != 1 || result.Copied != 0 {
		t.Fatalf("结果 = %+v, want 全部跳过", result)
	}
	data, err := os.ReadFile(filepath.Join(dstDir, "a.txt"))
	if err != nil {
		t.Fatalf("读取目标文件失败: %v", err)
	}
	if string(data) != "old" {
		t.Fatalf("跳过时不应覆盖目标: %q", string(data))
	}
}

// TestPasteOverwriteAll 验证「全部应用」覆盖策略。
func TestPasteOverwriteAll(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	writeTree(t, srcDir, map[string]string{"a.txt": "new-a", "b.txt": "new-b"})
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatalf("创建目标目录失败: %v", err)
	}
	writeTree(t, dstDir, map[string]string{"a.txt": "old-a", "b.txt": "old-b"})
	asked := 0
	result, err := Paste(context.Background(),
		[]string{filepath.Join(srcDir, "a.txt"), filepath.Join(srcDir, "b.txt")}, dstDir, false, nil,
		func(name string) (ConflictChoice, bool, error) {
			asked++
			return ConflictOverwrite, true, nil
		})
	if err != nil {
		t.Fatalf("Paste 失败: %v", err)
	}
	if asked != 1 {
		t.Fatalf("全部应用后应只询问一次，实际 %d 次", asked)
	}
	if result.Copied != 2 {
		t.Fatalf("Copied = %d, want 2", result.Copied)
	}
	data, err := os.ReadFile(filepath.Join(dstDir, "b.txt"))
	if err != nil {
		t.Fatalf("读取目标文件失败: %v", err)
	}
	if string(data) != "new-b" {
		t.Fatalf("覆盖后内容 = %q, want new-b", string(data))
	}
}

// TestPasteIntoSelfRejected 验证禁止把目录粘贴进自己的子目录（防止递归复制）。
func TestPasteIntoSelfRejected(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	sub := filepath.Join(src, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	if _, err := Paste(context.Background(), []string{src}, sub, false, nil, nil); !errors.Is(err, errPasteIntoSelf) {
		t.Fatalf("粘贴到自身子目录 err = %v, want errPasteIntoSelf", err)
	}
	if _, err := os.Lstat(filepath.Join(sub, "src")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("被拒绝的粘贴不应产生任何副本")
	}
}

// TestCreateEntry 验证新建文件/目录与非法名。
func TestCreateEntry(t *testing.T) {
	root := t.TempDir()
	if err := CreateEntry(root, "new.txt", false); err != nil {
		t.Fatalf("新建文件失败: %v", err)
	}
	if err := CreateEntry(root, "newdir", true); err != nil {
		t.Fatalf("新建目录失败: %v", err)
	}
	if err := CreateEntry(root, "new.txt", false); !errors.Is(err, errNameConflict) {
		t.Fatalf("重复新建 err = %v, want errNameConflict", err)
	}
	if err := CreateEntry(root, "bad/name", false); err == nil {
		t.Fatalf("含 / 的名称应被拒绝")
	}
}
