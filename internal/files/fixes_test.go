// fixes_test.go 覆盖审查修复项的回归测试：覆盖粘贴取消、剪切 EXDEV 源删除
// 失败、只读目录复制、重命名双检、测量进度、部分失败提示、控制字符净化、
// 详情 nil 守卫、删除计数、EOF 小高度、根目录时间、panic 隔离与详情按钮。
package files

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// TestPasteOverwriteCancelRestoresTarget 验证覆盖粘贴中途取消后旧目标仍在、
// 且不残留临时文件（P1）。
func TestPasteOverwriteCancelRestoresTarget(t *testing.T) {
	root := t.TempDir()
	destDir := filepath.Join(root, "dest")
	srcDir := filepath.Join(root, "src")
	for _, dir := range []string{destDir, srcDir} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatalf("创建目录失败: %v", err)
		}
	}
	payload := bytes.Repeat([]byte("x"), 256*1024)
	srcFile := filepath.Join(srcDir, "a.txt")
	if err := os.WriteFile(srcFile, payload, 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	target := filepath.Join(destDir, "a.txt")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatalf("写入旧目标失败: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := Paste(ctx, []string{srcFile}, destDir, false, func(progress PasteProgress) {
		// 统计阶段不取消；开始写第一块数据后取消，模拟用户按 Ctrl+C。
		if !progress.Measuring && progress.DoneBytes > 0 {
			cancel()
		}
	}, func(string) (ConflictChoice, bool, error) {
		return ConflictOverwrite, false, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	data, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatalf("取消后旧目标应仍存在: %v", readErr)
	}
	if string(data) != "old" {
		t.Fatalf("取消后旧目标内容 = %q, want old", string(data))
	}
	entries, readDirErr := os.ReadDir(destDir)
	if readDirErr != nil {
		t.Fatalf("读取目标目录失败: %v", readDirErr)
	}
	if len(entries) != 1 || entries[0].Name() != "a.txt" {
		names := make([]string, len(entries))
		for i, entry := range entries {
			names[i] = entry.Name()
		}
		t.Fatalf("取消后不应残留临时文件/备份，实际 %v", names)
	}
}

// TestPasteCutEXDVSourceRemoveFailureKeepsCopy 验证剪切跨设备降级后源删除
// 失败时保留完整目标副本并返回 errSourceRemoveFailed（P1）。
func TestPasteCutEXDVSourceRemoveFailureKeepsCopy(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	destDir := filepath.Join(root, "dest")
	for _, dir := range []string{srcDir, destDir} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatalf("创建目录失败: %v", err)
		}
	}
	srcFile := filepath.Join(srcDir, "a.txt")
	if err := os.WriteFile(srcFile, []byte("payload"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}

	oldRename, oldRemoveAll := renamePath, removeAllPath
	defer func() {
		renamePath, removeAllPath = oldRename, oldRemoveAll
	}()
	// 注入 EXDEV：模拟剪切跨挂载点，强制走复制+删除源降级。
	renamePath = func(oldPath, newPath string) error {
		if filepath.Base(oldPath) == "a.txt" && filepath.Base(newPath) == "a.txt" {
			return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: syscall.EXDEV}
		}
		return oldRename(oldPath, newPath)
	}
	// 注入源删除失败：拷贝已完成，但源删不掉。
	removeAllPath = func(string) error { return errors.New("permission denied") }

	result, err := Paste(context.Background(), []string{srcFile}, destDir, true, nil, nil)
	if !errors.Is(err, errSourceRemoveFailed) {
		t.Fatalf("err = %v, want errSourceRemoveFailed", err)
	}
	if result.Copied != 1 {
		t.Fatalf("Copied = %d, want 1", result.Copied)
	}
	data, readErr := os.ReadFile(filepath.Join(destDir, "a.txt"))
	if readErr != nil {
		t.Fatalf("源删除失败时目标副本必须保留: %v", readErr)
	}
	if string(data) != "payload" {
		t.Fatalf("目标副本内容 = %q, want payload", string(data))
	}
	if _, statErr := os.Lstat(srcFile); statErr != nil {
		t.Fatalf("源文件应仍在（模拟删除失败）: %v", statErr)
	}
}

