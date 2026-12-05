// helpers_test.go 提供 internal/xd 测试共用的构造、按键与异步命令驱动工具。
package xd

import (
	"archive/zip"
	"os"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// newTestModel 构造宽高已初始化的测试模型。
func newTestModel(t *testing.T, width, height int) *Model {
	t.Helper()
	m := New(Options{
		HomeDir: t.TempDir(),
		// 默认全部工具可用，测试不依赖 CI 是否安装 7zz/rar；需要不可用场景的
		// 用例会显式覆盖 LookPath。
		LookPath: func(string) (string, error) { return "/usr/bin/tool", nil },
	})
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return next.(*Model)
}

// update 调用 Update 并断言返回 *Model。
func update(t *testing.T, m *Model, msg tea.Msg) (*Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	got, ok := next.(*Model)
	if !ok {
		t.Fatalf("Update 返回类型 = %T，期望 *Model", next)
	}
	return got, cmd
}

// 按键消息构造。
func keyEnter() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyEnter} }
func keyEsc() tea.KeyMsg   { return tea.KeyMsg{Type: tea.KeyEsc} }
func keyDown() tea.KeyMsg  { return tea.KeyMsg{Type: tea.KeyDown} }
func keyRight() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRight} }
func keyCtrlC() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyCtrlC} }

// keyRune 构造一个可打印字符按键。
func keyRune(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

// typeText 逐字符输入到当前输入框。
func typeText(t *testing.T, m *Model, text string) *Model {
	t.Helper()
	for _, r := range text {
		next, _ := update(t, m, keyRune(r))
		m = next
	}
	return m
}

// enterInputScreen 从方式屏进入「输入路径」屏。
func enterInputScreen(t *testing.T, m *Model) *Model {
	t.Helper()
	m = enterExtractMethod(t, m)
	next, _ := update(t, m, keyEnter())
	if next.screen != screenInput {
		t.Fatalf("进入输入屏失败，screen=%v", next.screen)
	}
	return next
}

// enterExtractMethod 从首屏动作选择进入解压「选择方式」屏。
func enterExtractMethod(t *testing.T, m *Model) *Model {
	t.Helper()
	if m.screen == screenAction {
		next, _ := update(t, m, keyEnter())
		m = next
	}
	if m.screen != screenMethod {
		t.Fatalf("进入解压方式屏失败，screen=%v", m.screen)
	}
	return m
}

// submitArchivePath 在输入屏输入 path 并提交，返回更新后的模型。
func submitArchivePath(t *testing.T, m *Model, path string) *Model {
	t.Helper()
	m = enterInputScreen(t, m)
	m = typeText(t, m, path)
	next, _ := update(t, m, keyEnter())
	return next
}

// drainUntil 执行 tea.Cmd 产生的消息，直到模型到达 want 屏（或步数耗尽）。
//
// 返回到达目标屏时的模型与「可能仍需继续执行的命令」。
func drainUntil(t *testing.T, m *Model, cmd tea.Cmd, want screen) (*Model, tea.Cmd) {
	t.Helper()
	const maxSteps = 500
	for step := 0; step < maxSteps; step++ {
		if m.screen == want {
			return m, cmd
		}
		if cmd == nil {
			t.Fatalf("未到达屏幕 %v（当前 %v）且没有待执行命令", want, m.screen)
		}
		msg := cmd()
		if msg == nil {
			t.Fatalf("事件通道在到达屏幕 %v 前关闭（当前 %v）", want, m.screen)
		}
		next, nextCmd := update(t, m, msg)
		m, cmd = next, nextCmd
	}
	t.Fatalf("步数耗尽：未到达屏幕 %v（当前 %v）", want, m.screen)
	return nil, nil
}

// drainToResult 驱动命令直到结果页。
func drainToResult(t *testing.T, m *Model, cmd tea.Cmd) *Model {
	t.Helper()
	out, _ := drainUntil(t, m, cmd, screenResult)
	return out
}

// writeTestZip 在 path 创建用于解压测试的真实 zip（不依赖外部 7zz/unrar）。
func writeTestZip(t *testing.T, path string, files []struct{ Name, Content string }) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建测试 zip 失败: %v", err)
	}
	zw := zip.NewWriter(file)
	for _, item := range files {
		writer, createErr := zw.Create(item.Name)
		if createErr != nil {
			t.Fatalf("写入 zip 条目 %q 失败: %v", item.Name, createErr)
		}
		if _, writeErr := writer.Write([]byte(item.Content)); writeErr != nil {
			t.Fatalf("写入 zip 内容失败: %v", writeErr)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip writer 失败: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("关闭 zip 文件失败: %v", err)
	}
}

// createTestZipFile 创建包含 hello.txt 的 zip 并返回路径。
func createTestZipFile(t *testing.T, dir string) string {
	t.Helper()
	path := dir + "/hello.zip"
	writeTestZip(t, path, []struct{ Name, Content string }{{Name: "hello.txt", Content: "hello, xd"}})
	return path
}
