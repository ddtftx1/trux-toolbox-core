// model.go 实现换源模块的三屏 UI（主屏 / 镜像页 / 备份与回滚），
// 并接线测速、最后同步时间拉取、二次确认、写入与回滚（docs/KEYMAP.md K-MR）。
package mirror

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

const (
	// defaultWidth / defaultHeight 是尚未收到 WindowSizeMsg 时的兜底尺寸。
	defaultWidth  = 80
	defaultHeight = 20
	// maxConfirmWidth 是二次确认弹窗的最大宽度。
	maxConfirmWidth = 60
	// writeTimeout 是单次写入/回滚的超时。
	writeTimeout = 15 * time.Second
	// backupReadTimeout 是读取备份列表的超时。
	backupReadTimeout = 3 * time.Second
	// syncRetryBackoff 是同步时间失败后的短退避（不把失败缓存 5 分钟）。
	syncRetryBackoff = 30 * time.Second
	// wideColumnWidth / midColumnWidth 是 U-08 的宽度分档：
	// ≥80 列全字段；60–79 列收起可选列（镜像名 / 同步时间）；<60 列只留必要列。
	wideColumnWidth = 80
	midColumnWidth  = 60
	// 列表列宽：名称 / 镜像 / 延迟。
	targetNameWidth   = 14
	targetMirrorWidth = 14
	latencyColumn     = 6
	// 镜像页列宽：镜像名 / 延迟。
	mirrorNameWidth = 18
)

// 样式只使用 ANSI 256 色（SPEC U-09）。
var (
	styleSelected = lipgloss.NewStyle().
			Background(lipgloss.Color("12")).
			Foreground(lipgloss.Color("15"))
	styleFaint    = lipgloss.NewStyle().Faint(true)
	styleNotice   = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	styleError    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	styleProgress = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
)

// targetState 是单个换源目标的运行时状态。
type targetState struct {
	target       Target
	availability Availability
	results      []ProbeResult
}

// screen 标识换源模块内部的三个屏幕。
type screen int

const (
	screenTargets screen = iota
	screenMirrors
	screenBackups
)

// syncEntry 是「最后同步时间」的内存缓存项（5 分钟 TTL，SPEC MR-08）。
type syncEntry struct {
	fetchedAt time.Time
	value     time.Time
	ok        bool
	failed    bool
	fetching  bool
}

// confirmKind 标识二次确认的类型。
type confirmKind int

const (
	confirmSwitch confirmKind = iota
	confirmAuto
	confirmRollback
)

// autoItem 是「自动（最低延迟）」选出的单个目标/镜像。
type autoItem struct {
	targetIndex int
	mirrorIndex int
	latencyMS   float64
}

// confirmState 是当前二次确认弹窗。
type confirmState struct {
	kind        confirmKind
	targetIndex int
	mirrorIndex int
	plan        []autoItem
	backup      Backup
}

// writeResultKind 标识写入结果的来源。
type writeResultKind int

const (
	writeKindSwitch writeResultKind = iota
	writeKindAuto
	writeKindRollback
)

// probeEventMsg 包装一个测速事件；ok=false 表示测速结束（channel 关闭）。
type probeEventMsg struct {
	event probeEvent
	ok    bool
	ch    <-chan probeEvent
}

// syncTimeMsg 是单个镜像最后同步时间的异步结果。
type syncTimeMsg struct {
	baseURL string
	value   time.Time
	err     error
}

// writeResultMsg 是一次写入/回滚的异步结果。
type writeResultMsg struct {
	kind       writeResultKind
	successes  int
	files      int
	failures   []string
	warnings   []string
	mirrorName string
	backupDir  string
	err        error
}

// backupsLoadedMsg 是异步读取备份列表的结果。
type backupsLoadedMsg struct {
	backups []Backup
	err     error
}

// Model 是换源模块的 bubbletea 子模型，实现 ui.Module。
type Model struct {
	opts Options

	width  int
	height int

	screen screen

	targets []targetState
	order   []int // 主屏目标显示顺序（不含「自动」）

	targetCursor     int // 0 = 自动，1..len(order) = order[targetCursor-1]
	targetBar        ui.ButtonBar
	targetBarFocused bool

	mirrorTarget int
	mirrorOrder  []int
	mirrorCursor int

	backups      []Backup
	backupCursor int

	confirm *confirmState

	running       bool
	probeDone     int
	probeTotal    int
	probeCanceled bool
	pendingAuto   bool
	probeEvents   <-chan probeEvent
	cancel        context.CancelFunc

	writing     bool
	writeCancel context.CancelFunc

	baseCtx    context.Context
	baseCancel context.CancelFunc

	syncCache      map[string]syncEntry
	syncFetching   map[string]bool
	backupsLoading bool

	notice      string
	noticeError bool
}

// 编译期保证 *Model 满足根模型要求的模块契约（C-01 / ui.Module）。
var _ ui.Module = (*Model)(nil)

// New 构造换源模块。*Model 实现 ui.Module（Init/Update/View/Context/Hints）。
func New(opts Options) *Model {
	o := opts.withDefaults()
	baseCtx, baseCancel := context.WithCancel(context.Background())
	m := &Model{
		opts:         o,
		width:        defaultWidth,
		height:       defaultHeight,
		targetBar:    ui.NewButtonBar(buttonProbe, buttonBackups, buttonRefresh, buttonBack),
		syncCache:    make(map[string]syncEntry),
		syncFetching: make(map[string]bool),
		baseCtx:      baseCtx,
		baseCancel:   baseCancel,
	}
	if o.HomeDir == "" {
		m.setNotice(noticeMissingHome, true)
	}
	m.reloadTargets(context.Background())
	m.order = sortTargetOrder(m.targets)
	return m
}

