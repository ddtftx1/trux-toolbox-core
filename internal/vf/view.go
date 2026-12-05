// view.go 渲染校验文件模块的各个屏幕（U-01/U-02/U-03，VF-02/VF-04/VF-05）。
package vf

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/ddtftx1/trux-toolbox-core/internal/files"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 样式只使用 ANSI 256 色（SPEC U-09）。
var (
	styleSuccess = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	styleError   = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	styleFaint   = lipgloss.NewStyle().Faint(true)
)

// View 渲染当前屏幕，保证恰好 height 行、每行不超过 width 列（U-03）。
func (m *Model) View() string {
	width, height := m.width, m.height
	if width <= 0 {
		width = defaultWidth
	}
	if height <= 0 {
		height = defaultHeight
	}
	// 选择模式直接复用文件管理器的渲染（它已按转发尺寸保证行数/宽度）。
	if m.screen == screenPicker && m.picker != nil {
		return m.picker.View()
	}
	var lines []string
	switch m.screen {
	case screenInput:
		lines = m.renderInput(width)
	case screenAlgorithm:
		lines = m.renderAlgorithm(width)
	case screenExpected:
		lines = m.renderExpected(width)
	case screenProgress:
		lines = m.renderProgress(width)
	case screenResult:
		lines = m.renderResult(width)
	default:
		lines = m.renderChoice(width)
	}
	return joinScreenLines(lines, width, height)
}

// joinScreenLines 把内容行收敛为恰好 height 行、每行不超过 width 列。
//
// 含 ANSI 着色的行不再做宽度截断（着色前已按纯文本保证宽度），避免切断转义序列。
func joinScreenLines(lines []string, width, height int) string {
	if height <= 0 {
		return ""
	}
	if len(lines) > height {
		// 先尝试去掉空行再收敛：小高度下仍能完整显示哈希等关键字段。
		compact := make([]string, 0, len(lines))
		for _, line := range lines {
			if line == "" {
				continue
			}
			compact = append(compact, line)
		}
		if len(compact) > height {
			// 仍放不下：保留最后一行（按钮/操作行），丢弃中间多余内容。
			compact = append(append([]string(nil), compact[:height-1]...), compact[len(compact)-1])
		}
		lines = compact
	}
	out := make([]string, height)
	for i := 0; i < height; i++ {
		if i >= len(lines) {
			continue
		}
		line := lines[i]
		if !strings.ContainsRune(line, 0x1b) {
			line = ui.Truncate(line, width)
		}
		out[i] = line
	}
	return strings.Join(out, "\n")
}

// renderChoice 渲染「选择方式」屏（K-VF-01）。
func (m *Model) renderChoice(width int) []string {
	lines := []string{
		ui.TruncateEllipsis(choiceTitle, width),
		styleFaint.Render(ui.TruncateEllipsis(choiceSubtitle, width)),
		"",
	}
	for index, label := range choiceLabels() {
		marker := emptyMarker
		if index == m.choiceCursor {
			marker = cursorMarker
		}
		lines = append(lines, ui.Truncate(marker+label, width))
	}
	lines = append(lines, m.algoHintLines(width)...)
	return lines
}

// renderInput 渲染手打路径屏（K-VF-02）。
func (m *Model) renderInput(width int) []string {
	lines := []string{
		ui.TruncateEllipsis(inputTitle, width),
		"",
		ui.InputLine(inputPathLbl, m.input, width),
	}
	lines = append(lines, m.noticeLines(width)...)
	return lines
}

// renderAlgorithm 渲染算法选择屏（多算法时才进入）。
func (m *Model) renderAlgorithm(width int) []string {
	lines := []string{ui.TruncateEllipsis(algorithmTitle, width), ""}
	for index := range m.algos {
		marker := emptyMarker
		if index == m.algoCursor {
			marker = cursorMarker
		}
		lines = append(lines, ui.Truncate(marker+m.algos[index].name, width))
	}
	return lines
}

// renderExpected 渲染期望值输入屏（选完文件/算法后）。
func (m *Model) renderExpected(width int) []string {
	algo := m.algorithm()
	lines := []string{ui.TruncateEllipsis(expectedTitleText(algo.name), width), ""}
	lines = append(lines, wrapField(fieldAlgorithm, algo.name, width)...)
	lines = append(lines, wrapField(fieldFile, m.path, width)...)
	lines = append(lines, wrapField(fieldSize, files.FormatSize(m.size), width)...)
	lines = append(lines, "", ui.InputLine(expectedInputLabel(algo.name), m.expectedInput, width))
	lines = append(lines, m.noticeLines(width)...)
	lines = append(lines, m.algoHintLines(width)...)
	return lines
}

