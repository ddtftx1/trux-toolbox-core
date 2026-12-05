// Package vf 实现「校验文件」模块（SPEC VF-01..06，docs/KEYMAP.md K-VF；
// M8 融合扩展算法见 PACKAGING PK-23）。
//
// 状态机：选择方式屏 → 输入路径 / 文件管理器选择 →（多算法时）算法选择屏 →
// 输入期望值 → 计算进度 → 结果页（匹配/不匹配）。
//
// 约束：
//   - 算法 = 内置 SHA-256（复用 files.HashFileSHA256）+ 附加包声明的扩展算法；
//   - 选完文件后必须先输入期望值，只有输入合法才计算并比对；
//   - 扩展算法走 packrun 融合调用（argv --op hash --algo <algo> --src <path>）；
//   - 大文件校验可 Ctrl+C 中断，中断后停留结果页并显示「已中断」（VF-05/U-05）；
//   - 期望/实际哈希按终端宽度折行、不截断（VF-04）；
//   - 外部命令一律经 LookPath 绝对路径 + ctx 超时（C-03）；
//   - 面向用户文案集中在 strings.go（C-04）。
package vf

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
	"github.com/ddtftx1/trux-toolbox-core/internal/files"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// hashFile 是 SHA-256 计算入口；默认复用文件管理器实现，测试可替换（VF-06）。
var hashFile = files.HashFileSHA256

const (
	// defaultWidth / defaultHeight 是尚未收到 WindowSizeMsg 时的兜底尺寸。
	defaultWidth  = 80
	defaultHeight = 20
	// clipboardTimeout 是写剪贴板命令的超时。
	clipboardTimeout = 5 * time.Second
	// doneDeliverTimeout 是结果消息等待界面接收的上限，避免 goroutine 泄漏。
	doneDeliverTimeout = time.Second
	// sha256HexLength 是 SHA-256 十六进制串长度。
	sha256HexLength = 64
	// providerProgressInterval 是扩展算法（无内部进度）刷新"已运行时长"的间隔。
	providerProgressInterval = 200 * time.Millisecond
)

// Options 是校验文件模块的依赖。
type Options struct {
	// HomeDir 用于路径展开与文件选择器起始目录。
	HomeDir string
	// LookPath 是 termux-clipboard-set 等外部命令查找；可为 nil（默认 executil.LookPath）。
	LookPath func(string) (string, error)
	// PickerOptions 复用文件管理器选择模式（SPEC FM-15）。
	PickerOptions files.Options
	// HashPacks 是声明 hash 能力的附加包（app 负责过滤停用包，PK-20/PK-23）。
	HashPacks []packs.Package
}

// screen 标识校验文件模块内部的屏幕。
type screen int

const (
	// screenChoice 是「选择方式」屏（VF-02）。
	screenChoice screen = iota
	// screenInput 是手打路径屏。
	screenInput
	// screenPicker 是文件管理器选择模式（FM-15）。
	screenPicker
	// screenAlgorithm 是算法选择屏（仅当算法列表 >1）。
	screenAlgorithm
	// screenExpected 是输入期望值屏（选完文件/算法后）。
	screenExpected
	// screenProgress 是计算进度屏（VF-05/U-05）。
	screenProgress
	// screenResult 是结果页（VF-04）。
	screenResult
)

// choiceItem 是选择方式屏的条目（VF-02）。
type choiceItem int

const (
	// choiceItemInput 是「输入路径…」。
	choiceItemInput choiceItem = iota
	// choiceItemPicker 是「用文件管理器选择」。
	choiceItemPicker
	// choiceItemCancel 是「取消」。
	choiceItemCancel
	// choiceItemCount 是条目数。
	choiceItemCount = 3
)

// 结果页按钮下标（VF-04）。
const (
	resultBtnCopy = iota
	resultBtnReinput
	resultBtnReturn
)

// resultStatus 表示结果页的状态。
type resultStatus int

const (
	// resultOK 表示校验完成（是否匹配看 resultState.match）。
	resultOK resultStatus = iota
	// resultInterrupted 表示用户中断（VF-05）。
	resultInterrupted
	// resultFailed 表示校验失败。
	resultFailed
)

// progressState 是校验进度快照。
type progressState struct {
	read    int64
	total   int64
	elapsed time.Duration
	// indeterminate 表示扩展算法没有可解析的内部进度（显示不确定进度）。
	indeterminate bool
}

// resultState 是结果页数据。
type resultState struct {
	algorithm string
	expected  string
	actual    string
	match     bool
	elapsed   time.Duration
	status    resultStatus
	errText   string
}

