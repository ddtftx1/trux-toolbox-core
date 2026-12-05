// model_test.go 覆盖文件管理器交互：导航、多选、双击空格、长任务流程、
// 排序持久化与弹窗（K-FM/K-FD/K-SORT/K-LOC）。
package files

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 常用按键消息。
var (
	keyUp    = tea.KeyMsg{Type: tea.KeyUp}
	keyDown  = tea.KeyMsg{Type: tea.KeyDown}
	keyLeft  = tea.KeyMsg{Type: tea.KeyLeft}
	keyRight = tea.KeyMsg{Type: tea.KeyRight}
	keyEnter = tea.KeyMsg{Type: tea.KeyEnter}
	keyEsc   = tea.KeyMsg{Type: tea.KeyEsc}
	keySpace = tea.KeyMsg{Type: tea.KeySpace}
)

// runeKey 构造普通字符按键。
func runeKey(text string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)}
}

// update 执行一次 Update 并只取命令。
func update(model *Model, msg tea.Msg) tea.Cmd {
	_, cmd := model.Update(msg)
	return cmd
}

// drain 执行异步命令直到没有后续命令（弹窗打开时 Update 返回 nil cmd）。
func drain(t *testing.T, model *Model, cmd tea.Cmd) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for cmd != nil {
		if time.Now().After(deadline) {
			t.Fatal("等待异步消息超时")
		}
		result := make(chan tea.Msg, 1)
		go func(run tea.Cmd) { result <- run() }(cmd)
		select {
		case msg := <-result:
			cmd = update(model, msg)
		case <-time.After(2 * time.Second):
			t.Fatal("等待异步消息超时")
		}
	}
}

// openActionMenuFor 双击空格打开当前行操作菜单（FM-07）。
func openActionMenuFor(t *testing.T, model *Model) *actionGrid {
	t.Helper()
	update(model, keySpace)
	update(model, keySpace)
	if model.menu == nil {
		t.Fatalf("双击空格应打开操作菜单")
	}
	return model.menu
}

// chooseMenuAction 打开操作菜单并执行指定动作（FM-09）。
func chooseMenuAction(t *testing.T, model *Model, kind actionKind) tea.Cmd {
	t.Helper()
	grid := openActionMenuFor(t, model)
	for _, cell := range grid.cells() {
		if cell.item.kind == kind {
			grid.setFlatIndex(cell.flat)
			return update(model, keyEnter)
		}
	}
	t.Fatalf("操作菜单缺少动作 %v", kind)
	return nil
}

// openDetailForTest 通过操作菜单「详情」打开详情页（替代 v0.1 的双击空格）。
func openDetailForTest(t *testing.T, model *Model) tea.Cmd {
	t.Helper()
	return chooseMenuAction(t, model, actionDetail)
}

// TestNavigation 验证进入子目录、返回上级与根目录回主菜单（K-FM/K-G-02）。
func TestNavigation(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "subdir")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("创建子目录失败: %v", err)
	}
	model := newTestModel(t, root)
	update(model, keyDown)
	if model.cursor != 1 {
		t.Fatalf("光标 = %d, want 1", model.cursor)
	}
	update(model, keyEnter)
	if model.dir != sub {
		t.Fatalf("进入后目录 = %q, want %q", model.dir, sub)
	}
	if model.cursor != 0 {
		t.Fatalf("进入子目录后光标应定位到 ../，实际 %d", model.cursor)
	}
	// 首行 ../ 的 Enter 等价 Esc（FM-06）。
	update(model, keyEnter)
	if model.dir != root {
		t.Fatalf("../ Enter 应返回上级，目录 = %q, want %q", model.dir, root)
	}
}

