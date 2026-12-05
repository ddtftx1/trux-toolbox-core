// Package xd 实现「解压缩文件」模块（SPEC XD-01..06）。
//
// 流程：选择方式（输入路径 / 文件管理器选择）→ 校验归档格式 → 选择解压目标
// （默认同目录同名子目录，已存在则确认合并）→ archive.ExtractWithOptions 异步解压
// （进度/日志/Ctrl+C 中断/zip 超限确认/缺工具提示）→ 结果页（返回 / 再解压一个）。
//
// 本包只负责界面与状态机，解压引擎复用 internal/archive，压缩包选择复用
// internal/files 的选择模式（FM-15）。
package xd

import (
	"context"
	"errors"
	"io/fs"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/files"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

const (
	// defaultWidth / defaultHeight 是尚未收到 WindowSizeMsg 时的兜底内容区尺寸。
	defaultWidth  = 80
	defaultHeight = 24
)

// screen 标识解压缩模块的内部屏幕。
type screen int

const (
	// screenMethod 是「选择方式」屏（输入路径 / 用文件管理器选择 / 取消）。
	screenMethod screen = iota
	// screenInput 是手打压缩包路径屏。
	screenInput
	// screenPicker 是文件管理器选择模式屏（FM-15）。
	screenPicker
	// screenUnsupported 是非归档格式提示屏（XD-03）。
	screenUnsupported
	// screenTarget 是解压目标输入屏（XD-04）。
	screenTarget
	// screenConfirmMerge 是目标已存在时的合并确认屏。
	screenConfirmMerge
	// screenRunning 是解压执行屏（U-05）。
	screenRunning
	// screenConfirmZipBomb 是 zip 超过 4GB 安全阈值后的二次确认屏。
	screenConfirmZipBomb
	// screenResult 是完成/错误页。
	screenResult
)

// resultStatus 是结果页的语义状态。
type resultStatus int

const (
	// resultSuccess 表示解压成功。
	resultSuccess resultStatus = iota
	// resultInterrupted 表示用户 Ctrl+C 中断（已解压文件保留）。
	resultInterrupted
	// resultCanceled 表示用户取消（如拒绝 zip 超限解压）。
	resultCanceled
	// resultError 表示解压失败。
	resultError
)

// resultState 是结果页展示所需的数据。
type resultState struct {
	status  resultStatus
	target  string
	entries int
	total   int
	errText string
}

// Options 是解压缩文件模块的依赖。
type Options struct {
	// HomeDir 用于路径展开与文件选择器起始目录。
	HomeDir string
	// LookPath 是外部工具查找；可为 nil。
	LookPath func(string) (string, error)
	// PickerOptions 复用文件管理器选择模式（SPEC FM-15）。
	PickerOptions files.Options
}

// Model 是解压缩文件模块状态。
type Model struct {
	opts   Options
	width  int
	height int
	screen screen

	// 选择方式屏。
	methodCursor int

	// 输入压缩包路径屏。
	input    ui.Input
	inputErr string

	// 已选中的压缩包与文件管理器选择模式。
	archivePath      string
	picker           *files.Model
	unsupportedFocus int

	// 解压目标屏。
	targetInput   ui.Input
	targetErr     string
	pendingTarget string

	// 合并 / zip 超限确认的按钮焦点：0=确认，1=取消。
	confirmFocus int

	// 解压执行状态。
	runID              int
	cancel             context.CancelFunc
	events             chan tea.Msg
	targetPath         string
	runningDone        int
	runningTotal       int
	logs               []string
	phase              int
	lastAllowOverLimit bool

	// 结果页。
	result      resultState
	resultFocus int
}

// 编译期断言：*Model 必须满足根模型的 ui.Module 契约（C-01）。
var _ ui.Module = (*Model)(nil)

// New 构造解压缩文件模块。
func New(opts Options) *Model {
	return &Model{
		opts:   opts,
		width:  defaultWidth,
		height: defaultHeight,
		screen: screenMethod,
		input:  ui.NewInput(),
	}
}

// Init 不启动后台任务。
func (m *Model) Init() tea.Cmd { return nil }

// Update 处理尺寸、文件选择结果、解压事件与按键。
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		if m.picker != nil {
			updated, cmd := m.picker.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
			if next, ok := updated.(*files.Model); ok {
				m.picker = next
			}
			return m, cmd
		}
		return m, nil
	case files.SelectedMsg:
		if m.screen != screenPicker {
			return m, nil
		}
		return m, m.selectArchive(msg.Path)
	case files.SelectCanceledMsg:
		if m.screen == screenPicker {
			m.picker = nil
			m.screen = screenMethod
		}
		return m, nil
	case progressMsg:
		if m.screen != screenRunning || msg.runID != m.runID {
			return m, nil
		}
		m.runningDone = msg.done
		if msg.total > 0 {
			m.runningTotal = msg.total
		}
		m.phase++
		return m, waitEvent(m.events)
	case logMsg:
		if m.screen != screenRunning || msg.runID != m.runID {
			return m, nil
		}
		m.appendLog(msg.line)
		return m, waitEvent(m.events)
	case doneMsg:
		if msg.runID != m.runID {
			return m, nil
		}
		m.handleDone(msg)
		return m, nil
	case tea.KeyMsg:
		if m.screen == screenPicker && m.picker != nil {
			updated, cmd := m.picker.Update(msg)
			if next, ok := updated.(*files.Model); ok {
				m.picker = next
			}
			return m, cmd
		}
		return m, m.handleKey(msg)
	default:
		// 文件管理器选择模式自身的内部消息（如目录扫描）继续转发。
		if m.screen == screenPicker && m.picker != nil {
			updated, cmd := m.picker.Update(msg)
			if next, ok := updated.(*files.Model); ok {
				m.picker = next
			}
			return m, cmd
		}
		return m, nil
	}
}

