// Package app 持有 TUI 根模型：屏幕路由、顶/底栏、弹窗与首次启动提示（C-01）。
package app

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/xd"
)

// modalID 标识当前弹窗；modalNone 表示没有弹窗。
type modalID int

const (
	modalNone modalID = iota
	modalQuit
)

// 布局兜底尺寸：尚未收到 tea.WindowSizeMsg 时使用（M0 第 2 节）。
const (
	defaultWidth  = 80
	defaultHeight = 24
)

// 样式只使用 ANSI 256 色，不依赖真彩（SPEC U-09）。
var (
	styleSelected = lipgloss.NewStyle().
			Background(lipgloss.Color("12")).
			Foreground(lipgloss.Color("15"))
	styleTitle    = lipgloss.NewStyle().Foreground(lipgloss.Color("12"))
	styleContext  = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	styleHintBar  = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	styleHintKeys = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	styleError    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	styleFaint    = lipgloss.NewStyle().Faint(true)
)

// Model 是 TUI 根模型。
type Model struct {
	version   string
	configDir string

	width  int
	height int

	menu    *menuModel
	module  ui.Module
	modules map[string]ui.Module
	// started 记录各模块是否已调用过 Init（模块缓存复用时不重复 Init）。
	started map[string]bool

	imeHint bool
	notice  string
	modal   modalID

	// packsDir 是附加包目录；为空表示不扫描（测试用）。
	packsDir string
	// packDisabled 是 packs.json 的停用集合（name -> true）。
	packDisabled map[string]bool
	// installed 是附加包管理列表数据（含无效/重复包，PN-01）。
	installed []packs.Installed
	// enabledPacks 是已启用的有效包（Scan 结果按 packs.json 过滤后），
	// 供 VF/XD 融合扩展与文件管理器 StoragePacks 使用（PK-23）。
	enabledPacks []packs.Package
	// extensions 是传给文件管理器「扩展…」的已启用包（按 order/name）。
	extensions []packs.Package
	// scanErrors 是附加包扫描失败原因（M5 PK-05），关于页展示。
	scanErrors []string
	// alert 是附加包执行失败等全屏提示。
	alert string
}

// New 构造根模型；version 由 cmd/trux 在编译期注入（PACKAGING PK-16）。
func New(version string) Model {
	var m Model
	dir, err := configDir()
	if err != nil {
		m = newWithConfigDir(version, "", err)
	} else {
		m = newWithConfigDir(version, dir, nil)
	}
	m.packsDir = packs.DefaultDir()
	m.refreshPacks()
	return m
}

// newWithConfigDir 是 New 的可测试版本：配置目录由调用方给出（BUG-009）。
func newWithConfigDir(version, dir string, dirErr error) Model {
	m := Model{
		version:      version,
		width:        defaultWidth,
		height:       defaultHeight,
		menu:         newMenuModel(),
		modules:      map[string]ui.Module{},
		started:      map[string]bool{},
		packDisabled: map[string]bool{},
		imeHint:      true,
	}
	if dirErr != nil || dir == "" {
		m.notice = noticeNoConfigDir
		return m
	}
	m.configDir = dir
	cfg, warning := loadConfig(dir)
	m.imeHint = cfg.UI.IMEHintEnabled == nil || *cfg.UI.IMEHintEnabled
	if warning != "" {
		m.notice = warning
	}
	return m
}

// Init 不启动任何后台命令。
func (m Model) Init() tea.Cmd {
	return nil
}

