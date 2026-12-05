// input.go 提供单行文本输入组件：支持中英文、粘贴、光标移动与横向滚动。
package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// cursorMark 是输入框里的光标显示字符（占 1 列）。
const cursorMark = "▏"

// InputAction 表示一次按键对输入框的语义结果。
type InputAction int

const (
	// InputNone 表示按键已被输入框消费，但没有提交或取消。
	InputNone InputAction = iota
	// InputSubmitted 表示按下了 Enter。
	InputSubmitted
	// InputCanceled 表示按下了 Esc。
	InputCanceled
)

// Input 是单行文本输入框。
type Input struct {
	value  []rune
	cursor int
}

// NewInput 创建空输入框。
func NewInput() Input {
	return Input{}
}

// Value 返回当前文本。
func (i Input) Value() string {
	return string(i.value)
}

// Cursor 返回光标位置（以 rune 计）。
func (i Input) Cursor() int {
	return i.cursor
}

// Empty 返回输入框是否为空。
func (i Input) Empty() bool {
	return len(i.value) == 0
}

// SetValue 替换文本并把光标放到末尾；文本经 Sanitize 净化（单行输入不允许换行/控制字符）。
func (i *Input) SetValue(s string) {
	i.value = []rune(Sanitize(s))
	i.cursor = len(i.value)
}

// SetText 替换文本并把光标放到开头（用于回填默认值）；文本经 Sanitize 净化。
func (i *Input) SetText(s string) {
	i.value = []rune(Sanitize(s))
	i.cursor = 0
}

// Clear 清空文本。
func (i *Input) Clear() {
	i.value = nil
	i.cursor = 0
}

// Update 处理按键与粘贴；返回提交/取消语义，其余按键返回 InputNone。
func (i *Input) Update(msg tea.KeyMsg) InputAction {
	switch msg.Type {
	case tea.KeyRunes:
		i.insert(msg.Runes)
	case tea.KeySpace:
		i.insert([]rune(" "))
	case tea.KeyBackspace, tea.KeyCtrlH:
		i.backspace()
	case tea.KeyDelete:
		i.delete()
	case tea.KeyLeft, tea.KeyCtrlB:
		if i.cursor > 0 {
			i.cursor--
		}
	case tea.KeyRight, tea.KeyCtrlF:
		if i.cursor < len(i.value) {
			i.cursor++
		}
	case tea.KeyHome, tea.KeyCtrlA:
		i.cursor = 0
	case tea.KeyEnd, tea.KeyCtrlE:
		i.cursor = len(i.value)
	case tea.KeyCtrlU:
		i.value = i.value[:0]
		i.cursor = 0
	case tea.KeyEnter:
		return InputSubmitted
	case tea.KeyEsc:
		return InputCanceled
	}
	return InputNone
}

// insert 在光标处插入若干字符。
//
// 粘贴可能一次性带来多字符（bracketed paste），其中可能含换行/制表符等控制字符：
// 统一经 Sanitize 净化，避免单行输入框渲染出多行（SPEC U-03）。
func (i *Input) insert(runes []rune) {
	if len(runes) == 0 {
		return
	}
	cleaned := []rune(Sanitize(string(runes)))
	if len(cleaned) == 0 {
		return
	}
	tail := append([]rune(nil), i.value[i.cursor:]...)
	i.value = append(i.value[:i.cursor], cleaned...)
	i.value = append(i.value, tail...)
	i.cursor += len(cleaned)
}

// backspace 删除光标前一个字符。
func (i *Input) backspace() {
	if i.cursor == 0 {
		return
	}
	i.value = append(i.value[:i.cursor-1], i.value[i.cursor:]...)
	i.cursor--
}

// delete 删除光标后一个字符。
func (i *Input) delete() {
	if i.cursor >= len(i.value) {
		return
	}
	i.value = append(i.value[:i.cursor], i.value[i.cursor+1:]...)
}

// cursorView 渲染「光标窗口」：从光标向前滚动、保证光标可见，返回不超过
// width 列的单行纯文本（不含任何着色）。
//
// 复杂度 O(n)：从光标向前按显示单元累计宽度定位窗口，不重复测量前缀。
func (i Input) cursorView(width int) string {
	if width <= 0 {
		return ""
	}
	prefix := i.value[:i.cursor]
	suffix := i.value[i.cursor:]
	// 光标自身占 1 列；从光标向前尽可能保留更多的显示单元。
	used := RuneWidth([]rune(cursorMark)[0])
	start := len(prefix)
	for _, cluster := range reverseClusters(splitClusters(prefix)) {
		if used+cluster.width > width {
			break
		}
		used += cluster.width
		start = cluster.start
	}
	line := string(prefix[start:]) + cursorMark + string(suffix)
	return Truncate(line, width)
}

// View 渲染 width 列宽的输入框内容（含光标），超宽时滚动到光标附近。
func (i Input) View(width int) string {
	return i.cursorView(width)
}

// reverseClusters 返回倒序的显示单元（用于从光标向前累计宽度）。
func reverseClusters(clusters []textCluster) []textCluster {
	reversed := make([]textCluster, len(clusters))
	for i := range clusters {
		reversed[i] = clusters[len(clusters)-1-i]
	}
	return reversed
}

// ViewWithPlaceholder 在输入为空时用 Faint 渲染占位文案，并保留光标
// （SPEC U-04a / BUG-014）；有输入时与 View 完全一致。
//
// 光标固定占 1 列，占位文案可用宽度为 width-1；先对纯文本做截断，再套 Faint，
// 让 ANSI 转义不参与宽度计算，保证 40 列等调用方处不越界、不折行。
// 占位文案带 Faint 后整行含 ANSI，调用方不应再用 ui.Width 量原始字符串或
// 对其做截断（与 ui.ButtonBar 的着色约定一致）。
func (i Input) ViewWithPlaceholder(width int, placeholder string) string {
	if !i.Empty() || placeholder == "" {
		return i.View(width)
	}
	if width <= 0 {
		return ""
	}
	// 光标在输入位置（开头）占 1 列，剩余列给占位文案。
	cursor := i.cursorView(1)
	available := width - 1
	if available <= 0 {
		return cursor
	}
	text := TruncateEllipsis(placeholder, available)
	if text == "" {
		return cursor
	}
	return cursor + FaintText(text)
}

// InputLine 是模块常用的「标签 + 输入框」单行渲染，返回渲染文本与输入框宽度。
func InputLine(label string, input Input, width int) string {
	prefix := label + " "
	prefixWidth := Width(prefix)
	if prefixWidth >= width {
		return TruncateEllipsis(prefix, width)
	}
	return prefix + input.View(width-prefixWidth)
}

// IsBlank 判断字符串是否只有空白。
func IsBlank(s string) bool {
	return strings.TrimSpace(s) == ""
}