// hashProgressMsg 是 SHA-256 进度消息。
type hashProgressMsg struct {
	seq     int
	read    int64
	total   int64
	elapsed time.Duration
}

// hashDoneMsg 是计算结束消息。
type hashDoneMsg struct {
	seq     int
	algo    string
	hash    string
	err     error
	elapsed time.Duration
}

// clipboardResultMsg 是写剪贴板命令的结果。
type clipboardResultMsg struct {
	err error
}

// Model 是校验文件模块状态。
type Model struct {
	opts   Options
	width  int
	height int
	screen screen

	// choiceCursor 是选择方式屏的光标（0=输入路径，1=文件管理器，2=取消）。
	choiceCursor  int
	input         ui.Input
	expectedInput ui.Input
	notice        string
	noticeError   bool

	// picker 是文件管理器选择模式实例；lastDir 记住上次目录。
	picker  *files.Model
	lastDir string

	// algos 是可用算法列表（首个恒为内置 SHA-256）；algoIdx/algoCursor 是选择状态。
	algos      []algorithm
	algoIdx    int
	algoCursor int

	// path 是已选文件；size 是它的字节数；expected 是本次校验的期望值。
	path     string
	size     int64
	expected string

	// 校验任务状态。
	seq             int
	hashCh          chan tea.Msg
	cancelHash      context.CancelFunc
	cancelRequested bool
	progress        progressState
	result          resultState
	buttons         ui.ButtonBar
}

// New 构造校验文件模块。
func New(opts Options) *Model {
	return &Model{
		opts:    opts,
		width:   defaultWidth,
		height:  defaultHeight,
		screen:  screenChoice,
		algos:   buildAlgorithms(opts.HashPacks),
		buttons: ui.NewButtonBar(btnCopyHash, btnReinput, btnReturn),
	}
}

// Init 不启动后台任务。
func (m *Model) Init() tea.Cmd { return nil }

// Close 取消仍在进行的校验（模块卸载/程序退出时的资源兜底）。
func (m *Model) Close() {
	if m.cancelHash != nil {
		m.cancelHash()
		m.cancelHash = nil
	}
}

// Update 处理尺寸、按键与异步消息。
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, m.forwardToPicker(msg)
	case tea.KeyMsg:
		return m, m.handleKey(msg)
	case files.SelectedMsg:
		if m.screen != screenPicker {
			return m, nil
		}
		return m, m.handlePickerSelected(msg)
	case files.SelectCanceledMsg:
		if m.screen != screenPicker {
			return m, nil
		}
		m.picker = nil
		m.screen = screenChoice
		m.clearNotice()
		return m, nil
	case hashProgressMsg:
		return m, m.handleHashProgress(msg)
	case hashDoneMsg:
		return m, m.handleHashDone(msg)
	case clipboardResultMsg:
		m.handleClipboardResult(msg)
		return m, nil
	}
	// 其余消息（文件管理器内部的扫描/进度等）在选择模式下转发给 picker。
	return m, m.forwardToPicker(msg)
}

// handleKey 按「当前屏幕」分发按键（K-VF）。
func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	switch m.screen {
	case screenPicker:
		return m.forwardToPicker(msg)
	case screenProgress:
		switch msg.String() {
		case "ctrl+c", "esc":
			m.cancelCheck()
		}
		return nil
	case screenInput:
		return m.handleInputKey(msg)
	case screenAlgorithm:
		return m.handleAlgorithmKey(msg)
	case screenExpected:
		return m.handleExpectedKey(msg)
	case screenResult:
		return m.handleResultKey(msg)
	default:
		return m.handleChoiceKey(msg)
	}
}

// handleChoiceKey 处理选择方式屏：↑↓ 选择，Enter 确认，Esc 返回主菜单（K-VF-01）。
func (m *Model) handleChoiceKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up":
		if m.choiceCursor > 0 {
			m.choiceCursor--
		}
	case "down":
		if m.choiceCursor < choiceItemCount-1 {
			m.choiceCursor++
		}
	case "enter":
		switch choiceItem(m.choiceCursor) {
		case choiceItemInput:
			m.input = ui.NewInput()
			m.screen = screenInput
			m.clearNotice()
		case choiceItemPicker:
			return m.openPicker()
		default:
			return ui.BackToMenu()
		}
	case "esc":
		return ui.BackToMenu()
	}
	return nil
}

// handleInputKey 处理路径输入：Enter 提交，Esc 回方式屏（K-VF-02）。
func (m *Model) handleInputKey(msg tea.KeyMsg) tea.Cmd {
	m.clearNotice()
	action := m.input.Update(sanitizeInputKey(msg))
	switch action {
	case ui.InputCanceled:
		m.screen = screenChoice
		m.clearNotice()
		return nil
	case ui.InputSubmitted:
		return m.submitPath(m.input.Value())
	}
	return nil
}

