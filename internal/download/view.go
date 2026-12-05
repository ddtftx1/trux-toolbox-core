// view.go 负责下载模块内容区渲染：未授权存储提示、任务列表（含进度条）、
// 默认展开的日志区、按钮栏、URL 输入行与 ETag 确认框（SPEC DL-01/DL-03）。
package download

import (
	pathpkg "path"
	"strings"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// View 渲染内容区，保证行数不超过 height、每行不超过 width（共享 UI 契约）。
func (m *Model) View() string {
	width := m.viewWidth()
	height := m.height
	if height <= 0 {
		return ""
	}
	lines := m.buildLines(width, height)
	normalized := normalizeViewLines(lines, width, height)
	if m.confirmID != "" {
		boxWidth := width
		if boxWidth > 40 {
			boxWidth = 40
		}
		box := ui.Box([]string{confirmRestartTitleText, "", confirmRestartButtonText}, boxWidth)
		normalized = ui.OverlayLines(normalized, box, width, height)
	}
	return strings.Join(normalized, "\n")
}

// normalizeViewLines 把内容归一化为恰好 height 行。
//
// 含 ANSI 的行（按钮栏焦点着色）**不得再做宽度截断**：ui.Width 会把转义序列
// 里的字符计入宽度，截断会切坏转义序列/弄丢焦点按钮。这些行由 ui.ButtonBar
// 自己保证可见宽度不超限；纯文本行仍按 width 硬截断兜底。
func normalizeViewLines(lines []string, width, height int) []string {
	if height <= 0 {
		return nil
	}
	normalized := make([]string, height)
	for index := 0; index < height && index < len(lines); index++ {
		line := lines[index]
		if !strings.Contains(line, "\x1b") {
			line = ui.Truncate(line, width)
		}
		normalized[index] = line
	}
	return normalized
}

// viewWidth 返回可用列数。
func (m *Model) viewWidth() int {
	if m.width <= 0 {
		return 80
	}
	return m.width
}

// buildLines 生成内容区行；不足 height 时由 NormalizeLines 补齐。
func (m *Model) buildLines(width, height int) []string {
	lines := make([]string, 0, height)
	budget := height
	if m.storageNotice != "" && budget > 1 {
		lines = append(lines, ui.TruncateEllipsis(m.storageNotice, width))
		budget--
	}
	if budget <= 0 {
		return lines
	}
	if m.logFull {
		lines = append(lines, m.logLines(width, budget)...)
		return lines
	}

	footerHeight := 1
	body := budget - footerHeight
	if body < 0 {
		body = 0
		footerHeight = 0
	}
	listCap, _ := m.splitBody(body)
	listLines := m.listLines(width, listCap)
	lines = append(lines, listLines...)
	lines = append(lines, m.logLines(width, body-len(listLines))...)
	if footerHeight > 0 {
		lines = append(lines, m.footerLine(width))
	}
	return lines
}

// splitBody 把主体高度分给上半任务列表与下半日志（日志默认展开，DL-01）。
func (m *Model) splitBody(body int) (list int, log int) {
	switch {
	case body <= 0:
		return 0, 0
	case body >= 4:
		list = (body + 1) / 2
		return list, body - list
	case body == 3:
		return 2, 1
	default:
		return body, 0
	}
}

// listLines 渲染任务列表（末行固定 EOF，U-07）与选中任务的进度条。
func (m *Model) listLines(width, capacity int) []string {
	if capacity <= 0 {
		return nil
	}
	lines := make([]string, 0, capacity)
	progress := m.progressTask()
	showProgress := progress != nil && capacity >= 2
	rowCapacity := capacity
	if showProgress {
		rowCapacity--
	}
	rows := len(m.tasks) + 1
	focusRow := m.cursor
	if m.focus == focusButtons {
		focusRow = len(m.tasks)
	}
	start, end := ui.VisibleWindow(rows, rowCapacity, focusRow)
	for index := start; index < end; index++ {
		if index >= len(m.tasks) {
			lines = append(lines, ui.TruncateEllipsis("  "+eofLabel, width))
			continue
		}
		selected := m.focus == focusList && index == m.cursor
		lines = append(lines, taskLine(m.tasks[index], width, selected))
	}
	if showProgress && len(lines) < capacity {
		lines = append(lines, progressLine(progress, width))
	}
	return lines
}

// progressTask 返回当前选中且正在运行的任务（用于进度条，U-05）。
func (m *Model) progressTask() *Task {
	if m.cursor < 0 || m.cursor >= len(m.tasks) {
		return nil
	}
	task := &m.tasks[m.cursor]
	if task.Status != StatusRunning || task.Total <= 0 {
		return nil
	}
	return task
}

// taskLine 渲染单个任务行；窄屏按档位收起列（U-08）。
func taskLine(task Task, width int, selected bool) string {
	marker := "  "
	if selected {
		marker = "› "
	}
	// 文件名可能源自外部 URL，进入 View 前净化控制字符。
	name := ui.Sanitize(pathpkg.Base(task.Dest))
	status := task.Status.String()
	size := formatSizePair(task.Done, task.Total)
	percent := formatPercent(task.Done, task.Total)
	speed := unknownSizeText
	if task.Status == StatusRunning {
		speed = formatSpeed(task.Speed)
	}

	const percentWidth = 4
	const speedWidth = 9
	statusWidth := ui.Width(status)
	sizeWidth := ui.Width(size)
	fixed := ui.Width(marker) + sizeWidth + percentWidth + speedWidth + statusWidth + 4
	nameWidth := width - fixed
	if nameWidth >= 8 {
		return marker +
			ui.PadLine(name, nameWidth) + " " +
			ui.PadRight(size, sizeWidth) + " " +
			ui.PadRight(percent, percentWidth) + " " +
			ui.PadRight(speed, speedWidth) + " " +
			status
	}

	fixed = ui.Width(marker) + percentWidth + statusWidth + 2
	nameWidth = width - fixed
	if nameWidth >= 4 {
		return marker +
			ui.PadLine(name, nameWidth) + " " +
			ui.PadRight(percent, percentWidth) + " " +
			status
	}
	return ui.TruncateEllipsis(marker+name+" "+status, width)
}

// progressLine 渲染选中任务的进度条 + 实时计数 + 速度（U-05）。
func progressLine(task *Task, width int) string {
	if task == nil || task.Total <= 0 {
		return ""
	}
	ratio := float64(task.Done) / float64(task.Total)
	label := formatSizePair(task.Done, task.Total) + " " + formatSpeed(task.Speed)
	return ui.RenderProgress(ratio, label, width)
}

// logLines 渲染恰好 height 行的日志区，取最近日志并顶部对齐。
func (m *Model) logLines(width, height int) []string {
	if height <= 0 {
		return nil
	}
	lines := make([]string, 0, height)
	if height >= 3 {
		lines = append(lines, ui.TruncateEllipsis(logSectionTitle, width))
	}
	available := height - len(lines)
	start := len(m.logs) - available
	if start < 0 {
		start = 0
	}
	for _, line := range m.logs[start:] {
		// 日志里含远端错误文本等外部数据，渲染前统一净化。
		lines = append(lines, ui.TruncateEllipsis(ui.Sanitize(line), width))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

// footerLine 渲染按钮栏；新增 URL 时替换为输入行。
func (m *Model) footerLine(width int) string {
	if m.adding {
		labelWidth := ui.Width(urlInputLabel)
		if labelWidth+4 > width {
			return ui.TruncateEllipsis(urlInputHint, width)
		}
		// 粘贴的 URL 可能含控制字符；有控制字符时降级为净化后的静态文本（无光标）。
		if value := m.input.Value(); ui.Sanitize(value) != value {
			return urlInputLabel + ui.TruncateEllipsis(ui.Sanitize(value), width-labelWidth)
		}
		return urlInputLabel + m.input.ViewWithPlaceholder(width-labelWidth, urlInputHint)
	}
	return m.buttons.View(width, m.focus == focusButtons)
}