// TestPasteOverwriteCommitFailureRestoresTarget 验证目录覆盖在「提交」步骤
// 失败时会恢复旧目标、清理临时文件（P1）。
func TestPasteOverwriteCommitFailureRestoresTarget(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	destDir := filepath.Join(root, "dest")
	for _, dir := range []string{srcDir, destDir} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatalf("创建目录失败: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("new"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	target := filepath.Join(destDir, "src")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatalf("创建旧目标失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatalf("写入旧目标内容失败: %v", err)
	}

	oldRename := renamePath
	defer func() { renamePath = oldRename }()
	renamePath = func(oldPath, newPath string) error {
		// 只让「临时副本 -> 目标」的提交失败，备份/恢复仍走真实 rename。
		if strings.Contains(filepath.Base(oldPath), tempCopyPrefix) && filepath.Base(newPath) == "src" {
			return errors.New("commit boom")
		}
		return oldRename(oldPath, newPath)
	}

	_, err := Paste(context.Background(), []string{srcDir}, destDir, false, nil,
		func(string) (ConflictChoice, bool, error) {
			return ConflictOverwrite, false, nil
		})
	if err == nil {
		t.Fatalf("提交失败应返回错误")
	}
	data, readErr := os.ReadFile(filepath.Join(target, "keep.txt"))
	if readErr != nil {
		t.Fatalf("提交失败后旧目标应恢复: %v", readErr)
	}
	if string(data) != "keep" {
		t.Fatalf("旧目标内容 = %q, want keep", string(data))
	}
	entries, readDirErr := os.ReadDir(destDir)
	if readDirErr != nil {
		t.Fatalf("读取目标目录失败: %v", readDirErr)
	}
	if len(entries) != 1 || entries[0].Name() != "src" {
		names := make([]string, len(entries))
		for i, entry := range entries {
			names[i] = entry.Name()
		}
		t.Fatalf("提交失败后不应残留临时/备份文件，实际 %v", names)
	}
}

// TestPasteMeasureProgressReported 验证统计源大小阶段也会上报进度（P2/U-05）。
func TestPasteMeasureProgressReported(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "srcdir")
	destDir := filepath.Join(root, "dest")
	if err := os.Mkdir(srcDir, 0o755); err != nil {
		t.Fatalf("创建源目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("123456"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	if err := os.Mkdir(destDir, 0o755); err != nil {
		t.Fatalf("创建目标目录失败: %v", err)
	}
	sawMeasuring, sawItems := false, false
	_, err := Paste(context.Background(), []string{srcDir}, destDir, false, func(progress PasteProgress) {
		if !progress.Measuring {
			return
		}
		sawMeasuring = true
		if progress.DoneItems > 0 && progress.DoneBytes > 0 {
			sawItems = true
		}
	}, nil)
	if err != nil {
		t.Fatalf("Paste 失败: %v", err)
	}
	if !sawMeasuring {
		t.Fatalf("统计阶段应上报 Measuring 进度")
	}
	if !sawItems {
		t.Fatalf("统计阶段应上报已统计条目/字节")
	}
}

// TestOpRowsMeasuringStage 验证进度屏在统计阶段显示明确文案而不是 0/0（P2/U-05）。
func TestOpRowsMeasuringStage(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	model.width, model.height = 80, 10
	model.screen = screenOp
	model.op = &opState{title: opPasteTitle, measuring: true, doneItems: 3, doneBytes: 100}
	joined := rowsJoined(model.opRows(80, 10))
	if !strings.Contains(joined, "正在统计源大小") {
		t.Fatalf("统计阶段应显示明确文案，实际 %q", joined)
	}
}

