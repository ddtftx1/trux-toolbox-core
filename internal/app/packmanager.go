// packmanager.go 实现「附加包管理」模块（SPEC P-02 / PN-01..PN-08）：
// 两行列表（display + 状态/来源，summary 灰显）、启用/停用写 packs.json、
// d 删除（deb 走 pkg uninstall，绿色安装删目录），确认框写明实际命令。
package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

const (
	// packManagerCommandTimeout 是 dpkg 查询 / pkg uninstall 的超时。
	packManagerCommandTimeout = 120 * time.Second
	// packManagerInspectTimeout 是逐个包目录判定来源（dpkg -S）的超时；
	// 它发生在 UI 线程里，必须远小于删除命令的超时。
	packManagerInspectTimeout = 5 * time.Second
	// packManagerBoxMaxWidth 是删除确认框最大宽度。
	packManagerBoxMaxWidth = 64
)

// packManagerOptions 是附加包管理模块的依赖注入（测试可替换外部命令）。
type packManagerOptions struct {
	PacksDir  string
	ConfigDir string
	// LookPath 是 Termux 安全的可执行文件查找；nil 时用 executil.LookPath。
	LookPath func(string) (string, error)
	// InspectSource 判断包目录归属：source=="deb" 时 debName 为 deb 包名；
	// 返回空 source 表示绿色安装（直接解压到 packs/）。
	InspectSource func(dir string) (source string, debName string)
	// RunCommand 执行外部命令并返回合并输出；nil 时用 executil.LookPath 解析绝对路径。
	RunCommand func(ctx context.Context, name string, args ...string) (string, error)
}

// packSource 是一个包目录的归属信息。
type packSource struct {
	kind    string // "deb" 或 ""（绿色）
	debName string
}

// packDeleteConfirm 是删除二次确认框状态（PN-06）。
type packDeleteConfirm struct {
	inst    packs.Installed
	debName string
	command string // 实际将执行的命令/动作，必须显示给用户（PK-21）
	focus   int    // 0=取消（默认），1=确认
}

// packManagerActionMsg 是异步删除操作的结果。
type packManagerActionMsg struct {
	inst    packs.Installed
	debName string
	output  string
	err     error
}

// packManagerModel 是「附加包管理」模块。
type packManagerModel struct {
	opts packManagerOptions

	width  int
	height int

	installed []packs.Installed
	disabled  map[string]bool
	sources   map[string]packSource
	cursor    int

	notice    string
	noticeErr bool
	busy      bool
	confirm   *packDeleteConfirm
}

// newPackManager 构造附加包管理模块并完成首次扫描。
func newPackManager(opts packManagerOptions) *packManagerModel {
	if opts.LookPath == nil {
		opts.LookPath = executil.LookPath
	}
	if opts.RunCommand == nil {
		opts.RunCommand = defaultPackCommand(opts.LookPath)
	}
	if opts.InspectSource == nil {
		opts.InspectSource = dpkgInspectSource(opts.RunCommand)
	}
	m := &packManagerModel{
		opts:     opts,
		width:    defaultWidth,
		height:   defaultHeight,
		disabled: map[string]bool{},
		sources:  map[string]packSource{},
	}
	m.refresh()
	return m
}

// defaultPackCommand 用 LookPath 解析绝对路径后执行命令（避免 Android SIGSYS）。
func defaultPackCommand(lookPath func(string) (string, error)) func(context.Context, string, ...string) (string, error) {
	return func(ctx context.Context, name string, args ...string) (string, error) {
		binary, err := lookPath(name)
		if err != nil {
			return "", err
		}
		output, err := exec.CommandContext(ctx, binary, args...).CombinedOutput()
		return string(output), err
	}
}

// dpkgInspectSource 默认用 `dpkg -S <dir>` 判断包目录是否由 deb 安装（PACKAGING 4.3）：
// dpkg 不存在 / 命令失败 / 无输出 → 按绿色安装处理；有输出则取 `包名: 路径` 的包名。
func dpkgInspectSource(runCommand func(context.Context, string, ...string) (string, error)) func(string) (string, string) {
	return func(dir string) (string, string) {
		ctx, cancel := context.WithTimeout(context.Background(), packManagerInspectTimeout)
		defer cancel()
		output, err := runCommand(ctx, "dpkg", "-S", dir)
		if err != nil {
			return "", ""
		}
		line := strings.TrimSpace(strings.Split(output, "\n")[0])
		idx := strings.Index(line, ":")
		if idx <= 0 {
			return "", ""
		}
		debName := strings.TrimSpace(line[:idx])
		if debName == "" {
			return "", ""
		}
		return packManagerSourceDeb, debName
	}
}