// Init 不自动测速（M3 要求：进入屏不自动测速，省流量）。
func (m *Model) Init() tea.Cmd {
	return nil
}

// reloadTargets 重新探测工具与配置可用性，并尽量保留已有测速结果。
func (m *Model) reloadTargets(ctx context.Context) {
	fresh := DefaultTargets(m.opts)
	next := make([]targetState, 0, len(fresh))
	for _, target := range fresh {
		state := targetState{
			target:       target,
			availability: DetectAvailability(ctx, target, m.opts),
			results:      make([]ProbeResult, len(target.Mirrors)),
		}
		for _, previous := range m.targets {
			if previous.target.ID == target.ID && len(previous.results) == len(target.Mirrors) {
				copy(state.results, previous.results)
				break
			}
		}
		next = append(next, state)
	}
	m.targets = next
	if m.mirrorTarget >= len(m.targets) {
		m.mirrorTarget = 0
	}
}

// Update 处理按键、尺寸与异步消息。
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)
	case probeEventMsg:
		return m.handleProbeEvent(msg)
	case syncTimeMsg:
		return m.handleSyncTime(msg)
	case writeResultMsg:
		return m.handleWriteResult(msg)
	case backupsLoadedMsg:
		return m.handleBackupsLoaded(msg)
	default:
		return m, nil
	}
}

// Context 返回顶栏右侧上下文（SPEC U-01）。
func (m *Model) Context() string {
	switch m.screen {
	case screenMirrors:
		if m.mirrorTarget < len(m.targets) {
			return fmt.Sprintf(contextMirrorFormat, m.targets[m.mirrorTarget].target.Display)
		}
		return contextTargets
	case screenBackups:
		return contextBackups
	default:
		return contextTargets
	}
}

// Hints 返回底栏提示（SPEC U-02）。
func (m *Model) Hints() []ui.Hint {
	if m.confirm != nil {
		return confirmHints
	}
	if m.writing {
		return writingHints
	}
	if m.running {
		return probeRunningHints
	}
	switch m.screen {
	case screenMirrors:
		return mirrorHints
	case screenBackups:
		return backupHints
	default:
		return targetsHints
	}
}

// handleKey 按「弹窗 → Ctrl+C → Esc → 当前屏幕」分发按键（K-G-03）。
func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.confirm != nil {
		return m.handleConfirmKey(msg)
	}
	key := msg.String()
	if m.writing {
		// 写入进行中：只接受取消键，忽略重复触发（避免并发写同一份配置）。
		switch key {
		case "ctrl+c", "esc":
			m.cancelWrite()
		default:
			m.setNotice(noticeWritingBusy, false)
		}
		return m, nil
	}
	if key == "ctrl+c" {
		// Ctrl+C 只在长任务执行中生效（SPEC U-05 / K-G）。
		if m.running {
			m.cancelProbe()
		}
		return m, nil
	}
	if key == "esc" {
		return m.handleEsc()
	}
	switch m.screen {
	case screenTargets:
		return m.handleTargetsKey(msg)
	case screenMirrors:
		return m.handleMirrorsKey(msg)
	case screenBackups:
		return m.handleBackupsKey(msg)
	default:
		return m, nil
	}
}

// handleEsc 分级返回：子屏 → 主屏 → 主菜单（KEYMAP K-MR / ui.Module 契约）。
func (m *Model) handleEsc() (tea.Model, tea.Cmd) {
	if m.screen != screenTargets {
		m.screen = screenTargets
		m.clearNotice()
		return m, nil
	}
	// 离开模块：立即取消测速 / 同步时间 / 写入等全部在途操作（Close 幂等）。
	m.Close()
	return m, ui.BackToMenu()
}

// handleTargetsKey 处理主屏按键：列表 ↔ 按钮栏（K-G-01）。
func (m *Model) handleTargetsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up":
		if m.targetBarFocused {
			m.targetBarFocused = false
			m.targetCursor = len(m.order)
		} else if m.targetCursor > 0 {
			m.targetCursor--
		}
	case "down":
		if m.targetBarFocused {
			return m, nil
		}
		if m.targetCursor < len(m.order) {
			m.targetCursor++
		} else {
			m.targetBarFocused = true
		}
	case "left", "right":
		if m.targetBarFocused {
			m.targetBar.Update(msg)
		}
	case "enter":
		if m.targetBarFocused {
			if m.targetBar.Update(msg) {
				return m, m.runButtonBarAction()
			}
			return m, nil
		}
		return m.activateTarget()
	}
	return m, nil
}

// activateTarget 处理主屏 Enter：自动/进入镜像页/提示不可用原因。
func (m *Model) activateTarget() (tea.Model, tea.Cmd) {
	if m.targetCursor == 0 {
		if m.running {
			m.setNotice(noticeProbeBusy, false)
			return m, nil
		}
		return m, m.startProbe(true)
	}
	index := m.order[m.targetCursor-1]
	state := m.targets[index]
	if state.availability != Available {
		m.setNotice(fmt.Sprintf(noticeUnavailableFormat, state.target.Display, availabilityReason(state.availability)), true)
		return m, nil
	}
	if len(state.target.Mirrors) == 0 {
		m.setNotice(noticeNoMirrors, true)
		return m, nil
	}
	m.screen = screenMirrors
	m.mirrorTarget = index
	m.mirrorOrder = sortMirrorOrder(state.results)
	m.mirrorCursor = 0
	m.clearNotice()
	return m, m.ensureSyncTimes()
}

