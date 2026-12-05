// Package xd 实现「解压缩文件」模块：解压（SPEC XD-01..06）与压缩。
//
// 首屏选择动作（解压文件 / 压缩文件 / 取消）：
//   - 解压：选择方式（输入路径 / 文件管理器选择）→ 校验归档格式 → 解压目标
//     （默认同目录同名子目录，已存在则确认合并）→ archive.ExtractWithOptions
//     异步执行（进度/日志/Ctrl+C/zip 超限确认/缺工具）→ 结果页。
//   - 压缩：选择源（文件或目录）→ 选择格式（zip/7z/tar.gz；rar 只能解压、
//     不列入压缩，按 LookPath 标记不可用）→ 输出路径（默认源名 + 扩展名，
//     扩展名校验）→ 目标已存在则确认覆盖 → archive.Compress 异步执行
//     （进度/日志/Ctrl+C/Esc 取消）→ 结果页。
//   - AR-05：压缩格式屏缺工具项可选中，Enter 确认后执行 pkg install -y 并
//     流式回显；成功后刷新格式屏继续。AR-09：选中「文件扩展」附加包格式时
//     提示去附加包管理，不探测、不代解。
//
// 本包只负责界面与状态机，解压/压缩引擎复用 internal/archive，文件选择复用
// internal/files 的选择模式（FM-15）。
package xd

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
	"github.com/ddtftx1/trux-toolbox-core/internal/files"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/pkgmgr"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

const (
	// defaultWidth / defaultHeight 是尚未收到 WindowSizeMsg 时的兜底内容区尺寸。
	defaultWidth  = 80
	defaultHeight = 24
)

// taskMode 区分解压/压缩任务（执行屏与结果页复用）。
type taskMode int

const (
	// modeExtract 表示解压任务。
	modeExtract taskMode = iota
	// modeCompress 表示压缩任务。
	modeCompress
)

// pickerPurpose 区分文件选择模式返回后进入哪个流程。
type pickerPurpose int

const (
	// pickerForArchive 选择压缩包（解压流程）。
	pickerForArchive pickerPurpose = iota
	// pickerForSource 选择压缩源（压缩流程）。
	pickerForSource
)

// compressFormat 是一个压缩格式选项。
type compressFormat struct {
	format    archive.Format
	label     string
	ext       string
	tool      string
	pkg       string
	available bool
	// provider 为 true 表示该格式由附加包提供（M8 融合格式），始终可用。
	provider bool
	// owner 是提供该格式的附加包 manifest name（provider 项有效）。
	owner string
}

// screen 标识解压缩模块的内部屏幕。
type screen int

const (
	// screenAction 是首屏动作选择（解压文件 / 压缩文件 / 取消）。
	screenAction screen = iota
	// screenMethod 是解压「选择方式」屏（输入路径 / 用文件管理器选择 / 取消）。
	screenMethod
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
	// screenRunning 是解压/压缩执行屏（U-05）。
	screenRunning
	// screenConfirmZipBomb 是 zip 超过 4GB 安全阈值后的二次确认屏。
	screenConfirmZipBomb
	// screenResult 是完成/错误页。
	screenResult
	// screenCompressSource 是压缩源选择屏。
	screenCompressSource
	// screenCompressInput 是手打压缩源路径屏。
	screenCompressInput
	// screenCompressFormat 是压缩格式选择屏。
	screenCompressFormat
	// screenCompressOutput 是压缩输出路径输入屏。
	screenCompressOutput
	// screenConfirmOverwrite 是输出文件已存在时的覆盖确认屏。
	screenConfirmOverwrite
	// screenConfirmInstall 是缺工具时「执行 pkg install」的确认屏（AR-05）。
	screenConfirmInstall
	// screenInstalling 是安装执行/流式输出屏。
	screenInstalling
	// screenExtendedFormat 是扩展归档格式提示屏（AR-09）。
	screenExtendedFormat
)

// resultStatus 是结果页的语义状态。
type resultStatus int

const (
	// resultSuccess 表示任务成功。
	resultSuccess resultStatus = iota
	// resultInterrupted 表示用户中断（已解压文件保留 / 临时文件已清理）。
	resultInterrupted
	// resultCanceled 表示用户取消（如拒绝 zip 超限解压）。
	resultCanceled
	// resultError 表示任务失败。
	resultError
)

