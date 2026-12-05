// render.go 提供文件管理器各屏共用的行级渲染工具：行语义、选择行、进度条、
// 居中、边框与叠加（U-02/U-03/U-04/U-05）。
//
// 各行以纯文本构建（测试按 ui.Width 断言宽度），颜色样式在 View 中统一套用。
package files

import (
	"strings"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// rowKind 标记一行的语义，View 据此套用样式。
type rowKind int

const (
	// rowNormal 是普通行。
	rowNormal rowKind = iota
	// rowCursor 是当前光标行（高亮）。
	rowCursor
	// rowFaint 是灰显行（如 EOF、不可用位置项）。
	rowFaint
	// rowError 是错误/警告行（红字）。
	rowError
	// rowSuccess 是成功行（绿字）。
	rowSuccess
	// rowTitle 是标题行（加粗）。
	rowTitle
	// rowUnavailable 是 U-04 不可用项行：红色 "* " 前缀 + 灰显正文。
	rowUnavailable
	// rowUnavailableCursor 是聚焦中的 U-04 不可用项行（保留前缀与高亮）。
	rowUnavailableCursor
)

// viewRow 是一行待渲染文本及其语义。
type viewRow struct {
	text string
	kind rowKind
}

// blankRows 返回 height 行空行。
func blankRows(height int) []viewRow {
	if height <= 0 {
		return nil
	}
	rows := make([]viewRow, height)
	return rows
}

// fitRows 把 rows 收敛为恰好 height 行，每行显示宽度不超过 width（U-03, U-10）。
func fitRows(rows []viewRow, width, height int) []viewRow {
	if height <= 0 {
		return nil
	}
	base := make([]viewRow, height)
	for i := range base {
		if i < len(rows) {
			base[i] = rows[i]
		}
	}
	for i := range base {
		// 所有屏幕行在渲染前统一净化：文件名/路径/错误文案可能含 C0/C1 控制
		// 字符或 ESC 序列，直接输出会破坏行数/列宽甚至注入终端控制序列。
		// U-04 不可用项由渲染层额外加 2 列的红色 "* " 前缀，这里预留宽度，
		// 保证「先截断后着色」后整行仍不超过终端宽。
		textWidth := width
		if base[i].kind == rowUnavailable || base[i].kind == rowUnavailableCursor {
			textWidth = width - unavailableMarkWidth
		}
		base[i].text = padDisplay(ui.Sanitize(base[i].text), textWidth)
	}
	return base
}

// renderChoiceRow 渲染一行可聚焦选项（详情页按钮/弹窗按钮）：当前项前加 "> " 标记。
//
// 窄屏放不下全部选项时，围绕当前项横向滚动并加省略号，保证焦点项始终可见。
func renderChoiceRow(labels []string, focus int, focused bool, width int) string {
	if width <= 0 {
		return ""
	}
	if len(labels) == 0 {
		return padDisplay("", width)
	}
	parts := make([]string, len(labels))
	for i, label := range labels {
		text := "[ " + ui.Sanitize(label) + " ]"
		if focused && i == focus {
			text = "> " + text
		}
		parts[i] = text
	}
	focus = wrapIndex(focus, len(parts))
	const separator = "  "
	window := func(start, end int) string {
		text := strings.Join(parts[start:end], separator)
		if start > 0 {
			text = "… " + text
		}
		if end < len(parts) {
			text = text + " …"
		}
		return text
	}
	full := strings.Join(parts, separator)
	if ui.Width(full) <= width {
		return padDisplay(full, width)
	}
	bestStart, bestEnd := focus, focus+1
	bestCount := 1
	for start := 0; start <= focus; start++ {
		for end := focus + 1; end <= len(parts); end++ {
			if ui.Width(window(start, end)) > width {
				continue
			}
			if end-start > bestCount {
				bestCount = end - start
				bestStart, bestEnd = start, end
			}
		}
	}
	return padDisplay(ui.TruncateEllipsis(window(bestStart, bestEnd), width), width)
}

// fieldLine 渲染「标签 + 值」的详情页字段行，标签按显示宽度对齐。
func fieldLine(label, value string, labelWidth, width int) string {
	return padDisplay(ui.PadRight(ui.Sanitize(label), labelWidth)+ui.Sanitize(value), width)
}

// boxLines 用单线边框包住内容行；width 不足时退化为纯文本（不画边框）。
func boxLines(content []viewRow, width int) []viewRow {
	if width < 8 || len(content) == 0 {
		rows := make([]viewRow, len(content))
		for i, item := range content {
			rows[i] = viewRow{text: ui.TruncateEllipsis(ui.Sanitize(item.text), width), kind: item.kind}
		}
		return rows
	}
	inner := 0
	for _, item := range content {
		if w := ui.Width(ui.Sanitize(item.text)); w > inner {
			inner = w
		}
	}
	inner += 2
	if inner+2 > width {
		inner = width - 2
	}
	rows := make([]viewRow, 0, len(content)+2)
	rows = append(rows, viewRow{text: "┌" + strings.Repeat("─", inner) + "┐"})
	for _, item := range content {
		text := padDisplay(ui.Sanitize(item.text), inner)
		rows = append(rows, viewRow{text: "│" + text + "│", kind: item.kind})
	}
	rows = append(rows, viewRow{text: "└" + strings.Repeat("─", inner) + "┘"})
	return rows
}

// overlayRows 把 box 居中叠加到 base 上，仍返回恰好 height 行、每行 width 列。
func overlayRows(base, box []viewRow, width, height int) []viewRow {
	if height <= 0 {
		return nil
	}
	rows := make([]viewRow, height)
	copy(rows, base)
	if len(box) == 0 {
		return rows
	}
	top := (height - len(box)) / 2
	if top < 0 {
		top = 0
	}
	for i, item := range box {
		y := top + i
		if y >= height {
			break
		}
		text := ui.Truncate(ui.Sanitize(item.text), width)
		textWidth := ui.Width(text)
		left := (width - textWidth) / 2
		if left < 0 {
			left = 0
		}
		rows[y] = viewRow{
			text: padDisplay(strings.Repeat(" ", left)+text, width),
			kind: item.kind,
		}
	}
	return rows
}

// progressBarChars 是进度条使用的填充/空白字符。
const (
	barFilled = "█"
	barEmpty  = "░"
)

// progressBar 渲染确定进度条；ratio<0 表示不确定进度（用 phase 做游标动画）。
func progressBar(ratio float64, phase, width int, label string) string {
	if width <= 0 {
		return ""
	}
	label = ui.Sanitize(label)
	if ratio < 0 {
		return indeterminateBar(phase, width, label)
	}
	return ui.RenderProgress(ratio, label, width)
}

// indeterminateBar 渲染不确定进度条（长任务总量未知时使用，U-05）。
func indeterminateBar(phase, width int, label string) string {
	if width <= 0 {
		return ""
	}
	labelPart := ""
	if label != "" {
		labelPart = "  " + label
	}
	barWidth := width - ui.Width(labelPart) - 2
	if barWidth < 4 {
		labelPart = ""
		barWidth = width - 2
	}
	if barWidth < 4 {
		return ui.TruncateEllipsis(label, width)
	}
	block := 6
	if block > barWidth {
		block = barWidth
	}
	span := barWidth - block
	pos := 0
	if span > 0 {
		pos = phase % (span + 1)
		if pos < 0 {
			pos = 0
		}
	}
	bar := strings.Repeat(barEmpty, pos) + strings.Repeat(barFilled, block) +
		strings.Repeat(barEmpty, barWidth-pos-block)
	return padDisplay("["+bar+"]"+labelPart, width)
}

// splitLines 把多行文本按 "\n" 拆开（用于错误 stderr 尾部展示）。
func splitLines(text string) []string {
	return strings.Split(strings.TrimRight(text, "\n"), "\n")
}