// runButtonBarAction 执行主屏按钮栏当前按钮（K-MR-03）。
func (m *Model) runButtonBarAction() tea.Cmd {
	switch m.targetBar.Cursor() {
	case 0:
		if m.running {
			m.setNotice(noticeProbeBusy, false)
			return nil
		}
		return m.startProbe(false)
	case 1:
		return m.openBackups()
	case 2:
		selectedID, hasSelection := m.selectedTargetID()
		m.reloadTargets(context.Background())
		m.sortTargetsPreserving(selectedID, hasSelection)
		m.setNotice(noticeRefreshDone, false)
		return nil
	case 3:
		return ui.BackToMenu()
	default:
		return nil
	}
}

// clampTargetCursor 保证光标不越过列表末尾。
func (m *Model) clampTargetCursor() {
	if m.targetCursor > len(m.order) {
		m.targetCursor = len(m.order)
	}
}

// selectedTargetID 返回当前选中的目标 ID；光标停在「自动」或按钮栏时返回 false。
func (m *Model) selectedTargetID() (string, bool) {
	if m.targetCursor <= 0 || m.targetCursor > len(m.order) {
		return "", false
	}
	index := m.order[m.targetCursor-1]
	if index < 0 || index >= len(m.targets) {
		return "", false
	}
	return m.targets[index].target.ID, true
}

// sortTargetsPreserving 重排目标列表并尽量把光标落在同一个目标上（排序后不跳选）。
func (m *Model) sortTargetsPreserving(id string, hasSelection bool) {
	m.order = sortTargetOrder(m.targets)
	if !hasSelection {
		m.targetCursor = 0
		return
	}
	for position, index := range m.order {
		if m.targets[index].target.ID == id {
			m.targetCursor = position + 1
			return
		}
	}
	m.clampTargetCursor()
}

// resortTargets 按当前测速结果重排，并保持用户选中的目标不变。
func (m *Model) resortTargets() {
	id, hasSelection := m.selectedTargetID()
	m.sortTargetsPreserving(id, hasSelection)
}

// openBackups 异步读取备份列表并切到备份屏（读盘移出 Update，避免阻塞主循环）。
func (m *Model) openBackups() tea.Cmd {
	m.screen = screenBackups
	m.backups = nil
	m.backupCursor = 0
	m.backupsLoading = true
	m.clearNotice()
	opts := m.opts
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), backupReadTimeout)
		defer cancel()
		backups, err := ListBackups(ctx, opts)
		return backupsLoadedMsg{backups: backups, err: err}
	}
}

// handleBackupsLoaded 写入异步读取到的备份列表。
func (m *Model) handleBackupsLoaded(msg backupsLoadedMsg) (tea.Model, tea.Cmd) {
	m.backupsLoading = false
	if msg.err != nil {
		m.setNotice(noticeBackupReadFailed+msg.err.Error(), true)
		return m, nil
	}
	m.backups = msg.backups
	m.backupCursor = 0
	if len(msg.backups) == 0 {
		m.setNotice(noticeNoBackups, false)
	} else {
		m.clearNotice()
	}
	return m, nil
}

// handleMirrorsKey 处理镜像页按键。
func (m *Model) handleMirrorsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up":
		if m.mirrorCursor > 0 {
			m.mirrorCursor--
		}
	case "down":
		if m.mirrorCursor < len(m.mirrorOrder)-1 {
			m.mirrorCursor++
		}
	case "enter":
		if m.running {
			m.setNotice(noticeProbeBusy, false)
			return m, nil
		}
		if len(m.mirrorOrder) == 0 {
			m.setNotice(noticeNoMirrors, true)
			return m, nil
		}
		m.confirm = &confirmState{
			kind:        confirmSwitch,
			targetIndex: m.mirrorTarget,
			mirrorIndex: m.mirrorOrder[m.mirrorCursor],
		}
	}
	return m, nil
}

// handleBackupsKey 处理备份与回滚屏按键。
func (m *Model) handleBackupsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up":
		if m.backupCursor > 0 {
			m.backupCursor--
		}
	case "down":
		if m.backupCursor < len(m.backups)-1 {
			m.backupCursor++
		}
	case "enter":
		if m.running {
			m.setNotice(noticeProbeBusy, false)
			return m, nil
		}
		if len(m.backups) == 0 {
			m.setNotice(noticeNoBackups, false)
			return m, nil
		}
		m.confirm = &confirmState{kind: confirmRollback, backup: m.backups[m.backupCursor]}
	}
	return m, nil
}

// handleConfirmKey 处理二次确认弹窗：y/Enter 确认，n/Esc 取消（K-MODAL）。
func (m *Model) handleConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "enter":
		confirm := m.confirm
		m.confirm = nil
		return m, m.executeConfirm(confirm)
	case "n", "esc":
		m.confirm = nil
		m.setNotice(noticeCanceled, false)
	}
	return m, nil
}