// resultState 是结果页展示所需的数据。
type resultState struct {
	status  resultStatus
	target  string
	entries int
	total   int
	errText string
	size    int64
	elapsed time.Duration
}

// Options 是解压缩文件模块的依赖。
type Options struct {
	// HomeDir 用于路径展开与文件选择器起始目录。
	HomeDir string
	// LookPath 是外部工具查找；可为 nil（默认 executil.LookPath）。
	LookPath func(string) (string, error)
	// PickerOptions 复用文件管理器选择模式（SPEC FM-15）。
	PickerOptions files.Options
	// PkgOptions 注入包管理器依赖（AR-05 代装；零值使用真实 pkg，
	// 测试可注入 LookPath/Run 以避免真实安装）。
	PkgOptions pkgmgr.Options
	// ArchivePacks 是已启用（status=enabled，可能仍有 Unavailable）且声明了
	// archive 能力的附加包（M8/PK-23）。为空表示只用主包内置格式。
	ArchivePacks []packs.Package
}

// Model 是解压缩文件模块状态。
type Model struct {
	opts   Options
	width  int
	height int
	screen screen

	// 首屏动作选择。
	actionCursor int

	// 解压「选择方式」屏。
	methodCursor int

	// 输入压缩包路径屏。
	input    ui.Input
	inputErr string

	// 已选中的压缩包与文件管理器选择模式。
	archivePath      string
	picker           *files.Model
	pickerPurpose    pickerPurpose
	pickerReturn     screen
	unsupportedFocus int

	// 解压目标屏。
	targetInput   ui.Input
	targetErr     string
	pendingTarget string

	// 合并 / zip 超限 / 覆盖确认的按钮焦点：0=确认，1=取消。
	confirmFocus int

	// 压缩流程。
	compressSourceCursor int
	compressSourceInput  ui.Input
	compressSourceErr    string
	compressSource       string
	compressFormats      []compressFormat
	compressFormatIdx    int
	compressNotice       string
	compressOutput       ui.Input
	compressOutputErr    string
	compressPendingPath  string
	compressPendingSpec  archive.FormatSpec

	// 解压融合格式（M8）：选中的附加包格式；Owner=="" 表示内置格式。
	pendingUnpackSpec archive.FormatSpec

	// 任务执行状态（解压/压缩共用）。
	runID              int
	cancel             context.CancelFunc
	events             chan tea.Msg
	targetPath         string
	runningMode        taskMode
	runningDone        int
	runningTotal       int
	logs               []string
	phase              int
	lastAllowOverLimit bool
	runStarted         time.Time
	runningElapsed     time.Duration
	// runningProvider 表示当前任务由附加包执行（中断/清理语义与内置引擎不同）。
	runningProvider bool

	// 结果页。
	result      resultState
	resultFocus int
	resultMode  taskMode

	// AR-05 代装流程。
	installPkg          string
	installCommand      string
	installConfirmFocus int
	installRunID        int
	installCancel       context.CancelFunc
	installEvents       chan tea.Msg
	installOutput       []string

	// AR-09 扩展归档提示。
	extendedSuffix string
	extendedFocus  int
}

// 编译期断言：*Model 必须满足根模型的 ui.Module 契约（C-01）。
var _ ui.Module = (*Model)(nil)

// New 构造解压缩文件模块。
func New(opts Options) *Model {
	return &Model{
		opts:   opts,
		width:  defaultWidth,
		height: defaultHeight,
		screen: screenAction,
		input:  ui.NewInput(),
	}
}

// Init 不启动后台任务。
func (m *Model) Init() tea.Cmd { return nil }