// renderProgress 渲染计算进度屏（VF-05/U-05）；扩展算法显示不确定进度 + 已运行时长。
func (m *Model) renderProgress(width int) []string {
	algo := m.algorithm()
	lines := []string{ui.TruncateEllipsis(progressTitleText(algo.name), width), ""}
	lines = append(lines, wrapField(fieldAlgorithm, algo.name, width)...)
	lines = append(lines, wrapField(fieldFile, m.path, width)...)
	lines = append(lines, wrapField(fieldExpected, m.expected, width)...)
	if m.progress.indeterminate {
		lines = append(lines, ui.TruncateEllipsis(progressIndeterminateText, width))
		lines = append(lines, indeterminateBar(width))
		lines = append(lines, wrapField(fieldRunning, formatElapsed(m.progress.elapsed), width)...)
	} else {
		readText := files.FormatSize(m.progress.read) + " / " + files.FormatSize(m.progress.total)
		lines = append(lines, wrapField(fieldRead, readText, width)...)
		lines = append(lines, ui.RenderProgress(progressRatio(m.progress.read, m.progress.total), "", width))
		lines = append(lines, wrapField(fieldElapsed, formatElapsed(m.progress.elapsed), width)...)
	}
	lines = append(lines, "", styleFaint.Render(ui.TruncateEllipsis(progressHint, width)))
	lines = append(lines, m.noticeLines(width)...)
	return lines
}

// renderResult 渲染结果页（VF-04/VF-05）。
func (m *Model) renderResult(width int) []string {
	lines := []string{ui.TruncateEllipsis(resultTitle, width), ""}
	if m.result.algorithm == "" {
		lines = append(lines, wrapField(fieldAlgorithm, m.algorithm().name, width)...)
	} else {
		lines = append(lines, wrapField(fieldAlgorithm, m.result.algorithm, width)...)
	}
	lines = append(lines, wrapField(fieldFile, m.path, width)...)
	lines = append(lines, wrapField(fieldSize, files.FormatSize(m.size), width)...)

	expected := m.result.expected
	if expected == "" {
		expected = dashText
	}
	lines = append(lines, wrapField(fieldExpected, expected, width)...)

	actual := dashText
	switch m.result.status {
	case resultOK:
		actual = m.result.actual
	case resultInterrupted:
		actual = interruptedActual
	}
	if actual == "" {
		actual = dashText
	}
	lines = append(lines, wrapField(fieldActual, actual, width)...)
	lines = append(lines, wrapField(fieldElapsed, formatElapsed(m.result.elapsed), width)...)
	lines = append(lines, "", m.conclusionLine(width))
	lines = append(lines, m.noticeLines(width)...)
	lines = append(lines, "", m.buttons.View(width, true))
	return lines
}

// conclusionLine 渲染「结论」行：匹配绿色、不匹配红字、中断灰显、失败红字。
func (m *Model) conclusionLine(width int) string {
	text := fieldConclusion + dashText
	style := styleFaint
	switch m.result.status {
	case resultOK:
		if m.result.match {
			text = fieldConclusion + statusMatch
			style = styleSuccess
		} else {
			text = fieldConclusion + statusMismatch
			style = styleError
		}
	case resultInterrupted:
		text = fieldConclusion + statusInterrupted
	case resultFailed:
		text = fieldConclusion + statusFailedText(m.result.errText)
		style = styleError
	}
	return style.Render(ui.TruncateEllipsis(text, width))
}

// indeterminateBar 渲染不确定进度条（扩展算法无内部进度）。
func indeterminateBar(width int) string {
	if width <= 0 {
		return ""
	}
	if width < 6 {
		return ui.TruncateEllipsis("……", width)
	}
	return "[" + strings.Repeat("░", width-2) + "]"
}

// wrapField 渲染「标签 + 值」；值按剩余宽度折行，后续行按标签宽度缩进。
//
// 64/128 字符哈希必须完整显示、不得截断（VF-04），因此这里用 ui.Wrap 折行。
func wrapField(label, value string, width int) []string {
	labelWidth := ui.Width(label)
	avail := width - labelWidth
	if avail < 4 {
		// 极窄屏：标签单独占一行，值在下一行按全宽折行。
		lines := []string{ui.TruncateEllipsis(label, width)}
		for _, part := range ui.Wrap(value, maxInt(4, width)) {
			lines = append(lines, ui.Truncate(part, width))
		}
		return lines
	}
	parts := ui.Wrap(value, avail)
	if len(parts) == 0 {
		parts = []string{""}
	}
	indent := strings.Repeat(" ", labelWidth)
	lines := make([]string, len(parts))
	for index, part := range parts {
		if index == 0 {
			lines[index] = label + part
			continue
		}
		lines[index] = indent + part
	}
	return lines
}

// noticeLines 渲染一行提示（红字为错误）。
func (m *Model) noticeLines(width int) []string {
	if m.notice == "" {
		return nil
	}
	text := ui.TruncateEllipsis(ui.Sanitize(m.notice), width)
	if m.noticeError {
		return []string{"", styleError.Render(text)}
	}
	return []string{"", styleFaint.Render(text)}
}

// algoHintLines 在未安装 hash 能力附加包时，于屏底给出灰字提示（VF-03）。
func (m *Model) algoHintLines(width int) []string {
	if len(m.algos) > 1 {
		return nil
	}
	return []string{"", styleFaint.Render(ui.TruncateEllipsis(algoHintNoPack, width))}
}

// progressRatio 返回进度比例（0..1）。
func progressRatio(read, total int64) float64 {
	if total <= 0 {
		if read > 0 {
			return 1
		}
		return 0
	}
	ratio := float64(read) / float64(total)
	switch {
	case ratio < 0:
		return 0
	case ratio > 1:
		return 1
	default:
		return ratio
	}
}

// maxInt 返回两个整数中的较大者。
func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
