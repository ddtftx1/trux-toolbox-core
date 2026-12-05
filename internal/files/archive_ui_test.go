// archive_ui_test.go 覆盖解压 UI：同名冲突扫描、覆盖确认取消不写文件、
// zip 解压流程与进度（AR-06）。
package files

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
)

// createTestZip 在 path 创建 zip；文件名以 "/" 结尾视为目录条目。
func createTestZip(t *testing.T, path string, files []struct{ name, content string }) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 zip 失败: %v", err)
	}
	writer := zip.NewWriter(file)
	for _, item := range files {
		entry, err := writer.Create(item.name)
		if err != nil {
			t.Fatalf("写入 zip 条目 %q 失败: %v", item.name, err)
		}
		if strings.HasSuffix(item.name, "/") {
			continue
		}
		if _, err := entry.Write([]byte(item.content)); err != nil {
			t.Fatalf("写入 zip 内容失败: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("关闭 zip writer 失败: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("关闭 zip 文件失败: %v", err)
	}
}

// TestExtractConflictScan 验证冲突扫描：只统计文件条目、跳过目录与越界条目。
func TestExtractConflictScan(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "demo.zip")
	createTestZip(t, zipPath, []struct{ name, content string }{
		{"a.txt", "new-a"},
		{"sub/b.txt", "new-b"},
		{"dir/", ""},
		{"../evil", "bad"},
	})
	entries, err := archive.ListEntries(context.Background(), zipPath)
	if err != nil {
		t.Fatalf("archive.ListEntries 失败: %v", err)
	}
	dst := t.TempDir()
	if err := os.WriteFile(filepath.Join(dst, "a.txt"), []byte("old-a"), 0o644); err != nil {
		t.Fatalf("预置冲突文件失败: %v", err)
	}
	conflicts, fileCount, scanErr := scanExtractConflicts(context.Background(), dst, entries)
	if scanErr != nil {
		t.Fatalf("scanExtractConflicts 失败: %v", scanErr)
	}
	if len(conflicts) != 1 || conflicts[0] != "a.txt" {
		t.Fatalf("冲突列表 = %v, want [a.txt]", conflicts)
	}
	if fileCount != 2 {
		t.Fatalf("文件条目数 = %d, want 2（目录与越界条目不计）", fileCount)
	}
	// 扫描本身不能写文件。
	if _, err := os.Lstat(filepath.Join(dst, "sub")); !os.IsNotExist(err) {
		t.Fatalf("冲突扫描不应创建文件")
	}
}

// TestExtractOverwriteCancel 验证覆盖确认选「否」时不写任何文件（AR-06）。
func TestExtractOverwriteCancel(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "demo.zip")
	createTestZip(t, zipPath, []struct{ name, content string }{
		{"a.txt", "new-a"},
		{"sub/b.txt", "new-b"},
	})
	existing := filepath.Join(root, "a.txt")
	if err := os.WriteFile(existing, []byte("old-a"), 0o644); err != nil {
		t.Fatalf("预置冲突文件失败: %v", err)
	}
	model := newTestModel(t, root)
	cmd := model.startExtract(zipPath)
	if model.screen != screenOp {
		t.Fatalf("解压应先进入进度屏，screen=%v", model.screen)
	}
	drain(t, model, cmd)
	if model.modal == nil || model.modal.kind != modalExtractOverwrite {
		t.Fatalf("发现同名冲突应弹出覆盖确认，modal=%+v", model.modal)
	}
	body := strings.Join(model.modal.body, "\n")
	if !strings.Contains(body, "1 个同名文件") || !strings.Contains(body, "a.txt") {
		t.Fatalf("覆盖确认正文 = %q", body)
	}
	// 选「否」：不写任何文件。
	drain(t, model, update(model, runeKey("n")))
	data, err := os.ReadFile(existing)
	if err != nil {
		t.Fatalf("读取原文件失败: %v", err)
	}
	if string(data) != "old-a" {
		t.Fatalf("取消后原有文件被修改: %q", string(data))
	}
	if _, err := os.Lstat(filepath.Join(root, "sub")); !os.IsNotExist(err) {
		t.Fatalf("取消后不应写入任何归档条目")
	}
	if model.screen != screenList {
		t.Fatalf("取消后应回列表，screen=%v", model.screen)
	}
	if !strings.Contains(model.notice, "已取消解压") {
		t.Fatalf("取消提示 = %q", model.notice)
	}
}