// Update 处理尺寸、文件选择结果、任务事件与按键。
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
		if m.pickerPurpose == pickerForSource {
			return m, m.selectCompressSource(msg.Path)
		}
		return m, m.selectArchive(msg.Path)
	case files.SelectCanceledMsg:
		if m.screen == screenPicker {
			m.picker = nil
			m.screen = m.pickerReturn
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
	case compressDoneMsg:
		if msg.runID != m.runID {
			return m, nil
		}
		m.handleCompressDone(msg)
		return m, nil
	case tickMsg:
		if m.screen != screenRunning || msg.runID != m.runID {
			return m, nil
		}
		m.runningElapsed = time.Since(m.runStarted)
		return m, waitEvent(m.events)
	case installLogMsg:
		if m.screen != screenInstalling || msg.runID != m.installRunID {
			return m, nil
		}
		m.appendInstallLog(msg.line)
		return m, waitEvent(m.installEvents)
	case installDoneMsg:
		if m.screen != screenInstalling || msg.runID != m.installRunID {
			return m, nil
		}
		m.handleInstallDone(msg)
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
	case screenAction:
		return m.handleActionKey(msg)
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
	case screenCompressSource:
		return m.handleCompressSourceKey(msg)
	case screenCompressInput:
		return m.handleCompressInputKey(msg)
	case screenCompressFormat:
		return m.handleCompressFormatKey(msg)
	case screenCompressOutput:
		return m.handleCompressOutputKey(msg)
	case screenConfirmOverwrite:
		return m.handleOverwriteKey(msg)
	case screenConfirmInstall:
		return m.handleConfirmInstallKey(msg)
	case screenInstalling:
		return m.handleInstallingKey(msg)
	case screenExtendedFormat:
		return m.handleExtendedFormatKey(msg)
	default:
		return nil
	}
}

// handleActionKey 处理首屏动作选择：解压文件 / 压缩文件 / 取消。
func (m *Model) handleActionKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up":
		if m.actionCursor > 0 {
			m.actionCursor--
		}
	case "down":
		if m.actionCursor < 2 {
			m.actionCursor++
		}
	case "enter":
		switch m.actionCursor {
		case 0:
			m.resetToMethod()
		case 1:
			m.resetToCompressSource()
		case 2:
			return ui.BackToMenu()
		}
	case "esc":
		return ui.BackToMenu()
	}
	return nil
}

// handleMethodKey 处理解压「选择方式」屏：↑↓ 选项，Enter 确认，Esc 返回主菜单。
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
			return m.startPicker(pickerForArchive, screenMethod)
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
	spec, ok := m.detectUnpackSpec(path)
	if !ok {
		m.enterArchiveUnknownScreen(path)
		return nil
	}
	m.enterArchiveTarget(path, spec)
	return nil
}

// startPicker 进入文件管理器选择模式；cancelScreen 是选择模式取消后回到的屏幕。
func (m *Model) startPicker(purpose pickerPurpose, cancelScreen screen) tea.Cmd {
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
	m.pickerPurpose = purpose
	m.pickerReturn = cancelScreen
	m.screen = screenPicker
	return cmd
}

// selectArchive 处理选择模式返回的文件路径：非归档格式进入提示屏（XD-03）。
func (m *Model) selectArchive(path string) tea.Cmd {
	m.picker = nil
	m.archivePath = path
	spec, ok := m.detectUnpackSpec(path)
	if !ok {
		m.enterArchiveUnknownScreen(path)
		return nil
	}
	m.enterArchiveTarget(path, spec)
	return nil
}

// enterTarget 进入目标屏并填入默认目标目录（内置格式，SPEC XD-04）。
func (m *Model) enterTarget(path string) {
	m.enterArchiveTarget(path, archive.FormatSpec{})
}

// enterArchiveTarget 进入目标屏；附加包格式按命中的完整扩展名推导默认目标目录。
func (m *Model) enterArchiveTarget(path string, spec archive.FormatSpec) {
	m.pendingUnpackSpec = spec
	m.archivePath = path
	m.targetInput = ui.NewInput()
	if spec.Owner != "" {
		m.targetInput.SetValue(defaultTargetDirForSpec(path, spec))
	} else {
		m.targetInput.SetValue(defaultTargetDir(path))
	}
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
			return m.startPicker(pickerForArchive, screenMethod)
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
		return m.startUnpackTask(path)
	}
}

// handleMergeKey 处理合并确认：y/Enter 合并，n/Esc 返回目标屏。
func (m *Model) handleMergeKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left", "right":
		m.confirmFocus = 1 - m.confirmFocus
	case "y":
		return m.startUnpackTask(m.pendingTarget)
	case "n", "esc":
		m.screen = screenTarget
		m.confirmFocus = 0
	case "enter":
		if m.confirmFocus == 0 {
			return m.startUnpackTask(m.pendingTarget)
		}
		m.screen = screenTarget
		m.confirmFocus = 0
	}
	return nil
}