// startProbe 启动并发测速；auto=true 表示「自动（最低延迟）」全量测速后自动写入。
func (m *Model) startProbe(auto bool) tea.Cmd {
	tasks := make([]probeTask, 0, 48)
	for targetIndex, state := range m.targets {
		if state.availability != Available {
			continue
		}
		for mirrorIndex, mirror := range state.target.Mirrors {
			if mirror.Probe == "" {
				continue
			}
			tasks = append(tasks, probeTask{
				targetIndex: targetIndex,
				mirrorIndex: mirrorIndex,
				probeAddr:   mirror.Probe,
			})
		}
	}
	if len(tasks) == 0 {
		m.setNotice(noticeNoAvailableTargets, true)
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan probeEvent, probeEventBuffer)
	m.cancel = cancel
	m.probeEvents = events
	m.running = true
	m.probeDone = 0
	m.probeTotal = len(tasks)
	m.probeCanceled = false
	m.pendingAuto = auto
	m.clearNotice()
	go runProbeTasks(ctx, m.opts.Resolver, tasks, events)
	return waitProbeEvent(events)
}

// waitProbeEvent 等待下一个测速事件。
func waitProbeEvent(ch <-chan probeEvent) tea.Cmd {
	return func() tea.Msg {
		event, ok := <-ch
		return probeEventMsg{event: event, ok: ok, ch: ch}
	}
}

// cancelProbe 请求中断测速；已完成结果保留（K-MR-04）。
func (m *Model) cancelProbe() {
	if m.cancel != nil {
		m.cancel()
	}
	m.probeCanceled = true
}

// handleProbeEvent 累积测速结果、更新进度，结束后排序或进入自动确认。
func (m *Model) handleProbeEvent(msg probeEventMsg) (tea.Model, tea.Cmd) {
	if msg.ch != m.probeEvents {
		return m, nil
	}
	if !msg.ok {
		m.running = false
		if m.cancel != nil {
			m.cancel()
		}
		m.cancel = nil
		m.probeEvents = nil
		canceled := m.probeCanceled
		auto := m.pendingAuto
		m.pendingAuto = false
		m.probeCanceled = false
		m.resortTargets()
		if canceled {
			m.setNotice(noticeProbeInterrupted, false)
			return m, nil
		}
		if auto {
			return m.startAutoConfirm()
		}
		return m, nil
	}
	event := msg.event
	// 中断后新到达的失败结果不记为「超时」，避免误导；已完成的结果继续保留。
	if !(m.probeCanceled && event.err != nil) {
		state := &m.targets[event.task.targetIndex]
		if event.task.mirrorIndex < len(state.results) {
			if event.err != nil {
				state.results[event.task.mirrorIndex] = ProbeResult{TimedOut: true}
			} else {
				state.results[event.task.mirrorIndex] = ProbeResult{LatencyMS: event.latencyMS, Measured: true}
			}
		}
	}
	m.probeDone = event.done
	return m, waitProbeEvent(m.probeEvents)
}

// startAutoConfirm 在测速完成后为每个可用目标选择最低延迟镜像并弹确认框。
func (m *Model) startAutoConfirm() (tea.Model, tea.Cmd) {
	plan := make([]autoItem, 0, len(m.targets))
	for targetIndex, state := range m.targets {
		if state.availability != Available {
			continue
		}
		bestIndex := -1
		var bestLatency float64
		for mirrorIndex, result := range state.results {
			if !result.Measured {
				continue
			}
			if bestIndex < 0 || result.LatencyMS < bestLatency {
				bestIndex = mirrorIndex
				bestLatency = result.LatencyMS
			}
		}
		if bestIndex >= 0 {
			plan = append(plan, autoItem{targetIndex: targetIndex, mirrorIndex: bestIndex, latencyMS: bestLatency})
		}
	}
	if len(plan) == 0 {
		m.setNotice(noticeNoReachableMirror, true)
		return m, nil
	}
	m.confirm = &confirmState{kind: confirmAuto, plan: plan}
	return m, nil
}

// executeConfirm 按确认类型执行写入/回滚（I/O 在 tea.Cmd 中完成，不阻塞主循环）。
// 确认后置 writing=true：期间忽略重复触发，Esc/Ctrl+C 可取消（备份保留）。
func (m *Model) executeConfirm(confirm *confirmState) tea.Cmd {
	if confirm == nil {
		return nil
	}
	opts := m.opts
	switch confirm.kind {
	case confirmSwitch:
		target := m.targets[confirm.targetIndex].target
		if confirm.mirrorIndex >= len(target.Mirrors) {
			m.setNotice(noticeNoMirrors, true)
			return nil
		}
		mirror := target.Mirrors[confirm.mirrorIndex]
		ctx, cancel := m.beginWrite(writeTimeout)
		return func() tea.Msg {
			defer cancel()
			report, err := Apply(ctx, target, mirror, opts)
			return writeResultMsg{
				kind:       writeKindSwitch,
				successes:  successCount(err),
				files:      len(report.Files),
				warnings:   report.Warnings,
				mirrorName: mirror.Name,
				backupDir:  report.BackupDir,
				err:        err,
			}
		}
	case confirmAuto:
		plan := append([]autoItem(nil), confirm.plan...)
		// 在 Update 里快照目标/镜像，避免 tea.Cmd 的 goroutine 与主循环并发读写 Model。
		type autoWrite struct {
			target Target
			mirror Mirror
			label  string
		}
		writes := make([]autoWrite, 0, len(plan))
		for _, item := range plan {
			if item.targetIndex < 0 || item.targetIndex >= len(m.targets) {
				continue
			}
			target := m.targets[item.targetIndex].target
			if item.mirrorIndex < 0 || item.mirrorIndex >= len(target.Mirrors) {
				continue
			}
			writes = append(writes, autoWrite{
				target: target,
				mirror: target.Mirrors[item.mirrorIndex],
				label:  target.Display,
			})
		}
		if len(writes) == 0 {
			m.setNotice(noticeNoAvailableTargets, true)
			return nil
		}
		ctx, cancel := m.beginWrite(writeTimeout)
		return func() tea.Msg {
			defer cancel()
			result := writeResultMsg{kind: writeKindAuto}
			successNames := make([]string, 0, len(writes))
			for _, write := range writes {
				report, err := Apply(ctx, write.target, write.mirror, opts)
				if report.BackupDir != "" {
					result.backupDir = report.BackupDir
				}
				result.files += len(report.Files)
				if err != nil {
					result.failures = append(result.failures, fmt.Sprintf(failureFormat, write.label, err))
					continue
				}
				result.successes++
				result.warnings = append(result.warnings, report.Warnings...)
				successNames = append(successNames, write.mirror.Name)
			}
			if len(successNames) > 0 {
				result.mirrorName = strings.Join(successNames, listSeparator)
			}
			return result
		}
	case confirmRollback:
		backup := confirm.backup
		ctx, cancel := m.beginWrite(writeTimeout)
		return func() tea.Msg {
			defer cancel()
			report, err := Restore(ctx, backup, opts)
			return writeResultMsg{
				kind:      writeKindRollback,
				successes: successCount(err),
				files:     len(report.Files),
				warnings:  report.Warnings,
				backupDir: report.BackupDir,
				err:       err,
			}
		}
	default:
		return nil
	}
}