// teaKeyCtrlC 构造 Ctrl+C 按键消息。
func teaKeyCtrlC() tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyCtrlC}
}

// TestExtractDoneErrorMapping 验证解压结束提示按错误类型分流（AR-05/AR-06）。
func TestExtractDoneErrorMapping(t *testing.T) {
	tests := []struct {
		name     string
		message  opDoneMsg
		contains string
	}{
		{
			name:     "tool missing",
			message:  opDoneMsg{seq: 1, err: archive.ErrToolMissing{Tool: "7zz", Pkg: "7zip"}},
			contains: "* 缺少 7zz，请执行 pkg install 7zip",
		},
		{
			name:     "zip bomb",
			message:  opDoneMsg{seq: 1, err: archive.ErrZipBomb},
			contains: "已中止解压",
		},
		{
			name:     "other error",
			message:  opDoneMsg{seq: 1, err: errors.New("disk full")},
			contains: "操作失败：disk full",
		},
		{
			name:     "canceled",
			message:  opDoneMsg{seq: 1, canceled: true, err: context.Canceled, wroteFiles: true},
			contains: "已中断，部分文件已解压",
		},
		{
			name:     "canceled before writing",
			message:  opDoneMsg{seq: 1, canceled: true, err: context.Canceled},
			contains: "未写入任何文件",
		},
		{
			name:     "user canceled",
			message:  opDoneMsg{seq: 1, err: errUserCanceled},
			contains: "已取消解压",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			model := newTestModel(t, t.TempDir())
			model.screen = screenOp
			model.op = &opState{seq: 1, kind: opExtract}
			update(model, test.message)
			if !strings.Contains(model.notice, test.contains) {
				t.Fatalf("notice = %q, want contains %q", model.notice, test.contains)
			}
			if model.op != nil || model.screen != screenList {
				t.Fatalf("结束后应回列表并清理任务，screen=%v op=%v", model.screen, model.op)
			}
		})
	}
}

// TestArchiveModalConfirmStartsExtract 验证解压弹窗 Enter 后进入进度屏（AR-06）。
func TestArchiveModalConfirmStartsExtract(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "demo.zip")
	createTestZip(t, zipPath, []struct{ name, content string }{{"a.txt", "hello"}})
	model := newTestModel(t, root)
	model.cursor = entryIndex(model, "demo.zip")
	update(model, keyEnter)
	if model.modal == nil || model.modal.kind != modalArchive {
		t.Fatalf("应弹出解压确认")
	}
	cmd := update(model, keyEnter)
	if model.screen != screenOp || model.op == nil {
		t.Fatalf("确认解压后应进入进度屏，screen=%v", model.screen)
	}
	// Ctrl+C 中断并等待任务收尾（不校验文件是否已写出，两者都允许）。
	update(model, teaKeyCtrlC())
	drain(t, model, cmd)
	if model.op != nil {
		t.Fatalf("中断后任务应结束")
	}
}

// TestExtractZipFlow 验证 zip 解压完成、刷新列表并提示目标目录（AR-06）。
func TestExtractZipFlow(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "demo.zip")
	createTestZip(t, zipPath, []struct{ name, content string }{
		{"a.txt", "hello"},
		{"sub/b.txt", "world"},
	})
	model := newTestModel(t, root)
	cmd := model.startExtract(zipPath)
	drain(t, model, cmd)
	for path, want := range map[string]string{
		"a.txt":     "hello",
		"sub/b.txt": "world",
	} {
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatalf("解压结果 %s 缺失: %v", path, err)
		}
		if string(data) != want {
			t.Fatalf("解压结果 %s = %q, want %q", path, string(data), want)
		}
	}
	if model.screen != screenList {
		t.Fatalf("解压完成后应回列表，screen=%v", model.screen)
	}
	if !strings.Contains(model.notice, "已解压") || !strings.Contains(model.notice, root) {
		t.Fatalf("完成提示 = %q", model.notice)
	}
}