// submitPath 校验手打路径；合法则进入算法/期望值屏（VF-02）。
func (m *Model) submitPath(value string) tea.Cmd {
	value = strings.TrimSpace(value)
	if value == "" {
		m.setNotice(noticeInputEmpty, true)
		return nil
	}
	path := expandHome(value, m.opts.HomeDir)
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			m.setNotice(noticePathNotExist, true)
		} else {
			m.setNotice(noticePathUnreadable(err), true)
		}
		return nil
	}
	if info.IsDir() {
		m.setNotice(noticePathIsDir, true)
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		m.setNotice(noticeFileUnreadable(err), true)
		return nil
	}
	_ = file.Close()
	return m.chooseFile(path)
}

// handlePickerSelected 记录选择模式选中的文件，进入算法/期望值屏（K-VF-03）。
func (m *Model) handlePickerSelected(msg files.SelectedMsg) tea.Cmd {
	m.picker = nil
	m.lastDir = filepath.Dir(msg.Path)
	return m.chooseFile(msg.Path)
}

// chooseFile 记录已选文件：算法多于一个时先选算法，否则直接进入期望值屏。
func (m *Model) chooseFile(path string) tea.Cmd {
	m.path = path
	m.size = 0
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		m.size = info.Size()
	}
	m.expected = ""
	m.expectedInput = ui.NewInput()
	m.clearNotice()
	if len(m.algos) > 1 {
		// 算法屏默认停在 SHA-256（列表首项，VF-03 内置算法）。
		m.algoCursor = 0
		m.screen = screenAlgorithm
		return nil
	}
	m.algoIdx = 0
	m.screen = screenExpected
	return nil
}

// handleAlgorithmKey 处理算法选择屏：↑↓ 选择，Enter 确认，Esc 回方式屏。
func (m *Model) handleAlgorithmKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up":
		if m.algoCursor > 0 {
			m.algoCursor--
		}
	case "down":
		if m.algoCursor < len(m.algos)-1 {
			m.algoCursor++
		}
	case "enter":
		if len(m.algos) > 0 {
			m.algoIdx = m.algoCursor
		}
		m.screen = screenExpected
		m.clearNotice()
	case "esc":
		m.screen = screenChoice
		m.clearNotice()
	}
	return nil
}

// handleExpectedKey 处理期望值输入：Enter 提交，Esc 回方式屏；粘贴后按长度自动识别算法。
func (m *Model) handleExpectedKey(msg tea.KeyMsg) tea.Cmd {
	m.clearNotice()
	action := m.expectedInput.Update(sanitizeInputKey(msg))
	if msg.Paste {
		m.maybeAutoSwitchAlgo()
	}
	switch action {
	case ui.InputCanceled:
		m.screen = screenChoice
		m.clearNotice()
		return nil
	case ui.InputSubmitted:
		return m.submitExpected()
	}
	return nil
}

// submitExpected 校验期望值；合法才进入计算（长度/字符/空值均红字提示）。
func (m *Model) submitExpected() tea.Cmd {
	cleaned, errText := m.validateExpected(m.expectedInput.Value())
	if errText != "" {
		m.setNotice(errText, true)
		return nil
	}
	return m.beginCheck(m.path, cleaned)
}

// handleResultKey 处理结果页：←→/↑↓ 切按钮，Enter 执行，Esc 回方式屏（K-VF-04）。
func (m *Model) handleResultKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left", "up":
		m.buttons.SetCursor(wrapIndex(m.buttons.Cursor()-1, len(m.buttons.Labels())))
	case "right", "down":
		m.buttons.SetCursor(wrapIndex(m.buttons.Cursor()+1, len(m.buttons.Labels())))
	case "enter":
		return m.triggerResultButton()
	case "esc":
		m.screen = screenChoice
		m.clearNotice()
	}
	return nil
}

// triggerResultButton 执行结果页当前按钮（VF-04）。
func (m *Model) triggerResultButton() tea.Cmd {
	switch m.buttons.Cursor() {
	case resultBtnCopy:
		return m.copyHash()
	case resultBtnReinput:
		// 重新输入：文件与算法不变，回到期望值输入屏并回填上次输入便于修改。
		m.expectedInput = ui.NewInput()
		m.expectedInput.SetValue(m.result.expected)
		m.screen = screenExpected
		m.clearNotice()
		return nil
	default:
		m.screen = screenChoice
		m.clearNotice()
		return nil
	}
}