// TestRootEscBackToMenu 验证根目录 Esc 回主菜单（K-G-02）。
func TestRootEscBackToMenu(t *testing.T) {
	model := New(Options{StartDir: "/", LookPath: func(string) (string, error) { return "", os.ErrNotExist }})
	cmd := update(model, keyEsc)
	if cmd == nil {
		t.Fatalf("根目录 Esc 应返回 BackToMenu 命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("根目录 Esc 应发送 BackToMenuMsg")
	}
}

// TestQKeyBackToMenuAnyDepth 验证任意层级 q 直接退出文件管理器（FM-16，2026-12-05 用户要求）。
func TestQKeyBackToMenuAnyDepth(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub", "deep"), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	model := newTestModel(t, root)
	model.dir = filepath.Join(root, "sub", "deep")
	model.loadDir()

	cmd := update(model, runeKey("q"))
	if cmd == nil {
		t.Fatalf("子目录下 q 应返回 BackToMenu 命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("q 应发送 BackToMenuMsg，而不是回上级")
	}
	if model.dir == root {
		t.Fatalf("q 不应逐级回上级（dir 已变为根）")
	}
}

// TestListArrowNoopAndNoButtonBar 验证 v0.2 列表：无按钮栏、↓ 停在末项、左右不做事（K-FM-01）。
func TestListArrowNoopAndNoButtonBar(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("写入文件失败: %v", err)
		}
	}
	model := newTestModel(t, root)
	for i := 0; i < len(model.entries); i++ {
		update(model, keyDown)
	}
	if model.cursor != len(model.entries) {
		t.Fatalf("光标 = %d, want %d", model.cursor, len(model.entries))
	}
	// 末项再按 ↓ 不移动（不存在按钮栏）。
	update(model, keyDown)
	if model.cursor != len(model.entries) {
		t.Fatalf("末项按 ↓ 不应移动，cursor=%d", model.cursor)
	}
	// 列表态左右不做事（K-FM-01）。
	update(model, keyLeft)
	update(model, keyRight)
	if model.cursor != len(model.entries) || model.screen != screenList {
		t.Fatalf("左右键不应改变列表状态")
	}
	// 列表渲染末行是 EOF，而不是按钮栏。
	rows := model.listRows(80, 8)
	if rows[len(rows)-1].text != eofText && !strings.HasPrefix(rows[len(rows)-1].text, eofText) {
		t.Fatalf("列表末行应为 EOF: %q", rows[len(rows)-1].text)
	}
}

// TestSpaceSingleAndDouble 验证 v0.2 双击空格规则（K-FM-07）。
func TestSpaceSingleAndDouble(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	t.Run("single space timeouts with no action", func(t *testing.T) {
		model := newTestModel(t, root)
		update(model, keyDown)
		if cmd := update(model, keySpace); cmd == nil {
			t.Fatalf("第一次空格应启动 250ms 计时器")
		}
		if !model.pendingSpace {
			t.Fatalf("第一次空格后应处于等待第二次的状态")
		}
		seq := model.spaceSeq
		update(model, spaceTimerMsg{seq: seq, path: path})
		if model.pendingSpace {
			t.Fatalf("计时器超时后应清除等待状态")
		}
		if model.screen != screenList || model.menu != nil || model.detail != nil {
			t.Fatalf("单次空格超时不应有任何动作")
		}
	})
	t.Run("double space opens action menu", func(t *testing.T) {
		model := newTestModel(t, root)
		update(model, keyDown)
		update(model, keySpace)
		update(model, keySpace)
		if model.menu == nil {
			t.Fatalf("双击空格应打开操作菜单")
		}
		if model.screen != screenList || model.detail != nil {
			t.Fatalf("双击空格只打开菜单，不进入详情")
		}
	})
	t.Run("multi mode toggles immediately without menu", func(t *testing.T) {
		model := newTestModel(t, root)
		model.toggleMulti()
		update(model, keyDown)
		update(model, keySpace)
		if len(model.selected) != 1 || !model.selected[path] {
			t.Fatalf("多选模式空格应立即勾选，实际 %v", model.selected)
		}
		update(model, keySpace)
		if model.menu != nil {
			t.Fatalf("多选模式双击空格不应弹菜单")
		}
	})
}