// successCount 把 error 转成 0/1 成功数。
func successCount(err error) int {
	if err != nil {
		return 0
	}
	return 1
}

// handleWriteResult 清理写入状态并把结果转成 UI 提示（SPEC MR-10 / A-11）。
func (m *Model) handleWriteResult(msg writeResultMsg) (tea.Model, tea.Cmd) {
	m.writing = false
	if m.writeCancel != nil {
		m.writeCancel()
		m.writeCancel = nil
	}
	if msg.err != nil {
		if errors.Is(msg.err, context.Canceled) {
			switch {
			case msg.files > 0 && msg.backupDir != "":
				m.setNotice(fmt.Sprintf(noticeWriteCanceledPartialFormat, msg.files), false)
			case msg.backupDir != "":
				m.setNotice(noticeWriteCanceled, false)
			default:
				m.setNotice(noticeCanceled, false)
			}
			return m, nil
		}
		m.setNotice(noticeOperationFailed+msg.err.Error(), true)
		return m, nil
	}
	var text string
	switch msg.kind {
	case writeKindRollback:
		text = noticeRollbackDone
	default:
		if len(msg.failures) > 0 {
			m.setNotice(fmt.Sprintf(writePartialFormat, msg.successes, len(msg.failures),
				strings.Join(msg.failures, listSeparator)), true)
			return m, nil
		}
		if msg.successes > 1 {
			text = fmt.Sprintf(writeSuccessMultiFormat, msg.successes)
		} else {
			text = fmt.Sprintf(writeSuccessSingleFormat, msg.mirrorName)
		}
	}
	if len(msg.warnings) > 0 {
		text = fmt.Sprintf(writeWarningsFormat, text, strings.Join(msg.warnings, listSeparator))
	}
	m.setNotice(text, false)
	return m, nil
}

// rootContext 返回模块级上下文（Close 时取消），用于所有在途异步操作。
func (m *Model) rootContext() context.Context {
	if m.baseCtx != nil {
		return m.baseCtx
	}
	return context.Background()
}

// beginWrite 标记写入进行中并返回可取消的 ctx。
func (m *Model) beginWrite(timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(m.rootContext(), timeout)
	m.writing = true
	m.writeCancel = cancel
	return ctx, cancel
}

// cancelWrite 请求取消当前写入；结果消息到达后 writing 才清除（备份保留）。
func (m *Model) cancelWrite() {
	if m.writeCancel != nil {
		m.writeCancel()
		m.writeCancel = nil
	}
	m.setNotice(noticeWriteCanceling, false)
}

// Close 取消本模块全部在途操作（测速、同步时间、写入），供根模型离开屏幕时调用。
func (m *Model) Close() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if m.writeCancel != nil {
		m.writeCancel()
		m.writeCancel = nil
	}
	if m.baseCancel != nil {
		m.baseCancel()
	}
}

// ensureSyncTimes 进入镜像页时拉一次最后同步时间；缓存 5 分钟内不重复拉取（SPEC MR-08）。
func (m *Model) ensureSyncTimes() tea.Cmd {
	if m.mirrorTarget >= len(m.targets) {
		return nil
	}
	target := m.targets[m.mirrorTarget].target
	now := m.opts.Now()
	baseCtx := m.rootContext()
	cmds := make([]tea.Cmd, 0, len(target.Mirrors))
	for _, mirror := range target.Mirrors {
		if cached, ok := m.syncCache[mirror.BaseURL]; ok {
			if cached.fetching {
				continue
			}
			if cached.failed {
				// 失败只做短退避重试，不把一次网络抖动缓存成 5 分钟 —
				if now.Sub(cached.fetchedAt) < syncRetryBackoff {
					continue
				}
			} else if now.Sub(cached.fetchedAt) < syncCacheTTL {
				continue
			}
		}
		baseURL := mirror.BaseURL
		m.syncCache[baseURL] = syncEntry{fetchedAt: now, fetching: true}
		m.syncFetching[baseURL] = true
		kind := target.Kind
		resolver := m.opts.Resolver
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(baseCtx, syncTimeTimeout)
			defer cancel()
			value, err := fetchSyncTime(ctx, mirror, kind, resolver)
			return syncTimeMsg{baseURL: baseURL, value: value, err: err}
		})
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// handleSyncTime 写入同步时间缓存。
func (m *Model) handleSyncTime(msg syncTimeMsg) (tea.Model, tea.Cmd) {
	entry := m.syncCache[msg.baseURL]
	entry.fetchedAt = m.opts.Now()
	entry.fetching = false
	if msg.err == nil && !msg.value.IsZero() {
		entry.ok = true
		entry.value = msg.value
		entry.failed = false
	} else {
		entry.ok = false
		entry.failed = true
	}
	m.syncCache[msg.baseURL] = entry
	delete(m.syncFetching, msg.baseURL)
	return m, nil
}