// handleRunningKey 处理执行屏：解压只响应 Ctrl+C；压缩响应 Ctrl+C/ Esc（U-05）。
func (m *Model) handleRunningKey(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	interrupt := key == "ctrl+c" || (m.runningMode == modeCompress && key == "esc")
	if interrupt && m.cancel != nil {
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

// handleResultKey 处理结果页：返回主菜单 / 再解压一个 / 再压缩一个；Esc 回对应流程首屏。
func (m *Model) handleResultKey(msg tea.KeyMsg) tea.Cmd {
	twoButtons := m.resultMode == modeExtract ||
		(m.resultMode == modeCompress && m.result.status == resultSuccess)
	switch msg.String() {
	case "left", "right":
		if twoButtons {
			m.resultFocus = 1 - m.resultFocus
		}
	case "enter":
		if m.resultFocus == 0 {
			return ui.BackToMenu()
		}
		m.resetAfterResult()
	case "esc":
		m.resetAfterResult()
	}
	return nil
}

// resetAfterResult 按任务类型回到「再解压一个」/「再压缩一个」的入口屏。
func (m *Model) resetAfterResult() {
	if m.resultMode == modeCompress {
		m.resetToCompressSource()
		return
	}
	m.resetToMethod()
}

// resetToMethod 回到解压「选择方式」屏并清空一次性的选择/结果状态。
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
	m.pendingUnpackSpec = archive.FormatSpec{}
	m.result = resultState{}
	m.logs = nil
	m.confirmFocus = 0
	m.resultFocus = 0
}

// resetToCompressSource 回到压缩源选择屏并清空压缩流程状态（「再压缩一个」）。
func (m *Model) resetToCompressSource() {
	if m.installCancel != nil {
		m.installCancel()
		m.installCancel = nil
	}
	m.installEvents = nil
	m.installOutput = nil
	m.installPkg = ""
	m.installCommand = ""
	m.installConfirmFocus = 0
	m.extendedFocus = 0
	m.screen = screenCompressSource
	m.compressSourceCursor = 0
	m.compressSource = ""
	m.compressSourceInput = ui.NewInput()
	m.compressSourceErr = ""
	m.compressFormats = nil
	m.compressFormatIdx = 0
	m.compressNotice = ""
	m.compressOutput = ui.NewInput()
	m.compressOutputErr = ""
	m.compressPendingPath = ""
	m.compressPendingSpec = archive.FormatSpec{}
	m.pendingUnpackSpec = archive.FormatSpec{}
	m.runningElapsed = 0
	m.runStarted = time.Time{}
	m.result = resultState{}
	m.logs = nil
	m.confirmFocus = 0
	m.resultFocus = 0
}

// handleCompressSourceKey 处理压缩源选择屏：输入路径 / 文件管理器选择 / 取消。
func (m *Model) handleCompressSourceKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up":
		if m.compressSourceCursor > 0 {
			m.compressSourceCursor--
		}
	case "down":
		if m.compressSourceCursor < 2 {
			m.compressSourceCursor++
		}
	case "enter":
		switch m.compressSourceCursor {
		case 0:
			m.compressSourceInput = ui.NewInput()
			m.compressSourceErr = ""
			m.screen = screenCompressInput
		case 1:
			return m.startPicker(pickerForSource, screenCompressSource)
		case 2:
			return ui.BackToMenu()
		}
	case "esc":
		m.screen = screenAction
	}
	return nil
}

// handleCompressInputKey 处理手打压缩源路径：Enter 提交，Esc 回压缩源屏。
func (m *Model) handleCompressInputKey(msg tea.KeyMsg) tea.Cmd {
	if msg.String() == "esc" {
		m.screen = screenCompressSource
		m.compressSourceErr = ""
		return nil
	}
	switch m.compressSourceInput.Update(msg) {
	case ui.InputSubmitted:
		return m.submitCompressSource()
	case ui.InputCanceled:
		m.screen = screenCompressSource
		m.compressSourceErr = ""
	}
	return nil
}

// submitCompressSource 校验压缩源（文件或目录、存在、可读）后进入格式屏。
func (m *Model) submitCompressSource() tea.Cmd {
	path, errText := m.resolveCompressSource(m.compressSourceInput.Value())
	if errText != "" {
		m.compressSourceErr = errText
		return nil
	}
	if bad := validateCompressSource(path); bad != "" {
		m.compressSourceErr = bad
		return nil
	}
	m.compressSource = path
	m.compressSourceErr = ""
	m.enterCompressFormat()
	return nil
}