// entryIndex 返回名称对应的列表下标（0 是 ../ 伪条目）。
func entryIndex(model *Model, name string) int {
	for index, entry := range model.entries {
		if entry.Name == name {
			return index + 1
		}
	}
	return 0
}

// TestEnterByKind 验证 Enter 分流：归档/网页弹窗、文本进编辑器（FM-04, M2）。
func TestEnterByKind(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.zip", "b.html", "c.md"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("写入文件失败: %v", err)
		}
	}
	t.Run("archive opens extract confirm", func(t *testing.T) {
		model := newTestModel(t, root)
		model.cursor = entryIndex(model, "a.zip")
		update(model, keyEnter)
		if model.modal == nil || model.modal.kind != modalArchive {
			t.Fatalf("归档 Enter 应弹出解压确认，modal=%+v", model.modal)
		}
		if !strings.Contains(model.modal.title, "解压") {
			t.Fatalf("弹窗标题 = %q", model.modal.title)
		}
		update(model, keyEsc)
		if model.modal != nil || model.screen != screenList {
			t.Fatalf("Esc 应取消并回列表")
		}
	})
	t.Run("web opens preview choice", func(t *testing.T) {
		model := newTestModel(t, root)
		model.cursor = entryIndex(model, "b.html")
		update(model, keyEnter)
		if model.modal == nil || model.modal.kind != modalWeb {
			t.Fatalf("网页 Enter 应弹出预览/编辑选择，modal=%+v", model.modal)
		}
		update(model, keyEsc)
		if model.modal != nil {
			t.Fatalf("Esc 应关闭弹窗")
		}
	})
	t.Run("text opens editor or missing screen", func(t *testing.T) {
		model := newTestModel(t, root)
		model.cursor = entryIndex(model, "c.md")
		update(model, keyEnter)
		// newTestModel 注入的 LookPath 恒失败：应进入编辑器缺失提示屏而不是空屏。
		if model.screen != screenEditorMissing || model.editorMissing == nil {
			t.Fatalf("编辑器缺失时应进入提示屏，screen=%v", model.screen)
		}
		if !strings.Contains(rowsJoined(model.editorMissingRows(80, 10)), "pkg install") {
			t.Fatalf("提示屏应包含安装命令")
		}
		update(model, keyEnter)
		if model.screen != screenList {
			t.Fatalf("提示屏 Enter 应回列表")
		}
	})
}

// TestOpenExternalMissingTool 验证缺少 termux-open 时提示安装（A-11）。
func TestOpenExternalMissingTool(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "data.unknown")
	if err := os.WriteFile(path, []byte{0x00, 0x01}, 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, root)
	update(model, keyDown)
	cmd := update(model, keyEnter)
	if cmd == nil {
		t.Fatalf("打开未知类型文件应返回命令")
	}
	update(model, cmd())
	if !strings.Contains(model.notice, "termux-open") || !strings.Contains(model.notice, "pkg install") {
		t.Fatalf("缺少工具应在界面说明，notice = %q", model.notice)
	}
}

// TestMultiSelectToggle 验证多选模式：菜单进入、q 退出、Enter 不打开（FM-08）。
func TestMultiSelectToggle(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, root)
	model.cursor = 1
	chooseMenuAction(t, model, actionMulti)
	if !model.multi {
		t.Fatalf("菜单「多选」应进入多选模式")
	}
	update(model, keyDown)
	update(model, keySpace)
	if len(model.selected) != 1 {
		t.Fatalf("已选 = %d, want 1", len(model.selected))
	}
	update(model, keyEnter)
	if model.screen != screenList || model.detail != nil {
		t.Fatalf("多选模式 Enter 不应打开文件")
	}
	// q 退出多选并清除已选。
	update(model, runeKey("q"))
	if model.multi || len(model.selected) != 0 {
		t.Fatalf("q 应退出多选且清除选择")
	}
	// Esc 也可退出多选（先退多选、不回上级）。
	chooseMenuAction(t, model, actionMulti)
	update(model, keyEsc)
	if model.multi || model.screen != screenList {
		t.Fatalf("Esc 应先退出多选模式，screen=%v multi=%v", model.screen, model.multi)
	}
	if model.dir != root {
		t.Fatalf("Esc 退多选时不应回上级，dir=%q", model.dir)
	}
}