// Update 处理窗口尺寸、模块消息与按键。
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.module != nil {
			cmd := m.forwardToModule(tea.WindowSizeMsg{Width: m.normalizedWidth(), Height: m.contentHeight()})
			return m, cmd
		}
		return m, nil
	case ui.BackToMenuMsg:
		m.closeCurrentModule()
		m.module = nil
		m.notice = ""
		m.refreshPacks()
		return m, nil
	case ui.QuitRequestMsg:
		m.modal = modalQuit
		return m, nil
	case ui.OpenAboutMsg:
		return m.openAboutFromModule()
	case xd.OpenPackManagerMsg:
		// AR-09：解压模块提示「该格式需要文件扩展附加包」后直接跳到附加包管理。
		m.closeCurrentModule()
		module, ok, warning := m.createModule(modulePackManager)
		if !ok {
			m.module = nil
			m.notice = noticePackManagerUnavailable
			return m, nil
		}
		if warning != "" {
			m.notice = warning
		}
		return m, m.enterModule(modulePackManager, module)
	case runPackRequest:
		// 文件管理器已离开（极窄竞态）时忽略扩展调用，避免无来源地挂起 TUI。
		if m.module == nil {
			return m, nil
		}
		return m.startPack(msg.pkg, msg.ctx, true)
	case packDoneMsg:
		m.refreshPacks()
		m.applyPackResult(msg)
		return m, nil
	case tea.KeyMsg:
		updated, cmd := m.handleKey(msg)
		if next, ok := updated.(*Model); ok {
			return *next, cmd
		}
		return updated, cmd
	default:
		if m.module != nil {
			cmd := m.forwardToModule(msg)
			return m, cmd
		}
		return m, nil
	}
}

// openAboutFromModule 从模块内跳到关于页（文件管理按钮栏「关于」）。
func (m Model) openAboutFromModule() (tea.Model, tea.Cmd) {
	m.closeCurrentModule()
	module, ok, warning := m.newModule(moduleAbout)
	if !ok {
		m.notice = noticeModuleMissing
		return m, nil
	}
	cmd := m.enterModule(moduleAbout, module)
	if warning != "" {
		// 模块已占满内容区，降级提示用全屏 alert 才能真的被用户看到（A-11）。
		m.alert = warning
	}
	return m, cmd
}

// enterModule 把模块装到根模型上：先下发内容区尺寸，再按需调用 Init/Resume。
func (m *Model) enterModule(key string, module ui.Module) tea.Cmd {
	updated, cmd := module.Update(tea.WindowSizeMsg{Width: m.normalizedWidth(), Height: m.contentHeight()})
	if next, ok := updated.(ui.Module); ok {
		module = next
	}
	m.module = module
	m.notice = ""
	return tea.Batch(m.startModule(key, module), cmd)
}

// startModule 只在模块首次进入时调用 Init；缓存复用的模块可自行实现 Resume。
func (m *Model) startModule(key string, module ui.Module) tea.Cmd {
	if !m.started[key] {
		m.started[key] = true
		return module.Init()
	}
	if resumer, ok := module.(interface{ Resume() tea.Cmd }); ok {
		return resumer.Resume()
	}
	return nil
}

// closeCurrentModule 调用模块的 Close（若实现），用于预览服务器等资源兜底释放（PV-04）。
func (m *Model) closeCurrentModule() {
	if m.module == nil {
		return
	}
	if closer, ok := m.module.(interface{ Close() }); ok {
		closer.Close()
	}
}

// forwardToModule 把消息交给当前模块，并保存模块返回的新状态。
func (m *Model) forwardToModule(msg tea.Msg) tea.Cmd {
	updated, cmd := m.module.Update(msg)
	if next, ok := updated.(ui.Module); ok {
		m.module = next
	}
	return cmd
}

// normalizedWidth 返回可用宽度：窗口尺寸未初始化时回退默认值。
func (m Model) normalizedWidth() int {
	if m.width <= 0 {
		return defaultWidth
	}
	return m.width
}

// normalizedHeight 返回可用高度：窗口尺寸未初始化时回退默认值。
func (m Model) normalizedHeight() int {
	if m.height <= 0 {
		return defaultHeight
	}
	return m.height
}

// contentHeight 返回内容区高度（总高度 - 顶栏 - 底栏）。
func (m Model) contentHeight() int {
	height := m.normalizedHeight() - 2
	if height < 0 {
		height = 0
	}
	return height
}