// syncLabel 返回镜像「最后同步时间」列文案（取不到显示 —）。
func (m *Model) syncLabel(mirror Mirror) string {
	entry, ok := m.syncCache[mirror.BaseURL]
	if !ok {
		return statusDash
	}
	if entry.fetching {
		return statusLoading
	}
	if !entry.ok {
		return statusDash
	}
	return entry.value.Format(syncDateLayout)
}

// syncLoading 报告当前镜像页是否还有同步时间在加载。
func (m *Model) syncLoading() bool {
	if m.mirrorTarget >= len(m.targets) {
		return false
	}
	for _, mirror := range m.targets[m.mirrorTarget].target.Mirrors {
		if m.syncFetching[mirror.BaseURL] {
			return true
		}
	}
	return false
}

// setNotice 设置单行提示。
func (m *Model) setNotice(text string, isError bool) {
	m.notice = text
	m.noticeError = isError
}

// clearNotice 清空提示。
func (m *Model) clearNotice() {
	m.notice = ""
	m.noticeError = false
}

// View 渲染当前屏幕，保证恰好 height 行、每行不超过 width 列（SPEC U-03）。
func (m *Model) View() string {
	width, height := m.width, m.height
	if width <= 0 {
		width = defaultWidth
	}
	if height <= 0 {
		height = defaultHeight
	}
	lines := m.baseLines(width, height)
	if m.confirm != nil {
		lines = m.overlayConfirm(lines, width, height)
	}
	return strings.Join(lines, "\n")
}

// baseLines 渲染当前屏幕主体并补齐到恰好 height 行。
func (m *Model) baseLines(width, height int) []string {
	if height <= 0 {
		return nil
	}
	var rendered []string
	switch m.screen {
	case screenMirrors:
		rendered = m.renderMirrors(width, height)
	case screenBackups:
		rendered = m.renderBackups(width, height)
	default:
		rendered = m.renderTargets(width, height)
	}
	lines := make([]string, height)
	for i := 0; i < height; i++ {
		if i >= len(rendered) {
			continue
		}
		line := rendered[i]
		// 已着色行（含 ANSI 转义）不做宽度截断：着色文本的可见宽度已由各
		// render 函数在纯文本阶段保证；若对整行再 ui.Truncate，会把 ESC 序列
		// 从中间切断（丢掉 reset、尾部字符缺失）。纯文本行保持截断兜底（U-03）。
		if !strings.ContainsRune(line, 0x1b) {
			line = ui.Truncate(line, width)
		}
		lines[i] = line
	}
	return lines
}

// renderTargets 渲染主屏：自动项 + 目标列表 + EOF + 按钮栏 + 进度/提示。
func (m *Model) renderTargets(width, height int) []string {
	lines := make([]string, 0, height)
	metaLines := 0
	if m.running {
		metaLines++
	}
	if m.writing {
		metaLines++
	}
	if m.notice != "" {
		metaLines++
	}
	listHeight := height - metaLines
	if listHeight < 1 {
		listHeight = 1
	}
	rowsHeight := listHeight - 2 // EOF + 按钮栏
	if rowsHeight < 1 {
		rowsHeight = 1
	}
	totalItems := 1 + len(m.order)
	cursor := m.targetCursor
	if m.targetBarFocused {
		cursor = totalItems - 1
	}
	start, end := ui.VisibleWindow(totalItems, rowsHeight, cursor)
	for i := start; i < end; i++ {
		lines = append(lines, m.renderTargetItem(i, width))
	}
	for len(lines) < rowsHeight {
		lines = append(lines, "")
	}
	if listHeight >= 2 {
		lines = append(lines, styleFaint.Render(ui.Truncate(eofLabel, width)))
	}
	lines = append(lines, m.targetBar.View(width, m.targetBarFocused))
	if m.running {
		ratio := 0.0
		if m.probeTotal > 0 {
			ratio = float64(m.probeDone) / float64(m.probeTotal)
		}
		label := fmt.Sprintf(progressLabelFormat, m.probeDone, m.probeTotal)
		lines = append(lines, styleProgress.Render(ui.RenderProgress(ratio, label, width)))
	}
	if m.writing {
		lines = append(lines, styleProgress.Render(ui.TruncateEllipsis(writingText, width)))
	}
	if m.notice != "" {
		lines = append(lines, m.renderNotice(width))
	}
	return lines
}