// selectCompressSource 处理选择模式返回的压缩源；非法路径回到输入屏并红字提示。
func (m *Model) selectCompressSource(path string) tea.Cmd {
	m.picker = nil
	if bad := validateCompressSource(path); bad != "" {
		m.compressSourceInput = ui.NewInput()
		m.compressSourceInput.SetValue(path)
		m.compressSourceErr = bad
		m.screen = screenCompressInput
		return nil
	}
	m.compressSource = path
	m.compressSourceErr = ""
	m.enterCompressFormat()
	return nil
}

// enterCompressFormat 进入格式屏并按 LookPath 探测外部工具可用性。
//
// AR-05 要求缺失工具时可在本屏按 Enter 安装，因此即使只剩 zip 也保留格式屏，
// 不再按旧 XC-02 直接跳过（K-XC-01 的「跳过灰项」同样让位于 AR-05）。
func (m *Model) enterCompressFormat() {
	m.compressFormats = m.buildCompressFormats()
	if m.compressFormatIdx < 0 || m.compressFormatIdx >= len(m.compressFormats) {
		m.compressFormatIdx = 0
	}
	m.compressNotice = ""
	m.screen = screenCompressFormat
}

// buildCompressFormats 返回主包支持的三个压缩格式（zip / 7z / tar.gz）。
//
// rar 只能解压、不能压缩（AR-07 / 最新口径），因此不列入压缩格式屏；
// zip 恒可用，其余按 LookPath 探测工具。
func (m *Model) buildCompressFormats() []compressFormat {
	lookPath := m.opts.LookPath
	if lookPath == nil {
		lookPath = executil.LookPath
	}
	formats := make([]compressFormat, 0, len(archive.BuiltinFormats(archive.FormatOpPack))+4)
	for _, spec := range archive.BuiltinFormats(archive.FormatOpPack) {
		format := compressFormat{
			format:    formatForSpecName(spec.Name),
			label:     spec.Name,
			ext:       specPrimaryExt(spec),
			available: true,
		}
		switch spec.Name {
		case "7z":
			format.tool, format.pkg = tool7zName, pkg7zName
		case "tar.gz":
			format.tool, format.pkg = toolTarName, pkgTarName
		}
		if format.tool != "" {
			_, err := lookPath(format.tool)
			format.available = err == nil
		}
		formats = append(formats, format)
	}
	// 附加包提供的扩展压缩格式追加在后；provider 项始终可用（M8）。
	for _, spec := range m.providerFormatSpecs(archive.FormatOpPack) {
		formats = append(formats, compressFormat{
			label:     specPrimaryExt(spec),
			ext:       specPrimaryExt(spec),
			available: true,
			provider:  true,
			owner:     spec.Owner,
		})
	}
	return formats
}

// currentCompressFormat 返回当前选中的格式；越界时回退到 zip（防御）。
func (m *Model) currentCompressFormat() compressFormat {
	if m.compressFormatIdx >= 0 && m.compressFormatIdx < len(m.compressFormats) {
		return m.compressFormats[m.compressFormatIdx]
	}
	return compressFormat{format: archive.Zip, label: formatZipLabel, ext: formatZipExt, available: true}
}

// compressFormatFor 返回指定归档格式的选项；找不到时回退 zip。
func (m *Model) compressFormatFor(target archive.Format) compressFormat {
	for _, format := range m.compressFormats {
		if !format.provider && format.format == target {
			return format
		}
	}
	return compressFormat{format: archive.Zip, label: formatZipLabel, ext: formatZipExt, available: true}
}

// handleCompressFormatKey 处理格式选择：↑↓ 可停在任意项（含灰项，AR-05），
// 可用项 Enter 进入输出屏；不可用项 Enter 进入代装确认屏。
func (m *Model) handleCompressFormatKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up":
		if m.compressFormatIdx > 0 {
			m.compressFormatIdx--
		}
		m.compressNotice = ""
	case "down":
		if m.compressFormatIdx < len(m.compressFormats)-1 {
			m.compressFormatIdx++
		}
		m.compressNotice = ""
	case "enter":
		if len(m.compressFormats) == 0 {
			return nil
		}
		selected := m.compressFormats[m.compressFormatIdx]
		if !selected.available {
			m.promptInstall(selected)
			return nil
		}
		m.compressNotice = ""
		m.enterCompressOutput()
	case "esc":
		m.screen = screenCompressSource
	}
	return nil
}