// TestCopyReadOnlyDir 验证复制权限为 0555 的目录（P2）。
func TestCopyReadOnlyDir(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "ro")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatalf("创建源目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	if err := os.Chmod(src, 0o555); err != nil {
		t.Fatalf("设置只读权限失败: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(src, 0o755) })
	dst := filepath.Join(root, "dst")
	t.Cleanup(func() { _ = os.Chmod(dst, 0o755) })

	if err := CopyPath(context.Background(), src, dst); err != nil {
		t.Fatalf("复制只读目录失败: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "a.txt"))
	if err != nil {
		t.Fatalf("读取复制结果失败: %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("复制内容 = %q, want hello", string(data))
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat 目标目录失败: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o555 {
		t.Fatalf("目标目录权限 = %o, want 0555", perm)
	}
}

// TestCopyPathExistingDestPreserved 验证 CopyPath 失败时不会删除已存在的 dst（P3）。
func TestCopyPathExistingDestPreserved(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatalf("创建源目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("new"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	dst := filepath.Join(root, "dst")
	if err := os.Mkdir(dst, 0o755); err != nil {
		t.Fatalf("创建目标目录失败: %v", err)
	}
	keep := filepath.Join(dst, "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatalf("写入保护文件失败: %v", err)
	}
	if err := CopyPath(context.Background(), src, dst); err == nil {
		t.Fatalf("目标已存在时应返回错误")
	}
	data, err := os.ReadFile(keep)
	if err != nil {
		t.Fatalf("目标目录原有文件被删除: %v", err)
	}
	if string(data) != "keep" {
		t.Fatalf("目标目录原有内容被改动: %q", string(data))
	}
}

// TestRenameRecheckConflict 验证 rename 提交前的二次 Lstat 能拦住竞态窗口内
// 新建的同名目标（P2）。
func TestRenameRecheckConflict(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "a.txt")
	if err := os.WriteFile(source, []byte("source"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	target := filepath.Join(root, "c.txt")

	oldLstat := lstatPath
	defer func() { lstatPath = oldLstat }()
	calls := 0
	lstatPath = func(path string) (os.FileInfo, error) {
		calls++
		if calls == 1 {
			// 模拟第一次检查之后、rename 之前，目标被外部创建。
			if err := os.WriteFile(target, []byte("raced"), 0o644); err != nil {
				return nil, err
			}
			return nil, fs.ErrNotExist
		}
		return oldLstat(path)
	}

	_, err := RenameEntry(source, "c.txt")
	if !errors.Is(err, errNameConflict) {
		t.Fatalf("err = %v, want errNameConflict", err)
	}
	if calls < 2 {
		t.Fatalf("rename 前应再做一次 Lstat，实际调用 %d 次", calls)
	}
	if _, statErr := os.Lstat(source); statErr != nil {
		t.Fatalf("冲突时源文件不应被移动: %v", statErr)
	}
	data, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatalf("竞态创建的目标文件不应被覆盖: %v", readErr)
	}
	if string(data) != "raced" {
		t.Fatalf("目标内容 = %q, want raced", string(data))
	}
}

// TestScanDirRootError 验证根目录不可读/不存在时 ScanDir 返回错误（P3）。
func TestScanDirRootError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := ScanDir(context.Background(), missing, nil); err == nil {
		t.Fatalf("根目录不存在时 ScanDir 应返回错误")
	}
}

// TestDeleteProgressMatchesEntries 验证删除进度计数与 CountEntries 口径一致（P3）。
func TestDeleteProgressMatchesEntries(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "victim")
	writeTree(t, target, map[string]string{
		"a.txt":     "a",
		"b.txt":     "b",
		"sub/c.txt": "c",
	})
	want, err := CountEntries(context.Background(), target)
	if err != nil {
		t.Fatalf("CountEntries 失败: %v", err)
	}
	var maxDone int64
	if err := RemovePathWithProgress(context.Background(), target, func(done int64, _ string) {
		if done > maxDone {
			maxDone = done
		}
	}); err != nil {
		t.Fatalf("RemovePathWithProgress 失败: %v", err)
	}
	if maxDone != want {
		t.Fatalf("删除进度终值 = %d, want %d（与 CountEntries 一致）", maxDone, want)
	}
	if _, statErr := os.Lstat(target); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("删除后目标仍存在")
	}
}

// TestEOFAtSmallHeights 验证极小内容高度下 EOF 行仍优先显示（P3/U-07）。
func TestEOFAtSmallHeights(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, root)
	for _, height := range []int{2, 3, 4} {
		rows := model.listRows(40, height)
		if !strings.Contains(rowsJoined(rows), eofText) {
			t.Fatalf("height=%d 时应有 EOF 行: %q", height, rowsJoined(rows))
		}
	}
	// 有提示行时也不能挤掉 EOF。
	model.setNotice("提示")
	rows := model.listRows(40, 2)
	if !strings.Contains(rowsJoined(rows), eofText) {
		t.Fatalf("height=2 且有提示时仍应显示 EOF: %q", rowsJoined(rows))
	}
}

// TestRootParentTimeDash 验证根目录 ../ 不再显示 0001 年假日期（P3）。
func TestRootParentTimeDash(t *testing.T) {
	model := New(Options{StartDir: "/", LookPath: func(string) (string, error) {
		return "", os.ErrNotExist
	}})
	rows := model.listRows(80, 10)
	if strings.Contains(rows[0].text, "0001") {
		t.Fatalf("根目录 ../ 的时间列不应是零值日期: %q", rows[0].text)
	}
}

// TestControlCharactersSanitized 验证文件名中的 ESC/换行/制表符不会进入渲染
// 文本，也不会破坏 View 的行数与列宽（P2）。
func TestControlCharactersSanitized(t *testing.T) {
	root := t.TempDir()
	names := []string{"a\x1b[31mred.txt", "b\nc\td.txt"}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("创建控制字符文件名失败: %v", err)
		}
	}
	model := newTestModel(t, root)
	model.width, model.height = 80, 12
	rows := model.listRows(80, 12)
	if len(rows) != 12 {
		t.Fatalf("行数 = %d, want 12", len(rows))
	}
	for index, row := range rows {
		if strings.ContainsAny(row.text, "\x1b\n\r\t") {
			t.Fatalf("第 %d 行仍含控制字符: %q", index, row.text)
		}
		if got := ui.Width(row.text); got > 80 {
			t.Fatalf("第 %d 行宽 %d 超限: %q", index, got, row.text)
		}
	}
	lines := strings.Split(model.View(), "\n")
	if len(lines) != 12 {
		t.Fatalf("View 行数 = %d, want 12（控制字符不得撑出行数）", len(lines))
	}
}