// TestDeleteFlowWithCount 验证删除目录先扫描计数再二次确认（FM-09）。
func TestDeleteFlowWithCount(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(root, "victim")
	writeTree(t, victim, map[string]string{"a.txt": "a", "sub/b.txt": "b"})
	model := newTestModel(t, root)
	model.cursor = 1
	cmd := chooseMenuAction(t, model, actionDelete)
	if model.screen != screenOp {
		t.Fatalf("删除目录应先进入计数进度屏，screen=%v", model.screen)
	}
	drain(t, model, cmd)
	if model.modal == nil || model.modal.kind != modalConfirmDelete {
		t.Fatalf("计数完成后应弹出删除确认弹窗")
	}
	body := strings.Join(model.modal.body, " ")
	if !strings.Contains(body, "共 3 项") {
		t.Fatalf("目录删除确认应含条目数，实际 %q", body)
	}
	cmd = update(model, runeKey("y"))
	if model.screen != screenOp {
		t.Fatalf("确认后应进入删除进度屏，screen=%v", model.screen)
	}
	drain(t, model, cmd)
	if _, err := os.Lstat(victim); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("删除后目录仍存在")
	}
	if model.screen != screenList {
		t.Fatalf("删除完成后应回列表，screen=%v", model.screen)
	}
}

// TestPasteFlow 验证复制粘贴流程与标记清除（K-FM-05, FM-09）。
func TestPasteFlow(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	srcFile := filepath.Join(srcDir, "a.txt")
	if err := os.WriteFile(srcFile, []byte("hello"), 0o644); err != nil {
		t.Fatalf("写入源文件失败: %v", err)
	}
	model := newTestModel(t, dstDir)
	model.clipboard = &clipboard{paths: []string{srcFile}}
	cmd := update(model, tea.KeyMsg{Type: tea.KeyCtrlV})
	drain(t, model, cmd)
	if model.clipboard != nil {
		t.Fatalf("粘贴完成后应清除剪贴板标记")
	}
	data, err := os.ReadFile(filepath.Join(dstDir, "a.txt"))
	if err != nil {
		t.Fatalf("粘贴结果不存在: %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("粘贴内容 = %q", string(data))
	}
	if model.notice == "" {
		t.Fatalf("粘贴完成后应有提示")
	}
}

// TestMultiToggleCancelsSpaceTimer 验证切换多选模式时取消进行中的空格计时器（K-FM-07）。
func TestMultiToggleCancelsSpaceTimer(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, root)
	update(model, keyDown)
	update(model, keySpace)
	seq := model.spaceSeq
	// 直接切换模式（模拟菜单动作）：进行中的计时器必须取消。
	model.toggleMulti()
	if model.pendingSpace {
		t.Fatalf("切换多选模式应取消空格计时器")
	}
	// 旧计时器消息不得再打开菜单。
	update(model, spaceTimerMsg{seq: seq, path: path})
	if model.menu != nil {
		t.Fatalf("被取消的计时器不应打开操作菜单")
	}
	if model.screen != screenList {
		t.Fatalf("不应打开详情页")
	}
}

// TestDetailScanInterrupt 验证 Esc 先中断扫描显示已中断、再 Esc 关闭（K-FD-01）。
func TestDetailScanInterrupt(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	model := newTestModel(t, root)
	update(model, keyDown)
	openDetailForTest(t, model)
	if model.detail == nil || model.detail.scan == nil {
		t.Fatalf("目录详情应开始扫描")
	}
	seq := model.detail.scan.seq
	// 第一次 Esc 只中断扫描。
	update(model, keyEsc)
	if !model.detail.scan.cancelRequested {
		t.Fatalf("第一次 Esc 应请求中断扫描")
	}
	if model.detail == nil {
		t.Fatalf("第一次 Esc 不应关闭详情页")
	}
	// 扫描结束消息标记已中断。
	update(model, scanDoneMsg{seq: seq, canceled: true, count: 3, bytes: 100})
	if model.detailSizeText() != interruptedText {
		t.Fatalf("中断后大小应显示 %q，实际 %q", interruptedText, model.detailSizeText())
	}
	// 再 Esc 关闭详情页。
	update(model, keyEsc)
	if model.screen != screenList || model.detail != nil {
		t.Fatalf("第二次 Esc 应关闭详情页")
	}
}

