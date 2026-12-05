// dns_ui.go 实现 DNS 模块屏幕：输入框 → 选项区 → 结果区，布局与 Ping 同构（SPEC ND-01..ND-03）。
package netprobe

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// DNS 焦点分配；选项顺序即 ↑↓ 的移动顺序（K-ND）。
const (
	dnsFocusInput = iota
	dnsFocusType
	dnsFocusServer
	dnsFocusTransport
	dnsFocusCustomServer
)

// DNS 选项取值（SPEC ND-02）。
var (
	dnsRecordTypes = []RecordType{RecordA, RecordAAAA, RecordMX, RecordTXT, RecordNS, RecordCNAME, RecordSOA, RecordSRV}

	dnsServerKinds  = []ServerKind{ServerDefault, ServerAli, ServerTencent, ServerCustom}
	dnsServerLabels = []string{serverDefaultLabel, serverAliLabel, serverTencentLabel, serverCustomLabel}

	dnsTransports = []Transport{TransportUDP, TransportTCP, TransportDoH}
)

// dnsDoneMsg 是一次异步查询完成的消息。
type dnsDoneMsg struct {
	runID  uint64
	result *DNSResult
	err    error
}

// DNSModel 是 DNS 模块屏幕，实现 ui.Module。
type DNSModel struct {
	opts Options

	width  int
	height int
	focus  int

	host         ui.Input
	customServer ui.Input

	typeIdx      int
	serverIdx    int
	transportIdx int

	notice  string
	lines   []string
	running bool
	runID   uint64
	cancel  context.CancelFunc
}

// 编译期断言：DNSModel 必须满足根模型的 ui.Module 契约。
var _ ui.Module = (*DNSModel)(nil)

// NewDNS 构造 DNS 模块；Resolver 由根模型通过 Options 注入（C-05）。
func NewDNS(opts Options) *DNSModel {
	return &DNSModel{
		opts:         opts,
		width:        80,
		height:       24,
		typeIdx:      0, // 默认 A
		serverIdx:    0, // 默认（系统）
		transportIdx: 0, // 默认 UDP
	}
}

// Init 不启动后台命令；Enter 时才真正查询。
func (m *DNSModel) Init() tea.Cmd {
	return nil
}