// refresh 重新扫描包目录、读启停状态并重新判定每个目录的来源。
func (m *packManagerModel) refresh() {
	installed, _ := packs.ScanInstalled(m.opts.PacksDir)
	m.installed = installed
	disabled, warning := loadPackState(m.opts.ConfigDir)
	m.disabled = disabled
	if warning != "" {
		m.notice = warning
		m.noticeErr = true
	}
	sources := make(map[string]packSource, len(installed))
	for i := range installed {
		kind, debName := m.opts.InspectSource(installed[i].Dir)
		sources[installed[i].DirName] = packSource{kind: kind, debName: debName}
	}
	m.sources = sources
	if m.cursor >= len(m.installed) {
		m.cursor = len(m.installed) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

// Init 不启动后台命令。
func (m *packManagerModel) Init() tea.Cmd { return nil }

// Update 处理尺寸、异步删除结果与按键。
func (m *packManagerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case packManagerActionMsg:
		m.handleAction(msg)
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// handleKey 处理按键；busy 期间忽略全部按键（K-PN-05）。
func (m *packManagerModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	if m.confirm != nil {
		return m.handleConfirmKey(msg)
	}
	switch msg.String() {
	case "up":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down":
		if m.cursor < len(m.installed)-1 {
			m.cursor++
		}
	case "enter":
		m.toggleCurrent()
	case "d":
		m.startDelete()
	case "esc":
		return m, ui.BackToMenu()
	}
	return m, nil
}

// handleConfirmKey 处理删除确认框：←→ 切换、Enter 确认、Esc 取消（K-PN-02）。
func (m *packManagerModel) handleConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "left":
		if m.confirm.focus > 0 {
			m.confirm.focus--
		}
	case "right":
		if m.confirm.focus < 1 {
			m.confirm.focus++
		}
	case "enter":
		confirm := m.confirm
		m.confirm = nil
		if confirm.focus == 0 {
			return m, nil // 默认焦点在取消（PN-06）
		}
		m.busy = true
		m.notice = ""
		m.noticeErr = false
		return m, m.deleteCommand(confirm)
	case "esc":
		m.confirm = nil
	}
	return m, nil
}

// current 返回当前选中项。
func (m *packManagerModel) current() (packs.Installed, bool) {
	if m.cursor < 0 || m.cursor >= len(m.installed) {
		return packs.Installed{}, false
	}
	return m.installed[m.cursor], true
}

// toggleCurrent 切换当前包启用/停用并写 packs.json（PN-05）。
func (m *packManagerModel) toggleCurrent() {
	inst, ok := m.current()
	if !ok {
		return
	}
	if inst.Package == nil {
		if inst.Duplicate {
			m.setNotice(packManagerToggleDuplicateNotice, true)
		} else {
			m.setNotice(packManagerToggleInvalidNotice, true)
		}
		return
	}
	name := inst.Package.Name
	wasDisabled := m.disabled[name]
	next := !wasDisabled
	previous := m.disabled[name]
	if next {
		m.disabled[name] = true
	} else {
		delete(m.disabled, name)
	}
	if err := savePackState(m.opts.ConfigDir, m.disabled); err != nil {
		// 回滚内存状态，避免界面与磁盘不一致。
		if previous {
			m.disabled[name] = true
		} else {
			delete(m.disabled, name)
		}
		m.setNotice(packManagerToggleSaveFailedPrefix+err.Error(), true)
		return
	}
	if next {
		m.setNotice(packManagerDisabledNotice+displayOf(inst), false)
	} else {
		m.setNotice(packManagerEnabledNotice+displayOf(inst), false)
	}
}

// startDelete 打开删除二次确认框（PN-06/PK-21）。
func (m *packManagerModel) startDelete() {
	inst, ok := m.current()
	if !ok {
		return // 空列表 d 不做事（K-PN-03）
	}
	source := m.sources[inst.DirName]
	debName := ""
	command := fmt.Sprintf(packManagerDeleteGreenCommandFormat, inst.Dir)
	if source.kind == packManagerSourceDeb && source.debName != "" {
		debName = source.debName
		command = fmt.Sprintf(packManagerDeleteDebCommandFormat, debName)
	}
	m.confirm = &packDeleteConfirm{
		inst:    inst,
		debName: debName,
		command: command,
		focus:   0, // 默认焦点在取消
	}
}

// deleteCommand 返回执行删除的 tea.Cmd（deb: pkg uninstall -y；绿色: RemoveAll）。
func (m *packManagerModel) deleteCommand(confirm *packDeleteConfirm) tea.Cmd {
	inst := confirm.inst
	debName := confirm.debName
	return func() tea.Msg {
		msg := packManagerActionMsg{inst: inst, debName: debName}
		if debName != "" {
			ctx, cancel := context.WithTimeout(context.Background(), packManagerCommandTimeout)
			defer cancel()
			output, err := m.opts.RunCommand(ctx, "pkg", "uninstall", "-y", debName)
			msg.output = output
			msg.err = err
			return msg
		}
		if err := os.RemoveAll(inst.Dir); err != nil {
			msg.err = err
		}
		return msg
	}
}

// handleAction 处理异步删除结果：失败留在本屏显示原因（PN-07/PN-08），
// 成功刷新列表并清理 packs.json 中该 name 的停用项（PK-21）。
func (m *packManagerModel) handleAction(msg packManagerActionMsg) {
	m.busy = false
	if msg.err != nil {
		if msg.debName != "" {
			output := strings.TrimSpace(msg.output)
			if output == "" {
				output = msg.err.Error()
			}
			m.setNotice(packManagerDeleteDebFailedPrefix+output, true)
		} else {
			m.setNotice(packManagerDeleteGreenFailedPrefix+msg.inst.Dir+": "+msg.err.Error(), true)
		}
		return
	}
	name := ""
	if msg.inst.Package != nil {
		name = msg.inst.Package.Name
	}
	if name != "" {
		if _, ok := m.disabled[name]; ok {
			delete(m.disabled, name)
			if err := savePackState(m.opts.ConfigDir, m.disabled); err != nil {
				m.refresh()
				m.setNotice(packManagerCleanStateFailedPrefix+err.Error(), true)
				return
			}
		}
	}
	deleted := msg.inst.DirName
	if msg.inst.Package != nil {
		deleted = msg.inst.Package.Display
	}
	m.refresh()
	m.setNotice(packManagerDeletedNotice+deleted, false)
}

// setNotice 设置屏内提示。
func (m *packManagerModel) setNotice(text string, isErr bool) {
	m.notice = text
	m.noticeErr = isErr
}

// Context 返回顶栏右侧上下文。
func (m *packManagerModel) Context() string { return menuPackManager }

// Hints 返回底栏提示；确认框使用确认键位，空列表只保留 esc（K-PN-01）。
func (m *packManagerModel) Hints() []ui.Hint {
	if m.confirm != nil {
		return packManagerConfirmHints
	}
	if len(m.installed) == 0 {
		return packManagerEmptyHints
	}
	return packManagerHints
}

// View 渲染附加包管理列表。
func (m *packManagerModel) View() string {
	if m.height <= 0 {
		return ""
	}
	lines := m.listLines(m.width, m.height)
	lines = fitHeight(lines, m.height)
	if m.confirm != nil {
		lines = ui.OverlayLines(lines, m.confirmBox(m.width), m.width, m.height)
	}
	return strings.Join(lines, "\n")
}

// listLines 渲染两行列表，光标按项移动、以项为单位滚动。
func (m *packManagerModel) listLines(width, height int) []string {
	lines := make([]string, 0, height)
	if m.busy {
		lines = append(lines, ui.FaintText(ui.TruncateEllipsis(packManagerBusy, width)))
	}
	avail := height - len(lines)
	if len(m.installed) == 0 {
		if avail > 0 {
			lines = append(lines, ui.TruncateEllipsis(packManagerEmpty, width))
		}
		return m.appendNotice(lines, width, height)
	}
	blocks := make([][2]string, 0, len(m.installed))
	starts := make([]int, len(m.installed))
	total := 0
	for i := range m.installed {
		starts[i] = total
		rows := m.itemRows(m.installed[i], width)
		blocks = append(blocks, [2]string{rows[0], rows[1]})
		if rows[1] != "" {
			total++
		}
		total++
	}
	cursorLine := 0
	if m.cursor >= 0 && m.cursor < len(starts) {
		cursorLine = starts[m.cursor]
	}
	start := scrollStart(total, avail, cursorLine)
	lineIndex := 0
	for i, block := range blocks {
		selected := i == m.cursor
		for rowIndex, text := range block {
			if text == "" {
				continue
			}
			if lineIndex >= start && len(lines) < height {
				lines = append(lines, m.styleRow(m.installed[i], rowIndex, text, selected))
			}
			lineIndex++
		}
	}
	return m.appendNotice(lines, width, height)
}

// styleRow 给某一行套样式：选中项两行一起反白（K-PN-01a）；
// 未选中的异常项第一行用红色 `* ` 前缀，第二行（summary/原因）灰显。
func (m *packManagerModel) styleRow(inst packs.Installed, rowIndex int, text string, selected bool) string {
	if selected {
		return styleSelected.Render(text)
	}
	if rowIndex == 0 {
		bad := inst.Package == nil || inst.Package.Unavailable
		if bad && strings.HasPrefix(text, unavailablePrefix) {
			return ui.UnavailableMark() + ui.FaintText(text[len(unavailablePrefix):])
		}
		return text
	}
	return ui.FaintText(text)
}

// itemRows 生成一项的两行文本（第 2 行可能为空，不占行）。
func (m *packManagerModel) itemRows(inst packs.Installed, width int) [2]string {
	source := m.sources[inst.DirName]
	sourceText := packManagerSourceGreen
	if source.kind == packManagerSourceDeb {
		sourceText = packManagerSourceDeb
	}
	display := inst.DirName
	bad := false
	right := ""
	if inst.Package == nil {
		bad = true
		if inst.Duplicate {
			right = packManagerReasonDuplicate
		} else {
			right = packManagerReasonCorrupt
		}
	} else {
		display = inst.Package.Display
		if inst.Package.Unavailable {
			bad = true
		}
		status := packManagerEnabledTag
		if m.disabled[inst.Package.Name] {
			status = packManagerDisabledTag
		}
		right = status + " " + sourceText
	}
	mark := ""
	if bad {
		mark = unavailablePrefix
	}
	leftWidth := width - ui.Width(mark) - ui.Width(right) - 1
	if leftWidth < 1 {
		leftWidth = 1
	}
	left := ui.TruncateEllipsis(ui.Sanitize(display), leftWidth)
	gap := width - ui.Width(mark) - ui.Width(left) - ui.Width(right)
	if gap < 1 {
		gap = 1
	}
	first := mark + left + strings.Repeat(" ", gap) + right
	first = ui.TruncateEllipsis(first, width)
	second := ""
	if inst.Package != nil {
		parts := make([]string, 0, 2)
		if inst.Package.Unavailable && len(inst.Package.Missing) > 0 {
			parts = append(parts, packMissingPrefix+ui.Sanitize(strings.Join(inst.Package.Missing, "、")))
		}
		if summary := strings.TrimSpace(inst.Package.Summary); summary != "" {
			parts = append(parts, ui.Sanitize(summary))
		}
		if len(parts) > 0 {
			second = "  " + strings.Join(parts, "  ")
			second = ui.TruncateEllipsis(second, width)
		}
	}
	return [2]string{first, second}
}

// appendNotice 把屏内提示按宽度折行后放到列表底部（失败原因必须可见，PN-08）；
// 多行 pkg 输出保留末尾最多 4 行，避免单行截断吞掉关键错误。
func (m *packManagerModel) appendNotice(lines []string, width, height int) []string {
	if m.notice == "" || height <= 0 {
		return lines
	}
	wrapped := wrapText(ui.Sanitize(m.notice), width)
	const maxNoticeLines = 4
	if len(wrapped) > maxNoticeLines {
		wrapped = wrapped[len(wrapped)-maxNoticeLines:]
	}
	lines = fitHeight(lines, height)
	start := height - len(wrapped)
	if start < 0 {
		start = 0
		wrapped = wrapped[height:]
	}
	for i, text := range wrapped {
		row := start + i
		if row >= height {
			break
		}
		if m.noticeErr {
			lines[row] = styleError.Render(text)
		} else {
			lines[row] = ui.FaintText(text)
		}
	}
	return lines
}

// confirmBox 生成删除确认框：包含实际将执行的命令（PN-06/PK-21），默认焦点取消。
func (m *packManagerModel) confirmBox(width int) []string {
	confirm := m.confirm
	if confirm == nil {
		return nil
	}
	boxWidth := width - 4
	if boxWidth > packManagerBoxMaxWidth {
		boxWidth = packManagerBoxMaxWidth
	}
	if boxWidth < 10 {
		boxWidth = width
	}
	inner := boxWidth - 2
	if inner < 1 {
		inner = 1
	}
	cancelButton := "[ " + packManagerDeleteCancelButton + " ]"
	confirmButton := "[ " + packManagerDeleteConfirmButton + " ]"
	buttons := ""
	if confirm.focus == 0 {
		buttons = "› " + cancelButton + "    " + confirmButton
	} else {
		buttons = "  " + cancelButton + "    › " + confirmButton
	}
	content := []string{
		packManagerDeleteTitle,
		confirm.command,
		"",
		buttons,
	}
	wrapped := make([]string, 0, len(content))
	for _, line := range content {
		wrapped = append(wrapped, ui.Wrap(ui.Sanitize(line), inner)...)
	}
	return ui.Box(wrapped, boxWidth)
}

// displayOf 返回列表显示名（无效包退回目录名）。
func displayOf(inst packs.Installed) string {
	if inst.Package != nil {
		return inst.Package.Display
	}
	return inst.DirName
}

var _ ui.Module = (*packManagerModel)(nil)
