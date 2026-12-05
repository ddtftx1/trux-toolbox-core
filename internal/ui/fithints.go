// fithints.go 实现底栏提示的窄屏丢弃策略（SPEC U-02）。
package ui

import "strings"

// Hint 是一条底栏提示：按键 + 行为说明。
type Hint struct {
	Keys string
	Desc string
}

// String 返回单条提示的渲染文本。
func (h Hint) String() string {
	return h.Keys + " " + h.Desc
}

const (
	// hintSep 是提示之间的分隔（两个空格）。
	hintSep = "  "
	// minHints 是窄屏时至少保留的提示条数（SPEC U-02）。
	minHints = 3
)

// FitHints 把 hints 排进宽度为 width 的底栏一行：
// 放不下时从尾部依次丢弃，但至少保留前 3 条；仍超宽则硬截断，保证不折行。
func FitHints(width int, hints []Hint) string {
	if width <= 0 || len(hints) == 0 {
		return ""
	}
	kept := hints
	for len(kept) > minHints && hintsWidth(kept) > width {
		kept = kept[:len(kept)-1]
	}
	out := joinHints(kept)
	if Width(out) > width {
		out = TruncateEllipsis(out, width)
	}
	return out
}

// joinHints 用分隔符拼接提示。
func joinHints(hints []Hint) string {
	parts := make([]string, len(hints))
	for i, h := range hints {
		parts[i] = h.String()
	}
	return strings.Join(parts, hintSep)
}

// hintsWidth 返回拼接后的显示宽度。
func hintsWidth(hints []Hint) int {
	return Width(joinHints(hints))
}
