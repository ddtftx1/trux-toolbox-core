// buttonbar.go 提供可聚焦按钮栏：←→ 切换，Enter 触发（KEYMAP K-G-01）。
package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// styleButtonSelected 是当前按钮的样式（ANSI 256 色，U-09）。
var styleButtonSelected = lipgloss.NewStyle().
	Background(lipgloss.Color("12")).
	Foreground(lipgloss.Color("15"))

// ButtonBar 是一行按钮。
type ButtonBar struct {
	labels []string
	cursor int
}

const (
	// buttonBarSep 是按钮之间的分隔（两个空格）。
	buttonBarSep = "  "
	// buttonBarHidden 是窗口两侧「还有按钮被隐藏」的标记。
	buttonBarHidden = "…"
)

// NewButtonBar 用标签列表创建按钮栏。
func NewButtonBar(labels ...string) ButtonBar {
	return ButtonBar{labels: append([]string(nil), labels...)}
}

// Labels 返回按钮标签副本。
func (b ButtonBar) Labels() []string {
	return append([]string(nil), b.labels...)
}

// Cursor 返回当前焦点下标。
func (b ButtonBar) Cursor() int {
	return b.cursor
}

// SetCursor 设置焦点下标（越界时夹取）。
func (b *ButtonBar) SetCursor(index int) {
	if len(b.labels) == 0 {
		b.cursor = 0
		return
	}
	if index < 0 {
		index = 0
	}
	if index >= len(b.labels) {
		index = len(b.labels) - 1
	}
	b.cursor = index
}

// Update 处理 ←/→ 与 Enter；Enter 时返回 true 表示触发当前按钮。
func (b *ButtonBar) Update(msg tea.KeyMsg) bool {
	switch msg.String() {
	case "left":
		if len(b.labels) > 0 {
			b.cursor = (b.cursor - 1 + len(b.labels)) % len(b.labels)
		}
	case "right":
		if len(b.labels) > 0 {
			b.cursor = (b.cursor + 1) % len(b.labels)
		}
	case "enter":
		return len(b.labels) > 0
	}
	return false
}

// View 渲染按钮栏，保证不折行、宽度不超过 width，且焦点按钮可见。
//
// 实现要点：先在**纯文本**上计算可见窗口（必要时两端用省略号标记隐藏的按钮），
// 最后只对选中的那个按钮着色。绝不对已着色的字符串做宽度计算或 Truncate——
// 那会把 ANSI 转义序列从中间切断，导致颜色泄漏/终端状态损坏。
func (b ButtonBar) View(width int, focused bool) string {
	if width <= 0 || len(b.labels) == 0 {
		return ""
	}
	parts := make([]string, len(b.labels))
	for i, label := range b.labels {
		parts[i] = "[ " + label + " ]"
	}
	if joinedWidth(parts) <= width {
		return b.renderWindow(parts, 0, len(parts), focused)
	}

	cursor := b.cursor
	if cursor < 0 || cursor >= len(parts) {
		cursor = 0
	}
	// 单个按钮就超过 width：显示该按钮的截断文本（先截断、后着色）。
	if Width(parts[cursor]) > width {
		text := TruncateEllipsis(parts[cursor], width)
		if focused {
			return styleButtonSelected.Render(text)
		}
		return text
	}

	bestStart, bestEnd := cursor, cursor+1
	bestCount := 0
	bestBalance := 0
	for start := 0; start <= cursor; start++ {
		for end := cursor + 1; end <= len(parts); end++ {
			if windowWidth(parts, start, end) > width {
				break
			}
			count := end - start
			balance := (cursor - start) - (end - 1 - cursor)
			if balance < 0 {
				balance = -balance
			}
			if count > bestCount || (count == bestCount && balance < bestBalance) {
				bestStart, bestEnd = start, end
				bestCount, bestBalance = count, balance
			}
		}
	}
	if bestCount == 0 {
		// 连「单个按钮 + 两侧隐藏标记」都放不下：退化为截断的焦点按钮。
		text := TruncateEllipsis(parts[cursor], width)
		if focused {
			return styleButtonSelected.Render(text)
		}
		return text
	}
	return b.renderWindow(parts, bestStart, bestEnd, focused)
}

// renderWindow 渲染 [start,end) 区间的按钮；两端被隐藏时加省略号标记。
//
// 先在纯文本上拼接，只对选中按钮单独着色（着色后不再做任何截断）。
func (b ButtonBar) renderWindow(parts []string, start, end int, focused bool) string {
	var out strings.Builder
	if start > 0 {
		out.WriteString(buttonBarHidden)
		out.WriteString(" ")
	}
	cursor := b.cursor
	if cursor < 0 || cursor >= len(parts) {
		cursor = 0
	}
	for i := start; i < end; i++ {
		if i > start {
			out.WriteString(buttonBarSep)
		}
		if focused && i == cursor {
			out.WriteString(styleButtonSelected.Render(parts[i]))
		} else {
			out.WriteString(parts[i])
		}
	}
	if end < len(parts) {
		out.WriteString(" ")
		out.WriteString(buttonBarHidden)
	}
	return out.String()
}

// windowWidth 返回 [start,end) 窗口（含隐藏标记）的纯文本显示宽度。
func windowWidth(parts []string, start, end int) int {
	width := 0
	for i := start; i < end; i++ {
		if i > start {
			width += Width(buttonBarSep)
		}
		width += Width(parts[i])
	}
	if start > 0 {
		width += Width(buttonBarHidden) + 1
	}
	if end < len(parts) {
		width += 1 + Width(buttonBarHidden)
	}
	return width
}

// joinedWidth 返回全部按钮按分隔符拼接后的纯文本显示宽度。
func joinedWidth(parts []string) int {
	width := 0
	for i, part := range parts {
		if i > 0 {
			width += Width(buttonBarSep)
		}
		width += Width(part)
	}
	return width
}