// TestSortEscDoesNotSave 验证排序屏 Esc 不保存（K-SORT）。
func TestSortEscDoesNotSave(t *testing.T) {
	root := t.TempDir()
	store := &fakeSortStore{}
	model := New(Options{StartDir: root, SortStore: store,
		LookPath: func(string) (string, error) { return "", os.ErrNotExist }})
	update(model, runeKey("s"))
	update(model, keyDown)
	update(model, keyRight)
	update(model, keyEsc)
	if model.screen != screenList {
		t.Fatalf("Esc 应返回列表")
	}
	if model.sortDesc {
		t.Fatalf("Esc 不应保存排序方向")
	}
	if store.saved {
		t.Fatalf("Esc 不应写入 SortStore")
	}
}

// fakeSortStore 是测试用的排序存储。
type fakeSortStore struct {
	field   string
	desc    bool
	saved   bool
	saveErr error
}

// LoadSort 返回预设值。
func (f *fakeSortStore) LoadSort() (string, bool) { return f.field, f.desc }

// SaveSort 记录保存结果。
func (f *fakeSortStore) SaveSort(field string, desc bool) error {
	f.field, f.desc, f.saved = field, desc, true
	return f.saveErr
}

// TestSortScreenAndPersistence 验证排序屏应用与持久化（FM-10/K-SORT）。
func TestSortScreenAndPersistence(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	store := &fakeSortStore{}
	model := New(Options{StartDir: root, SortStore: store,
		LookPath: func(string) (string, error) { return "", os.ErrNotExist }})
	update(model, runeKey("s"))
	if model.screen != screenSort {
		t.Fatalf("s 加速器应打开排序屏，screen=%v", model.screen)
	}
	update(model, keyDown)
	update(model, keyRight)
	update(model, keyEnter)
	if model.screen != screenList {
		t.Fatalf("Enter 应应用并返回列表，screen=%v", model.screen)
	}
	if !model.sortDesc {
		t.Fatalf("排序方向应为降序")
	}
	if !store.saved || !store.desc {
		t.Fatalf("排序设置未持久化，store=%+v", store)
	}
}

// TestSortSaveErrorShown 验证排序保存失败不静默（A-11）。
func TestSortSaveErrorShown(t *testing.T) {
	root := t.TempDir()
	store := &fakeSortStore{saveErr: errors.New("disk full")}
	model := New(Options{StartDir: root, SortStore: store,
		LookPath: func(string) (string, error) { return "", os.ErrNotExist }})
	update(model, runeKey("s"))
	update(model, keyEnter)
	if !strings.Contains(model.notice, "排序设置保存失败") {
		t.Fatalf("保存失败应在界面说明，notice = %q", model.notice)
	}
}

// TestDetailDirectoryScan 验证目录详情自动扫描并显示累计大小（FD-01/FD-02）。
func TestDetailDirectoryScan(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	writeTree(t, sub, map[string]string{"a.txt": "12345", "b.txt": "123"})
	model := newTestModel(t, root)
	update(model, keyDown)
	if model.entries[0].Name != "sub" {
		t.Fatalf("目录应排在文件之前: %v", model.entries)
	}
	cmd := openDetailForTest(t, model)
	if model.detail == nil || !model.detail.scanning() {
		t.Fatalf("目录详情打开后应开始扫描")
	}
	drain(t, model, cmd)
	if model.detail.scanning() {
		t.Fatalf("扫描应结束")
	}
	if model.detail.scan.count != 2 {
		t.Fatalf("扫描条目数 = %d, want 2", model.detail.scan.count)
	}
	if got := model.detailSizeText(); got != "8 B" {
		t.Fatalf("目录大小 = %q, want 8 B", got)
	}
	update(model, keyEsc)
	if model.screen != screenList {
		t.Fatalf("Esc 应关闭详情页")
	}
}

