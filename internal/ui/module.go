// module.go 定义主菜单可进入的模块屏幕契约，以及模块与根模型之间的消息。
package ui

import tea "github.com/charmbracelet/bubbletea"

// Module 是主菜单可进入的模块屏幕。
//
// 根模型会把内容区高度（终端高度 - 2）通过 tea.WindowSizeMsg 转发给模块，
// 并调用 View() 取内容区。模块自己负责把 View() 控制在当前宽高内；
// 根模型仍会再做一次兜底裁剪。
type Module interface {
	tea.Model

	// Context 返回顶栏右侧上下文（SPEC U-01）。
	Context() string

	// Hints 返回底栏提示，按优先级排列（SPEC U-02）。
	Hints() []Hint
}

// BackToMenuMsg 由模块发出，要求根模型返回主菜单。
type BackToMenuMsg struct{}

// BackToMenu 返回一个发送 BackToMenuMsg 的 tea.Cmd。
func BackToMenu() tea.Cmd {
	return func() tea.Msg { return BackToMenuMsg{} }
}

// OpenAboutMsg 由模块发出，要求根模型切换到「关于」页（文件管理按钮栏「关于」）。
type OpenAboutMsg struct{}

// OpenAbout 返回一个发送 OpenAboutMsg 的 tea.Cmd。
func OpenAbout() tea.Cmd {
	return func() tea.Msg { return OpenAboutMsg{} }
}

// QuitRequestMsg 由模块发出，要求根模型弹出退出确认。
type QuitRequestMsg struct{}

// QuitRequest 返回一个发送 QuitRequestMsg 的 tea.Cmd。
func QuitRequest() tea.Cmd {
	return func() tea.Msg { return QuitRequestMsg{} }
}
