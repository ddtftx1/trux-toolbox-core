// model_test.go 验证下载模块的共享 UI 契约：View 尺寸、Esc 返回主菜单、
// 未授权存储提示、新增 URL 流程与日志全屏切换。
package download

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// TestModelViewBounds 验证 View 行数不超过内容区高度、每行不超过宽度。
func TestModelViewBounds(t *testing.T) {
	model := New(Options{HomeDir: t.TempDir()})
	sizes := [][2]int{{80, 24}, {40, 12}, {20, 6}, {120, 40}, {60, 3}, {8, 2}}
	for _, size := range sizes {
		model.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		lines := strings.Split(model.View(), "\n")
		if len(lines) != size[1] {
			t.Fatalf("尺寸 %dx%d：View 行数 %d", size[0], size[1], len(lines))
		}
		for index, line := range lines {
			if ui.Width(line) > size[0] {
				t.Fatalf("尺寸 %dx%d 第 %d 行宽 %d 超过限制：%q", size[0], size[1], index, ui.Width(line), line)
			}
		}
	}

	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(model.View(), "未授权存储") {
		t.Fatalf("未授权存储时应提示，实际 View：\n%s", model.View())
	}
}

// TestModelEscReturnsToMenu 验证模块根 Esc 返回主菜单。
func TestModelEscReturnsToMenu(t *testing.T) {
	model := New(Options{HomeDir: t.TempDir()})
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	_, command := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if command == nil {
		t.Fatal("Esc 应返回命令")
	}
	if _, ok := command().(ui.BackToMenuMsg); !ok {
		t.Fatalf("期望 ui.BackToMenuMsg，实际 %T", command())
	}
}

// TestModelAddURLFlow 验证按钮栏「新增」→ 输入 URL → Enter 提交。
func TestModelAddURLFlow(t *testing.T) {
	model := New(Options{HomeDir: t.TempDir()})
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	model.Update(tea.KeyMsg{Type: tea.KeyDown})
	model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !model.adding {
		t.Fatal("「新增」后应进入输入状态")
	}
	url := "http://example.com/files/demo.bin"
	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(url)})
	model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if model.adding {
		t.Fatal("Enter 提交后应退出输入状态")
	}
	if len(model.tasks) != 1 {
		t.Fatalf("应添加 1 个任务，实际 %d", len(model.tasks))
	}
	if model.tasks[0].Status != StatusPending {
		t.Fatalf("新任务应为 Pending，实际 %v", model.tasks[0].Status)
	}

	model.logFull = true
	if lines := strings.Split(model.View(), "\n"); len(lines) != 24 {
		t.Fatalf("日志全屏时 View 行数应为 24，实际 %d", len(lines))
	}
	model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if model.logFull {
		t.Fatal("日志全屏 Esc 应返回列表")
	}
}