// handleKey 按「弹窗 → 首次提示 → 模块 → 主菜单」的顺序分发按键（K-G-03）。
func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.modal != modalNone {
		return m.handleModalKey(key)
	}
	if m.alert != "" {
		if key == "enter" || key == "esc" {
			m.alert = ""
		}
		return m, nil
	}
	if m.imeHint {
		if key == "enter" || key == "esc" {
			m.dismissIMEHint()
		}
		return m, nil
	}
	if m.module != nil {
		cmd := m.forwardToModule(msg)
		return m, cmd
	}
	return m.handleMenuKey(key)
}

// handleMenuKey 处理两级主菜单：只认 ↑ ↓ Enter Esc（SPEC MM-02 / K-MM）。
func (m *Model) handleMenuKey(key string) (tea.Model, tea.Cmd) {
	if m.menu.level == menuLevelItem {
		switch key {
		case "up":
			m.menu.moveItem(-1)
		case "down":
			m.menu.moveItem(1)
		case "enter":
			return m.activateMenuItem()
		case "esc":
			m.menu.backToCategories()
		}
		return m, nil
	}
	switch key {
	case "up":
		m.menu.moveCategory(-1)
	case "down":
		m.menu.moveCategory(1)
	case "enter":
		return m.activateMenuEntry()
	case "esc":
		m.modal = modalQuit
	}
	return m, nil
}

// activateMenuEntry 处理一级条目：进入栏目、执行附加包或提示不可用。
func (m *Model) activateMenuEntry() (tea.Model, tea.Cmd) {
	entry := m.menu.currentEntry()
	if entry.pack != nil {
		if entry.disabled != "" {
			m.notice = noticePackDisabledPrefix + entry.disabled
			return m, nil
		}
		return m.runPack(*entry.pack)
	}
	if entry.disabled != "" {
		m.notice = noticePackDisabledPrefix + entry.disabled
		return m, nil
	}
	if !m.menu.enterLevelItem() {
		return m, nil
	}
	m.notice = ""
	return m, nil
}

// activateMenuItem 处理二级条目：进入模块或弹出退出确认。
func (m *Model) activateMenuItem() (tea.Model, tea.Cmd) {
	item := m.menu.currentItem()
	if item.module == moduleQuit {
		m.modal = modalQuit
		return m, nil
	}
	if item.disabled != "" {
		m.notice = noticePackDisabledPrefix + item.disabled
		return m, nil
	}
	if item.pack != nil {
		return m.runPack(*item.pack)
	}
	module, ok, warning := m.newModule(item.module)
	if !ok {
		m.notice = noticeModuleMissing
		return m, nil
	}
	cmd := m.enterModule(item.module, module)
	if warning != "" {
		// 模块已占满内容区，降级提示用全屏 alert 才能真的被用户看到（A-11）。
		m.alert = warning
	}
	return m, cmd
}

// handleModalKey 处理弹窗按键：y/Enter 确认，n/Esc 取消（K-MODAL）。
func (m *Model) handleModalKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "y", "enter":
		m.closeCurrentModule()
		return m, tea.Quit
	case "n", "esc":
		m.modal = modalNone
	}
	return m, nil
}

// dismissIMEHint 关闭首次提示并把 ime_hint_enabled=false 写回配置。
func (m *Model) dismissIMEHint() {
	m.imeHint = false
	if m.configDir == "" {
		m.notice = noticeNoConfigDir
		return
	}
	if err := saveUISetting(m.configDir, false); err != nil {
		m.notice = noticeConfigSaveFailedPrefix + err.Error()
	}
}

