// ping_ui.go 实现 Ping 模块屏幕：输入框 → 选项区 → 结果区，边跑边刷（SPEC NP-01..NP-04）。
package netprobe

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// Ping 焦点分配；选项顺序即 ↑↓ 的移动顺序（K-NP）。
const (
	pingFocusInput = iota
	pingFocusProtocol
	pingFocusCount
	pingFocusInterval
	pingFocusPort
	pingFocusCustomPort
)

// Ping 选项取值（SPEC NP-02）。
var (
	pingProtocols      = []Protocol{ProtocolAuto, ProtocolTCP}
	pingProtocolLabels = []string{protocolICMP, protocolTCP}

	pingCountOptions = []int{1, 4, 10, 20}
	pingCountLabels  = []string{"1", "4", "10", "20"}

	pingIntervals     = []time.Duration{200 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second}
	pingIntervalLabel = []string{"0.2s", "0.5s", "1s", "2s"}

	pingPorts       = []int{80, 443, 8080, 0} // 0 表示自定义
	pingPortLabels  = []string{"80", "443", "8080", valueCustom}
	pingEventBuffer = 128
)

// pingEventKind 是后台 Ping 发回的事件类型。
type pingEventKind int

const (
	pingEventMethod pingEventKind = iota
	pingEventResult
	pingEventDone
	pingEventFailed
)

// pingEvent 是 Ping 引擎发回 UI 的一条事件。
type pingEvent struct {
	kind    pingEventKind
	method  Method
	icmpErr error
	result  PingResult
	err     error
}

// pingEventMsg 携带 runID，避免中断后的旧事件污染新结果。
type pingEventMsg struct {
	runID uint64
	event pingEvent
}

// PingModel 是 Ping 模块屏幕，实现 ui.Module。
type PingModel struct {
	opts Options

	width  int
	height int
	focus  int

	host       ui.Input
	customPort ui.Input

	protocolIdx int
	countIdx    int
	intervalIdx int
	portIdx     int

	notice      string
	methodLine  string
	errLine     string
	results     []PingResult
	stats       PingStats
	running     bool
	done        bool
	failed      bool
	interrupted bool

	runID  uint64
	events chan pingEvent
	cancel context.CancelFunc
}

// 编译期断言：PingModel 必须满足根模型的 ui.Module 契约。
var _ ui.Module = (*PingModel)(nil)

// NewPing 构造 Ping 模块；Resolver 由根模型通过 Options 注入（C-05）。
func NewPing(opts Options) *PingModel {
	model := &PingModel{
		opts:        opts,
		width:       80,
		height:      24,
		protocolIdx: 0,
		countIdx:    1, // 默认 4 次
		intervalIdx: 2, // 默认 1s
		portIdx:     1, // 默认 443
	}
	model.customPort.SetValue(defaultCustomPortText)
	return model
}

// Init 不启动后台命令；Enter 时才真正开始探测。
func (m *PingModel) Init() tea.Cmd {
	return nil
}

// Update 处理窗口尺寸、后台事件与按键。
func (m *PingModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case pingEventMsg:
		if msg.runID != m.runID {
			return m, nil
		}
		return m.handleEvent(msg.event)
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// handleKey 实现 K-NP：↑↓ 移动、←→ 改值、Enter 执行/切换、Esc 返回、Ctrl+C 中断。
func (m *PingModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		if m.running && m.cancel != nil {
			m.interrupted = true
			m.cancel()
		}
		return m, nil
	}
	m.notice = ""
	switch key {
	case "esc":
		// K-G：输入态内 Esc 先退出输入（blur），再按一次才返回主菜单。
		if m.focus == pingFocusInput || m.focus == pingFocusCustomPort {
			m.focus = m.blurFocus()
			return m, nil
		}
		if m.running && m.cancel != nil {
			m.cancel()
			m.interrupted = true
		}
		return m, ui.BackToMenu()
	case "up":
		m.moveFocus(-1)
	case "down":
		m.moveFocus(1)
	case "left":
		if m.focusOnOption() {
			m.cycleOption(m.focus, -1)
		} else {
			m.updateInput(msg)
		}
	case "right":
		if m.focusOnOption() {
			m.cycleOption(m.focus, 1)
		} else {
			m.updateInput(msg)
		}
	case "enter":
		if m.focusOnOption() {
			m.cycleOption(m.focus, 1)
			return m, nil
		}
		return m, m.start()
	default:
		m.updateInput(msg)
	}
	return m, nil
}