// beginCheck 用当前选中算法与给定期望值启动计算与比对。
func (m *Model) beginCheck(path, expected string) tea.Cmd {
	if path == "" {
		m.setNotice(noticeInputEmpty, true)
		return nil
	}
	algo := m.algorithm()
	m.path = path
	m.expected = expected
	m.seq++
	seq := m.seq
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelHash = cancel
	m.cancelRequested = false
	m.progress = progressState{indeterminate: algo.provider}
	m.result = resultState{algorithm: algo.name, expected: expected}
	m.clearNotice()
	m.screen = screenProgress
	ch := make(chan tea.Msg, 16)
	m.hashCh = ch
	start := time.Now()
	go func() {
		defer cancel()
		stopElapsed := make(chan struct{})
		if algo.provider {
			// 扩展算法没有内部进度回调：定时刷新"已运行时长"。
			go reportElapsed(ctx, stopElapsed, ch, seq, start)
		}
		hash, err := m.computeHash(ctx, algo, path, func(read, total int64) {
			select {
			case ch <- hashProgressMsg{seq: seq, read: read, total: total, elapsed: time.Since(start)}:
			case <-ctx.Done():
			}
		})
		close(stopElapsed)
		deliverHashMsg(ch, hashDoneMsg{
			seq:     seq,
			algo:    algo.name,
			hash:    hash,
			err:     err,
			elapsed: time.Since(start),
		})
	}()
	return waitHashMsg(ch)
}

// reportElapsed 在扩展算法运行期间定时发送进度消息，仅用于刷新已运行时长。
func reportElapsed(ctx context.Context, stop <-chan struct{}, ch chan<- tea.Msg, seq int, start time.Time) {
	ticker := time.NewTicker(providerProgressInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			select {
			case ch <- hashProgressMsg{seq: seq, elapsed: time.Since(start)}:
			case <-ctx.Done():
				return
			}
		}
	}
}

// cancelCheck 请求中断当前校验（Ctrl+C / Esc）；结果由 hashDoneMsg 送回。
func (m *Model) cancelCheck() {
	if m.screen != screenProgress || m.cancelHash == nil || m.cancelRequested {
		return
	}
	m.cancelRequested = true
	m.cancelHash()
	m.setNotice(noticeCancelRequested, false)
}

// handleHashProgress 更新进度并继续等待下一条消息。
func (m *Model) handleHashProgress(msg hashProgressMsg) tea.Cmd {
	if msg.seq != m.seq || m.screen != screenProgress {
		return nil
	}
	m.progress.read = msg.read
	m.progress.total = msg.total
	m.progress.elapsed = msg.elapsed
	return waitHashMsg(m.hashCh)
}

// handleHashDone 结束校验并停留结果页（VF-04/VF-05）：
// 完成时按当前算法做大小写不敏感比对，得出「匹配/不匹配」。
func (m *Model) handleHashDone(msg hashDoneMsg) tea.Cmd {
	if msg.seq != m.seq {
		return nil
	}
	if m.cancelHash != nil {
		m.cancelHash()
		m.cancelHash = nil
	}
	m.hashCh = nil
	m.progress.indeterminate = false
	m.progress.elapsed = msg.elapsed
	algoName := msg.algo
	if algoName == "" {
		algoName = m.algorithm().name
	}
	switch {
	case msg.err != nil && errors.Is(msg.err, context.Canceled):
		m.result = resultState{
			algorithm: algoName,
			expected:  m.expected,
			status:    resultInterrupted,
			elapsed:   msg.elapsed,
		}
	case msg.err != nil:
		m.result = resultState{
			algorithm: algoName,
			expected:  m.expected,
			status:    resultFailed,
			errText:   msg.err.Error(),
			elapsed:   msg.elapsed,
		}
	default:
		m.result = resultState{
			algorithm: algoName,
			expected:  m.expected,
			actual:    msg.hash,
			match:     hashValuesMatch(m.expected, msg.hash),
			status:    resultOK,
			elapsed:   msg.elapsed,
		}
	}
	m.buttons.SetCursor(0)
	m.clearNotice()
	m.screen = screenResult
	return nil
}

// copyHash 把实际哈希写入剪贴板；命令缺失时降级为屏幕显示 + 安装提示（VF-04/A-11）。
func (m *Model) copyHash() tea.Cmd {
	if m.result.status != resultOK || m.result.actual == "" {
		m.setNotice(noticeHashIncomplete, true)
		return nil
	}
	lookPath := m.opts.LookPath
	if lookPath == nil {
		lookPath = executil.LookPath
	}
	binary, err := lookPath(clipboardToolName)
	if err != nil {
		m.setNotice(noticeClipboardMissing, true)
		return nil
	}
	hash := m.result.actual
	ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
	command := exec.CommandContext(ctx, binary, hash)
	return func() tea.Msg {
		defer cancel()
		return clipboardResultMsg{err: command.Run()}
	}
}

