// actionmenu.go 实现文件管理器的双击空格操作菜单（FM-07/FM-09, K-FM-02）：
// 2 列网格、越界不绕回、窄屏（<40 列）退化为单列行优先列表。
package files

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

// actionKind 是操作菜单里的动作类型（FM-09 操作集）。
type actionKind int

const (
	// actionOpen 打开当前项（Enter 等价行为）。
	actionOpen actionKind = iota
	// actionDetail 打开详情页。
	actionDetail
	// actionCopy 标记复制。
	actionCopy
	// actionCut 标记剪切。
	actionCut
	// actionPaste 粘贴。
	actionPaste
	// actionDelete 删除（二次确认）。
	actionDelete
	// actionRename 重命名。
	actionRename
	// actionMulti 进入多选模式。
	actionMulti
	// actionNew 新建文件/目录。
	actionNew
	// actionLocation 打开位置屏。
	actionLocation
	// actionSort 打开排序屏。
	actionSort
	// actionExtension 打开扩展包选择屏（CHG-005，条件项）。
	actionExtension
)

// actionItem 是操作菜单中的一项。
type actionItem struct {
	label string
	kind  actionKind
	// disabled 表示当前文件系统不支持该操作（FM-18：灰显不隐藏）。
	disabled bool
	// reason 是不可用原因（U-04 裸原因）。
	reason string
}

// actionCell 是网格展开后的一个单元（记录逻辑行列与行优先序号）。
type actionCell struct {
	item actionItem
	row  int
	col  int
	flat int
}

// actionGrid 是操作菜单的网格状态。
//
// rows 按 2 列布局定义（末行可只有左列）；窄屏时按行优先展开为单列。
// 越界移动不绕回（K-FM-02）。
type actionGrid struct {
	title string
	rows  [][]actionItem
	row   int
	col   int
}

// actionMenuNarrowWidth 是退化为单列布局的终端宽度阈值（K-FM-02）。
const actionMenuNarrowWidth = 40

// newFileActionMenu 构造文件项上的操作菜单（10 项，2 列 × 5 行）。
//
// showExtension 为 true 时追加第 6 行左格「扩展…」（右格留空、不可选中，PK-09）。
// FM-18：SAF 下「打开（预览）」与「重命名」灰显（item 前加 * 并显示原因）。
func newFileActionMenu(entry DirEntry, caps vfs.Capability, showExtension bool) *actionGrid {
	openItem := actionItem{label: btnOpen, kind: actionOpen}
	// 目录进入与归档解压不属于「预览」，SAF 下仍可用（FM-18）。
	openSupported := entry.IsDir || entry.Kind == KindArchive
	if !caps.Preview && !openSupported {
		openItem = actionItem{label: "* " + safReasonPreview, kind: actionOpen, disabled: true, reason: safReasonPreview}
	}
	renameItem := actionItem{label: btnRename, kind: actionRename}
	if !caps.Rename {
		renameItem = actionItem{label: "* " + safReasonRename, kind: actionRename, disabled: true, reason: safReasonRename}
	}
	rows := [][]actionItem{
		{openItem, {label: btnDetail, kind: actionDetail}},
		{{label: btnCopy, kind: actionCopy}, {label: btnCut, kind: actionCut}},
		{{label: btnPaste, kind: actionPaste}, {label: btnDelete, kind: actionDelete}},
		{renameItem, {label: btnMulti, kind: actionMulti}},
		{{label: btnLocation, kind: actionLocation}, {label: btnSort, kind: actionSort}},
	}
	if showExtension {
		rows = append(rows, []actionItem{{label: btnExtension, kind: actionExtension}})
	}
	return &actionGrid{title: ui.Sanitize(entry.Name), rows: rows}
}

// newParentActionMenu 构造 ../ 上的操作菜单（5 项，2 列 × 3 行）。
func newParentActionMenu() *actionGrid {
	return &actionGrid{
		title: menuTitleParent,
		rows: [][]actionItem{
			{{label: btnPaste, kind: actionPaste}, {label: btnNew, kind: actionNew}},
			{{label: btnMulti, kind: actionMulti}, {label: btnLocation, kind: actionLocation}},
			{{label: btnSort, kind: actionSort}},
		},
	}
}

