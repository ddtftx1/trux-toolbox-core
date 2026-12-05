// Package ui 提供与业务无关的终端界面基元：显示宽度、截断、折行与底栏提示排布。
//
// width.go 负责显示宽度（SPEC U-10）：中文等宽字符按 2 列计算，
// 不得使用 len() 或 utf8.RuneCountInString()。
//
// 局限（近似处理，见包注释与测试）：宽度表只覆盖常用 East Asian Wide/Fullwidth
// 与 emoji 区间；emoji 呈现选择符（VS16/U+FE0F）与文本呈现选择符（VS15/U+FE0E）
// 不作区分；ZWJ 组合序列按「首字符宽度」计、后续连接字符宽度为 0，因此
// 家庭/职业等组合 emoji 记为 2 列；成对 regional indicator（国旗）合计 2 列。
// 均属终端近似，不是严格 Unicode 字素簇宽度。
package ui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

// 不可用项前缀与文字样式（SPEC U-04）：星号红色醒目，正文灰显。
var (
	styleUnavailableMark = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	styleFaintText       = lipgloss.NewStyle().Faint(true)
)

// UnavailableMark 返回不可用项的红色 `* ` 前缀（SPEC U-04）。
func UnavailableMark() string { return styleUnavailableMark.Render("* ") }

// FaintText 返回灰显文本（不改变宽度语义，调用方须先截断再着色）。
func FaintText(s string) string { return styleFaintText.Render(s) }

// eastAsianWide 是占两列的码点区间，取自 Unicode East Asian Width 的
// Wide/Fullwidth 以及 wcwidth 常用的 emoji 区间（按区间起点升序、互不重叠）。
//
// 注意区域指示符（U+1F1E6–U+1F1FF）**不**列入宽区间：单个按 1 列、成对（国旗）
// 合计 2 列；若列入会让国旗算成 4 列。U+1F100–U+1F1AD 的 enclosed 字母数字属 W。
var eastAsianWide = [][2]rune{
	{0x1100, 0x115F},
	{0x231A, 0x231B},
	{0x2329, 0x232A},
	{0x23E9, 0x23EC},
	{0x23F0, 0x23F0},
	{0x23F3, 0x23F3},
	{0x25FD, 0x25FE},
	{0x2600, 0x27BF},
	{0x2B1B, 0x2B1C},
	{0x2B50, 0x2B50},
	{0x2B55, 0x2B55},
	{0x2E80, 0x303E},
	{0x3041, 0x33FF},
	{0x3400, 0x4DBF},
	{0x4DC0, 0x4DFF},
	{0x4E00, 0x9FFF},
	{0xA000, 0xA4CF},
	{0xA960, 0xA97F},
	{0xAC00, 0xD7A3},
	{0xF900, 0xFAFF},
	{0xFE10, 0xFE19},
	{0xFE30, 0xFE6F},
	{0xFF00, 0xFF60},
	{0xFFE0, 0xFFE6},
	{0x1B000, 0x1B001},
	{0x1F000, 0x1F0FF},
	{0x1F100, 0x1F1AD},
	{0x1F200, 0x1F64F},
	{0x1F680, 0x1F6FF},
	{0x1F7E0, 0x1F7EB},
	{0x1F900, 0x1F9FF},
	{0x1FA70, 0x1FAFF},
	{0x20000, 0x2FFFD},
	{0x30000, 0x3FFFD},
}

// zeroWidthJoiner 是 emoji ZWJ 组合序列的连接符（U+200D，Cf，宽度 0）。
const zeroWidthJoiner rune = 0x200D

// isControlBreak 报告 r 是否是必须单独成簇的控制字符（含换行）。
func isControlBreak(r rune) bool {
	return r < 0x20 || (r >= 0x7F && r < 0xA0)
}

// isZeroWidth 报告 r 是否不占显示宽度（控制字符、组合符、零宽格式符、肤色修饰符）。
func isZeroWidth(r rune) bool {
	switch {
	case r == 0:
		return true
	case isControlBreak(r):
		return true
	case r >= 0x1F3FB && r <= 0x1F3FF:
		// 肤色修饰符（Emoji_Modifier）：跟随 emoji 时不额外占列。
		return true
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return true
	default:
		return false
	}
}