// handleClipboardResult 说明复制结果（A-11：成功/失败都不静默）。
func (m *Model) handleClipboardResult(msg clipboardResultMsg) {
	if msg.err != nil {
		m.setNotice(noticeCopyFailed(msg.err), true)
		return
	}
	m.setNotice(noticeCopied, false)
}

// openPicker 进入文件管理器选择模式（FM-15/K-VF-03）。
func (m *Model) openPicker() tea.Cmd {
	opts := m.opts.PickerOptions
	opts.SelectMode = true
	switch {
	case m.lastDir != "":
		opts.StartDir = m.lastDir
	case m.opts.HomeDir != "":
		opts.StartDir = m.opts.HomeDir
	}
	m.picker = files.New(opts)
	m.screen = screenPicker
	m.clearNotice()
	// 把当前内容区尺寸同步给 picker，避免首帧按默认尺寸渲染。
	return m.forwardToPicker(tea.WindowSizeMsg{Width: m.width, Height: m.height})
}

// forwardToPicker 把消息转发给选择模式实例（若存在）。
func (m *Model) forwardToPicker(msg tea.Msg) tea.Cmd {
	if m.picker == nil {
		return nil
	}
	updated, cmd := m.picker.Update(msg)
	if next, ok := updated.(*files.Model); ok {
		m.picker = next
	}
	return cmd
}

// waitHashMsg 返回读取下一条校验消息的 tea.Cmd。
func waitHashMsg(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg { return <-ch }
}

// deliverHashMsg 把结束消息送回界面；界面已离开时最多等待 doneDeliverTimeout。
func deliverHashMsg(ch chan<- tea.Msg, msg tea.Msg) {
	select {
	case ch <- msg:
	case <-time.After(doneDeliverTimeout):
	}
}

// sanitizeInputKey 去掉粘贴内容里的换行，避免单行输入被污染（K-VF-02）。
func sanitizeInputKey(msg tea.KeyMsg) tea.KeyMsg {
	if !msg.Paste {
		return msg
	}
	cleaned := make([]rune, 0, len(msg.Runes))
	for _, r := range msg.Runes {
		if r == '\n' || r == '\r' {
			continue
		}
		cleaned = append(cleaned, r)
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: cleaned, Paste: true}
}

// expandHome 展开 ~ 前缀；相对路径按 HomeDir 解析（VF-02）。
func expandHome(value, home string) string {
	switch {
	case value == "~":
		if home == "" {
			return value
		}
		return home
	case strings.HasPrefix(value, "~/"):
		if home == "" {
			return value
		}
		return filepath.Join(home, value[2:])
	case filepath.IsAbs(value):
		return filepath.Clean(value)
	default:
		return filepath.Join(home, value)
	}
}

// wrapIndex 在 [0,size) 内循环移动下标。
func wrapIndex(index, size int) int {
	if size <= 0 {
		return 0
	}
	return ((index % size) + size) % size
}

// setNotice 设置提示（noticeError 决定红字/普通色）。
func (m *Model) setNotice(text string, isError bool) {
	m.notice = text
	m.noticeError = isError
}

// clearNotice 清空提示。
func (m *Model) clearNotice() {
	m.notice = ""
	m.noticeError = false
}

// Context 返回顶栏右侧上下文（U-01）；选择模式下显示当前目录。
func (m *Model) Context() string {
	if m.screen == screenPicker && m.picker != nil {
		return selectContext(m.picker.CurrentDir())
	}
	switch m.screen {
	case screenInput:
		return contextInput
	case screenAlgorithm:
		return contextAlgorithm
	case screenExpected:
		return contextExpected
	case screenProgress:
		return contextProgress
	case screenResult:
		return contextResult
	default:
		return contextChoice
	}
}

// Hints 返回底栏提示（U-02）。
func (m *Model) Hints() []ui.Hint {
	if m.screen == screenPicker && m.picker != nil {
		return m.picker.Hints()
	}
	switch m.screen {
	case screenInput:
		return inputScreenHints()
	case screenAlgorithm:
		return algorithmScreenHints()
	case screenExpected:
		return expectedScreenHints()
	case screenProgress:
		return progressScreenHints()
	case screenResult:
		return resultScreenHints()
	default:
		return choiceScreenHints()
	}
}

var _ ui.Module = (*Model)(nil)
