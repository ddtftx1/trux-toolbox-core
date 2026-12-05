// list.go 实现文件列表屏的渲染：三档宽度、列对齐、伪条目与 EOF
// （FM-01/FM-03/FM-06/FM-14, U-08/U-10）。
package files

import (
	"strings"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 列宽（按显示宽度）。
const (
	sizeColumnWidth = 9
	dateColumnWidth = 16
	typeColumnWidth = 8
)

// listTier 是列表宽度档位（U-08）。
type listTier int

const (
	// tierFull 是 ≥80 列：全字段。
	tierFull listTier = iota
	// tierMedium 是 60–79 列：收起类型。
	tierMedium
	// tierNarrow 是 <60 列：只留名称 + 大小。
	tierNarrow
)

// widthTier 根据内容区宽度选择档位（U-08）。
func widthTier(width int) listTier {
	switch {
	case width >= 80:
		return tierFull
	case width >= 60:
		return tierMedium
	default:
		return tierNarrow
	}
}

// listRows 渲染文件列表屏，返回恰好 height 行（U-03）。
//
// v0.2 起列表占满内容区、无底部按钮栏；EOF 固定为末行（FM-14）。
func (m *Model) listRows(width, height int) []viewRow {
	if height <= 0 {
		return nil
	}
	noticeRows := 0
	if m.notice != "" {
		noticeRows = 1
	}
	itemRows := height - noticeRows
	// 极小高度下 EOF 优先于提示行，保证末行语义（FM-14）。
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
	if visibleItems > 0 {
		total := 1 + len(m.entries)
		start, end := ui.VisibleWindow(total, visibleItems, m.cursor)
		for index := start; index < end; index++ {
			rows = append(rows, m.entryRow(index, width))
		}
	}
	if eofVisible {
		// EOF 固定为列表末行（条目不足一屏时贴底显示）。
		for len(rows) < itemRows-1 {
			rows = append(rows, viewRow{text: padDisplay("", width)})
		}
		rows = append(rows, viewRow{text: padDisplay(eofText, width), kind: rowFaint})
	}
	if noticeRows > 0 {
		rows = append(rows, viewRow{text: padDisplay(ui.Sanitize(m.notice), width), kind: m.noticeKind})
	}
	return fitRows(rows, width, height)
}

// entryRow 渲染列表中的一行；index=0 是 ../ 伪条目。
func (m *Model) entryRow(index, width int) viewRow {
	entry, isParent := m.rowEntry(index)
	cursorMark := emptyMarker
	if index == m.cursor {
		cursorMark = cursorMarker
	}
	stateMark := emptyMarker
	if !isParent {
		switch {
		case m.multi && m.selected[entry.Path]:
			stateMark = selectedMarker
		default:
			if mark := m.clipboardMarker(entry.Path); mark != "" {
				stateMark = mark
			}
		}
	}
	text := formatListLine(entry, cursorMark, stateMark, width, widthTier(width))
	kind := rowNormal
	if index == m.cursor {
		kind = rowCursor
	}
	return viewRow{text: text, kind: kind}
}

// rowEntry 返回列表下标对应的目录项；0 表示 ../。
func (m *Model) rowEntry(index int) (DirEntry, bool) {
	if index <= 0 {
		return DirEntry{
			Name:    parentEntryName,
			Path:    m.dir,
			IsDir:   true,
			Kind:    KindDir,
			ModTime: m.parentModTime,
		}, true
	}
	if index-1 >= len(m.entries) {
		return DirEntry{}, false
	}
	return m.entries[index-1], false
}

// formatListLine 按档位拼出一行列表文本，结果恰好 width 列。
func formatListLine(entry DirEntry, cursorMark, stateMark string, width int, tier listTier) string {
	icon := Icon(entry.Kind)
	// 文件名来自文件系统，可能含换行/制表符/ESC 等终端控制字符：先净化，
	// 否则会破坏 U-03 行数/U-10 宽度，甚至造成 ANSI 注入。
	name := ui.Sanitize(entry.Name)
	date := FormatTime(entry.ModTime)
	if entry.ModTime.IsZero() {
		// 根目录的 ../ 没有父目录 mtime；显示零值会变成 0001-01-01。
		date = dashText
	}
	size := FormatEntrySize(entry)
	typeLabel := TypeLabel(entry.Kind)
	switch tier {
	case tierFull:
		fixed := 2 + 1 + 1 + 2 + 2 + dateColumnWidth + 2 + sizeColumnWidth + 2 + typeColumnWidth
		nameWidth := width - fixed
		if nameWidth < 1 {
			nameWidth = 1
		}
		line := cursorMark + icon + " " + stateMark +
			ui.PadRight(ui.TruncateEllipsis(name, nameWidth), nameWidth) + "  " +
			ui.PadRight(ui.TruncateEllipsis(date, dateColumnWidth), dateColumnWidth) + "  " +
			padLeft(size, sizeColumnWidth) + "  " +
			ui.PadRight(ui.TruncateEllipsis(typeLabel, typeColumnWidth), typeColumnWidth)
		return padDisplay(line, width)
	case tierMedium:
		fixed := 2 + 1 + 1 + 2 + 2 + dateColumnWidth + 2 + sizeColumnWidth
		nameWidth := width - fixed
		if nameWidth < 1 {
			nameWidth = 1
		}
		line := cursorMark + icon + " " + stateMark +
			ui.PadRight(ui.TruncateEllipsis(name, nameWidth), nameWidth) + "  " +
			ui.PadRight(ui.TruncateEllipsis(date, dateColumnWidth), dateColumnWidth) + "  " +
			padLeft(size, sizeColumnWidth)
		return padDisplay(line, width)
	default:
		fixed := 2 + 2 + 2 + sizeColumnWidth
		nameWidth := width - fixed
		if nameWidth < 1 {
			nameWidth = 1
		}
		line := cursorMark + stateMark +
			ui.PadRight(ui.TruncateEllipsis(name, nameWidth), nameWidth) + "  " +
			padLeft(size, sizeColumnWidth)
		return padDisplay(line, width)
	}
}

// padLeft 右侧对齐：在 s 左侧补空格到 width 列；超宽时按显示宽度截断。
func padLeft(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = ui.Truncate(s, width)
	gap := width - ui.Width(s)
	if gap <= 0 {
		return s
	}
	return strings.Repeat(" ", gap) + s
}