// handleKey 按当前屏幕分发按键（K-VF / K-XD）。
func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	switch m.screen {
	case screenMethod:
		return m.handleMethodKey(msg)
	case screenInput:
		return m.handleInputKey(msg)
	case screenUnsupported:
		return m.handleUnsupportedKey(msg)
	case screenTarget:
		return m.handleTargetKey(msg)
	case screenConfirmMerge:
		return m.handleMergeKey(msg)
	case screenRunning:
		return m.handleRunningKey(msg)
	case screenConfirmZipBomb:
		return m.handleZipBombKey(msg)
	case screenResult:
		return m.handleResultKey(msg)
	default:
		return nil
	}
}

// handleMethodKey 处理「选择方式」屏：↑↓ 选项，Enter 确认，Esc 返回主菜单。
func (m *Model) handleMethodKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up":
		if m.methodCursor > 0 {
			m.methodCursor--
		}
	case "down":
		if m.methodCursor < 2 {
			m.methodCursor++
		}
	case "enter":
		switch m.methodCursor {
		case 0:
			m.input = ui.NewInput()
			m.inputErr = ""
			m.screen = screenInput
		case 1:
			return m.startPicker()
		case 2:
			return ui.BackToMenu()
		}
	case "esc":
		return ui.BackToMenu()
	}
	return nil
}

// handleInputKey 处理手打压缩包路径：Enter 提交，Esc 取消回方式屏。
func (m *Model) handleInputKey(msg tea.KeyMsg) tea.Cmd {
	if msg.String() == "esc" {
		m.screen = screenMethod
		m.inputErr = ""
		return nil
	}
	switch m.input.Update(msg) {
	case ui.InputSubmitted:
		return m.submitArchiveInput()
	case ui.InputCanceled:
		m.screen = screenMethod
		m.inputErr = ""
	}
	return nil
}

// submitArchiveInput 校验手打路径后进入目标屏或非归档提示屏（XD-03）。
func (m *Model) submitArchiveInput() tea.Cmd {
	path, errText := m.resolveArchivePath(m.input.Value())
	if errText != "" {
		m.inputErr = errText
		return nil
	}
	info, statErr := os.Stat(path)
	switch {
	case statErr != nil:
		m.inputErr = errPathNotExist
		return nil
	case info.IsDir() || !info.Mode().IsRegular():
		m.inputErr = errPathNotFile
		return nil
	}
	m.inputErr = ""
	m.archivePath = path
	if archive.DetectFormat(path) == archive.Unknown {
		m.unsupportedFocus = 0
		m.screen = screenUnsupported
		return nil
	}
	m.enterTarget(path)
	return nil
}

// startPicker 进入文件管理器选择模式，起始目录为 PickerOptions.StartDir 或主目录。
func (m *Model) startPicker() tea.Cmd {
	opts := m.opts.PickerOptions
	opts.SelectMode = true
	if opts.StartDir == "" {
		opts.StartDir = m.resolveHome()
	}
	m.picker = files.New(opts)
	updated, cmd := m.picker.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
	if next, ok := updated.(*files.Model); ok {
		m.picker = next
	}
	m.archivePath = ""
	m.screen = screenPicker
	return cmd
}

// selectArchive 处理选择模式返回的文件路径：非归档格式进入提示屏（XD-03）。
func (m *Model) selectArchive(path string) tea.Cmd {
	m.picker = nil
	m.archivePath = path
	if archive.DetectFormat(path) == archive.Unknown {
		m.unsupportedFocus = 0
		m.screen = screenUnsupported
		return nil
	}
	m.enterTarget(path)
	return nil
}

// enterTarget 进入目标屏并填入默认目标目录（SPEC XD-04）。
func (m *Model) enterTarget(path string) {
	m.archivePath = path
	m.targetInput = ui.NewInput()
	m.targetInput.SetValue(defaultTargetDir(path))
	m.targetErr = ""
	m.screen = screenTarget
}