// updateInput 把按键交给当前输入框。
func (m *PingModel) updateInput(msg tea.KeyMsg) {
	switch {
	case m.focus == pingFocusInput:
		m.host.Update(msg)
	case m.focus == pingFocusCustomPort:
		m.customPort.Update(msg)
	}
}

// focusOnOption 判断焦点是否落在选项行上。
func (m *PingModel) focusOnOption() bool {
	return m.focus != pingFocusInput && m.focus != pingFocusCustomPort
}

// blurFocus 把焦点从输入框移到选项区：自定义端口输入框回到端口行，主机输入框回到协议行。
func (m *PingModel) blurFocus() int {
	if m.focus == pingFocusCustomPort {
		return pingFocusPort
	}
	return pingFocusProtocol
}

// focusIDs 返回当前可见的焦点顺序（自定义端口仅在选中「自定义」时出现）。
func (m *PingModel) focusIDs() []int {
	ids := []int{pingFocusInput, pingFocusProtocol, pingFocusCount, pingFocusInterval, pingFocusPort}
	if m.portCustom() {
		ids = append(ids, pingFocusCustomPort)
	}
	return ids
}

// moveFocus 在可见焦点之间循环移动。
func (m *PingModel) moveFocus(delta int) {
	ids := m.focusIDs()
	index := 0
	for i, id := range ids {
		if id == m.focus {
			index = i
			break
		}
	}
	m.focus = ids[cycleIndex(index, len(ids), delta)]
}

// cycleOption 切换当前选项取值（Enter 与 ←→ 共用）。
func (m *PingModel) cycleOption(focus, delta int) {
	switch focus {
	case pingFocusProtocol:
		m.protocolIdx = cycleIndex(m.protocolIdx, len(pingProtocols), delta)
	case pingFocusCount:
		m.countIdx = cycleIndex(m.countIdx, len(pingCountOptions), delta)
	case pingFocusInterval:
		m.intervalIdx = cycleIndex(m.intervalIdx, len(pingIntervals), delta)
	case pingFocusPort:
		m.portIdx = cycleIndex(m.portIdx, len(pingPorts), delta)
		if !m.portCustom() && m.focus == pingFocusCustomPort {
			m.focus = pingFocusPort
		}
	}
}

// portCustom 判断 TCP 端口是否选了「自定义」。
func (m *PingModel) portCustom() bool {
	return pingPorts[m.portIdx] == 0
}

// portValue 返回有效端口；非法时返回 0。
func (m *PingModel) portValue() int {
	if !m.portCustom() {
		return pingPorts[m.portIdx]
	}
	value, err := strconv.Atoi(strings.TrimSpace(m.customPort.Value()))
	if err != nil || value < 1 || value > 65535 {
		return 0
	}
	return value
}

