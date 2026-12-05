// model.go 实现下载模块的 bubbletea 界面模型：任务列表、按钮栏、日志区、
// 新增 URL 输入、ETag 变化确认，以及暂停/取消/清除等操作（SPEC DL-01..DL-04）。
package download

import (
	"errors"
	"fmt"
	pathpkg "path"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// focusArea 表示当前焦点在任务列表还是按钮栏（KEYMAP K-G-01）。
type focusArea int

const (
	focusList focusArea = iota
	focusButtons
)

// 按钮下标，与 NewButtonBar 的标签顺序一致（SPEC DL-03 / KEYMAP K-DL-01）。
const (
	buttonAdd = iota
	buttonToggle
	buttonCancel
	buttonClearDone
	buttonLogFull
	buttonBack
)

// maxLogLines 是内存中保留的日志行数上限。
const maxLogLines = 256

// eventPollInterval 是引擎事件轮询间隔（与 10Hz 刷新节奏一致）。
const eventPollInterval = 100 * time.Millisecond

// Model 是下载模块的屏幕模型。
type Model struct {
	engine *Engine

	width  int
	height int

	tasks  []Task
	cursor int
	focus  focusArea

	buttons ui.ButtonBar

	logs    []string
	logFull bool

	adding bool
	input  ui.Input

	storageNotice string
	confirmID     string
	waiting       bool // 是否已有一个未完成的轮询 waiter，保证同一时刻只有一个
}

// downloadPollMsg 是轮询引擎事件的消息。
//
// 用定时器轮询而不是阻塞读事件通道：模块被缓存且暂时离开主界面时，
// 消息会被根模型丢弃；轮询定时器随之停止，重新进入通过 Init/Resume
// 可以安全恢复，不会留下永久卡住的 waiter。
type downloadPollMsg struct{}

// New 构造下载模块模型。opts 由 app 注入 Resolver/HomeDir/HTTPClient。
func New(opts Options) *Model {
	engine := NewEngine(opts)
	model := &Model{
		engine:  engine,
		buttons: ui.NewButtonBar(ButtonAdd, ButtonToggle, ButtonCancel, ButtonClearDone, ButtonLogFull, ButtonBack),
		width:   80,
		height:  20,
	}
	if engine.homeErr != nil {
		model.appendLog(fmt.Sprintf("%v", engine.homeErr))
		return model
	}
	dir, fallback := engine.DownloadDir()
	model.appendLog(fmt.Sprintf(logDirText, dir))
	if fallback {
		notice := fmt.Sprintf(logStorageFallbackText, dir)
		model.storageNotice = notice
		model.appendLog(notice)
	}
	return model
}

// Init 刷新任务快照并开始轮询引擎事件。
func (m *Model) Init() tea.Cmd {
	m.refresh()
	return m.waitEvent()
}

// Resume 供 app 从主菜单返回本模块时调用：刷新任务快照并恢复事件轮询。
// 已有一个未完成的 waiter 时会复用，不重复起。
func (m *Model) Resume() tea.Cmd {
	m.refresh()
	if m.waiting {
		return nil
	}
	return m.waitEvent()
}

// Close 供 app 离开模块/退出时调用：暂停所有运行任务并保留临时文件供续传。
// 不关闭引擎事件通道，因此再次 Resume 仍可继续使用。
func (m *Model) Close() {
	m.pauseRunning()
	// 离开模块后旧轮询消息会被根模型丢弃；清掉等待标记，让下次 Resume/Init 能重新挂起。
	m.waiting = false
}

// Update 处理窗口尺寸、按键与引擎事件。
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch message := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = message.Width, message.Height
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(message)
	case downloadPollMsg:
		m.waiting = false
		for _, event := range m.drainEngineEvents() {
			m.applyEvent(event)
		}
		return m, m.waitEvent()
	default:
		return m, nil
	}
}

// Context 返回顶栏右侧上下文（SPEC U-01）。
func (m *Model) Context() string { return Context }

// Hints 返回底栏提示，按当前交互状态选择（SPEC U-02）。
func (m *Model) Hints() []ui.Hint {
	switch {
	case m.confirmID != "":
		return hintsConfirm
	case m.adding:
		return hintsAdding
	case m.logFull:
		return hintsLogFull
	case m.focus == focusButtons:
		return hintsButtons
	default:
		return hintsList
	}
}

// waitEvent 返回下一次轮询命令；同一时刻只允许一个未完成的 waiter。
func (m *Model) waitEvent() tea.Cmd {
	if m.waiting {
		return nil
	}
	m.waiting = true
	return tea.Tick(eventPollInterval, func(time.Time) tea.Msg { return downloadPollMsg{} })
}

// drainEngineEvents 非阻塞取走当前已排队的引擎事件。
func (m *Model) drainEngineEvents() []Event {
	events := make([]Event, 0, 8)
	for {
		select {
		case event := <-m.engine.Events():
			events = append(events, event)
		default:
			return events
		}
	}
}

