// about.go 实现关于页与第三方组件子菜单（SPEC AB-01..AB-03）。
package app

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/about"
	"github.com/ddtftx1/trux-toolbox-core/internal/donate"
	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

const (
	// aboutLabelWidth 是字段名的显示宽度。
	aboutLabelWidth = 12
	// aboutFeedbackTTL 是底栏反馈停留时长（K-AB：3 秒）。
	aboutFeedbackTTL = 3 * time.Second
	// aboutCommandTimeout 是 termux-open / 剪贴板命令的超时。
	aboutCommandTimeout = 10 * time.Second
	// aboutComponentWideMinWidth 是组件清单恢复单行表格的最小宽度。
	aboutComponentWideMinWidth = 100
	// 组件表格的固定列宽（仅宽屏使用）。
	aboutComponentNameWidth    = 26
	aboutComponentVersionWidth = 14
	aboutComponentLicenseWidth = 24
	// aboutDonateQRMinWidth 是二维码可用的最小终端宽度（AB-04）。
	aboutDonateQRMinWidth = 37
)

// aboutNewCommand/aboutRunCommand 构造外部命令；测试可替换以捕获 argv/stdin。
var (
	aboutNewCommand = func(ctx context.Context, path string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, path, args...)
	}
	aboutRunCommand = func(ctx context.Context, path string, stdin io.Reader) error {
		cmd := exec.CommandContext(ctx, path)
		if stdin != nil {
			cmd.Stdin = stdin
		}
		return cmd.Run()
	}
)

// aboutField 是「关于」页的一行。
type aboutField struct {
	label  string
	value  func() string
	action string
}

// aboutModel 是「关于」页。
type aboutModel struct {
	width  int
	height int

	version    string
	scanErrors []string
	cursor     int

	sub        bool
	compCursor int

	// AB-04 捐赠子菜单状态。
	donateChannels  []donate.Resolved
	donateIntro     string
	donateSub       bool
	donateCursor    int
	donateQR        bool
	donateQRCode    []string
	donateNotice    string
	donateNoticeErr bool

	feedback    string
	feedbackSeq int
	alert       string

	lookPath func(string) (string, error)
}

// aboutTickMsg 用于 3 秒后清除底栏反馈。
type aboutTickMsg struct {
	seq int
}

// aboutDoneMsg 是外部命令执行结果。
type aboutDoneMsg struct {
	err error
	// kind 是 aboutKindCopy 或 aboutKindOpen，用于区分成功反馈与失败文案。
	kind string
}

// newAboutModel 创建关于页；homeDir/shareDir 用于加载 AB-04 捐赠配置
// （home 覆盖优先，shareDir 为 $PREFIX/share/trux-toolbox/donate）。
func newAboutModel(version string, scanErrors []string, homeDir, shareDir string) *aboutModel {
	m := &aboutModel{
		width:      defaultWidth,
		height:     defaultHeight,
		version:    version,
		scanErrors: scanErrors,
		lookPath:   executil.LookPath,
	}
	if cfg, err := donate.Load(homeDir, shareDir); err == nil && cfg != nil {
		if channels := cfg.Resolve(homeDir, shareDir); len(channels) > 0 {
			m.donateChannels = channels
			m.donateIntro = ui.Sanitize(cfg.Intro)
		}
	}
	return m
}

// Init 不启动后台命令。
func (m *aboutModel) Init() tea.Cmd {
	return nil
}

// fields 返回 AB-01 固定顺序的字段；AB-04 捐赠行仅在有合法渠道时插入。
func (m *aboutModel) fields() []aboutField {
	fields := []aboutField{
		{label: aboutFieldProject, value: func() string { return about.AppName }},
		{label: aboutFieldVersion, value: func() string { return "v" + m.version }},
		{label: aboutFieldAuthor, value: func() string { return about.Author }},
		{label: aboutFieldHomepage, value: func() string { return about.Homepage }, action: aboutActionOpen},
		{label: aboutFieldEmail, value: func() string { return about.Email }, action: aboutActionCopy},
		{label: aboutFieldLicense, value: func() string { return about.License }},
		{label: aboutFieldComponents, value: func() string { return ">" }, action: aboutActionEnter},
	}
	if len(m.donateChannels) > 0 {
		fields = append(fields, aboutField{
			label:  aboutFieldDonate,
			value:  m.donateValue,
			action: aboutActionEnter,
		})
	}
	fields = append(fields, aboutField{label: aboutFieldThanks, value: func() string { return aboutThanksEmpty }})
	return fields
}