// Update 处理窗口尺寸、查询结果与按键。
func (m *DNSModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case dnsDoneMsg:
		if msg.runID != m.runID {
			return m, nil
		}
		m.running = false
		m.cancel = nil
		if errors.Is(msg.err, context.Canceled) {
			m.lines = []string{msgDNSInterrupted}
			return m, nil
		}
		m.lines = buildDNSLines(msg.result, msg.err)
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// handleKey 实现 K-ND：↑↓ 移动、←→ 改值、Enter 执行/切换、Esc 返回、Ctrl+C 中断。
func (m *DNSModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		if m.running && m.cancel != nil {
			m.cancel()
		}
		return m, nil
	}
	m.notice = ""
	switch key {
	case "esc":
		// K-G：输入态内 Esc 先退出输入（blur），再按一次才返回主菜单。
		if m.focus == dnsFocusInput || m.focus == dnsFocusCustomServer {
			m.focus = m.blurFocus()
			return m, nil
		}
		if m.running && m.cancel != nil {
			m.cancel()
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
func (m *DNSModel) updateInput(msg tea.KeyMsg) {
	switch {
	case m.focus == dnsFocusInput:
		m.host.Update(msg)
	case m.focus == dnsFocusCustomServer:
		m.customServer.Update(msg)
	}
}

// focusOnOption 判断焦点是否落在选项行上。
func (m *DNSModel) focusOnOption() bool {
	return m.focus != dnsFocusInput && m.focus != dnsFocusCustomServer
}

// blurFocus 把焦点从输入框移到选项区：自定义服务器输入框回到服务器行，域名输入框回到记录类型行。
func (m *DNSModel) blurFocus() int {
	if m.focus == dnsFocusCustomServer {
		return dnsFocusServer
	}
	return dnsFocusType
}

// focusIDs 返回当前可见的焦点顺序（自定义服务器仅在选中「自定义」时出现，K-ND-02）。
func (m *DNSModel) focusIDs() []int {
	ids := []int{dnsFocusInput, dnsFocusType, dnsFocusServer, dnsFocusTransport}
	if m.serverCustom() {
		ids = append(ids, dnsFocusCustomServer)
	}
	return ids
}

// moveFocus 在可见焦点之间循环移动。
func (m *DNSModel) moveFocus(delta int) {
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
func (m *DNSModel) cycleOption(focus, delta int) {
	switch focus {
	case dnsFocusType:
		m.typeIdx = cycleIndex(m.typeIdx, len(dnsRecordTypes), delta)
	case dnsFocusServer:
		m.serverIdx = cycleIndex(m.serverIdx, len(dnsServerKinds), delta)
		if !m.serverCustom() && m.focus == dnsFocusCustomServer {
			m.focus = dnsFocusServer
		}
	case dnsFocusTransport:
		m.transportIdx = cycleIndex(m.transportIdx, len(dnsTransports), delta)
	}
}

// serverCustom 判断服务器是否选了「自定义」。
func (m *DNSModel) serverCustom() bool {
	return dnsServerKinds[m.serverIdx] == ServerCustom
}

// start 校验输入并启动异步查询。
func (m *DNSModel) start() tea.Cmd {
	if m.running {
		return nil
	}
	host := strings.TrimSpace(m.host.Value())
	if host == "" {
		m.notice = msgDNSNeedHost
		return nil
	}
	m.running = true
	m.lines = nil
	m.runID++
	runID := m.runID

	config := DNSConfig{
		Resolver:  m.opts.resolver(),
		Type:      dnsRecordTypes[m.typeIdx],
		Server:    ServerConfig{Kind: dnsServerKinds[m.serverIdx], Custom: strings.TrimSpace(m.customServer.Value())},
		Transport: dnsTransports[m.transportIdx],
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	return func() tea.Msg {
		result, err := Lookup(ctx, host, config)
		return dnsDoneMsg{runID: runID, result: result, err: err}
	}
}

// Context 返回顶栏右侧上下文（SPEC U-01）。
func (m *DNSModel) Context() string {
	return contextDNS
}

// Hints 返回底栏提示（SPEC U-02）。
func (m *DNSModel) Hints() []ui.Hint {
	return dnsHints
}

// View 渲染内容区，行数不超过 height、每行不超过 width（SPEC U-03/U-08）。
func (m *DNSModel) View() string {
	width, height := m.viewSize()
	return strings.Join(m.render(width, height), "\n")
}

// viewSize 返回兜底尺寸（根模型会先下发 tea.WindowSizeMsg）。
func (m *DNSModel) viewSize() (int, int) {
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
func (m *DNSModel) labelWidth() int {
	labels := []string{labelDNSHost, labelRecordType, labelServer, labelTransport}
	if m.serverCustom() {
		labels = append(labels, labelCustomServer)
	}
	return labelsWidth(labels...)
}

// render 生成恰好 height 行的内容。
func (m *DNSModel) render(width, height int) []string {
	labelWidth := m.labelWidth()
	lines := make([]string, 0, height)
	lines = append(lines, inputLine(labelDNSHost, m.host, m.focus == dnsFocusInput, placeholderDNSHost, labelWidth, width))

	options := []struct {
		label   string
		value   string
		focusID int
	}{
		{labelRecordType, dnsRecordTypes[m.typeIdx].String(), dnsFocusType},
		{labelServer, dnsServerLabels[m.serverIdx], dnsFocusServer},
		{labelTransport, dnsTransports[m.transportIdx].String(), dnsFocusTransport},
	}
	for _, option := range options {
		if len(lines) >= height {
			return lines
		}
		lines = append(lines, optionLine(option.label, option.value, labelWidth, m.focus == option.focusID, width))
	}
	if m.serverCustom() && len(lines) < height {
		lines = append(lines, inputLine(labelCustomServer, m.customServer, m.focus == dnsFocusCustomServer, placeholderCustomServe, labelWidth, width))
	}
	if len(lines) < height {
		lines = append(lines, separatorLine(width))
	}
	if m.running && len(lines) < height {
		lines = append(lines, ui.Truncate(msgDNSQuerying, width))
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

// resultLines 组装结果区文本。
func (m *DNSModel) resultLines() []string {
	lines := make([]string, 0, len(m.lines)+2)
	if m.notice != "" {
		lines = append(lines, m.notice)
	}
	if len(m.lines) == 0 && !m.running {
		lines = append(lines, msgDNSIdleHint)
		return lines
	}
	lines = append(lines, m.lines...)
	return lines
}

// buildDNSLines 把查询结果格式化为结果区行（SPEC ND-03）。
func buildDNSLines(result *DNSResult, err error) []string {
	if err != nil {
		return []string{fmt.Sprintf(msgDNSFailed, err.Error())}
	}
	if result == nil {
		return []string{fmt.Sprintf(msgDNSFailed, errDNSResponseShort)}
	}
	lines := []string{
		fmt.Sprintf(fmtDNSHeaderServer, result.Server, result.Transport, result.Type),
		fmt.Sprintf(fmtDNSHeaderStatus, result.Status, formatElapsed(result.Elapsed)),
	}
	if result.Note != "" {
		lines = append(lines, result.Note)
	}
	if len(result.Answers) == 0 {
		lines = append(lines, msgDNSNoAnswer)
	}
	for _, answer := range result.Answers {
		lines = append(lines, FormatAnswer(answer)...)
	}
	return lines
}