// RuneWidth 返回单个字符在终端里占用的列数（不考虑 ZWJ 序列等上下文）。
func RuneWidth(r rune) int {
	if isZeroWidth(r) {
		return 0
	}
	if isWide(r) {
		return 2
	}
	return 1
}

// isWide 判断 r 是否属于占两列的区间。
func isWide(r rune) bool {
	lo, hi := 0, len(eastAsianWide)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		switch {
		case r < eastAsianWide[mid][0]:
			hi = mid - 1
		case r > eastAsianWide[mid][1]:
			lo = mid + 1
		default:
			return true
		}
	}
	return false
}

// textCluster 是一个「不可拆分」的显示单元（字素簇近似）：普通字符、CJK 宽字符、
// 控制字符，或 emoji 组合序列（含 VS16 / 肤色修饰符 / ZWJ 连接）。
type textCluster struct {
	// start、end 是 rune 下标区间 [start,end)。
	start int
	end   int
	// width 是该显示单元占用的列数。
	width int
}

// splitClusters 把 rune 切片切成显示单元；组合符/ZWJ 连接的后续字符并入前一单元，
// 控制字符（含换行）单独成簇。
func splitClusters(rs []rune) []textCluster {
	if len(rs) == 0 {
		return nil
	}
	clusters := make([]textCluster, 0, len(rs))
	for i := 0; i < len(rs); {
		cluster := textCluster{start: i, width: RuneWidth(rs[i])}
		j := i + 1
		joined := false
		if !isControlBreak(rs[i]) {
			for j < len(rs) {
				r := rs[j]
				switch {
				case isControlBreak(r):
					// 控制字符独立成簇，结束当前簇。
					goto done
				case r == zeroWidthJoiner:
					joined = true
					j++
				case joined:
					// ZWJ 之后的基础字符与它自己的修饰符并入本簇，宽度记 0。
					joined = false
					j++
				case isZeroWidth(r):
					j++
				default:
					goto done
				}
			}
		}
	done:
		cluster.end = j
		clusters = append(clusters, cluster)
		i = j
	}
	return clusters
}

// Width 返回字符串的终端显示宽度（列数）。
//
// 组合符与 ZWJ 组合序列按一个显示单元计算，见包注释的局限说明。
func Width(s string) int {
	if s == "" {
		return 0
	}
	total := 0
	for _, cluster := range splitClusters([]rune(s)) {
		total += cluster.width
	}
	return total
}

// Truncate 按显示宽度硬截断 s，保证返回值宽度不超过 width；不拆分显示单元。
func Truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	rs := []rune(s)
	end := 0
	used := 0
	for _, cluster := range splitClusters(rs) {
		if used+cluster.width > width {
			break
		}
		used += cluster.width
		end = cluster.end
	}
	return string(rs[:end])
}

// TruncateEllipsis 按显示宽度截断 s，并在末尾补一个省略号（占 1 列）。
func TruncateEllipsis(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if Width(s) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	return Truncate(s, width-1) + "…"
}

// PadRight 在 s 右侧补空格，直到显示宽度达到 width；s 已超宽时原样返回。
func PadRight(s string, width int) string {
	gap := width - Width(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

// Wrap 按显示宽度折行，保留原有换行；宽字符与组合序列不会被拆开。
//
// width < 1 时按 1 列处理；width == 1 时无法容纳宽字符，宽字符用省略号代替，
// 保证每行显示宽度不超过 width（BUG-004）。
func Wrap(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	rs := []rune(s)
	clusters := splitClusters(rs)
	lines := make([]string, 0, 4)
	var current []rune
	used := 0
	flush := func() {
		lines = append(lines, string(current))
		current = nil
		used = 0
	}
	for _, cluster := range clusters {
		if rs[cluster.start] == '\n' {
			flush()
			continue
		}
		if width < 2 {
			if cluster.width > width {
				lines = append(lines, "…")
			} else {
				lines = append(lines, string(rs[cluster.start:cluster.end]))
			}
			continue
		}
		if used > 0 && used+cluster.width > width {
			flush()
		}
		current = append(current, rs[cluster.start:cluster.end]...)
		used += cluster.width
	}
	flush()
	return lines
}
