// buttonbar_test.go 覆盖按钮栏的左右循环与触发语义。
package ui

import (
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestButtonBarNavigation(t *testing.T) {
	t.Parallel()
	bar := NewButtonBar("复制", "剪切", "粘贴")
	if bar.Cursor() != 0 {
		t.Fatalf("初始焦点 = %d", bar.Cursor())
	}
	bar.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if bar.Cursor() != 2 {
		t.Fatalf("左移应循环到末项，得到 %d", bar.Cursor())
	}
	bar.Update(tea.KeyMsg{Type: tea.KeyRight})
	if bar.Cursor() != 0 {
		t.Fatalf("右移应循环回首项，得到 %d", bar.Cursor())
	}
	if !bar.Update(tea.KeyMsg{Type: tea.KeyEnter}) {
		t.Fatal("Enter 应触发按钮")
	}
	if bar.Update(tea.KeyMsg{Type: tea.KeyDown}) {
		t.Fatal("其他按键不应触发按钮")
	}
}

// TestButtonBarViewWidth 按钮栏宽度契约：可见宽度不超过 width，焦点按钮按宽度
// 完整可见或用省略号截断，且着色不改变可见文本。
//
// 注意：不能在可能含着色（如外部 CLICOLOR_FORCE=1 强制颜色）的环境下直接用
// Width 量原始输出——Width 只面向纯文本；这里先剥掉完整 SGR 再断言可见宽度。
func TestButtonBarViewWidth(t *testing.T) {
	t.Parallel()
	bar := NewButtonBar("重新测速", "备份与回滚", "刷新列表", "返回")
	parts := buttonParts(bar.Labels())
	for _, width := range []int{10, 30, 80} {
		got := bar.View(width, true)
		visible := stripSGR(got)
		if strings.Contains(visible, "\x1b") {
			t.Fatalf("width=%d 残留未闭合 ANSI 序列: %q", width, got)
		}
		if w := Width(visible); w > width {
			t.Fatalf("width=%d 可见宽度 %d 超限: %q", width, w, visible)
		}
		if visible == "" {
			t.Fatalf("width=%d 渲染不应为空", width)
		}
		// 着色不得改变可见文本：剥色后应与未聚焦渲染一致。
		if plain := bar.View(width, false); visible != plain {
			t.Fatalf("width=%d 着色改变可见文本: %q vs %q", width, visible, plain)
		}
		if width >= Width(parts[0]) {
			if !strings.Contains(visible, parts[0]) {
				t.Fatalf("width=%d 焦点按钮不可见: %q", width, visible)
			}
		} else if !strings.Contains(visible, "…") {
			t.Fatalf("width=%d 极窄屏应以省略号截断焦点按钮: %q", width, visible)
		}
	}
}

func TestVisibleWindow(t *testing.T) {
	t.Parallel()
	cases := []struct {
		total, height, cursor int
		wantStart, wantEnd    int
	}{
		{8, 10, 0, 0, 8},
		{20, 5, 0, 0, 5},
		{20, 5, 10, 6, 11},
		{20, 5, 19, 15, 20},
		{0, 5, 0, 0, 0},
	}
	for _, tc := range cases {
		start, end := VisibleWindow(tc.total, tc.height, tc.cursor)
		if start != tc.wantStart || end != tc.wantEnd {
			t.Fatalf("VisibleWindow(%d,%d,%d) = [%d,%d), 期望 [%d,%d)",
				tc.total, tc.height, tc.cursor, start, end, tc.wantStart, tc.wantEnd)
		}
	}
}

func TestLayoutHelpers(t *testing.T) {
	t.Parallel()
	if got := TruncateLeft("/data/data/com.termux/files/home", 12); Width(got) > 12 {
		t.Fatalf("TruncateLeft 超宽: %q", got)
	}
	got := TruncateLeft("abcdefghij", 5)
	if got != "…ghij" {
		t.Fatalf("TruncateLeft = %q", got)
	}
	if Width(CenterLine("中文", 10)) > 10 {
		t.Fatal("CenterLine 超宽")
	}
	if got := PadLine("中", 4); Width(got) != 4 {
		t.Fatalf("PadLine 宽度 = %d", Width(got))
	}
	lines := NormalizeLines("a\nbb", 3, 4)
	if len(lines) != 4 || lines[2] != "" || lines[3] != "" {
		t.Fatalf("NormalizeLines = %#v", lines)
	}
	over := OverlayLines([]string{"aaaaaa", "bbbbbb", "cccccc"}, []string{"框"}, 6, 3)
	if len(over) != 3 {
		t.Fatalf("OverlayLines 行数 = %d", len(over))
	}
	for _, line := range over {
		if Width(line) > 6 {
			t.Fatalf("OverlayLines 超宽: %q", line)
		}
	}
	box := Box([]string{"退出?"}, 10)
	for _, line := range box {
		if Width(line) > 10 {
			t.Fatalf("Box 超宽: %q", line)
		}
	}
}

// sgrRe 匹配完整的 SGR（ANSI 颜色）序列。
var sgrRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// forceANSI256 让 lipgloss 在测试进程里按真机 256 色渲染（离屏测试默认是 Ascii，
// 会隐藏 ANSI 问题），测试结束恢复。
func forceANSI256(t *testing.T) {
	t.Helper()
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
}

// stripSGR 去掉完整 SGR 序列，返回可见文本。
func stripSGR(s string) string { return sgrRe.ReplaceAllString(s, "") }

// buttonParts 返回按钮栏的纯文本按钮文本，供可见性断言使用。
func buttonParts(labels []string) []string {
	parts := make([]string, len(labels))
	for i, label := range labels {
		parts[i] = "[ " + label + " ]"
	}
	return parts
}

// TestButtonBarFocusVisible 覆盖真机常见宽度与全部焦点：焦点按钮必须完整可见，
// 输出可见宽度不超过 width（ANSI 不计列）。
func TestButtonBarFocusVisible(t *testing.T) {
	forceANSI256(t)
	bars := map[string][]string{
		"files":    {"复制", "剪切", "粘贴", "删除", "新建", "多选", "位置", "排序", "关于"},
		"download": {"新增", "开始/暂停", "取消", "清除已完成", "日志全屏"},
		"mirror":   {"重新测速", "备份与回滚", "刷新列表", "返回"},
	}
	for name, labels := range bars {
		parts := buttonParts(labels)
		bar := NewButtonBar(labels...)
		for _, width := range []int{40, 45, 52, 80} {
			for cursor := range labels {
				bar.SetCursor(cursor)
				got := bar.View(width, true)
				visible := stripSGR(got)
				if w := Width(visible); w > width {
					t.Fatalf("%s width=%d cursor=%d 可见宽度 %d 超限: %q", name, width, cursor, w, visible)
				}
				if !strings.Contains(visible, parts[cursor]) {
					t.Fatalf("%s width=%d cursor=%d 焦点按钮 %q 不可见: %q", name, width, cursor, parts[cursor], visible)
				}
			}
		}
	}
}

// TestButtonBarANSINotBroken 扫描宽度 1..120 × 全部焦点：
// 去掉完整 SGR 后不得残留 ESC（截断不得发生在转义序列内部），且可见宽度不超限。
func TestButtonBarANSINotBroken(t *testing.T) {
	forceANSI256(t)
	labels := []string{"复制", "剪切", "粘贴", "删除", "新建", "多选", "位置", "排序", "关于"}
	bar := NewButtonBar(labels...)
	for cursor := range labels {
		bar.SetCursor(cursor)
		for width := 1; width <= 120; width++ {
			got := bar.View(width, true)
			rest := stripSGR(got)
			if strings.Contains(rest, "\x1b") {
				t.Fatalf("cursor=%d width=%d 截断破坏 ANSI 序列: %q", cursor, width, got)
			}
			if w := Width(rest); w > width {
				t.Fatalf("cursor=%d width=%d 可见宽度 %d 超限: %q", cursor, width, w, rest)
			}
			// 着色不得改变可见文本：剥掉 ANSI 后应与未聚焦渲染完全一致。
			if plain := bar.View(width, false); rest != plain {
				t.Fatalf("cursor=%d width=%d 着色改变了可见文本: %q vs %q", cursor, width, rest, plain)
			}
		}
	}
}

// TestButtonBarNoANSIWhenNotFocused 未聚焦时不输出 ANSI。
func TestButtonBarNoANSIWhenNotFocused(t *testing.T) {
	forceANSI256(t)
	bar := NewButtonBar("复制", "剪切", "粘贴")
	for _, width := range []int{10, 30, 80} {
		if got := bar.View(width, false); strings.Contains(got, "\x1b") {
			t.Fatalf("width=%d 未聚焦时不应含着色序列: %q", width, got)
		}
	}
}

// TestButtonBarNarrowFallback 极窄屏（单个按钮都放不下）也要显示焦点按钮的截断文本。
func TestButtonBarNarrowFallback(t *testing.T) {
	forceANSI256(t)
	bar := NewButtonBar("备份与回滚", "刷新列表")
	for _, width := range []int{1, 3, 8, 12, 15} {
		for cursor := 0; cursor < 2; cursor++ {
			bar.SetCursor(cursor)
			got := bar.View(width, true)
			visible := stripSGR(got)
			if w := Width(visible); w > width {
				t.Fatalf("width=%d cursor=%d 超宽 %d: %q", width, cursor, w, visible)
			}
			if visible == "" {
				t.Fatalf("width=%d cursor=%d 不应为空", width, cursor)
			}
			if strings.Contains(visible, "\x1b") {
				t.Fatalf("width=%d cursor=%d 残留 ESC: %q", width, cursor, got)
			}
		}
	}
}
