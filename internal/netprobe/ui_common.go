// ui_common.go 提供 Ping/DNS 两个同构模块共享的选项行渲染、焦点轮转与数值格式化。
package netprobe

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 样式只使用 ANSI 256 色（SPEC U-09）。
var (
	styleFocus = lipgloss.NewStyle().
		Background(lipgloss.Color("12")).
		Foreground(lipgloss.Color("15"))
)

// focusMarker 是焦点行前缀（显示宽度 2）。
const focusMarker = "› "

// normalMarker 是非焦点行前缀（显示宽度 2）。
const normalMarker = "  "

// padLabel 把标签按显示宽度补空格并加上冒号。
func padLabel(label string, labelWidth int) string {
	padding := labelWidth - ui.Width(label)
	if padding < 0 {
		padding = 0
	}
	return label + strings.Repeat(" ", padding) + ": "
}

// labelsWidth 返回一组标签中最大的显示宽度。
func labelsWidth(labels ...string) int {
	width := 0
	for _, label := range labels {
		if w := ui.Width(label); w > width {
			width = w
		}
	}
	return width
}

// optionLine 渲染一行「标签: 取值」，整行宽度不超过 width。
func optionLine(label, value string, labelWidth int, focused bool, width int) string {
	marker := normalMarker
	if focused {
		marker = focusMarker
	}
	line := ui.PadLine(marker+padLabel(label, labelWidth)+value, width)
	if focused {
		return styleFocus.Render(line)
	}
	return line
}

// inputLine 渲染一行「标签: 输入框」，焦点内显示光标。
//
// SPEC U-04a：空输入框的占位文案必须 Faint 且保留光标，统一走
// ui.Input.ViewWithPlaceholder（内部「先截断纯文本、再套 Faint」，保证 40 列等
// 窄屏不越界）。该函数返回的占位内容含 ANSI，不能再被量宽或截断，
// 因此这里按已知可见宽度手工补空格，而不是用 ui.PadLine 处理样式串。
func inputLine(label string, input ui.Input, focused bool, placeholder string, labelWidth, width int) string {
	marker := normalMarker
	if focused {
		marker = focusMarker
	}
	prefix := marker + padLabel(label, labelWidth)
	if width <= 0 {
		return ""
	}
	prefixWidth := ui.Width(prefix)
	if prefixWidth >= width {
		// 窄屏连「标签: 」都放不下时退化为截断的纯文本标签。
		return ui.TruncateEllipsis(prefix, width)
	}
	available := width - ui.Width(prefix)
	if input.Empty() {
		// 占位文案是本地常量，仍先净化以防将来引入外部来源。
		cleanPlaceholder := ui.Sanitize(placeholder)
		content := input.ViewWithPlaceholder(available, cleanPlaceholder)
		// 可见宽度 = 1 列光标 + 占位文案（最多 available-1 列）。
		visible := 1 + ui.Width(cleanPlaceholder)
		if visible > available {
			visible = available
		}
		line := prefix + content
		padding := width - prefixWidth - visible
		if padding < 0 {
			padding = 0
		}
		if focused {
			// 占位文案内部带 Faint 重置序列，会把焦点底色截断在占位文案末尾；
			// 因此尾部补白单独套一次焦点样式，保证整行高亮连续。
			styled := styleFocus.Render(line)
			if padding > 0 {
				styled += styleFocus.Render(strings.Repeat(" ", padding))
			}
			return styled
		}
		return line + strings.Repeat(" ", padding)
	}
	var content string
	if focused {
		// 主机名/自定义服务器等可能来自外部输入或粘贴，进入 View 前必须净化。
		content = ui.Sanitize(input.View(available))
	} else {
		content = ui.Truncate(ui.Sanitize(input.Value()), available)
	}
	line := ui.PadLine(prefix+content, width)
	if focused {
		return styleFocus.Render(line)
	}
	return line
}

// separatorLine 返回整行分隔线。
func separatorLine(width int) string {
	if width <= 0 {
		return ""
	}
	return strings.Repeat("─", width)
}

// renderResultArea 取结果尾部填满 height 行（自动滚到底），并保证每行不超过 width。
func renderResultArea(lines []string, width, height int) []string {
	if height <= 0 {
		return nil
	}
	if len(lines) > height {
		lines = lines[len(lines)-height:]
	}
	out := make([]string, 0, height)
	for _, line := range lines {
		// DNS 应答/错误/服务器名等来自网络，渲染前统一净化控制字符。
		out = append(out, ui.TruncateEllipsis(ui.Sanitize(line), width))
	}
	for len(out) < height {
		out = append(out, "")
	}
	return out
}

// cycleIndex 在 [0,total) 内循环移动光标。
func cycleIndex(current, total, delta int) int {
	if total <= 0 {
		return 0
	}
	return ((current+delta)%total + total) % total
}

// formatRTT 把耗时格式化为毫秒（>=1s 用秒）。
func formatRTT(duration time.Duration) string {
	if duration <= 0 {
		return "0.0ms"
	}
	if duration >= time.Second {
		return fmt.Sprintf("%.2fs", duration.Seconds())
	}
	return fmt.Sprintf("%.1fms", float64(duration)/float64(time.Millisecond))
}

// formatPercent 把 0..1 的比例格式化为百分比，整数不显示小数。
func formatPercent(rate float64) string {
	percent := rate * 100
	if math.Abs(percent-math.Round(percent)) < 0.05 {
		return fmt.Sprintf("%.0f%%", percent)
	}
	return fmt.Sprintf("%.1f%%", percent)
}

// formatElapsed 把耗时格式化为整数毫秒。
func formatElapsed(duration time.Duration) string {
	if duration < 0 {
		duration = 0
	}
	if duration < time.Millisecond {
		return "<1ms"
	}
	return fmt.Sprintf("%dms", duration.Milliseconds())
}