// TestVerifyFlow 验证 SHA-256 校验的匹配与不匹配（FD-04）。
func TestVerifyFlow(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	actual, err := HashFileSHA256(context.Background(), path, nil)
	if err != nil {
		t.Fatalf("计算 SHA-256 失败: %v", err)
	}
	model := newTestModel(t, root)
	update(model, keyDown)
	openDetailForTest(t, model)
	if model.detail == nil {
		t.Fatalf("菜单「详情」应打开详情页")
	}
	// 打开校验输入框。
	model.detail.focus = detailButtonFocus
	model.detail.button = detailBtnVerify
	update(model, keyEnter)
	if model.modal == nil || model.modal.kind != modalInput {
		t.Fatalf("校验应打开 SHA-256 输入框")
	}
	// 不匹配。
	model.modal.input.SetValue(strings.Repeat("0", 64))
	cmd := update(model, keyEnter)
	if model.screen != screenOp {
		t.Fatalf("校验应进入进度屏，screen=%v", model.screen)
	}
	drain(t, model, cmd)
	if model.detail.verify == nil || model.detail.verify.status != verifyMismatch {
		t.Fatalf("错误 hash 应显示不匹配，实际 %+v", model.detail.verify)
	}
	if model.detail.verify.actual != actual {
		t.Fatalf("应显示实际 SHA-256，got %q want %q", model.detail.verify.actual, actual)
	}
	// 匹配。
	model.detail.focus = detailButtonFocus
	model.detail.button = detailBtnVerify
	update(model, keyEnter)
	model.modal.input.SetValue(actual)
	cmd = update(model, keyEnter)
	drain(t, model, cmd)
	if model.detail.verify == nil || model.detail.verify.status != verifyOK {
		t.Fatalf("正确 hash 应显示匹配，实际 %+v", model.detail.verify)
	}
}

// TestNewEntryFlow 验证新建文件与非法名红字拒绝（FM-09）。
func TestNewEntryFlow(t *testing.T) {
	root := t.TempDir()
	model := newTestModel(t, root)
	chooseMenuAction(t, model, actionNew)
	if model.modal == nil || model.modal.kind != modalNewChoice {
		t.Fatalf("新建应先选择文件/目录")
	}
	update(model, keyEnter)
	if model.modal == nil || model.modal.kind != modalInput {
		t.Fatalf("选择文件后应打开名称输入框")
	}
	model.modal.input.SetValue("bad/name")
	update(model, keyEnter)
	if model.modal == nil || model.modal.inputErr == "" {
		t.Fatalf("非法名应红字拒绝且不关闭弹窗")
	}
	model.modal.input.SetValue("hello.txt")
	update(model, keyEnter)
	if model.modal != nil {
		t.Fatalf("合法名提交后应关闭弹窗")
	}
	if _, err := os.Lstat(filepath.Join(root, "hello.txt")); err != nil {
		t.Fatalf("新建文件失败: %v", err)
	}
}

// TestContextAndHints 验证各屏顶栏上下文与底栏提示（U-01/U-02）。
func TestContextAndHints(t *testing.T) {
	root := t.TempDir()
	model := newTestModel(t, root)
	if model.Context() != root {
		t.Fatalf("列表 Context = %q, want %q", model.Context(), root)
	}
	if len(model.Hints()) < 3 {
		t.Fatalf("列表底栏至少 3 条提示，实际 %d", len(model.Hints()))
	}
	model.toggleMulti()
	hints := model.Hints()
	if hints[0].String() != "已选 0 项｜q 退出多选" {
		t.Fatalf("多选底栏应显示已选数量与退出方式，首条 = %q", hints[0].String())
	}
}