// donateValue 返回捐赠字段的值列：单渠道=渠道名，多渠道=`N 个渠道 >`。
func (m *aboutModel) donateValue() string {
	if len(m.donateChannels) == 1 {
		return m.donateChannels[0].Name
	}
	return fmt.Sprintf(aboutDonateMultiFormat, len(m.donateChannels))
}

// fieldLabels 返回字段名顺序（测试 AB-01 用）。
func (m *aboutModel) fieldLabels() []string {
	fields := m.fields()
	labels := make([]string, len(fields))
	for i, field := range fields {
		labels[i] = field.label
	}
	return labels
}

// Update 处理按键（K-AB）。
func (m *aboutModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case aboutTickMsg:
		if msg.seq == m.feedbackSeq {
			m.feedback = ""
		}
	case aboutDoneMsg:
		if msg.err != nil {
			if msg.kind == aboutKindCopy || msg.kind == aboutKindDonateText {
				m.alert = fmt.Sprintf("%s%v", aboutCopyFailed, msg.err)
			} else {
				m.alert = fmt.Sprintf("%s%v", aboutOpenFailed, msg.err)
			}
			return m, nil
		}
		if msg.kind == aboutKindCopy || msg.kind == aboutKindDonateText {
			// 反馈在命令成功之后才开始计时，避免命令耗时超过 TTL 时反馈永不清除。
			m.feedback = aboutCopied
			if msg.kind == aboutKindDonateText {
				m.feedback = aboutDonateCopied
			}
			m.feedbackSeq++
			seq := m.feedbackSeq
			return m, tea.Tick(aboutFeedbackTTL, func(time.Time) tea.Msg {
				return aboutTickMsg{seq: seq}
			})
		}
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// handleKey 处理关于页按键；弹窗提示优先。
func (m *aboutModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.alert != "" {
		if key == "enter" || key == "esc" {
			m.alert = ""
		}
		return m, nil
	}
	if m.donateSub {
		return m.handleDonateKey(key)
	}
	if m.sub {
		switch key {
		case "up":
			if m.compCursor > 0 {
				m.compCursor--
			}
		case "down":
			if m.compCursor < len(about.Components)-1 {
				m.compCursor++
			}
		case "esc":
			m.sub = false
		}
		return m, nil
	}
	switch key {
	case "up":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down":
		if m.cursor < len(m.fields())-1 {
			m.cursor++
		}
	case "enter":
		return m.activate(m.cursor)
	case "esc":
		return m, ui.BackToMenu()
	}
	return m, nil
}

// activate 执行当前字段的操作（按字段元数据分发，字段顺序变化不会错位）。
func (m *aboutModel) activate(index int) (tea.Model, tea.Cmd) {
	fields := m.fields()
	if index < 0 || index >= len(fields) {
		return m, nil
	}
	switch fields[index].action {
	case aboutActionOpen:
		return m.openHomepage()
	case aboutActionCopy:
		return m.copyEmail()
	case aboutActionEnter:
		if fields[index].label == aboutFieldDonate {
			if len(m.donateChannels) == 0 {
				return m, nil
			}
			m.donateSub = true
			m.donateCursor = 0
			m.donateQR = false
			m.donateQRCode = nil
			m.donateNotice = ""
			m.donateNoticeErr = false
			return m, nil
		}
		m.sub = true
		m.compCursor = 0
		return m, nil
	}
	return m, nil
}

// handleDonateKey 处理捐赠子菜单：QR 显示时 Esc 回子菜单，其余按键忽略；
// 子菜单内 ↑↓ 选择、Enter 执行、Esc 回关于页（AB-04）。
func (m *aboutModel) handleDonateKey(key string) (tea.Model, tea.Cmd) {
	if m.donateQR {
		if key == "esc" {
			m.donateQR = false
			m.donateQRCode = nil
		}
		return m, nil
	}
	switch key {
	case "up":
		if m.donateCursor > 0 {
			m.donateCursor--
		}
	case "down":
		if m.donateCursor < len(m.donateChannels)-1 {
			m.donateCursor++
		}
	case "enter":
		return m.activateDonate(m.donateCursor)
	case "esc":
		m.donateSub = false
		m.donateNotice = ""
		m.donateNoticeErr = false
	}
	return m, nil
}

// activateDonate 按渠道 Kind 执行动作（AB-04）。
func (m *aboutModel) activateDonate(index int) (tea.Model, tea.Cmd) {
	if index < 0 || index >= len(m.donateChannels) {
		return m, nil
	}
	channel := m.donateChannels[index]
	switch channel.Kind {
	case donate.KindURL:
		return m.openDonateURL(channel.Value)
	case donate.KindText:
		return m.copyDonateText(channel.Value)
	case donate.KindImage:
		return m.openDonateImage(channel.Value)
	case donate.KindQR:
		return m.showDonateQR(channel.Value)
	}
	return m, nil
}

// donateMissingAlert 复用关于页的 termux-api 缺失全屏提示（A-11）。
func donateMissingAlert(missing, value string) string {
	lines := []string{missing, aboutInstallAPI}
	if strings.TrimSpace(value) != "" {
		lines = append(lines, aboutCurrentDonateValue+value)
	}
	return strings.Join(lines, "\n")
}

// openDonateURL 用 termux-open-url 打开链接（AB-04）。
func (m *aboutModel) openDonateURL(value string) (tea.Model, tea.Cmd) {
	binary, err := m.lookPath("termux-open-url")
	if err != nil {
		m.alert = donateMissingAlert(aboutMissingOpenURL, value)
		return m, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), aboutCommandTimeout)
	cmd := aboutNewCommand(ctx, binary, value)
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		cancel()
		return aboutDoneMsg{err: err, kind: aboutKindURL}
	})
}