// View 渲染三段式界面：顶栏 1 行 + 内容区 + 底栏 1 行（SPEC U-01/02/03）。
func (m Model) View() string {
	width, height := m.normalizedWidth(), m.normalizedHeight()
	// U-02：任何屏都必须有底栏；高度只有 1 行时优先保底栏。
	if height == 1 {
		return m.bottomBar(width)
	}
	contentHeight := height - 2
	if contentHeight < 0 {
		contentHeight = 0
	}
	lines := make([]string, 0, height)
	lines = append(lines, m.topBar(width))
	lines = append(lines, m.contentLines(width, contentHeight)...)
	lines = append(lines, m.bottomBar(width))
	return strings.Join(lines, "\n")
}

// topBar 渲染顶栏：左标题永不主动截断，宽度不足时先牺牲右侧上下文。
func (m Model) topBar(width int) string {
	return renderTopBar(width, appTitlePrefix+m.version, m.contextLabel())
}

// renderTopBar 组合顶栏两段文本：先按纯文本宽度布局/截断，再分别着色
// （左标题 Color 12、右上下文 Color 14）。外部来源先净化（防 ANSI/换行注入），
// 左侧放不下时只做物理硬截断，保证不折行。
func renderTopBar(width int, left, right string) string {
	if width <= 0 {
		return ""
	}
	left = ui.Sanitize(left)
	right = ui.Sanitize(right)
	if ui.Width(left) > width {
		left = ui.Truncate(left, width)
	}
	leftWidth := ui.Width(left)
	if width <= leftWidth {
		return styleTitle.Render(left)
	}
	remaining := width - leftWidth
	const sep = 2
	avail := remaining - sep
	if right == "" || avail <= 0 {
		return styleTitle.Render(left) + strings.Repeat(" ", remaining)
	}
	if strings.Contains(right, "/") {
		// 文件管理路径保留尾部目录名，信息量更大（M1 第 7 节）。
		right = ui.TruncateLeft(right, avail)
	} else {
		right = ui.TruncateEllipsis(right, avail)
	}
	rightWidth := ui.Width(right)
	return styleTitle.Render(left) +
		strings.Repeat(" ", remaining-rightWidth) +
		styleContext.Render(right)
}

// contextLabel 返回顶栏右侧上下文（SPEC U-01）。
func (m Model) contextLabel() string {
	if m.modal != modalNone {
		return contextConfirm
	}
	if m.alert != "" {
		return contextAlert
	}
	if m.module != nil {
		return m.module.Context()
	}
	if m.menu != nil && m.menu.level == menuLevelItem {
		return m.menu.categoryLabel()
	}
	return contextMain
}

// bottomBar 渲染底栏提示：先按纯文本交给 ui.FitHints 丢尾/截断（SPEC U-02），
// 再逐条着色（按键名 Color 11、说明 Faint），保证 ANSI 不参与宽度计算、不折行。
func (m Model) bottomBar(width int) string {
	var hints []ui.Hint
	switch {
	case m.modal != modalNone:
		hints = quitModalHints
	case m.alert != "":
		hints = alertHints
	case m.imeHint:
		hints = imeHintHints
	case m.module != nil:
		hints = m.module.Hints()
	case m.menu != nil && m.menu.level == menuLevelItem:
		hints = menuLevelItemHints
	default:
		hints = mainMenuHints
	}
	return fitStyledHints(width, hints)
}

// hintSeparator 是底栏提示之间的分隔（与 ui.FitHints 的内部实现保持一致）。
const hintSeparator = "  "

// fitStyledHints 用纯文本布局函数 ui.FitHints 决定保留/截断哪些提示，再逐条着色。
func fitStyledHints(width int, hints []ui.Hint) string {
	hints = sanitizeHints(hints)
	plain := ui.FitHints(width, hints)
	if plain == "" {
		return ""
	}
	var b strings.Builder
	pos := 0
	for i, hint := range hints {
		sep := ""
		if i > 0 {
			sep = hintSeparator
		}
		part := hint.String()
		if !strings.HasPrefix(plain[pos:], sep+part) {
			break
		}
		b.WriteString(sep)
		b.WriteString(styleHintKeys.Render(hint.Keys))
		b.WriteString(" ")
		b.WriteString(ui.FaintText(hint.Desc))
		pos += len(sep) + len(part)
	}
	if pos < len(plain) {
		// 末条被 ui.FitHints 截断（或极端窄屏只剩省略号）：剩余部分统一灰显。
		b.WriteString(ui.FaintText(plain[pos:]))
	}
	if b.Len() == 0 {
		return ui.FaintText(plain)
	}
	return b.String()
}

