// extension.go 实现 CHG-005 文件管理器「扩展…」入口与 K-EXT 扩展包选择屏：
// 只列出已启用且 accepts 匹配当前条目的附加包（PK-09），按 order 升序；
// 选中后以 context.source="fm" 交给调用方（Options.RunExtension）。
package files

import (
	"sort"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// extensionState 是扩展包选择屏状态（K-EXT）。
//
// K-EXT-02：本屏不缓存列表，每次进入都重新计算匹配的包。
type extensionState struct {
	entry    DirEntry
	packages []packs.Package
	cursor   int
	notice   string
}

// matchingExtensions 返回当前条目匹配的扩展包，按 order 升序、同名按 name 稳定排序。
func (m *Model) matchingExtensions(entry DirEntry) []packs.Package {
	if len(m.opts.Extensions) == 0 {
		return nil
	}
	matched := make([]packs.Package, 0, len(m.opts.Extensions))
	for _, pkg := range m.opts.Extensions {
		if pkg.MatchesEntry(entry.Name, entry.IsDir) {
			matched = append(matched, pkg)
		}
	}
	sort.SliceStable(matched, func(left, right int) bool {
		if matched[left].Order != matched[right].Order {
			return matched[left].Order < matched[right].Order
		}
		if matched[left].Name != matched[right].Name {
			return matched[left].Name < matched[right].Name
		}
		return matched[left].Display < matched[right].Display
	})
	return matched
}

// canShowExtension 报告文件项操作菜单是否显示条件项「扩展…」（FM-07/PK-09）。
//
// 条件：调用方提供了 RunExtension，且存在 accepts 匹配的已启用包。
func (m *Model) canShowExtension(entry DirEntry) bool {
	if m.opts.RunExtension == nil {
		return false
	}
	return len(m.matchingExtensions(entry)) > 0
}

// openExtensionsScreen 打开扩展包选择屏；无匹配时保持原屏幕（K-EXT-03）。
func (m *Model) openExtensionsScreen(entry DirEntry) tea.Cmd {
	matched := m.matchingExtensions(entry)
	if len(matched) == 0 {
		return nil
	}
	m.extension = &extensionState{entry: entry, packages: matched}
	m.screen = screenExtensions
	m.menu = nil
	m.clearNotice()
	return nil
}

// handleExtensionsKey 处理扩展包选择屏按键（K-EXT）。
func (m *Model) handleExtensionsKey(msg tea.KeyMsg) tea.Cmd {
	ext := m.extension
	if ext == nil {
		m.screen = screenList
		return nil
	}
	switch msg.String() {
	case "up":
		if ext.cursor > 0 {
			ext.cursor--
		}
		return nil
	case "down":
		if ext.cursor < len(ext.packages)-1 {
			ext.cursor++
		}
		return nil
	case "enter":
		return m.enterExtension()
	case "esc":
		// K-EXT：Esc 返回操作菜单，而不是返回列表。
		m.extension = nil
		m.screen = screenList
		m.openActionMenu()
		return nil
	}
	// K-EXT：←→ 不做事；其余按键忽略。
	return nil
}

// enterExtension 执行当前选中的扩展包。
func (m *Model) enterExtension() tea.Cmd {
	ext := m.extension
	if ext == nil || len(ext.packages) == 0 {
		return nil
	}
	if ext.cursor < 0 || ext.cursor >= len(ext.packages) {
		return nil
	}
	pkg := ext.packages[ext.cursor]
	if pkg.Unavailable {
		// U-04/PK-09：不可用包列出来但不可调用，Enter 只提示原因。
		ext.notice = extensionUnavailableNotice(pkg.Missing)
		return nil
	}
	return m.runExtension(pkg)
}

// runExtension 调用 Options.RunExtension：先回到列表，再交回选中的路径上下文（K-EXT）。
func (m *Model) runExtension(pkg packs.Package) tea.Cmd {
	ext := m.extension
	if ext == nil {
		return nil
	}
	dir := m.dir
	multi := m.multi
	selected := make([]string, 0, len(m.selected)+1)
	if multi {
		for path := range m.selected {
			selected = append(selected, path)
		}
		sort.Strings(selected)
	} else {
		selected = append(selected, ext.entry.Path)
	}
	// K-EXT：调用后返回文件管理器（列表），不是扩展包选择屏。
	m.extension = nil
	m.screen = screenList
	m.menu = nil
	m.clearNotice()
	if m.opts.RunExtension == nil {
		return nil
	}
	return m.opts.RunExtension(pkg, dir, selected, multi)
}

// extensionRows 渲染扩展包选择屏，返回恰好 height 行（U-03/U-07）。
func (m *Model) extensionRows(width, height int) []viewRow {
	if height <= 0 {
		return nil
	}
	ext := m.extension
	if ext == nil {
		return blankRows(height)
	}
	noticeRows := 0
	if ext.notice != "" {
		noticeRows = 1
	}
	itemRows := height - noticeRows
	if height >= 2 && itemRows < 1 {
		itemRows = 1
		noticeRows = 0
	}
	rows := make([]viewRow, 0, height)
	eofVisible := itemRows >= 1
	visibleItems := itemRows
	if eofVisible {
		visibleItems--
	}
	if visibleItems > 0 && len(ext.packages) > 0 {
		start, end := ui.VisibleWindow(len(ext.packages), visibleItems, ext.cursor)
		for index := start; index < end; index++ {
			rows = append(rows, m.extensionRow(index, width))
		}
	}
	if eofVisible {
		for len(rows) < itemRows-1 {
			rows = append(rows, viewRow{text: padDisplay("", width)})
		}
		rows = append(rows, viewRow{text: padDisplay(eofText, width), kind: rowFaint})
	}
	if noticeRows > 0 {
		rows = append(rows, viewRow{text: padDisplay(ui.Sanitize(ext.notice), width), kind: rowError})
	}
	return fitRows(rows, width, height)
}

// extensionRow 渲染一行扩展包（不可用包按 U-04 标 * 与原因）。
func (m *Model) extensionRow(index, width int) viewRow {
	ext := m.extension
	if ext == nil || index < 0 || index >= len(ext.packages) {
		return viewRow{text: padDisplay("", width)}
	}
	pkg := ext.packages[index]
	display := ui.Sanitize(pkg.Display)
	if display == "" {
		display = ui.Sanitize(pkg.Name)
	}
	cursorMark := emptyMarker
	if index == ext.cursor {
		cursorMark = cursorMarker
	}
	if pkg.Unavailable {
		textWidth := width - unavailableMarkWidth
		if textWidth < 1 {
			textWidth = 1
		}
		line := cursorMark + display + "  " + extensionMissingReason(pkg.Missing)
		kind := rowUnavailable
		if index == ext.cursor {
			kind = rowUnavailableCursor
		}
		return viewRow{text: ui.TruncateEllipsis(line, textWidth), kind: kind}
	}
	text := cursorMark + display
	kind := rowNormal
	if index == ext.cursor {
		kind = rowCursor
	}
	return viewRow{text: padDisplay(text, width), kind: kind}
}