// renderTargetItem 渲染主屏第 index 项（0 = 自动）。
func (m *Model) renderTargetItem(index, width int) string {
	selected := !m.targetBarFocused && m.targetCursor == index
	if index == 0 {
		marker := "  "
		if selected {
			marker = "> "
		}
		return m.renderRow(marker+autoItemLabel, width, selected, false)
	}
	state := m.targets[m.order[index-1]]
	prefix := "  "
	if selected {
		prefix = "> "
	}
	if state.availability != Available {
		return m.renderUnavailableItem(state, width, selected)
	}
	faint := false
	mirrorName, latency, timedOut := m.targetStatus(state)
	faint = timedOut
	row := prefix + ui.PadRight(ui.TruncateEllipsis(state.target.Display, targetNameWidth), targetNameWidth) + "  "
	if width >= wideColumnWidth {
		// U-08：<80 列收起「镜像名」列，只留目标名 + 延迟。
		row += ui.PadRight(ui.TruncateEllipsis(mirrorName, targetMirrorWidth), targetMirrorWidth) + "  "
	}
	row += ui.PadRight(latency, latencyColumn)
	return m.renderRow(row, width, selected, faint)
}

// renderUnavailableItem 渲染不可用目标行（SPEC U-04）：
// 红色 `* ` 前缀（不参与灰显）+ 灰显的名称与原因；先按纯文本截断/布局，再着色，
// 保证 40/60/80 列下不越界且着色不改变可见宽度。
func (m *Model) renderUnavailableItem(state targetState, width int, selected bool) string {
	const mark = "* "
	markWidth := ui.Width(mark)
	if width < markWidth {
		// 极窄兜底：返回纯文本星号，交给 baseLines 按纯文本截断。
		return "*"
	}
	if width == markWidth {
		return ui.UnavailableMark()
	}
	body := ui.Sanitize(state.target.Display)
	reason := ui.Sanitize(availabilityReason(state.availability))
	if width >= midColumnWidth && reason != "" {
		// ≥60 列：原因同行右侧显示，与文字之间至少两个空格（U-04）。
		if padding := width - markWidth - ui.Width(body) - ui.Width(reason); padding >= 2 {
			body += strings.Repeat(" ", padding) + reason
		} else {
			body += "  " + reason
		}
	}
	body = ui.TruncateEllipsis(body, width-markWidth)
	if body == "" {
		return ui.UnavailableMark()
	}
	if selected {
		return ui.UnavailableMark() + styleSelected.Render(body)
	}
	return ui.UnavailableMark() + ui.FaintText(body)
}

// targetStatus 汇总目标的最佳镜像与延迟。
func (m *Model) targetStatus(state targetState) (mirrorName, latency string, timedOut bool) {
	bestIndex := -1
	var bestLatency float64
	for index, result := range state.results {
		switch {
		case result.Measured:
			if bestIndex < 0 || result.LatencyMS < bestLatency {
				bestIndex = index
				bestLatency = result.LatencyMS
			}
		case result.TimedOut:
			timedOut = true
		}
	}
	if bestIndex >= 0 {
		return state.target.Mirrors[bestIndex].Name, fmt.Sprintf(latencyFormat, bestLatency), false
	}
	if timedOut {
		return statusTimeout, statusDash, true
	}
	return statusDash, statusDash, false
}

// renderMirrors 渲染镜像页：镜像名 | 平均延迟 | 最后同步时间。
func (m *Model) renderMirrors(width, height int) []string {
	lines := make([]string, 0, height)
	metaLines := 0
	if m.notice != "" {
		metaLines++
	}
	if m.writing {
		metaLines++
	}
	loading := m.syncLoading()
	if loading {
		metaLines++
	}
	listHeight := height - metaLines
	if listHeight < 1 {
		listHeight = 1
	}
	rowsHeight := listHeight - 1 // EOF
	if rowsHeight < 1 {
		rowsHeight = 1
	}
	start, end := ui.VisibleWindow(len(m.mirrorOrder), rowsHeight, m.mirrorCursor)
	for i := start; i < end; i++ {
		lines = append(lines, m.renderMirrorItem(i, width))
	}
	for len(lines) < rowsHeight {
		lines = append(lines, "")
	}
	lines = append(lines, styleFaint.Render(ui.Truncate(eofLabel, width)))
	if loading {
		lines = append(lines, styleFaint.Render(ui.TruncateEllipsis(syncLoadingText, width)))
	}
	if m.writing {
		lines = append(lines, styleProgress.Render(ui.TruncateEllipsis(writingText, width)))
	}
	if m.notice != "" {
		lines = append(lines, m.renderNotice(width))
	}
	return lines
}

// renderMirrorItem 渲染镜像页第 orderIndex 项。
func (m *Model) renderMirrorItem(orderIndex, width int) string {
	if m.mirrorTarget >= len(m.targets) || orderIndex >= len(m.mirrorOrder) {
		return ""
	}
	state := m.targets[m.mirrorTarget]
	mirrorIndex := m.mirrorOrder[orderIndex]
	if mirrorIndex >= len(state.target.Mirrors) {
		return ""
	}
	mirror := state.target.Mirrors[mirrorIndex]
	result := state.results[mirrorIndex]
	latency := statusDash
	if result.Measured {
		latency = fmt.Sprintf(latencyFormat, result.LatencyMS)
	} else if result.TimedOut {
		latency = statusTimeout
	}
	prefix := "  "
	selected := orderIndex == m.mirrorCursor
	if selected {
		prefix = "> "
	}
	row := prefix + ui.PadRight(ui.TruncateEllipsis(mirror.Name, mirrorNameWidth), mirrorNameWidth) + "  " +
		ui.PadRight(latency, latencyColumn+2)
	if width >= wideColumnWidth {
		// U-08：<80 列收起「最后同步时间」列。
		row += "  " + m.syncLabel(mirror)
	}
	return m.renderRow(row, width, selected, result.TimedOut)
}

