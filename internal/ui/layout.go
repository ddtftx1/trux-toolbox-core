// layout.go 提供内容区排布工具：可见窗口、左右截断、居中、叠加与归一化。
package ui

import "strings"

// VisibleWindow 返回 [start,end)，保证 height 行内能看到 cursor。
// total 为条目总数，height 为可见行数。
func VisibleWindow(total, height, cursor int) (int, int) {
	if total <= 0 || height <= 0 {
		return 0, 0
	}
	if height >= total {
		return 0, total
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= total {
		cursor = total - 1
	}
	start := cursor - height + 1
	if start < 0 {
		start = 0
	}
	if start+height > total {
		start = total - height
	}
	return start, start + height
}

// TruncateLeft 从左侧截断并加省略号，尽量保留尾部内容（用于路径显示）；
// 不拆分显示单元（组合字符、ZWJ 序列不会被截开）。
func TruncateLeft(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if Width(s) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	rs := []rune(s)
	clusters := splitClusters(rs)
	used := 0
	start := len(rs)
	for i := len(clusters) - 1; i >= 0; i-- {
		if used+clusters[i].width > width-1 {
			break
		}
		used += clusters[i].width
		start = clusters[i].start
	}
	return "…" + string(rs[start:])
}

// CenterLine 把单行文本在 width 列内水平居中。
func CenterLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = TruncateEllipsis(s, width)
	textWidth := Width(s)
	left := (width - textWidth) / 2
	if left < 0 {
		left = 0
	}
	return strings.Repeat(" ", left) + s
}

// PadLine 右侧补空格到 width 列；超宽时按显示宽度截断。
func PadLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = Truncate(s, width)
	return PadRight(s, width)
}

// NormalizeLines 把多行文本归一化为恰好 height 行、每行不超过 width 列：
// 不足补空行，超出截断。
func NormalizeLines(text string, width, height int) []string {
	if height <= 0 {
		return nil
	}
	source := strings.Split(text, "\n")
	lines := make([]string, height)
	for i := 0; i < height; i++ {
		if i < len(source) {
			lines[i] = Truncate(source[i], width)
		}
	}
	return lines
}

// OverlayLines 把 box 居中叠加到 base（长度 height）上，返回恰好 width 列的结果。
//
// 除被 box 覆盖的行外，base 中不含 ANSI 转义的行也会被归一化为恰好 width 列
// （超宽截断、不足补空格）；含 ANSI 的行原样保留——着色文本的宽度由调用方保证，
// 这里不做截断以免切断转义序列（SPEC U-03）。
func OverlayLines(base, box []string, width, height int) []string {
	if height <= 0 {
		return nil
	}
	lines := make([]string, height)
	copy(lines, base)
	covered := make([]bool, height)
	if len(box) > 0 {
		top := (height - len(box)) / 2
		if top < 0 {
			top = 0
		}
		for i := range box {
			y := top + i
			if y >= height {
				break
			}
			covered[y] = true
		}
	}
	for i := range lines {
		if covered[i] || strings.ContainsRune(lines[i], 0x1b) {
			continue
		}
		lines[i] = PadRight(Truncate(lines[i], width), width)
	}
	if len(box) == 0 {
		return lines
	}
	top := (height - len(box)) / 2
	if top < 0 {
		top = 0
	}
	for i, line := range box {
		y := top + i
		if y >= height {
			break
		}
		text := Truncate(line, width)
		textWidth := Width(text)
		left := (width - textWidth) / 2
		if left < 0 {
			left = 0
		}
		lines[y] = strings.Repeat(" ", left) + text + strings.Repeat(" ", width-textWidth-left)
	}
	return lines
}

// Box 用单线边框包住内容行，宽度为 width（含边框），超窄时退化为纯文本。
func Box(lines []string, width int) []string {
	if width < 4 {
		out := make([]string, len(lines))
		for i, line := range lines {
			out[i] = TruncateEllipsis(line, width)
		}
		return out
	}
	inner := width - 2
	out := make([]string, 0, len(lines)+2)
	out = append(out, "┌"+strings.Repeat("─", inner)+"┐")
	for _, line := range lines {
		out = append(out, "│"+PadRight(Truncate(line, inner), inner)+"│")
	}
	out = append(out, "└"+strings.Repeat("─", inner)+"┘")
	return out
}