// handleUnsupportedKey 处理非归档提示屏：重新选择（文件管理器）/ 返回方式屏。
func (m *Model) handleUnsupportedKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left", "right":
		m.unsupportedFocus = 1 - m.unsupportedFocus
	case "enter":
		if m.unsupportedFocus == 0 {
			return m.startPicker()
		}
		m.screen = screenMethod
	case "esc":
		m.screen = screenMethod
	}
	return nil
}

// handleTargetKey 处理目标目录输入：Enter 提交，Esc 返回方式屏（K-XD-01）。
func (m *Model) handleTargetKey(msg tea.KeyMsg) tea.Cmd {
	if msg.String() == "esc" {
		m.screen = screenMethod
		m.targetErr = ""
		return nil
	}
	switch m.targetInput.Update(msg) {
	case ui.InputSubmitted:
		return m.submitTargetInput()
	case ui.InputCanceled:
		m.screen = screenMethod
		m.targetErr = ""
	}
	return nil
}

// submitTargetInput 校验目标路径；已存在的目录进入合并确认，否则直接解压。
func (m *Model) submitTargetInput() tea.Cmd {
	path, errText := m.resolveTargetPath(m.targetInput.Value())
	if errText != "" {
		m.targetErr = errText
		return nil
	}
	info, statErr := os.Stat(path)
	switch {
	case statErr == nil && !info.IsDir():
		m.targetErr = errTargetNotDir
		return nil
	case statErr != nil && !errors.Is(statErr, fs.ErrNotExist):
		m.targetErr = errPathStat
		return nil
	case statErr == nil:
		// 目录已存在：二次确认「目录已存在，将合并」（XD-04）。
		m.targetErr = ""
		m.pendingTarget = path
		m.confirmFocus = 0
		m.screen = screenConfirmMerge
		return nil
	default:
		m.targetErr = ""
		return m.startExtract(path, false)
	}
}

// handleMergeKey 处理合并确认：y/Enter 合并，n/Esc 返回目标屏。
func (m *Model) handleMergeKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left", "right":
		m.confirmFocus = 1 - m.confirmFocus
	case "y":
		return m.startExtract(m.pendingTarget, false)
	case "n", "esc":
		m.screen = screenTarget
		m.confirmFocus = 0
	case "enter":
		if m.confirmFocus == 0 {
			return m.startExtract(m.pendingTarget, false)
		}
		m.screen = screenTarget
		m.confirmFocus = 0
	}
	return nil
}

// handleRunningKey 处理执行屏：只响应 Ctrl+C 中断（U-05）。
func (m *Model) handleRunningKey(msg tea.KeyMsg) tea.Cmd {
	if msg.String() == "ctrl+c" && m.cancel != nil {
		m.cancel()
	}
	return nil
}

// handleZipBombKey 处理 zip 超限确认：继续则 AllowOverLimit 重试，取消进入结果页。
func (m *Model) handleZipBombKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left", "right":
		m.confirmFocus = 1 - m.confirmFocus
	case "y":
		return m.startExtract(m.targetPath, true)
	case "n", "esc":
		m.screen = screenResult
		m.resultFocus = 0
	case "enter":
		if m.confirmFocus == 0 {
			return m.startExtract(m.targetPath, true)
		}
		m.screen = screenResult
		m.resultFocus = 0
	}
	return nil
}

// handleResultKey 处理结果页：返回主菜单 / 再解压一个；Esc 回方式屏。
func (m *Model) handleResultKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left", "right":
		m.resultFocus = 1 - m.resultFocus
	case "enter":
		if m.resultFocus == 0 {
			return ui.BackToMenu()
		}
		m.resetToMethod()
	case "esc":
		m.resetToMethod()
	}
	return nil
}

// resetToMethod 回到方式屏并清空一次性的选择/结果状态（「再解压一个」）。
func (m *Model) resetToMethod() {
	m.screen = screenMethod
	m.methodCursor = 0
	m.archivePath = ""
	m.picker = nil
	m.input = ui.NewInput()
	m.inputErr = ""
	m.targetInput = ui.NewInput()
	m.targetErr = ""
	m.pendingTarget = ""
	m.result = resultState{}
	m.logs = nil
	m.confirmFocus = 0
	m.resultFocus = 0
}

// appendLog 追加一行解压日志，只保留最近 logCapacity 行。
func (m *Model) appendLog(line string) {
	if line == "" {
		return
	}
	m.logs = append(m.logs, line)
	if len(m.logs) > logCapacity {
		m.logs = append([]string(nil), m.logs[len(m.logs)-logCapacity:]...)
	}
}

// Close 释放模块资源：取消进行中的解压并关闭选择模式里的预览服务器等。
func (m *Model) Close() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if m.picker != nil {
		m.picker.Close()
	}
}