// start 校验输入并启动后台 Ping，返回等待第一条事件的命令。
func (m *PingModel) start() tea.Cmd {
	if m.running {
		return nil
	}
	host := strings.TrimSpace(m.host.Value())
	if host == "" {
		m.notice = msgPingNeedHost
		return nil
	}
	port := m.portValue()
	if port <= 0 {
		m.notice = msgPingBadPort
		return nil
	}

	m.running = true
	m.done = false
	m.failed = false
	m.interrupted = false
	m.stats = PingStats{}
	m.results = nil
	m.methodLine = ""
	m.errLine = ""
	m.runID++
	runID := m.runID

	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	events := make(chan pingEvent, pingEventBuffer)
	m.events = events

	config := PingConfig{
		Protocol: pingProtocols[m.protocolIdx],
		Count:    pingCountOptions[m.countIdx],
		Interval: pingIntervals[m.intervalIdx],
		Port:     port,
		Resolver: m.opts.resolver(),
		OnMethod: func(method Method, icmpErr error) {
			event := pingEvent{kind: pingEventMethod, method: method, icmpErr: icmpErr}
			select {
			case events <- event:
			case <-ctx.Done():
			}
		},
	}
	go func() {
		_, err := Ping(ctx, host, config, func(result PingResult) {
			event := pingEvent{kind: pingEventResult, result: result}
			select {
			case events <- event:
			case <-ctx.Done():
			}
		})
		event := pingEvent{kind: pingEventDone}
		if err != nil {
			event = pingEvent{kind: pingEventFailed, err: err}
		}
		// 终止事件必须无条件投递（不能与 ctx.Done() 竞争）：Ctrl+C 取消后
		// select 会随机丢弃 Done，导致 UI 永远 running=true、统计不显示。
		// 事件数受 Count(<=20) 限制，128 缓冲足以保证这里不会阻塞。
		events <- event
	}()
	return m.waitEvent(runID)
}

// waitEvent 返回读取下一条后台事件的命令。
func (m *PingModel) waitEvent(runID uint64) tea.Cmd {
	events := m.events
	return func() tea.Msg {
		event, ok := <-events
		if !ok {
			return pingEventMsg{runID: runID, event: pingEvent{kind: pingEventDone}}
		}
		return pingEventMsg{runID: runID, event: event}
	}
}

// handleEvent 把后台事件写入模型；运行中继续等待下一条。
func (m *PingModel) handleEvent(event pingEvent) (tea.Model, tea.Cmd) {
	switch event.kind {
	case pingEventMethod:
		m.methodLine = pingMethodLine(event.method, event.icmpErr)
	case pingEventResult:
		m.results = append(m.results, event.result)
	case pingEventFailed:
		// Ctrl+C 在解析阶段取消：展示「已中断」而不是「解析失败」。
		if event.err != nil && errors.Is(event.err, context.Canceled) {
			m.interrupted = true
			m.failed = false
			m.errLine = ""
			m.stats = ComputeStats(m.results)
			m.done = true
			m.running = false
			break
		}
		m.errLine = event.err.Error()
		m.failed = true
		m.done = true
		m.running = false
	case pingEventDone:
		m.stats = ComputeStats(m.results)
		m.done = true
		m.running = false
	}
	if m.running {
		return m, m.waitEvent(m.runID)
	}
	return m, nil
}

// Context 返回顶栏右侧上下文（SPEC U-01）。
func (m *PingModel) Context() string {
	return contextPing
}

// Hints 返回底栏提示（SPEC U-02）。
func (m *PingModel) Hints() []ui.Hint {
	return pingHints
}

// View 渲染内容区，行数不超过 height、每行不超过 width（SPEC U-03/U-08）。
func (m *PingModel) View() string {
	width, height := m.viewSize()
	return strings.Join(m.render(width, height), "\n")
}

// viewSize 返回兜底尺寸（根模型会先下发 tea.WindowSizeMsg）。
func (m *PingModel) viewSize() (int, int) {
	width, height := m.width, m.height
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	return width, height
}

// labelWidth 返回当前可见行标签的最大显示宽度。
func (m *PingModel) labelWidth() int {
	labels := []string{labelPingHost, labelProtocol, labelCount, labelInterval, labelTCPPort}
	if m.portCustom() {
		labels = append(labels, labelPortCustom)
	}
	return labelsWidth(labels...)
}

