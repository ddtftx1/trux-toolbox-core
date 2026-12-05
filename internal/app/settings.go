// settings.go 实现设置屏（SPEC K-SET）：v0.1 只有 IME 提示开关。
package app

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// settingsModel 是设置屏。
type settingsModel struct {
	width  int
	height int

	configDir string
	enabled   bool
	notice    string
	// noticeErr 为 true 时用错误样式展示 notice（成功保存不用红色）。
	noticeErr bool
}

// newSettingsModel 创建设置屏。
func newSettingsModel(configDir string, enabled bool) *settingsModel {
	return &settingsModel{
		width:     defaultWidth,
		height:    defaultHeight,
		configDir: configDir,
		enabled:   enabled,
	}
}

// Init 不启动后台命令。
func (m *settingsModel) Init() tea.Cmd {
	return nil
}

// Update 处理窗口尺寸与按键（K-SET）。
func (m *settingsModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "left", "right", "enter":
			m.toggle()
		case "esc":
			return m, ui.BackToMenu()
		}
	}
	return m, nil
}

// toggle 切换 IME 提示开关并写回配置。
func (m *settingsModel) toggle() {
	next := !m.enabled
	if m.configDir == "" {
		m.notice = noticeNoConfigDir
		m.noticeErr = true
		return
	}
	if err := saveUISetting(m.configDir, next); err != nil {
		m.notice = noticeConfigSaveFailedPrefix + err.Error()
		m.noticeErr = true
		return
	}
	m.enabled = next
	m.notice = settingsSaved
	m.noticeErr = false
}

// View 渲染设置屏：一个选项 + EOF 行。
func (m *settingsModel) View() string {
	if m.height <= 0 {
		return ""
	}
	width := m.width
	lines := make([]string, 0, m.height)
	value := settingsOff
	if m.enabled {
		value = settingsOn
	}
	row := "› " + ui.PadRight(settingsToggleLabel, 28) + "  " + value + "    ← →"
	lines = append(lines, ui.TruncateEllipsis(row, width))
	lines = append(lines, styleFaint.Render(ui.TruncateEllipsis("  "+eofRow, width)))
	if m.notice != "" {
		text := ui.TruncateEllipsis(ui.Sanitize(m.notice), width)
		if m.noticeErr {
			text = styleError.Render(text)
		}
		lines = append(lines, text)
	}
	return strings.Join(fitHeight(lines, m.height), "\n")
}

// Context 返回顶栏右侧上下文。
func (m *settingsModel) Context() string {
	return menuSettings
}

// Hints 返回底栏提示（设置屏只有一项，不提供 ↑↓ 选择）。
func (m *settingsModel) Hints() []ui.Hint {
	return settingsHints
}