// TestDetailNilView 验证 screenDetail 与 detail 状态不一致时渲染不再 panic（P3）。
func TestDetailNilView(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	model.screen = screenDetail
	model.detail = nil
	model.width, model.height = 80, 10
	lines := strings.Split(model.View(), "\n")
	if len(lines) != 10 {
		t.Fatalf("View 行数 = %d, want 10", len(lines))
	}
}

// TestPastePartialFailureNotice 验证粘贴/删除中途失败会报告已完成项数（P2）。
func TestPastePartialFailureNotice(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	model.screen = screenList
	model.op = &opState{seq: 1, kind: opPaste, returnScreen: screenList}
	update(model, opDoneMsg{seq: 1, err: errors.New("boom"), copied: 2, skipped: 1})
	if !strings.Contains(model.notice, "已完成 2 项") {
		t.Fatalf("粘贴失败提示应含已完成项数，实际 %q", model.notice)
	}

	model.op = &opState{seq: 2, kind: opDelete, returnScreen: screenList}
	update(model, opDoneMsg{seq: 2, err: errors.New("boom"), count: 3})
	if !strings.Contains(model.notice, "已删除 3 项") {
		t.Fatalf("删除失败提示应含已删除项数，实际 %q", model.notice)
	}
}

// TestBeginOpCancelsExisting 验证启动新长任务前会取消旧的（防御性）。
func TestBeginOpCancelsExisting(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	canceled := false
	model.op = &opState{cancel: func() { canceled = true }}
	cmd := model.beginOp(opPaste, opPasteTitle, screenList, func(context.Context, func(tea.Msg) error) opDoneMsg {
		return opDoneMsg{}
	})
	if !canceled {
		t.Fatalf("已有 op 时应先调用其 cancel")
	}
	if cmd != nil {
		// 消费结束消息，避免遗留待读 channel。
		_ = cmd()
	}
}

// TestBeginOpRecoversPanic 验证后台 body panic 被兜住并转成 opDoneMsg（P3）。
func TestBeginOpRecoversPanic(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	cmd := model.beginOp(opPaste, opPasteTitle, screenList, func(context.Context, func(tea.Msg) error) opDoneMsg {
		panic("boom")
	})
	if cmd == nil {
		t.Fatalf("beginOp 应返回等待命令")
	}
	msg := cmd()
	done, ok := msg.(opDoneMsg)
	if !ok {
		t.Fatalf("msg 类型 = %T, want opDoneMsg", msg)
	}
	if done.err == nil {
		t.Fatalf("panic 应转成错误")
	}
	update(model, msg)
	if model.screen != screenList {
		t.Fatalf("panic 兜住后应回到触发前屏幕，screen=%v", model.screen)
	}
}

// TestMenuDetailOpensDetailAndRestoresCursor 验证 v0.2 操作菜单「详情」打开详情页，
// 关闭后光标回到原位置（K-R2 不依赖字母键即可达）。
func TestMenuDetailOpensDetailAndRestoresCursor(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("写入文件失败: %v", err)
		}
	}
	model := newTestModel(t, root)
	model.cursor = 2
	original := model.cursor
	update(model, chooseMenuAction(t, model, actionDetail))
	if model.screen != screenDetail || model.detail == nil {
		t.Fatalf("菜单「详情」应打开详情页，screen=%v", model.screen)
	}
	update(model, keyEsc)
	if model.screen != screenList {
		t.Fatalf("Esc 应关闭详情页")
	}
	if model.cursor != original {
		t.Fatalf("关闭详情后光标应回到原位 %d，实际 %d", original, model.cursor)
	}
}

// TestCreatedTimeLabelApproximate 验证创建时间字段标注为近似值（A-11）。
func TestCreatedTimeLabelApproximate(t *testing.T) {
	if !strings.Contains(fieldCreated, "近似") {
		t.Fatalf("创建时间字段应标注近似值: %q", fieldCreated)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, root)
	model.cursor = 1
	model.openDetail()
	if !strings.Contains(rowsJoined(model.detailRows(80, 12)), fieldCreated) {
		t.Fatalf("详情页应显示 %q", fieldCreated)
	}
}

// TestSanitizeInputPaste 验证粘贴进输入框的内容不会携带 ESC/换行。
func TestSanitizeInputPaste(t *testing.T) {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a\x1b[31mb\nc\td"), Paste: true}
	got := sanitizeInputKey(msg)
	if strings.ContainsAny(string(got.Runes), "\x1b\n\r") {
		t.Fatalf("粘贴内容仍含控制字符: %q", string(got.Runes))
	}
	if !strings.Contains(string(got.Runes), "a") || !strings.Contains(string(got.Runes), "b") {
		t.Fatalf("可打印字符应保留: %q", string(got.Runes))
	}
}