// enterCompressOutput 进入输出路径屏并预填默认输出名（源名 + 格式扩展名）。
func (m *Model) enterCompressOutput() {
	format := m.currentCompressFormat()
	m.compressOutput = ui.NewInput()
	m.compressOutput.SetValue(defaultCompressOutput(m.compressSource, format))
	m.compressOutputErr = ""
	m.screen = screenCompressOutput
}

// handleCompressOutputKey 处理输出路径输入：Enter 校验/提交，Esc 回格式屏。
func (m *Model) handleCompressOutputKey(msg tea.KeyMsg) tea.Cmd {
	if msg.String() == "esc" {
		m.screen = screenCompressFormat
		m.compressOutputErr = ""
		return nil
	}
	switch m.compressOutput.Update(msg) {
	case ui.InputSubmitted:
		return m.submitCompressOutput()
	case ui.InputCanceled:
		m.screen = screenCompressFormat
		m.compressOutputErr = ""
	}
	return nil
}

// submitCompressOutput 校验输出路径（扩展名/父目录/覆盖）后开始压缩或进入覆盖确认。
func (m *Model) submitCompressOutput() tea.Cmd {
	format := m.currentCompressFormat()
	path, notice, errText := m.resolveCompressOutput(m.compressOutput.Value(), format)
	if errText != "" {
		m.compressOutputErr = errText
		return nil
	}
	m.compressNotice = notice
	spec, ok := m.detectPackExecution(path)
	if !ok {
		m.compressOutputErr = errOutputExtUnknown
		return nil
	}
	m.compressPendingSpec = spec
	if path == m.compressSource {
		m.compressOutputErr = errOutputIsSource
		return nil
	}
	if info, statErr := os.Stat(m.compressSource); statErr == nil && info.IsDir() {
		if isWithinDir(m.compressSource, path) {
			m.compressOutputErr = errOutputInsideSource
			return nil
		}
	}
	parent := filepath.Dir(path)
	parentInfo, parentErr := os.Stat(parent)
	switch {
	case parentErr != nil:
		m.compressOutputErr = errParentNotExist
		return nil
	case !parentInfo.IsDir():
		m.compressOutputErr = errParentNotDir
		return nil
	case !dirWritable(parent):
		m.compressOutputErr = errParentNotWritable
		return nil
	}
	info, statErr := os.Stat(path)
	switch {
	case statErr == nil && info.IsDir():
		m.compressOutputErr = errOutputIsDir
		return nil
	case statErr == nil:
		// 目标已存在：二次确认覆盖（默认焦点取消）。
		m.compressOutputErr = ""
		m.compressPendingPath = path
		m.confirmFocus = 1
		m.screen = screenConfirmOverwrite
		return nil
	case !errors.Is(statErr, fs.ErrNotExist):
		m.compressOutputErr = errPathStat
		return nil
	default:
		m.compressOutputErr = ""
		return m.startCompressTask(path, spec)
	}
}

// handleOverwriteKey 处理覆盖确认：y/Enter(焦点覆盖) 覆盖，n/Esc 回输出屏。
func (m *Model) handleOverwriteKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left", "right":
		m.confirmFocus = 1 - m.confirmFocus
	case "y":
		return m.startCompressTask(m.compressPendingPath, m.compressPendingSpec)
	case "n", "esc":
		m.screen = screenCompressOutput
		m.confirmFocus = 0
	case "enter":
		if m.confirmFocus == 0 {
			return m.startCompressTask(m.compressPendingPath, m.compressPendingSpec)
		}
		m.screen = screenCompressOutput
		m.confirmFocus = 0
	}
	return nil
}

// appendLog 追加一行任务日志，只保留最近 logCapacity 行。
func (m *Model) appendLog(line string) {
	if line == "" {
		return
	}
	m.logs = append(m.logs, line)
	if len(m.logs) > logCapacity {
		m.logs = append([]string(nil), m.logs[len(m.logs)-logCapacity:]...)
	}
}

// Close 释放模块资源：取消进行中的任务并关闭选择模式里的预览服务器等。
func (m *Model) Close() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if m.picker != nil {
		m.picker.Close()
	}
}