// cells 返回行优先展开的全部单元。
func (g *actionGrid) cells() []actionCell {
	cells := make([]actionCell, 0, 10)
	flat := 0
	for rowIndex, row := range g.rows {
		for colIndex, item := range row {
			cells = append(cells, actionCell{item: item, row: rowIndex, col: colIndex, flat: flat})
			flat++
		}
	}
	return cells
}

// flatIndex 返回当前光标在行优先序列中的下标。
func (g *actionGrid) flatIndex() int {
	for _, cell := range g.cells() {
		if cell.row == g.row && cell.col == g.col {
			return cell.flat
		}
	}
	return 0
}

// setFlatIndex 按行优先下标设置当前光标；越界忽略。
func (g *actionGrid) setFlatIndex(index int) {
	for _, cell := range g.cells() {
		if cell.flat == index {
			g.row, g.col = cell.row, cell.col
			return
		}
	}
}

// selected 返回当前光标项。
func (g *actionGrid) selected() (actionItem, bool) {
	if g.row < 0 || g.row >= len(g.rows) {
		return actionItem{}, false
	}
	if g.col < 0 || g.col >= len(g.rows[g.row]) {
		return actionItem{}, false
	}
	return g.rows[g.row][g.col], true
}

// move 移动光标；越界或目标格不存在时不移动（不绕回）。
//
// narrow 为 true 时按行优先单列移动，左右方向不做事（K-FM-02）。
func (g *actionGrid) move(deltaRow, deltaCol int, narrow bool) {
	if narrow {
		if deltaCol != 0 {
			return
		}
		index := g.flatIndex() + deltaRow
		if index < 0 || index >= len(g.cells()) {
			return
		}
		g.setFlatIndex(index)
		return
	}
	if deltaRow != 0 {
		next := g.row + deltaRow
		if next < 0 || next >= len(g.rows) {
			return
		}
		// 目标行缺右列时（如 ../ 菜单最后一行只有「排序」），不移动。
		if g.col >= len(g.rows[next]) {
			return
		}
		g.row = next
		return
	}
	if deltaCol != 0 {
		next := g.col + deltaCol
		if next < 0 || next >= len(g.rows[g.row]) {
			return
		}
		g.col = next
	}
}

// currentRowKey 返回双击判定用的行标识：../ 用空串，文件用绝对路径。
func (m *Model) currentRowKey() string {
	if m.cursor == 0 {
		return ""
	}
	entry, ok := m.currentEntry()
	if !ok {
		return ""
	}
	return entry.Path
}

// openActionMenu 为当前光标行打开操作菜单（FM-07）。
func (m *Model) openActionMenu() {
	if m.cursor == 0 {
		m.menu = newParentActionMenu()
		return
	}
	entry, ok := m.currentEntry()
	if !ok {
		return
	}
	m.menu = newFileActionMenu(entry, m.capabilities(), m.canShowExtension(entry))
}

// handleMenuKey 处理操作菜单按键：只认 ↑↓←→ Enter Esc/q（K-FM-02）。
func (m *Model) handleMenuKey(msg tea.KeyMsg) tea.Cmd {
	grid := m.menu
	if grid == nil {
		return nil
	}
	narrow := m.width < actionMenuNarrowWidth
	switch msg.String() {
	case "up":
		grid.move(-1, 0, narrow)
	case "down":
		grid.move(1, 0, narrow)
	case "left":
		grid.move(0, -1, narrow)
	case "right":
		grid.move(0, 1, narrow)
	case "enter":
		item, ok := grid.selected()
		if !ok {
			m.menu = nil
			return nil
		}
		m.menu = nil
		if item.disabled {
			// FM-18/U-04：不可用项可聚焦，但 Enter 只说明原因。
			m.setNotice(item.reason)
			return nil
		}
		return m.executeMenuAction(item)
	case "esc", "q":
		m.menu = nil
	}
	return nil
}

