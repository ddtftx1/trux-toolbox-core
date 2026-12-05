// view.go 负责解压缩模块各屏渲染：恰好 height 行、每行不超过 width（U-03）。
//
// 本模块全部使用纯文本 + 前缀标记（不做着色），因此 40 列窄屏下也不会被 ANSI
// 宽度问题影响；外部字符串（路径/日志/错误）进入行之前统一 ui.Sanitize。
package xd

import (
	"fmt"
	"strings"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// viewSize 返回内容区尺寸，未收到 WindowSizeMsg 时用兜底值。
func (m *Model) viewSize() (int, int) {
	width, height := m.width, m.height
	if width <= 0 {
		width = defaultWidth
	}
	if height <= 0 {
		height = defaultHeight
	}
	return width, height
}

// View 渲染内容区；文件管理器选择模式屏直接复用其 View。
func (m *Model) View() string {
	width, height := m.viewSize()
	if height <= 0 {
		return ""
	}
	if m.screen == screenPicker && m.picker != nil {
		return fitLineCount(strings.Split(m.picker.View(), "\n"), width, height)
	}
	return strings.Join(m.renderScreen(width, height), "\n")
}

// Context 返回顶栏右侧上下文（U-01）。
func (m *Model) Context() string {
	if m.screen == screenPicker {
		return contextPicker
	}
	return contextModule
}

// Hints 返回底栏提示（U-02 / K-VF / K-XD）。
func (m *Model) Hints() []ui.Hint {
	switch m.screen {
	case screenPicker:
		if m.picker != nil {
			return m.picker.Hints()
		}
		return nil
	case screenAction:
		return []ui.Hint{
			{Keys: hintKeysArrows, Desc: descChoose},
			{Keys: hintKeysEnter, Desc: descConfirm},
			{Keys: hintKeysEsc, Desc: descBack},
		}
	case screenMethod, screenCompressSource:
		return []ui.Hint{
			{Keys: hintKeysArrows, Desc: descChoose},
			{Keys: hintKeysEnter, Desc: descConfirm},
			{Keys: hintKeysEsc, Desc: descBack},
		}
	case screenInput, screenCompressInput, screenTarget, screenCompressOutput:
		return []ui.Hint{
			{Keys: hintKeysEnter, Desc: descSubmit},
			{Keys: hintKeysEsc, Desc: descCancel},
		}
	case screenUnsupported:
		return []ui.Hint{
			{Keys: hintKeysLR, Desc: descSwitch},
			{Keys: hintKeysEnter, Desc: descConfirm},
			{Keys: hintKeysEsc, Desc: descBack},
		}
	case screenConfirmMerge:
		return []ui.Hint{
			{Keys: hintKeysYes, Desc: descMerge},
			{Keys: hintKeysNo, Desc: descCancel},
			{Keys: hintKeysLR, Desc: descSwitch},
		}
	case screenRunning:
		if m.runningMode == modeCompress {
			return []ui.Hint{{Keys: hintKeysCtrlCEsc, Desc: descInterrupt}}
		}
		return []ui.Hint{{Keys: hintKeysCtrlC, Desc: descInterrupt}}
	case screenConfirmZipBomb:
		return []ui.Hint{
			{Keys: hintKeysYes, Desc: descContinue},
			{Keys: hintKeysNo, Desc: descCancel},
			{Keys: hintKeysLR, Desc: descSwitch},
		}
	case screenConfirmOverwrite:
		return []ui.Hint{
			{Keys: hintKeysYes, Desc: descOverwrite},
			{Keys: hintKeysNo, Desc: descCancel},
			{Keys: hintKeysLR, Desc: descSwitch},
		}
	case screenCompressFormat:
		return []ui.Hint{
			{Keys: hintKeysArrows, Desc: descChoose},
			{Keys: hintKeysEnter, Desc: descConfirm},
			{Keys: hintKeysEsc, Desc: descBack},
		}
	case screenConfirmInstall:
		return []ui.Hint{
			{Keys: hintKeysYes, Desc: descInstall},
			{Keys: hintKeysNo, Desc: descCancel},
			{Keys: hintKeysLR, Desc: descSwitch},
		}
	case screenInstalling:
		return []ui.Hint{{Keys: hintKeysEsc, Desc: descInterrupt}}
	case screenExtendedFormat:
		return []ui.Hint{
			{Keys: hintKeysLR, Desc: descSwitch},
			{Keys: hintKeysEnter, Desc: descConfirm},
			{Keys: hintKeysEsc, Desc: descBack},
		}
	case screenResult:
		return resultHints(m)
	default:
		return nil
	}
}

// resultHints 返回结果页底栏提示（压缩失败只有「返回」一个按钮）。
func resultHints(m *Model) []ui.Hint {
	twoButtons := m.resultMode == modeExtract ||
		(m.resultMode == modeCompress && m.result.status == resultSuccess)
	if !twoButtons {
		return []ui.Hint{
			{Keys: hintKeysEnter, Desc: descExecute},
			{Keys: hintKeysEsc, Desc: descCompress},
		}
	}
	escDesc := descMethod
	if m.resultMode == modeCompress {
		escDesc = descCompress
	}
	return []ui.Hint{
		{Keys: hintKeysLR, Desc: descSwitch},
		{Keys: hintKeysEnter, Desc: descExecute},
		{Keys: hintKeysEsc, Desc: escDesc},
	}
}

// renderScreen 渲染当前屏幕并补齐为恰好 height 行。
func (m *Model) renderScreen(width, height int) []string {
	var lines []string
	switch m.screen {
	case screenInput:
		lines = m.inputLines(width)
	case screenUnsupported:
		lines = m.unsupportedLines(width)
	case screenTarget:
		lines = m.targetLines(width)
	case screenConfirmMerge:
		lines = m.mergeLines(width)
	case screenRunning:
		lines = m.runningLines(width, height)
	case screenConfirmZipBomb:
		lines = m.zipBombLines(width)
	case screenResult:
		lines = m.resultLines(width, height)
	case screenCompressSource:
		lines = m.compressSourceLines(width)
	case screenCompressInput:
		lines = m.compressInputLines(width)
	case screenCompressFormat:
		lines = m.compressFormatLines(width)
	case screenCompressOutput:
		lines = m.compressOutputLines(width)
	case screenConfirmOverwrite:
		lines = m.overwriteLines(width)
	case screenConfirmInstall:
		lines = m.confirmInstallLines(width)
	case screenInstalling:
		lines = m.installingLines(width, height)
	case screenExtendedFormat:
		lines = m.extendedFormatLines(width)
	case screenMethod:
		lines = m.methodLines(width)
	default:
		lines = m.actionLines(width)
	}
	return fitLines(lines, width, height)
}

// actionLines 渲染首屏动作选择：解压文件 / 压缩文件 / 取消。
func (m *Model) actionLines(width int) []string {
	lines := []string{actionTitle, ""}
	labels := []string{actionExtract, actionCompress, methodCancel}
	for index, label := range labels {
		marker := "  "
		if index == m.actionCursor {
			marker = "› "
		}
		lines = append(lines, marker+label)
	}
	return lines
}

// methodLines 渲染解压「选择方式」屏（K-VF-01）。
func (m *Model) methodLines(width int) []string {
	lines := []string{methodTitle, ""}
	labels := []string{methodByInput, methodByPicker, methodCancel}
	for index, label := range labels {
		marker := "  "
		if index == m.methodCursor {
			marker = "› "
		}
		lines = append(lines, marker+label)
	}
	return lines
}

// inputLines 渲染手打压缩包路径屏。
func (m *Model) inputLines(width int) []string {
	lines := []string{inputTitle, ""}
	lines = append(lines, ui.InputLine(inputLabel, m.input, width))
	if m.inputErr != "" {
		lines = append(lines, wrapLines(m.inputErr, width)...)
	} else {
		lines = append(lines, "")
	}
	lines = append(lines, "")
	lines = append(lines, inputHint)
	return lines
}

// unsupportedLines 渲染非归档提示屏（XD-03：不退出模块）。
func (m *Model) unsupportedLines(width int) []string {
	lines := []string{unsupportedTitle, ""}
	lines = append(lines, wrapLines(unsupportedText, width)...)
	if !m.hasArchiveCapability() {
		lines = append(lines, archivePacksHint)
	}
	lines = append(lines, "")
	lines = append(lines, renderButtons([]string{btnReselect, btnBack}, m.unsupportedFocus, width))
	return lines
}

// targetLines 渲染解压目标屏（XD-04）。
func (m *Model) targetLines(width int) []string {
	lines := []string{targetTitle, ""}
	lines = append(lines, targetArchive+shortPath(m.archivePath, width-ui.Width(targetArchive)))
	lines = append(lines, "")
	lines = append(lines, ui.InputLine(targetLabel, m.targetInput, width))
	if m.targetErr != "" {
		lines = append(lines, wrapLines(m.targetErr, width)...)
	}
	return lines
}

// mergeLines 渲染「目录已存在，将合并」确认屏。
func (m *Model) mergeLines(width int) []string {
	lines := []string{mergeTitle, ""}
	lines = append(lines, wrapLines(mergePrompt, width)...)
	lines = append(lines, "")
	lines = append(lines, renderButtons([]string{btnMerge, btnCancel}, m.confirmFocus, width))
	return lines
}

// runningLines 渲染执行屏：标题 + 目标 + 进度 + 日志尾部（U-05）。
func (m *Model) runningLines(width, height int) []string {
	title := runningTitle
	targetLabel := runningTarget
	if m.runningMode == modeCompress {
		title = compressRunningTitle
		targetLabel = compressOutputLabel
	}
	lines := []string{
		title,
		targetLabel + shortPath(m.targetPath, width-ui.Width(targetLabel)),
		m.progressLine(width),
	}
	if m.runningMode == modeCompress && m.runningElapsed > 0 {
		lines = append(lines, sprintf(runningElapsedFmt, formatElapsed(m.runningElapsed)))
	}
	if rest := height - len(lines); rest >= 2 {
		lines = append(lines, runningLogTitle)
		room := rest - 1
		for _, line := range tailStrings(m.logs, room) {
			lines = append(lines, ui.TruncateEllipsis(ui.Sanitize(line), width))
		}
	}
	return lines
}

// zipBombLines 渲染 zip 超限二次确认屏。
func (m *Model) zipBombLines(width int) []string {
	lines := []string{zipBombTitle, ""}
	lines = append(lines, wrapLines(zipBombPrompt, width)...)
	lines = append(lines, "")
	lines = append(lines, renderButtons([]string{btnContinue, btnCancel}, m.confirmFocus, width))
	return lines
}

// compressSourceLines 渲染压缩源选择屏。
func (m *Model) compressSourceLines(width int) []string {
	lines := []string{compressSourceTitle, ""}
	labels := []string{compressByInput, compressByPicker, methodCancel}
	for index, label := range labels {
		marker := "  "
		if index == m.compressSourceCursor {
			marker = "› "
		}
		lines = append(lines, marker+label)
	}
	return lines
}

// compressInputLines 渲染手打压缩源路径屏。
func (m *Model) compressInputLines(width int) []string {
	lines := []string{compressInputTitle, ""}
	lines = append(lines, ui.InputLine(compressInputLabel, m.compressSourceInput, width))
	if m.compressSourceErr != "" {
		lines = append(lines, wrapLines(m.compressSourceErr, width)...)
	} else {
		lines = append(lines, "")
	}
	lines = append(lines, "")
	lines = append(lines, inputHint)
	return lines
}

// compressFormatLines 渲染格式选择屏；不可用项显示「* … 缺少 <tool>」。
func (m *Model) compressFormatLines(width int) []string {
	lines := []string{compressFormatTitle, ""}
	for index, format := range m.compressFormats {
		marker := "  "
		if index == m.compressFormatIdx {
			marker = "› "
		}
		line := marker + format.label
		if !format.available {
			line = marker + "* " + format.label + sprintf(formatMissingFmt, format.tool)
		}
		lines = append(lines, ui.TruncateEllipsis(ui.Sanitize(line), width))
	}
	if !m.hasArchiveCapability() {
		lines = append(lines, archivePacksHint)
	}
	if m.compressNotice != "" {
		lines = append(lines, "")
		lines = append(lines, wrapLines(m.compressNotice, width)...)
	}
	return lines
}

// compressOutputLines 渲染输出路径屏（显示源/格式/默认输出）。
func (m *Model) compressOutputLines(width int) []string {
	format := m.currentCompressFormat()
	lines := []string{compressOutputTitle, ""}
	lines = append(lines, compressSourceLabel+shortPath(m.compressSource, width-ui.Width(compressSourceLabel)))
	lines = append(lines, compressFormatLabel+format.label)
	lines = append(lines, "")
	lines = append(lines, ui.InputLine(compressOutLabel, m.compressOutput, width))
	if m.compressOutputErr != "" {
		lines = append(lines, wrapLines(m.compressOutputErr, width)...)
	}
	return lines
}

// overwriteLines 渲染输出已存在时的覆盖确认屏。
func (m *Model) overwriteLines(width int) []string {
	prompt := sprintf(overwritePromptFmt, m.compressPendingPath)
	lines := []string{overwriteTitle, ""}
	lines = append(lines, wrapLines(prompt, width)...)
	lines = append(lines, "")
	lines = append(lines, renderButtons([]string{btnOverwrite, btnCancel}, m.confirmFocus, width))
	return lines
}

// confirmInstallLines 渲染「将执行 pkg install -y <pkg>，继续？」确认屏（AR-05）。
func (m *Model) confirmInstallLines(width int) []string {
	lines := []string{installConfirmTitle, ""}
	lines = append(lines, wrapLines(sprintf(installConfirmFmt, m.installCommand), width)...)
	lines = append(lines, "")
	lines = append(lines, renderButtons([]string{btnContinue, btnCancel}, m.installConfirmFocus, width))
	return lines
}

// installingLines 渲染安装执行屏：命令 + 流式输出尾部 + 中断提示。
func (m *Model) installingLines(width, height int) []string {
	lines := []string{installRunningTitle, sprintf(installCommandFmt, m.installCommand), ""}
	if room := height - len(lines); room > 1 {
		lines = append(lines, installOutputLabel)
		for _, line := range tailStrings(m.installOutput, room-1) {
			lines = append(lines, ui.TruncateEllipsis(ui.Sanitize(line), width))
		}
	}
	return lines
}

// extendedFormatLines 渲染 AR-09 扩展归档提示屏：说明 + 三个按钮。
func (m *Model) extendedFormatLines(width int) []string {
	lines := []string{extendedTitle, ""}
	lines = append(lines, wrapLines(extendedText, width)...)
	if m.extendedSuffix != "" {
		lines = append(lines, ui.TruncateEllipsis(sprintf(extendedSuffixFmt, m.extendedSuffix), width))
	}
	if !m.hasArchiveCapability() {
		lines = append(lines, archivePacksHint)
	}
	lines = append(lines, "")
	lines = append(lines, renderButtons([]string{btnOpenPackMgr, btnChangeFile, btnBack}, m.extendedFocus, width))
	return lines
}

// resultLines 渲染完成/错误页：目标路径、大小/耗时/条目数或错误、按钮。
func (m *Model) resultLines(width, height int) []string {
	title := m.resultTitle()
	targetLabel := resultTargetLabel
	if m.resultMode == modeCompress {
		targetLabel = compressOutputResultLabel
	}
	lines := []string{title, ""}
	lines = append(lines, wrapLines(targetLabel+m.result.target, width)...)
	if m.resultMode == modeCompress {
		if m.result.status == resultSuccess {
			lines = append(lines, sprintf(resultSizeFmt, formatBytes(m.result.size)))
			lines = append(lines, sprintf(resultElapsedFmt, formatElapsed(m.result.elapsed)))
		}
	} else if m.result.status == resultSuccess && m.result.total > 0 {
		lines = append(lines, fmt.Sprintf(resultCountTotalFmt, m.result.entries, m.result.total))
	} else if m.result.entries > 0 {
		lines = append(lines, fmt.Sprintf(resultCountFmt, m.result.entries))
	}
	if m.result.errText != "" {
		lines = append(lines, "")
		lines = append(lines, wrapLines(m.result.errText, width)...)
	}
	buttons := []string{btnBack, btnAgain}
	if m.resultMode == modeCompress {
		buttons = []string{btnBack, btnCompressAgain}
		if m.result.status != resultSuccess {
			buttons = []string{btnBack}
		}
	}
	// 底部固定两行：空行 + 按钮栏。
	if height >= 2 {
		if room := height - 2; len(lines) > room {
			lines = lines[:room]
		}
		lines = append(lines, "", renderButtons(buttons, m.resultFocus, width))
	} else if height == 1 {
		lines = []string{renderButtons(buttons, m.resultFocus, width)}
	}
	return lines
}

// resultTitle 返回结果页标题。
func (m *Model) resultTitle() string {
	switch m.result.status {
	case resultInterrupted:
		return resultInterruptedTitle
	case resultCanceled:
		return resultCanceledTitle
	case resultError:
		if m.resultMode == modeCompress {
			return compressErrorTitle
		}
		return resultErrorTitle
	default:
		if m.resultMode == modeCompress {
			return compressSuccessTitle
		}
		return resultSuccessTitle
	}
}

// progressLine 渲染进度条：条目总数已知用百分比，未知用不确定进度。
func (m *Model) progressLine(width int) string {
	if m.runningTotal > 0 {
		ratio := float64(m.runningDone) / float64(m.runningTotal)
		if ratio > 1 {
			ratio = 1
		}
		return ui.RenderProgress(ratio, fmt.Sprintf(runningCountTotalFmt, m.runningDone, m.runningTotal), width)
	}
	return indeterminateBar(m.phase, width, fmt.Sprintf(runningCountFmt, m.runningDone))
}

// indeterminateBar 渲染条目总数未知时的不确定进度条（纯文本）。
func indeterminateBar(phase, width int, label string) string {
	if width <= 0 {
		return ""
	}
	labelPart := ""
	if label != "" {
		labelPart = "  " + label
	}
	barWidth := width - ui.Width(labelPart) - 2
	if barWidth < 8 {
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
	}
	bar := "[" + strings.Repeat("░", pos) + strings.Repeat("█", block) +
		strings.Repeat("░", barWidth-pos-block) + "]"
	return ui.TruncateEllipsis(bar+labelPart, width)
}

// renderButtons 渲染一行按钮；放不下时只显示焦点按钮（保证焦点可见、不折行）。
func renderButtons(labels []string, focus, width int) string {
	if len(labels) == 0 {
		return ""
	}
	if focus < 0 || focus >= len(labels) {
		focus = 0
	}
	parts := make([]string, len(labels))
	for index, label := range labels {
		text := "[ " + ui.Sanitize(label) + " ]"
		if index == focus {
			text = "> " + text
		}
		parts[index] = text
	}
	line := strings.Join(parts, "  ")
	if ui.Width(line) > width {
		return ui.TruncateEllipsis(parts[focus], width)
	}
	return line
}

// fitLines 把所有行补齐/收敛到恰好 height 行，并保证每行不超过 width。
func fitLines(lines []string, width, height int) []string {
	if height <= 0 || width <= 0 {
		return nil
	}
	out := make([]string, height)
	for index := 0; index < height; index++ {
		if index < len(lines) {
			out[index] = padLine(lines[index], width)
		} else {
			out[index] = blankLine(width)
		}
	}
	return out
}

// fitLineCount 只收敛行数（不截宽度），用于复用文件管理器的着色 View。
func fitLineCount(lines []string, width, height int) string {
	if height <= 0 || width <= 0 {
		return ""
	}
	out := make([]string, height)
	for index := 0; index < height; index++ {
		if index < len(lines) {
			out[index] = lines[index]
		} else {
			out[index] = blankLine(width)
		}
	}
	return strings.Join(out, "\n")
}

// padLine 把一行净化、截断并补齐到 width 列。
func padLine(text string, width int) string {
	if width <= 0 {
		return ""
	}
	return ui.PadRight(ui.TruncateEllipsis(ui.Sanitize(text), width), width)
}

// blankLine 返回 width 列的空行。
func blankLine(width int) string {
	if width <= 0 {
		return ""
	}
	return strings.Repeat(" ", width)
}

// wrapLines 按显示宽度把一段文本折成多行（保留原有换行语义，超长行才折）。
func wrapLines(text string, width int) []string {
	if width <= 0 {
		return nil
	}
	return append([]string(nil), ui.Wrap(ui.Sanitize(text), width)...)
}

// shortPath 保留路径尾部，避免长路径挤掉关键信息；可用宽度不足时返回空串。
func shortPath(path string, width int) string {
	if width <= 0 {
		return ""
	}
	return ui.TruncateLeft(ui.Sanitize(path), width)
}

// tailStrings 返回末尾 n 行副本。
func tailStrings(lines []string, n int) []string {
	if n <= 0 || len(lines) == 0 {
		return nil
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

// sprintf 是 fmt.Sprintf 的包内简写（避免 view.go 直接 import fmt 以外的格式化点）。
func sprintf(format string, args ...any) string {
	return fmt.Sprintf(format, args...)
}
