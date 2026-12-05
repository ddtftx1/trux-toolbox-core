// buttons_test.go 覆盖 KEYMAP K-DL-01 的按钮栏「返回」按钮、Hints 与窄屏焦点可见性。
package download

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// ansiPattern 用于剥离按钮栏的 256 色样式序列后测量显示宽度。
var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

// stripANSI 去掉 ANSI SGR 序列。
func stripANSI(text string) string {
	return ansiPattern.ReplaceAllString(text, "")
}

// forceANSI256 让 lipgloss 在测试进程里按真机 256 色渲染（离屏默认 Ascii 会隐藏 ANSI 问题）。
func forceANSI256(t *testing.T) {
	t.Helper()
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
}

// TestButtonBarIncludesBack 验证按钮栏顺序符合 K-DL-01（返回在最后）。
func TestButtonBarIncludesBack(t *testing.T) {
	model := New(Options{HomeDir: t.TempDir()})
	want := []string{ButtonAdd, ButtonToggle, ButtonCancel, ButtonClearDone, ButtonLogFull, ButtonBack}
	got := model.buttons.Labels()
	if len(got) != len(want) {
		t.Fatalf("按钮数量 = %d，期望 %d：%v", len(got), len(want), got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("第 %d 个按钮 = %q，期望 %q（顺序需与 K-DL-01 一致）", index, got[index], want[index])
		}
	}
}

// TestBackButtonTriggersBackToMenu 验证「返回」按钮 Enter 触发 ui.BackToMenu。
func TestBackButtonTriggersBackToMenu(t *testing.T) {
	model := New(Options{HomeDir: t.TempDir()})
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	// 空列表按 ↓ 进入按钮栏，再把焦点移到最后一个「返回」。
	if _, _ = model.Update(tea.KeyMsg{Type: tea.KeyDown}); model.focus != focusButtons {
		t.Fatalf("空列表按 ↓ 应进入按钮栏，实际 focus=%v", model.focus)
	}
	model.buttons.SetCursor(buttonBack)
	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("「返回」按钮 Enter 应返回命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("期望 ui.BackToMenuMsg，实际 %T", cmd())
	}
}

// TestEscStillReturnsToMenu 验证 Esc 行为保持不变。
func TestEscStillReturnsToMenu(t *testing.T) {
	model := New(Options{HomeDir: t.TempDir()})
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	model.focus = focusButtons
	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("Esc 应返回主菜单命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("期望 ui.BackToMenuMsg，实际 %T", cmd())
	}
}

// TestBackButtonPausesRunningTasks 验证「返回」按钮离开前会暂停运行中任务并保留临时文件。
func TestBackButtonPausesRunningTasks(t *testing.T) {
	content := testContent(2 * 1024 * 1024)
	server := newTestFileServer(t, content)
	server.setThrottle(5 * time.Millisecond)
	model := New(Options{HomeDir: t.TempDir()})
	task, err := model.engine.Add(server.URL("/back.bin"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	model.refresh()
	model.engine.Start(task.ID)
	waitDonePositive(t, model.engine, task.ID, 10*time.Second)

	model.focus = focusButtons
	model.buttons.SetCursor(buttonBack)
	if _, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Fatal("「返回」按钮应返回主菜单命令")
	}
	waitStatus(t, model.engine, task.ID, StatusPaused, 10*time.Second)
	paused, _ := model.engine.Task(task.ID)
	if _, ok := fileSize(partPath(paused.Dest)); !ok {
		t.Fatal("「返回」后应保留 .truxpart 供续传")
	}
}

// TestButtonHintsMentionBack 验证按钮栏 Hints 已随「返回」按钮更新。
func TestButtonHintsMentionBack(t *testing.T) {
	model := New(Options{HomeDir: t.TempDir()})
	model.focus = focusButtons
	hints := model.Hints()
	if len(hints) != len(hintsButtons) {
		t.Fatalf("按钮栏 Hints 数量 = %d，期望 %d", len(hints), len(hintsButtons))
	}
	found := false
	for _, hint := range hints {
		if strings.Contains(hint.Desc, "返回") {
			found = true
		}
	}
	if !found {
		t.Fatalf("按钮栏 Hints 应说明「返回」：%+v", hints)
	}
}

// TestButtonBarFocusVisibleOnNarrowScreens 验证 45/52 列窄屏下焦点按钮（返回）可见且不折行。
func TestButtonBarFocusVisibleOnNarrowScreens(t *testing.T) {
	forceANSI256(t)
	for _, width := range []int{45, 52} {
		const height = 20
		model := New(Options{HomeDir: t.TempDir()})
		model.Update(tea.WindowSizeMsg{Width: width, Height: height})
		model.focus = focusButtons
		model.buttons.SetCursor(buttonBack)
		view := model.View()

		lines := strings.Split(view, "\n")
		if len(lines) != height {
			t.Fatalf("宽 %d：View 行数 = %d，期望 %d", width, len(lines), height)
		}
		footerFocused := false
		for index, line := range lines {
			stripped := stripANSI(line)
			if strings.Contains(stripped, "\x1b") {
				t.Fatalf("宽 %d 第 %d 行截断破坏了 ANSI 序列：%q", width, index+1, line)
			}
			if got := ui.Width(stripped); got > width {
				t.Fatalf("宽 %d 第 %d 行显示宽度 = %d，超过列宽：%q", width, index+1, got, stripped)
			}
			if strings.Contains(stripped, "[ "+ButtonBack+" ]") {
				footerFocused = true
				// 着色不得改变可见文本：剥掉 ANSI 后行内仍应有完整按钮文本。
				if !strings.Contains(stripped, "…") && strings.Count(stripped, "[ ") < 1 {
					t.Fatalf("宽 %d：按钮栏可见文本异常：%q", width, stripped)
				}
			}
		}
		if !footerFocused {
			t.Fatalf("宽 %d：焦点在「返回」按钮时必须可见，View：\n%s", width, view)
		}

		// 强制 ANSI 下焦点按钮必须带样式（且样式未破坏其他行）。
		footer := footerLineOf(model.View())
		if footer == "" {
			t.Fatalf("宽 %d：找不到含「返回」的按钮栏行：\n%s", width, view)
		}
		if !strings.Contains(footer, "\x1b[") {
			t.Fatalf("宽 %d：焦点在「返回」时应有选中样式，实际行 %q", width, footer)
		}
		if plain := stripANSI(footer); !strings.Contains(plain, "[ "+ButtonBack+" ]") {
			t.Fatalf("宽 %d：焦点「返回」按钮文本被破坏：%q", width, plain)
		}
	}
}

// footerLineOf 返回 View 里包含按钮文本的行。
func footerLineOf(view string) string {
	for _, line := range strings.Split(view, "\n") {
		plain := stripANSI(line)
		if strings.Contains(plain, "[ ") && strings.Contains(plain, ButtonBack) {
			return line
		}
	}
	return ""
}
