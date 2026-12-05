// sort_screen.go 实现排序屏：字段/方向/应用/取消，Enter 应用并持久化
// （FM-10, K-SORT）。
package files

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 排序屏焦点：0=字段，1=方向，2=按钮栏。
const sortButtonFocus = 2

// sortState 是排序屏状态。
type sortState struct {
	field  SortField
	desc   bool
	focus  int
	button int
}

// openSort 打开排序屏，带入当前生效的取值。
func (m *Model) openSort() {
	m.sortState = &sortState{field: m.sortField, desc: m.sortDesc}
	m.screen = screenSort
	m.clearNotice()
}

// closeSort 关闭排序屏且不保存（Esc）。
func (m *Model) closeSort() {
	m.sortState = nil
	m.screen = screenList
}

// handleSortKey 处理排序屏按键（K-SORT）。
func (m *Model) handleSortKey(msg tea.KeyMsg) tea.Cmd {
	st := m.sortState
	if st == nil {
		m.screen = screenList
		return nil
	}
	switch msg.String() {
	case "up":
		if st.focus > 0 {
			st.focus--
		}
	case "down":
		if st.focus < sortButtonFocus {
			st.focus++
		}
	case "left", "right":
		delta := 1
		if msg.String() == "left" {
			delta = -1
		}
		switch st.focus {
		case 0:
			st.field = cycleSortField(st.field, delta)
		case 1:
			st.desc = !st.desc
		default:
			st.button = wrapIndex(st.button+delta, 2)
		}
	case "enter":
		if st.focus == sortButtonFocus && st.button == 1 {
			m.closeSort()
			return nil
		}
		m.applySort()
	case "esc":
		m.closeSort()
	}
	return nil
}

// cycleSortField 在四个排序字段间循环取值。
func cycleSortField(current SortField, delta int) SortField {
	fields := []SortField{SortByName, SortByDate, SortBySize, SortByKind}
	index := 0
	for i, field := range fields {
		if field == current {
			index = i
			break
		}
	}
	return fields[wrapIndex(index+delta, len(fields))]
}

// applySort 应用排序并持久化（FM-10）。
func (m *Model) applySort() {
	st := m.sortState
	if st == nil {
		return
	}
	m.sortField = st.field
	m.sortDesc = st.desc
	keepPath := ""
	if entry, ok := m.currentEntry(); ok {
		keepPath = entry.Path
	}
	m.entries = sortEntries(m.entries, m.sortField, m.sortDesc)
	if keepPath != "" {
		for index, entry := range m.entries {
			if entry.Path == keepPath {
				m.cursor = index + 1
				break
			}
		}
	}
	m.sortState = nil
	m.screen = screenList
	if m.opts.SortStore != nil {
		if err := m.opts.SortStore.SaveSort(string(m.sortField), m.sortDesc); err != nil {
			m.setNotice(sortSaveFailed(err))
		}
	}
}

// sortRows 渲染排序屏（K-SORT 示意图）。
func (m *Model) sortRows(width, height int) []viewRow {
	if height <= 0 {
		return nil
	}
	st := m.sortState
	if st == nil {
		return []viewRow{{text: renderChoiceRow([]string{btnApply, btnCancel}, 0, false, width)}}
	}
	const labelWidth = 12
	fieldMarker := emptyMarker
	if st.focus == 0 {
		fieldMarker = cursorMarker
	}
	dirMarker := emptyMarker
	if st.focus == 1 {
		dirMarker = cursorMarker
	}
	content := []viewRow{
		{text: padDisplay(fieldMarker+ui.PadRight(sortFieldLabel, labelWidth)+SortFieldLabel(st.field)+"    ← →", width)},
		{text: padDisplay(dirMarker+ui.PadRight(sortDirLabel, labelWidth)+sortDirText(st.desc)+"    ← →", width)},
		{},
		{text: renderChoiceRow([]string{btnApply, btnCancel}, st.button, st.focus == sortButtonFocus, width)},
	}
	if len(content) > height {
		content = content[:height]
	}
	return content
}

// sortDirText 返回排序方向文案。
func sortDirText(desc bool) string {
	if desc {
		return sortDescLabel
	}
	return sortAscLabel
}
