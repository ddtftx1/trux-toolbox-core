// select_test.go 覆盖 FM-15 选择模式：选中文件返回路径、目录仍进入、
// Esc 取消与 CurrentDir（供 VF/XD 复用文件管理器）。
package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// newSelectModel 构造选择模式模型。
func newSelectModel(t *testing.T, dir string) *Model {
	t.Helper()
	return New(Options{
		StartDir:   dir,
		SelectMode: true,
		LookPath:   func(string) (string, error) { return "", os.ErrNotExist },
	})
}

// TestSelectModeSelectedFile 验证文件上 Enter 返回 SelectedMsg（FM-15）。
func TestSelectModeSelectedFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newSelectModel(t, root)
	update(model, keyDown)
	cmd := update(model, keyEnter)
	if cmd == nil {
		t.Fatalf("选择模式文件 Enter 应返回命令")
	}
	msg := cmd()
	selected, ok := msg.(SelectedMsg)
	if !ok {
		t.Fatalf("消息类型 = %T, want SelectedMsg", msg)
	}
	if selected.Path != path {
		t.Fatalf("SelectedMsg.Path = %q, want %q", selected.Path, path)
	}
	// 不应打开文件/进入编辑页。
	if model.screen != screenList || model.detail != nil {
		t.Fatalf("选择模式不应打开文件，screen=%v", model.screen)
	}
}

// TestSelectModeDirectoryEnters 验证目录上 Enter 仍进入目录（FM-15）。
func TestSelectModeDirectoryEnters(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	model := newSelectModel(t, root)
	update(model, keyDown)
	cmd := update(model, keyEnter)
	if cmd != nil {
		t.Fatalf("进入目录不应返回消息")
	}
	if model.dir != sub {
		t.Fatalf("目录 = %q, want %q", model.dir, sub)
	}
	if model.cursor != 0 {
		t.Fatalf("进入目录后光标应定位到 ../，实际 %d", model.cursor)
	}
}

// TestSelectModeEscCanceled 验证任意列表态 Esc 返回 SelectCanceledMsg（FM-15）。
func TestSelectModeEscCanceled(t *testing.T) {
	t.Run("non root", func(t *testing.T) {
		model := newSelectModel(t, t.TempDir())
		cmd := update(model, keyEsc)
		if cmd == nil {
			t.Fatalf("选择模式 Esc 应返回命令")
		}
		if _, ok := cmd().(SelectCanceledMsg); !ok {
			t.Fatalf("消息类型应为 SelectCanceledMsg")
		}
	})
	t.Run("root", func(t *testing.T) {
		model := newSelectModel(t, "/")
		cmd := update(model, keyEsc)
		if cmd == nil {
			t.Fatalf("根目录 Esc 也应返回取消消息")
		}
		if _, ok := cmd().(SelectCanceledMsg); !ok {
			t.Fatalf("根目录 Esc 应返回 SelectCanceledMsg 而不是 BackToMenu")
		}
	})
}

// TestSelectModeCurrentDir 验证 CurrentDir 返回当前目录。
func TestSelectModeCurrentDir(t *testing.T) {
	root := t.TempDir()
	model := newSelectModel(t, root)
	if got := model.CurrentDir(); got != root {
		t.Fatalf("CurrentDir = %q, want %q", got, root)
	}
}

// TestSelectModeNoActionMenu 验证选择模式不弹操作菜单、空间键无动作（FM-15）。
func TestSelectModeNoActionMenu(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newSelectModel(t, root)
	update(model, keyDown)
	update(model, keySpace)
	update(model, keySpace)
	if model.menu != nil {
		t.Fatalf("选择模式不应打开操作菜单")
	}
	if model.multi || len(model.selected) != 0 {
		t.Fatalf("选择模式不应进入多选")
	}
	// 加速键也不应生效。
	update(model, tea.KeyMsg{Type: tea.KeyCtrlV})
	if model.op != nil {
		t.Fatalf("选择模式不应启动粘贴")
	}
}

// TestSelectModeContextAndHints 验证选择模式顶栏与底栏（FM-15/U-01/U-02）。
func TestSelectModeContextAndHints(t *testing.T) {
	root := t.TempDir()
	model := newSelectModel(t, root)
	context := model.Context()
	if !strings.HasPrefix(context, "选择文件 ") || !strings.Contains(context, root) {
		t.Fatalf("选择模式 Context = %q", context)
	}
	hints := model.Hints()
	if len(hints) != 3 {
		t.Fatalf("选择模式底栏应为 3 条提示，实际 %d", len(hints))
	}
	joined := hints[0].String() + " " + hints[1].String() + " " + hints[2].String()
	for _, want := range []string{"↑↓", "⏎", "esc"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("选择模式底栏缺少 %q: %q", want, joined)
		}
	}
}

// TestSelectModeEnterParent 验证 ../ 上 Enter 进入上级目录。
func TestSelectModeEnterParent(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	model := newSelectModel(t, sub)
	update(model, keyEnter) // 光标在 ../ 上
	if model.dir != root {
		t.Fatalf("Enter ../ 应进入上级，dir=%q want %q", model.dir, root)
	}
}