// openDonateImage 用 termux-open 打开已解析的图片绝对路径（AB-04）。
func (m *aboutModel) openDonateImage(path string) (tea.Model, tea.Cmd) {
	binary, err := m.lookPath("termux-open")
	if err != nil {
		m.alert = donateMissingAlert(aboutMissingOpen, path)
		return m, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), aboutCommandTimeout)
	cmd := aboutNewCommand(ctx, binary, path)
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		cancel()
		return aboutDoneMsg{err: err, kind: aboutKindImage}
	})
}

// copyDonateText 通过 stdin 把文本交给 termux-clipboard-set（AB-04）。
func (m *aboutModel) copyDonateText(value string) (tea.Model, tea.Cmd) {
	binary, err := m.lookPath("termux-clipboard-set")
	if err != nil {
		m.alert = donateMissingAlert(aboutMissingCopy, value)
		return m, nil
	}
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), aboutCommandTimeout)
		defer cancel()
		if err := aboutRunCommand(ctx, binary, strings.NewReader(value)); err != nil {
			return aboutDoneMsg{err: err, kind: aboutKindDonateText}
		}
		return aboutDoneMsg{kind: aboutKindDonateText}
	}
}

// showDonateQR 在终端内渲染二维码；终端过窄提示、超长/错误回退显示 value 原文。
func (m *aboutModel) showDonateQR(value string) (tea.Model, tea.Cmd) {
	m.donateNotice = ""
	m.donateNoticeErr = false
	if m.width < aboutDonateQRMinWidth {
		m.donateNotice = fmt.Sprintf(aboutDonateTooNarrow, aboutDonateQRMinWidth)
		return m, nil
	}
	rendered, err := donate.RenderQR(value)
	if err != nil {
		// 超长/编码失败：不渲染，回退显示 value 原文供复制（AB-04）。
		m.donateNotice = aboutDonateFallback + value
		return m, nil
	}
	lines := strings.Split(rendered, "\n")
	maxWidth := 0
	for _, line := range lines {
		if width := ui.Width(line); width > maxWidth {
			maxWidth = width
		}
	}
	if maxWidth > m.width {
		m.donateNotice = fmt.Sprintf(aboutDonateTooNarrow, maxWidth)
		return m, nil
	}
	m.donateQRCode = lines
	m.donateQR = true
	return m, nil
}

// openHomepage 用 termux-open 打开主页；缺失时全屏提示（A-11）。
func (m *aboutModel) openHomepage() (tea.Model, tea.Cmd) {
	binary, err := m.lookPath("termux-open")
	if err != nil {
		m.alert = strings.Join([]string{
			aboutMissingOpen,
			aboutInstallAPI,
			aboutCurrentHomepage + about.Homepage,
		}, "\n")
		return m, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), aboutCommandTimeout)
	cmd := exec.CommandContext(ctx, binary, about.Homepage)
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		cancel()
		return aboutDoneMsg{err: err, kind: aboutKindOpen}
	})
}

