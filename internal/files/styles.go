// styles.go 定义文件管理器的 ANSI 256 色样式与行渲染（U-09）。
package files

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 样式只使用 ANSI 256 色，不依赖真彩（U-09）。
var (
	// styleCursor 是高亮光标行。
	styleCursor = lipgloss.NewStyle().
			Background(lipgloss.Color("12")).
			Foreground(lipgloss.Color("15"))
	// styleFaint 是灰显行（EOF、不可用项）。
	styleFaint = lipgloss.NewStyle().Faint(true)
	// styleError 是错误/警告行。
	styleError = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	// styleSuccess 是成功/匹配行。
	styleSuccess = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	// styleTitle 是标题行。
	styleTitle = lipgloss.NewStyle().Bold(true)
)

// renderRow 按行语义套用样式。行文本在构建阶段已按显示宽度对齐。
func renderRow(row viewRow) string {
	switch row.kind {
	case rowCursor:
		return styleCursor.Render(row.text)
	case rowFaint:
		return styleFaint.Render(row.text)
	case rowError:
		return styleError.Render(row.text)
	case rowSuccess:
		return styleSuccess.Render(row.text)
	case rowTitle:
		return styleTitle.Render(row.text)
	case rowUnavailable:
		// U-04：红色 "* " 前缀 + 灰显裸原因/条目（先截断后着色）。
		return ui.UnavailableMark() + ui.FaintText(row.text)
	case rowUnavailableCursor:
		return ui.UnavailableMark() + styleCursor.Render(row.text)
	default:
		return row.text
	}
}