// sanitizeHints 净化底栏提示（模块可能把外部字符串放进提示）。
func sanitizeHints(hints []ui.Hint) []ui.Hint {
	if len(hints) == 0 {
		return nil
	}
	out := make([]ui.Hint, len(hints))
	for i, hint := range hints {
		out[i] = ui.Hint{Keys: ui.Sanitize(hint.Keys), Desc: ui.Sanitize(hint.Desc)}
	}
	return out
}

// contentLines 返回恰好 height 行的内容区（SPEC U-03）。
//
// 模块契约（internal/ui/module.go）要求模块自己把 View 控制在当前宽高内，
// 因此这里只按行数收敛，不再对样式化文本做宽度截断（ANSI 转义不计入显示宽度，
// 含 ANSI 的截断会切掉可见字符并丢失 reset 序列）。
func (m Model) contentLines(width, height int) []string {
	if height <= 0 {
		return nil
	}
	var lines []string
	if m.module != nil {
		lines = clipLines(m.module.View(), height)
	} else {
		lines = m.menuLines(width, height)
	}
	lines = fitHeight(lines, height)
	if m.modal != modalNone {
		lines = ui.OverlayLines(lines, quitBox(width), width, height)
	}
	if m.alert != "" {
		lines = ui.OverlayLines(lines, alertBox(m.alert, width, 72), width, height)
	}
	return lines
}

// clipLines 把多行文本按行数收敛到 height（不截宽度，保留模块自带样式）。
func clipLines(text string, height int) []string {
	if height <= 0 {
		return nil
	}
	source := strings.Split(text, "\n")
	if len(source) > height {
		return source[:height]
	}
	return source
}

// fitHeight 把行数补齐/收敛到恰好 height 行。
func fitHeight(lines []string, height int) []string {
	if height <= 0 {
		return nil
	}
	if len(lines) > height {
		return lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

// alertBox 生成全屏提示的边框盒；文本先净化再按宽度折行（防注入、防右侧丢失）。
func alertBox(message string, width, maxWidth int) []string {
	if width <= 0 {
		return nil
	}
	boxWidth := width - 4
	if boxWidth > maxWidth {
		boxWidth = maxWidth
	}
	if boxWidth < 10 {
		boxWidth = width
	}
	inner := boxWidth - 2
	if inner < 1 {
		inner = 1
	}
	content := wrapText(ui.SanitizeLines(message), inner)
	return ui.Box(content, boxWidth)
}

// wrapText 按显示宽度折行（保留原有换行结构）。
func wrapText(text string, width int) []string {
	if width <= 0 {
		width = 1
	}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		out = append(out, ui.Wrap(line, width)...)
	}
	return out
}

// renderStyledNotice 把提示按宽度折行后覆盖到 lines 底部（最多 4 行）；
// 用于模块内失败原因/回退原文等必须可见的屏内提示（PN-08/AB-04）。
func renderStyledNotice(lines []string, width, height int, notice string, isErr bool) []string {
	if notice == "" || height <= 0 {
		return lines
	}
	wrapped := wrapText(ui.Sanitize(notice), width)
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
		if isErr {
			lines[row] = styleError.Render(text)
		} else {
			lines[row] = ui.FaintText(text)
		}
	}
	return lines
}