// copyEmail 通过 stdin 把邮箱交给 termux-clipboard-set（AB-03）。
func (m *aboutModel) copyEmail() (tea.Model, tea.Cmd) {
	binary, err := m.lookPath("termux-clipboard-set")
	if err != nil {
		m.alert = strings.Join([]string{
			aboutMissingCopy,
			aboutInstallAPI,
			aboutCurrentEmail + about.Email,
		}, "\n")
		return m, nil
	}
	email := about.Email
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), aboutCommandTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary)
		cmd.Stdin = strings.NewReader(email)
		if err := cmd.Run(); err != nil {
			return aboutDoneMsg{err: err, kind: aboutKindCopy}
		}
		return aboutDoneMsg{kind: aboutKindCopy}
	}
}

// View 渲染关于页或第三方组件子菜单。
//
// 先在纯文本层面完成宽度截断/折行，再给当前行套样式，最后按行裁剪；
// 不在着色之后做含 ANSI 的宽度截断（否则会切掉可见字符与 reset 序列）。
func (m *aboutModel) View() string {
	if m.height <= 0 {
		return ""
	}
	var lines []string
	switch {
	case m.donateSub && m.donateQR:
		lines = m.donateQRLines(m.width, m.height)
	case m.donateSub:
		lines = m.donateLines(m.width, m.height)
	case m.sub:
		lines = m.componentLines(m.width, m.height)
	default:
		lines = m.mainLines(m.width, m.height)
	}
	lines = fitHeight(lines, m.height)
	if m.alert != "" {
		lines = ui.OverlayLines(lines, alertBox(m.alert, m.width, 64), m.width, m.height)
	}
	return strings.Join(lines, "\n")
}

// mainLines 渲染 8 个固定字段（可滚动）与附加包跳过原因（参与滚动）。
func (m *aboutModel) mainLines(width, height int) []string {
	fields := m.fields()
	type aboutRow struct {
		text     string
		selected bool
	}
	rows := make([]aboutRow, 0, len(fields)+len(m.scanErrors)+2)
	for i, field := range fields {
		marker := "  "
		if i == m.cursor {
			marker = "› "
		}
		value := ui.Sanitize(field.value())
		if field.action != "" {
			value += "  " + field.action
		}
		text := marker + ui.PadRight(ui.Sanitize(field.label), aboutLabelWidth) + "  " + value
		rows = append(rows, aboutRow{
			text:     ui.TruncateEllipsis(text, width),
			selected: i == m.cursor,
		})
	}
	if len(m.scanErrors) > 0 {
		rows = append(rows, aboutRow{text: ""})
		rows = append(rows, aboutRow{text: ui.TruncateEllipsis(
			aboutSkipPrefix+strconv.Itoa(len(m.scanErrors))+aboutSkipSuffix, width)})
		for _, reason := range m.scanErrors {
			rows = append(rows, aboutRow{
				text: ui.TruncateEllipsis("  "+ui.Sanitize(reason), width),
			})
		}
	}
	start, end := ui.VisibleWindow(len(rows), height, m.cursor)
	// 光标在最后一个字段时，把窗口下移到能显示扫描原因的位置。
	if m.cursor == len(fields)-1 && len(rows) > height {
		start = len(rows) - height
		end = start + height
	}
	if start < 0 {
		start = 0
	}
	if end > len(rows) {
		end = len(rows)
	}
	lines := make([]string, 0, height)
	for i := start; i < end; i++ {
		text := rows[i].text
		if rows[i].selected {
			text = styleSelected.Render(text)
		}
		lines = append(lines, text)
	}
	return lines
}

// donateLines 渲染捐赠子菜单：intro 灰字（换行）、渠道行 `名称  note`、
// 底部通知/回退原文（终端太窄、二维码超长等，AB-04）。
func (m *aboutModel) donateLines(width, height int) []string {
	lines := make([]string, 0, height)
	if m.donateIntro != "" {
		for _, line := range ui.Wrap(m.donateIntro, width) {
			lines = append(lines, ui.FaintText(line))
		}
		lines = append(lines, "")
	}
	introLines := len(lines)
	avail := height - introLines
	if avail < 0 {
		avail = 0
	}
	total := len(m.donateChannels)
	start := scrollStart(total, avail, m.donateCursor)
	for i := start; i < total && len(lines) < height; i++ {
		channel := m.donateChannels[i]
		text := ui.Sanitize(channel.Name)
		if note := strings.TrimSpace(channel.Note); note != "" {
			text += "  " + ui.Sanitize(note)
		}
		text = ui.TruncateEllipsis(text, width)
		if i == m.donateCursor {
			text = styleSelected.Render(text)
		}
		lines = append(lines, text)
	}
	lines = fitHeight(lines, height)
	if m.donateNotice != "" {
		lines = renderStyledNotice(lines, width, height, m.donateNotice, m.donateNoticeErr)
	}
	return lines
}