// render 生成恰好 height 行的内容。
func (m *PingModel) render(width, height int) []string {
	labelWidth := m.labelWidth()
	lines := make([]string, 0, height)
	lines = append(lines, inputLine(labelPingHost, m.host, m.focus == pingFocusInput, placeholderPingHost, labelWidth, width))

	options := []struct {
		label   string
		value   string
		focusID int
	}{
		{labelProtocol, pingProtocolLabels[m.protocolIdx], pingFocusProtocol},
		{labelCount, pingCountLabels[m.countIdx], pingFocusCount},
		{labelInterval, pingIntervalLabel[m.intervalIdx], pingFocusInterval},
		{labelTCPPort, pingPortLabels[m.portIdx], pingFocusPort},
	}
	for _, option := range options {
		if len(lines) >= height {
			return lines
		}
		lines = append(lines, optionLine(option.label, option.value, labelWidth, m.focus == option.focusID, width))
	}
	if m.portCustom() && len(lines) < height {
		lines = append(lines, inputLine(labelPortCustom, m.customPort, m.focus == pingFocusCustomPort, defaultCustomPortText, labelWidth, width))
	}
	if len(lines) < height {
		lines = append(lines, separatorLine(width))
	}
	if m.running && len(lines) < height {
		total := pingCountOptions[m.countIdx]
		ratio := 0.0
		if total > 0 {
			ratio = float64(len(m.results)) / float64(total)
		}
		label := fmt.Sprintf("%d/%d", len(m.results), total)
		lines = append(lines, ui.RenderProgress(ratio, label, width))
	}
	remaining := height - len(lines)
	if remaining > 0 {
		lines = append(lines, renderResultArea(m.resultLines(), width, remaining)...)
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return lines
}

// resultLines 组装结果区文本（method 首行、逐次结果、统计）。
func (m *PingModel) resultLines() []string {
	lines := make([]string, 0, len(m.results)+8)
	if m.notice != "" {
		lines = append(lines, m.notice)
	}
	if m.errLine != "" {
		lines = append(lines, m.errLine)
	}
	if m.methodLine != "" {
		lines = append(lines, m.methodLine)
	}
	if m.running && m.methodLine == "" && m.errLine == "" {
		lines = append(lines, msgPingStarting)
	}
	if !m.running && !m.done && m.methodLine == "" && m.errLine == "" {
		lines = append(lines, msgPingIdleHint)
	}
	for _, result := range m.results {
		if line := formatPingResult(result); line != "" {
			lines = append(lines, line)
		}
	}
	if m.done && !m.failed {
		if m.interrupted {
			lines = append(lines, msgPingInterrupted)
		}
		lines = append(lines, msgPingStatsTitle)
		lines = append(lines, fmt.Sprintf(fmtPingStatsCount, m.stats.Sent, m.stats.Recv, formatPercent(m.stats.LossRate)))
		minText, avgText, maxText, mdevText := valueDash, valueDash, valueDash, valueDash
		if m.stats.Recv > 0 {
			minText = formatRTT(m.stats.Min)
			avgText = formatRTT(m.stats.Avg)
			maxText = formatRTT(m.stats.Max)
			mdevText = formatRTT(m.stats.Mdev)
		}
		lines = append(lines, fmt.Sprintf(fmtPingStatsTail, minText, avgText, maxText, mdevText))
	}
	return lines
}

// formatPingResult 把单次结果格式化为一行；被取消的探测不显示。
func formatPingResult(result PingResult) string {
	if result.Err != nil {
		if errors.Is(result.Err, context.Canceled) {
			return ""
		}
		if errors.Is(result.Err, ErrTimeout) {
			return fmt.Sprintf(fmtPingTimeoutLine, result.Seq)
		}
		return fmt.Sprintf(fmtPingErrorLine, result.Seq, result.Err.Error())
	}
	ttl := "-"
	if result.TTL >= 0 {
		ttl = strconv.Itoa(result.TTL)
	}
	return fmt.Sprintf(fmtPingResultLine, result.Seq, ttl, formatRTT(result.RTT))
}