// handleKey 按「确认 → 输入 → 日志全屏 → 列表/按钮」的顺序分发按键。
func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if m.confirmID != "" {
		switch key {
		case "y", "enter":
			m.confirmRestart()
		case "n", "esc":
			m.confirmID = ""
		}
		return m, nil
	}
	if m.adding {
		switch m.input.Update(msg) {
		case ui.InputSubmitted:
			m.submitURL()
		case ui.InputCanceled:
			m.adding = false
			m.input.Clear()
		}
		return m, nil
	}
	if key == "ctrl+c" {
		m.pauseRunning()
		return m, nil
	}
	if m.logFull {
		if key == "esc" {
			m.logFull = false
		}
		return m, nil
	}
	if key == "esc" {
		m.pauseRunning()
		return m, ui.BackToMenu()
	}

	if m.focus == focusButtons {
		if key == "up" {
			m.focus = focusList
			return m, nil
		}
		if m.buttons.Update(msg) {
			return m, m.triggerButton()
		}
		return m, nil
	}

	switch key {
	case "up":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down":
		if m.cursor < len(m.tasks)-1 {
			m.cursor++
		} else {
			m.focus = focusButtons
		}
	case "enter":
		m.toggleSelected()
	}
	return m, nil
}

// applyEvent 把引擎事件并入模型状态。
func (m *Model) applyEvent(event Event) {
	m.refresh()
	switch event.Kind {
	case eventLog:
		m.appendLog(m.decorate(event))
	case eventState:
		if event.Err != nil && errors.Is(event.Err, ErrETagMismatch) {
			m.confirmID = event.TaskID
		}
	}
}

// refresh 从引擎拉取任务快照并夹取光标。
func (m *Model) refresh() {
	m.tasks = m.engine.Tasks()
	if len(m.tasks) == 0 {
		m.cursor = 0
		return
	}
	if m.cursor >= len(m.tasks) {
		m.cursor = len(m.tasks) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

// selectedTask 返回当前选中任务。
func (m *Model) selectedTask() (Task, bool) {
	if m.cursor < 0 || m.cursor >= len(m.tasks) {
		return Task{}, false
	}
	return m.tasks[m.cursor], true
}

// toggleSelected 开始/继续/暂停选中任务（KEYMAP K-DL：Enter）。
func (m *Model) toggleSelected() {
	task, ok := m.selectedTask()
	if !ok {
		m.appendLog(noticeNoTaskText)
		return
	}
	if task.Err != nil && errors.Is(task.Err, ErrETagMismatch) {
		m.confirmID = task.ID
		return
	}
	switch task.Status {
	case StatusRunning:
		m.engine.Pause(task.ID)
	case StatusPending, StatusPaused, StatusFailed, StatusCanceled:
		m.engine.Start(task.ID)
	case StatusDone:
		m.appendLog(noticeAlreadyDoneText)
	}
}

// cancelSelected 取消选中任务。
func (m *Model) cancelSelected() {
	task, ok := m.selectedTask()
	if !ok {
		m.appendLog(noticeNoTaskText)
		return
	}
	if task.Status == StatusDone || task.Status == StatusCanceled {
		m.appendLog(noticeCannotCancelText)
		return
	}
	if task.Err != nil && errors.Is(task.Err, ErrETagMismatch) {
		m.confirmID = task.ID
		return
	}
	m.engine.Cancel(task.ID)
}

// pauseRunning 中断所有正在传输的任务（Ctrl+C / Esc 离开模块），保留临时文件。
func (m *Model) pauseRunning() {
	paused := false
	for _, task := range m.engine.Tasks() {
		if task.Status == StatusRunning {
			m.engine.Pause(task.ID)
			paused = true
		}
	}
	if paused {
		m.appendLog(logInterruptedText)
	}
}

// triggerButton 触发当前焦点按钮；「返回」按钮与 Esc 等价（暂停任务后回主菜单）。
func (m *Model) triggerButton() tea.Cmd {
	switch m.buttons.Cursor() {
	case buttonAdd:
		m.adding = true
		m.input.Clear()
	case buttonToggle:
		m.toggleSelected()
	case buttonCancel:
		m.cancelSelected()
	case buttonClearDone:
		cleared := m.engine.ClearDone()
		if cleared == 0 {
			m.appendLog(noticeNoDoneText)
		} else {
			m.appendLog(fmt.Sprintf(logClearedText, cleared))
		}
		m.refresh()
	case buttonLogFull:
		m.logFull = true
	case buttonBack:
		m.pauseRunning()
		return ui.BackToMenu()
	}
	return nil
}

// submitURL 把输入框内容加为任务。
func (m *Model) submitURL() {
	raw := strings.TrimSpace(m.input.Value())
	if raw == "" {
		m.appendLog(noticeEmptyURLText)
		return
	}
	_, err := m.engine.Add(raw)
	if err != nil {
		m.appendLog(err.Error())
		return
	}
	m.adding = false
	m.input.Clear()
	m.refresh()
	m.cursor = len(m.tasks) - 1
}

// confirmRestart 在 ETag 变化确认框里选择重新下载。
func (m *Model) confirmRestart() {
	id := m.confirmID
	m.confirmID = ""
	name := ""
	if task, ok := m.engine.Task(id); ok {
		name = pathpkg.Base(task.Dest)
	}
	m.appendLog(fmt.Sprintf(logConfirmRestartText, name))
	m.engine.StartForce(id)
	m.refresh()
}

// decorate 给任务级日志加上文件名前缀。
func (m *Model) decorate(event Event) string {
	if event.TaskID == "" {
		return event.Message
	}
	for _, task := range m.tasks {
		if task.ID == event.TaskID {
			return pathpkg.Base(task.Dest) + " " + event.Message
		}
	}
	return event.Message
}

// appendLog 追加一条带时间戳的日志，超过上限丢弃最旧行。
func (m *Model) appendLog(text string) {
	m.logs = append(m.logs, "["+time.Now().Format("15:04:05")+"] "+text)
	if len(m.logs) > maxLogLines {
		m.logs = append([]string(nil), m.logs[len(m.logs)-maxLogLines:]...)
	}
}