// donateQRLines 渲染终端内二维码（垂直半块）与扫码提示；宽度不足时不截断。
func (m *aboutModel) donateQRLines(width, height int) []string {
	if width < aboutDonateQRMinWidth {
		return fitHeight([]string{ui.TruncateEllipsis(
			fmt.Sprintf(aboutDonateTooNarrow, aboutDonateQRMinWidth), width)}, height)
	}
	lines := make([]string, 0, height)
	for _, line := range m.donateQRCode {
		lines = append(lines, ui.CenterLine(line, width))
	}
	lines = append(lines, ui.FaintText(ui.TruncateEllipsis(aboutDonateScanHint, width)))
	return fitHeight(lines, height)
}

// componentLines 渲染第三方组件列表：窄屏每项两行（名称/版本 + 许可证/备注折行），
// 宽屏恢复单行表格；列表以光标为中心滚动。
func (m *aboutModel) componentLines(width, height int) []string {
	lines := []string{ui.TruncateEllipsis(aboutComponentsHeader, width)}
	avail := height - 1
	if avail <= 0 {
		return lines
	}
	blocks := m.componentBlocks(width)
	starts := make([]int, len(blocks))
	total := 0
	for i, block := range blocks {
		starts[i] = total
		total += len(block)
	}
	cursorLine := 0
	if m.compCursor >= 0 && m.compCursor < len(starts) {
		cursorLine = starts[m.compCursor]
	}
	start := scrollStart(total, avail, cursorLine)
	lineIndex := 0
	for i, block := range blocks {
		for _, text := range block {
			if lineIndex >= start && len(lines) < height {
				if i == m.compCursor {
					text = styleSelected.Render(text)
				}
				lines = append(lines, text)
			}
			lineIndex++
		}
	}
	return lines
}

// componentBlocks 把第三方组件排成「一项多行」的块。
func (m *aboutModel) componentBlocks(width int) [][]string {
	blocks := make([][]string, 0, len(about.Components))
	if width >= aboutComponentWideMinWidth {
		for _, component := range about.Components {
			line := ui.PadRight(ui.Sanitize(component.Name), aboutComponentNameWidth) + " " +
				ui.PadRight(ui.Sanitize(component.Version), aboutComponentVersionWidth) + " " +
				ui.PadRight(ui.Sanitize(component.License), aboutComponentLicenseWidth) + " " +
				ui.Sanitize(component.Note)
			blocks = append(blocks, []string{ui.TruncateEllipsis(line, width)})
		}
		return blocks
	}
	for _, component := range about.Components {
		name := ui.Sanitize(component.Name)
		version := ui.Sanitize(component.Version)
		license := ui.Sanitize(component.License)
		note := ui.Sanitize(component.Note)
		block := []string{ui.TruncateEllipsis(name+"  "+version, width)}
		detail := strings.TrimSpace(license + "  " + note)
		if detail != "" {
			for _, line := range ui.Wrap(detail, maxInt(width-2, 1)) {
				block = append(block, "  "+line)
			}
		}
		blocks = append(blocks, block)
	}
	return blocks
}

// scrollStart 返回以 cursor 行居中、且不越界的滚动起点。
func scrollStart(total, height, cursor int) int {
	if total <= height || height <= 0 {
		return 0
	}
	start := cursor - height/2
	if start < 0 {
		start = 0
	}
	if start > total-height {
		start = total - height
	}
	return start
}

// Context 返回顶栏右侧上下文。
func (m *aboutModel) Context() string {
	if m.donateSub {
		return aboutDonateContext
	}
	if m.sub {
		return menuAbout + aboutComponentsContextSuffix
	}
	return menuAbout
}

// Hints 返回底栏提示；alert 优先，其次复制反馈（K-AB）。
func (m *aboutModel) Hints() []ui.Hint {
	if m.alert != "" {
		return alertHints
	}
	if m.feedback != "" {
		if m.feedback == aboutDonateCopied {
			// AB-04 文案本身带 `* ` 前缀，不再叠加 ✓。
			return []ui.Hint{{Keys: "", Desc: ui.Sanitize(m.feedback)}}
		}
		return []ui.Hint{{Keys: aboutFeedbackKey, Desc: ui.Sanitize(m.feedback)}}
	}
	if m.donateSub {
		if m.donateQR {
			return aboutDonateQRHints
		}
		return aboutDonateHints
	}
	if m.sub {
		return aboutComponentHints
	}
	return aboutHints
}

// maxInt 返回较大值。
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
