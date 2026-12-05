// task24_test.go 覆盖位置输入跟随符号链接（/sdcard、~/storage/shared 风格）
// 与位置屏不可用项单前缀/裸原因渲染。
package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeSymlink 创建符号链接；文件系统不支持时跳过测试。
func makeSymlink(t *testing.T, oldname, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		t.Skipf("当前文件系统不支持符号链接: %v", err)
	}
}

// inputPathModal 构造「输入路径」弹窗所需的最小状态。
func inputPathModal() *modalState {
	return &modalState{kind: modalInput, purpose: inputPath}
}

// TestSubmitPathFollowsSymlinkDir 验证 submitPath 用 os.Stat 跟随符号链接，
// 可从 ~/storage/shared 这类链接进入真实目录（FM-11）。
func TestSubmitPathFollowsSymlinkDir(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, "real", "shared")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("创建真实目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入目标文件失败: %v", err)
	}
	storageDir := filepath.Join(home, "storage")
	if err := os.MkdirAll(storageDir, 0o755); err != nil {
		t.Fatalf("创建 storage 目录失败: %v", err)
	}
	link := filepath.Join(storageDir, "shared")
	makeSymlink(t, target, link)

	model := newTestModel(t, t.TempDir())
	model.home = home
	model.modal = inputPathModal()
	if cmd := model.submitPath("~/storage/shared"); cmd != nil {
		t.Fatalf("submitPath 不应返回命令")
	}
	if model.modal != nil {
		t.Fatalf("合法符号链接路径应关闭输入框，inputErr=%q", model.modal.inputErr)
	}
	if model.dir != link {
		t.Fatalf("进入目录 = %q, want %q（保留链接路径）", model.dir, link)
	}
	found := false
	for _, entry := range model.entries {
		if entry.Name == "a.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("应列出符号链接目标目录内容，entries=%v", model.entries)
	}
}

// TestSubmitPathAbsoluteSymlinkDir 验证 /sdcard 风格绝对路径符号链接可进入。
func TestSubmitPathAbsoluteSymlinkDir(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real-sdcard")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("创建真实目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "photo.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入目标文件失败: %v", err)
	}
	link := filepath.Join(root, "sdcard")
	makeSymlink(t, target, link)

	model := newTestModel(t, t.TempDir())
	model.modal = inputPathModal()
	model.submitPath(link)
	if model.modal != nil {
		t.Fatalf("绝对符号链接路径应可进入，inputErr=%q", model.modal.inputErr)
	}
	if model.dir != link {
		t.Fatalf("进入目录 = %q, want %q", model.dir, link)
	}
}

// TestSubmitPathDanglingSymlinkNotExist 验证悬空符号链接报「路径不存在」。
func TestSubmitPathDanglingSymlinkNotExist(t *testing.T) {
	home := t.TempDir()
	dangling := filepath.Join(home, "dangling")
	makeSymlink(t, filepath.Join(home, "not-created"), dangling)

	model := newTestModel(t, t.TempDir())
	model.home = home
	model.modal = inputPathModal()
	model.submitPath("~/dangling")
	if model.modal == nil {
		t.Fatalf("悬空符号链接应保持输入框打开")
	}
	if model.modal.inputErr != noticePathNotExist {
		t.Fatalf("悬空符号链接提示 = %q, want %q", model.modal.inputErr, noticePathNotExist)
	}
}

// TestSubmitPathSymlinkToFileNotDir 验证指向文件的符号链接报「不是目录」。
func TestSubmitPathSymlinkToFileNotDir(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	link := filepath.Join(home, "filelink")
	makeSymlink(t, file, link)

	model := newTestModel(t, t.TempDir())
	model.home = home
	model.modal = inputPathModal()
	model.submitPath("~/filelink")
	if model.modal == nil {
		t.Fatalf("指向文件的符号链接应保持输入框打开")
	}
	if model.modal.inputErr != noticePathNotDir {
		t.Fatalf("指向文件的链接提示 = %q, want %q", model.modal.inputErr, noticePathNotDir)
	}
}

// TestLocationRowsNoDoubleStarPrefix 验证 U-04 不可用项：裸文案先截断，
// "* " 前缀只由渲染层 ui.UnavailableMark 加一次（不出现双前缀）。
func TestLocationRowsNoDoubleStarPrefix(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	model.home = t.TempDir() // 无 storage 子目录
	model.openLocation()

	rows := model.locationRows(80, 20)
	if len(rows) < 5 {
		t.Fatalf("位置屏行数不足: %d", len(rows))
	}
	storageRow := rows[1] // ~/storage/shared 不可用项
	if storageRow.kind != rowUnavailable {
		t.Fatalf("不可用项行语义 = %v, want rowUnavailable", storageRow.kind)
	}
	if strings.Contains(storageRow.text, "*") {
		t.Fatalf("行文本不应自带旧 * 前缀（前缀由渲染层加）: %q", storageRow.text)
	}
	if !strings.Contains(storageRow.text, locUnauthorizedReason) {
		t.Fatalf("同行应显示裸原因 %q，实际 %q", locUnauthorizedReason, storageRow.text)
	}
	rendered := stripANSI(renderRow(storageRow))
	if got := strings.Count(rendered, "*"); got != 1 {
		t.Fatalf("渲染后应只有一个 * 前缀，实际 %d: %q", got, rendered)
	}

	// 光标移到不可用项：notice 保存裸原因。
	model.location.cursor = 1
	model.syncLocationNotice()
	if model.location.notice != locUnauthorizedReason {
		t.Fatalf("notice = %q, want %q", model.location.notice, locUnauthorizedReason)
	}
	// 宽屏原因已同行显示，底部不再追加重复提示。
	wideRows := model.locationRows(80, 20)
	if strings.Contains(rowsJoined(wideRows), locUnauthorizedReason) == false {
		t.Fatalf("宽屏应显示原因: %q", rowsJoined(wideRows))
	}
	if len(wideRows) != 5 {
		t.Fatalf("宽屏不应追加底部重复提示，行数 = %d", len(wideRows))
	}
	// 窄屏放不下同行原因，用 U-04 提示行补充（渲染后带单个 "* " 前缀）。
	narrowRows := model.locationRows(40, 20)
	renderedNarrow := ""
	for _, row := range narrowRows {
		renderedNarrow += stripANSI(renderRow(row)) + "\n"
	}
	if !strings.Contains(renderedNarrow, "* 未授权存储") {
		t.Fatalf("窄屏应显示带前缀的未授权提示: %q", renderedNarrow)
	}
}

// TestLocationHomeUnavailableReason 验证主目录不可用时原因与提示文案。
func TestLocationHomeUnavailableReason(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	model.home = ""
	model.openLocation()
	item := model.location.items[0]
	if item.available {
		t.Fatalf("无主目录时首项不应可用")
	}
	if item.reason != locHomeUnavailableReason {
		t.Fatalf("主目录原因 = %q, want %q", item.reason, locHomeUnavailableReason)
	}
	model.location.cursor = 0
	model.syncLocationNotice()
	if want := locHomeUnavailableReason; model.location.notice != want {
		t.Fatalf("主目录 notice = %q, want %q", model.location.notice, want)
	}
}