// executeMenuAction 执行菜单动作；复用列表/详情的既有实现（FM-09）。
func (m *Model) executeMenuAction(item actionItem) tea.Cmd {
	switch item.kind {
	case actionOpen:
		return m.openCurrent()
	case actionDetail:
		return m.openDetail()
	case actionCopy:
		m.markClipboard(false)
	case actionCut:
		m.markClipboard(true)
	case actionPaste:
		return m.startPaste()
	case actionDelete:
		return m.startDeleteFlow()
	case actionRename:
		entry, ok := m.currentEntry()
		if !ok {
			m.setNotice(noticeSelectFirst)
			return nil
		}
		m.openRenameModal(entry)
	case actionMulti:
		m.toggleMulti()
	case actionNew:
		m.openNewChoice()
	case actionLocation:
		m.openLocation()
	case actionSort:
		m.openSort()
	case actionExtension:
		entry, ok := m.currentEntry()
		if !ok {
			m.setNotice(noticeSelectFirst)
			return nil
		}
		return m.openExtensionsScreen(entry)
	}
	return nil
}

// menuLabelWidth 返回菜单某列的显示宽度（2 列布局用）。
func (g *actionGrid) menuLabelWidths() []int {
	widths := make([]int, 0, 2)
	for _, row := range g.rows {
		for index, item := range row {
			for len(widths) <= index {
				widths = append(widths, 0)
			}
			if width := ui.Width(item.label); width > widths[index] {
				widths[index] = width
			}
		}
	}
	return widths
}

// actionMenuRows 渲染操作菜单盒（叠加在列表之上）；先截断后着色。
func (m *Model) actionMenuRows(width, height int) []viewRow {
	grid := m.menu
	if grid == nil || width <= 0 || height <= 0 {
		return nil
	}
	narrow := width < actionMenuNarrowWidth
	titleWidth := width - 4
	if titleWidth < 1 {
		titleWidth = 1
	}
	title := ui.TruncateEllipsis(ui.Sanitize(grid.title), titleWidth)
	gridLines, selectedRow := m.menuGridLines(width, narrow)
	// 高度窗口：上下边框 2 行 + 标题/空行 2 行。
	maxGrid := height - 4
	if maxGrid < 1 {
		maxGrid = 1
	}
	if len(gridLines) > maxGrid {
		start := selectedRow - maxGrid/2
		if start < 0 {
			start = 0
		}
		if start+maxGrid > len(gridLines) {
			start = len(gridLines) - maxGrid
		}
		gridLines = gridLines[start : start+maxGrid]
	}
	content := make([]viewRow, 0, len(gridLines)+2)
	content = append(content, viewRow{text: title, kind: rowTitle})
	content = append(content, viewRow{})
	content = append(content, gridLines...)
	return boxLines(content, width)
}

// menuGridLines 生成网格行文本；返回内容行与当前选中行的下标。
func (m *Model) menuGridLines(width int, narrow bool) ([]viewRow, int) {
	grid := m.menu
	if narrow {
		cells := grid.cells()
		lines := make([]viewRow, 0, len(cells))
		selected := 0
		for _, cell := range cells {
			line := emptyMarker + cell.item.label
			kind := rowNormal
			if cell.row == grid.row && cell.col == grid.col {
				line = menuCellSelectedPrefix + cell.item.label
				kind = rowCursor
				selected = len(lines)
			}
			lines = append(lines, viewRow{text: ui.TruncateEllipsis(line, maxInt(width-4, 1)), kind: kind})
		}
		return lines, selected
	}
	widths := grid.menuLabelWidths()
	lines := make([]viewRow, 0, len(grid.rows))
	selected := 0
	for rowIndex, row := range grid.rows {
		parts := make([]string, 0, len(row))
		for colIndex, item := range row {
			labelWidth := widths[colIndex]
			marker := emptyMarker
			if rowIndex == grid.row && colIndex == grid.col {
				marker = menuCellSelectedPrefix
				selected = rowIndex
			}
			parts = append(parts, marker+ui.PadRight(item.label, labelWidth))
		}
		line := strings.Join(parts, "  ")
		kind := rowNormal
		if rowIndex == grid.row {
			kind = rowCursor
		}
		lines = append(lines, viewRow{text: ui.TruncateEllipsis(line, maxInt(width-4, 1)), kind: kind})
	}
	return lines, selected
}

// maxInt 返回两个整数中的较大值。
func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