// renderBackups 渲染备份与回滚屏：时间 + 目标。
func (m *Model) renderBackups(width, height int) []string {
	lines := make([]string, 0, height)
	metaLines := 0
	if m.notice != "" {
		metaLines++
	}
	if m.backupsLoading {
		metaLines++
	}
	if m.writing {
		metaLines++
	}
	listHeight := height - metaLines
	if listHeight < 1 {
		listHeight = 1
	}
	rowsHeight := listHeight - 1 // EOF
	if rowsHeight < 1 {
		rowsHeight = 1
	}
	start, end := ui.VisibleWindow(len(m.backups), rowsHeight, m.backupCursor)
	for i := start; i < end; i++ {
		backup := m.backups[i]
		prefix := "  "
		selected := i == m.backupCursor
		if selected {
			prefix = "> "
		}
		row := prefix + backup.Time.Format(backupTimeLayout) + "  " + backup.TargetID
		lines = append(lines, m.renderRow(row, width, selected, false))
	}
	for len(lines) < rowsHeight {
		lines = append(lines, "")
	}
	lines = append(lines, styleFaint.Render(ui.Truncate(eofLabel, width)))
	if m.backupsLoading {
		lines = append(lines, styleFaint.Render(ui.TruncateEllipsis(backupLoadingText, width)))
	}
	if m.writing {
		lines = append(lines, styleProgress.Render(ui.TruncateEllipsis(writingText, width)))
	}
	if m.notice != "" {
		lines = append(lines, m.renderNotice(width))
	}
	return lines
}

// renderRow 统一处理行截断与选中/灰显样式。
func (m *Model) renderRow(text string, width int, selected, faint bool) string {
	// 外部来源（配置路径、备份元数据、命令输出）进入行文本前先净化，再截断/着色。
	text = ui.TruncateEllipsis(ui.Sanitize(text), width)
	switch {
	case selected:
		return styleSelected.Render(text)
	case faint:
		return styleFaint.Render(text)
	default:
		return text
	}
}

// renderNotice 渲染底部提示行（错误红字，普通黄字）。
func (m *Model) renderNotice(width int) string {
	style := styleNotice
	if m.noticeError {
		style = styleError
	}
	return style.Render(ui.TruncateEllipsis(ui.Sanitize(m.notice), width))
}

// overlayConfirm 把二次确认弹窗居中叠加到当前屏幕上。
func (m *Model) overlayConfirm(base []string, width, height int) []string {
	confirm := m.confirm
	if confirm == nil || height <= 0 || width <= 0 {
		return base
	}
	content := make([]string, 0, 10)
	switch confirm.kind {
	case confirmSwitch:
		state := m.targets[confirm.targetIndex]
		mirror := state.target.Mirrors[confirm.mirrorIndex]
		content = append(content, confirmSwitchTitle, "")
		content = append(content, fmt.Sprintf(confirmTargetLabel, state.target.Display))
		content = append(content, fmt.Sprintf(confirmMirrorLabel, mirror.Name))
		content = append(content, fmt.Sprintf(confirmModifyLabel, state.target.configPrimaryPath()))
		if state.target.Kind == KindAptSources && state.target.ConfigDir != "" {
			content = append(content, fmt.Sprintf(confirmAptDirLabel, state.target.ConfigDir))
		}
		content = append(content, confirmBackupLabel)
	case confirmAuto:
		content = append(content, fmt.Sprintf(confirmAutoTitleFormat, len(confirm.plan)), "")
		displays := make([]string, 0, len(confirm.plan))
		files := 0
		for _, item := range confirm.plan {
			state := m.targets[item.targetIndex]
			displays = append(displays, state.target.Display)
			if state.target.Kind == KindAptSources {
				files += 2
			} else {
				files++
			}
		}
		content = append(content, fmt.Sprintf(confirmAutoTargetsLabel, strings.Join(displays, listSeparator)))
		content = append(content, fmt.Sprintf(confirmAutoFilesLabel, files))
	case confirmRollback:
		content = append(content, confirmRollbackTitle, "")
		content = append(content, fmt.Sprintf(confirmRollbackBodyFormat,
			confirm.backup.Time.Format(backupTimeLayout), confirm.backup.TargetID))
		content = append(content, confirmRollbackBackupLabel)
	}
	content = append(content, "", confirmHint)

	boxWidth := width - 2
	if boxWidth > maxConfirmWidth {
		boxWidth = maxConfirmWidth
	}
	if boxWidth < 12 {
		boxWidth = width
	}
	if boxWidth <= 0 {
		return base
	}
	inner := boxWidth - 4
	if inner < 4 {
		inner = 4
	}
	wrapped := make([]string, 0, len(content))
	for _, line := range content {
		wrapped = append(wrapped, ui.Wrap(ui.Sanitize(line), inner)...)
	}
	box := ui.Box(wrapped, boxWidth)
	return ui.OverlayLines(base, box, width, height)
}

// availabilityReason 把可用性枚举转成用户文案（SPEC MR-03 / U-04）。
func availabilityReason(availability Availability) string {
	switch availability {
	case NotInstalled:
		return reasonNotInstalled
	case NoConfigFile:
		return reasonNoConfig
	case NoPrefix:
		return reasonNoPrefix
	default:
		return ""
	}
}
