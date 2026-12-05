// about.go 实现关于页与第三方组件子菜单（SPEC AB-01..AB-03）。
package app

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/about"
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

// newAboutModel 创建关于页。
func newAboutModel(version string, scanErrors []string) *aboutModel {
	return &aboutModel{
		width:      defaultWidth,
		height:     defaultHeight,
		version:    version,
		scanErrors: scanErrors,
		lookPath:   executil.LookPath,
	}
}

// Init 不启动后台命令。
func (m *aboutModel) Init() tea.Cmd {
	return nil
}

// fields 返回 AB-01 固定顺序的字段。
func (m *aboutModel) fields() []aboutField {
	return []aboutField{
		{label: aboutFieldProject, value: func() string { return about.AppName }},
		{label: aboutFieldVersion, value: func() string { return "v" + m.version }},
		{label: aboutFieldAuthor, value: func() string { return about.Author }},
		{label: aboutFieldHomepage, value: func() string { return about.Homepage }, action: aboutActionOpen},
		{label: aboutFieldEmail, value: func() string { return about.Email }, action: aboutActionCopy},
		{label: aboutFieldLicense, value: func() string { return about.License }},
		{label: aboutFieldComponents, value: func() string { return ">" }, action: aboutActionEnter},
		{label: aboutFieldThanks, value: func() string { return aboutThanksEmpty }},
	}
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
			if msg.kind == aboutKindOpen {
				m.alert = fmt.Sprintf("%s%v", aboutOpenFailed, msg.err)
			} else {
				m.alert = fmt.Sprintf("%s%v", aboutCopyFailed, msg.err)
			}
			return m, nil
		}
		if msg.kind == aboutKindCopy {
			// 反馈在命令成功之后才开始计时，避免命令耗时超过 TTL 时反馈永不清除。
			m.feedback = aboutCopied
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
		m.sub = true
		m.compCursor = 0
		return m, nil
	}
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
	if m.sub {
		lines = m.componentLines(m.width, m.height)
	} else {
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
		return []ui.Hint{{Keys: aboutFeedbackKey, Desc: ui.Sanitize(m.feedback)}}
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