// refreshPacks 重新扫描附加包：刷新一级独立栏目（extra_menu）、文件管理器
// 「扩展…」列表、附加包管理数据与跳过原因，并重新读取启停状态（PK-08/PK-20/PN-05）。
func (m *Model) refreshPacks() {
	// packs.json 只在切换时写、扫描时读（PACKAGING 4.2）；每次重扫都重新读，
	// 保证从附加包管理返回主菜单后入口立即消失/出现（PN-05）。
	disabled, stateWarning := loadPackState(m.configDir)
	m.packDisabled = disabled
	if stateWarning != "" && m.notice == "" {
		m.notice = stateWarning
	}
	if m.packsDir == "" {
		m.installed = nil
		m.enabledPacks = nil
		m.extensions = nil
		m.menu.setPacks(nil)
		m.scanErrors = nil
		return
	}
	m.installed, _ = packs.ScanInstalled(m.packsDir)
	pkgs, errs := packs.Scan(m.packsDir)
	enabled := make([]packs.Package, 0, len(pkgs))
	for i := range pkgs {
		if m.packDisabled[pkgs[i].Name] {
			continue
		}
		enabled = append(enabled, pkgs[i])
	}
	m.enabledPacks = enabled

	packEntries := make([]menuEntry, 0, len(enabled))
	extensions := make([]packs.Package, 0, len(enabled))
	for i := range enabled {
		pkg := enabled[i]
		// 融合式包（声明了 capabilities）不得出现在一级栏目或「扩展…」（PK-23/MM-01）；
		// 本地存储入口位于文件管理器位置屏（MM-01a/V-05），由 files 通过 StoragePacks 实现。
		if len(pkg.Capabilities) > 0 {
			continue
		}
		display := ui.Sanitize(packLabel(&pkg))
		if pkg.ExtraMenu {
			// PK-08：每个 extra_menu 包是一级栏目，栏内只有它自己一个二级项。
			entry := menuEntry{
				label: display,
				items: []menuItem{{label: display, pack: &pkg}},
			}
			if pkg.Unavailable {
				entry.disabled = packMissingPrefix + ui.Sanitize(strings.Join(pkg.Missing, "、"))
			}
			packEntries = append(packEntries, entry)
		}
		if len(pkg.Accepts) > 0 {
			extensions = append(extensions, pkg)
		}
	}
	m.menu.setPacks(packEntries)
	m.extensions = extensions
	m.scanErrors = make([]string, len(errs))
	for i, scanErr := range errs {
		m.scanErrors[i] = ui.Sanitize(scanErr.Error())
	}
}

// menuLines 渲染主菜单，首次提示条占用内容区顶部若干行。
func (m Model) menuLines(width, height int) []string {
	lines := make([]string, 0, height)
	if m.imeHint {
		banner := ui.Wrap(imeHintText, width)
		banner = append(banner, ui.Truncate(imeHintAction, width))
		for _, line := range banner {
			if len(lines) >= height {
				break
			}
			lines = append(lines, styleHintBar.Render(line))
		}
	}
	remaining := height - len(lines)
	if remaining > 0 {
		lines = append(lines, m.menu.view(width, remaining)...)
	}
	lines = fitHeight(lines, height)
	if m.notice != "" {
		lines[height-1] = styleError.Render(ui.TruncateEllipsis(ui.Sanitize(m.notice), width))
	}
	return lines
}

// quitBox 生成退出确认弹窗；宽度不足时退化为无边框两行文本。
func quitBox(width int) []string {
	inner := ui.Width(quitModalTitle)
	if w := ui.Width(quitModalButtons); w > inner {
		inner = w
	}
	inner += 2
	boxWidth := inner + 2
	if boxWidth > width || width < 8 {
		return []string{
			ui.TruncateEllipsis(quitModalTitle, width),
			ui.TruncateEllipsis(quitModalButtons, width),
		}
	}
	return []string{
		"┌" + strings.Repeat("─", inner) + "┐",
		"│" + ui.PadRight(" "+quitModalTitle, inner) + "│",
		"│" + strings.Repeat(" ", inner) + "│",
		"│" + ui.PadRight(" "+quitModalButtons, inner) + "│",
		"└" + strings.Repeat("─", inner) + "┘",
	}
}
