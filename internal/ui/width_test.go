// width_test.go 覆盖 SPEC U-10：中英混排、宽字符、截断与折行的显示宽度。
package ui

import (
	"strings"
	"testing"
)

func TestWidth(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"空串", "", 0},
		{"纯 ASCII", "abc", 3},
		{"纯中文", "中文", 4},
		{"中英混排", "中a文b", 6},
		{"全角字母", "Ａ", 2},
		{"半角片假名", "ｱ", 1},
		{"emoji", "🚀", 2},
		{"组合字符", "e\u0301", 1},
		{"空格与符号", "a b!", 4},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Width(tc.in); got != tc.want {
				t.Fatalf("Width(%q) = %d, 期望 %d", tc.in, got, tc.want)
			}
			if got := len([]rune(tc.in)); got == tc.want && tc.name == "纯中文" {
				t.Fatalf("Width 对中文返回了 rune 数 %d", got)
			}
		})
	}
}

func TestRuneWidth(t *testing.T) {
	t.Parallel()
	cases := []struct {
		r    rune
		want int
	}{
		{'a', 1},
		{'中', 2},
		{'🚀', 2},
		{'\x1b', 0},
		{0x0301, 0},
	}
	for _, tc := range cases {
		if got := RuneWidth(tc.r); got != tc.want {
			t.Fatalf("RuneWidth(%q) = %d, 期望 %d", tc.r, got, tc.want)
		}
	}
}

func TestTruncate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		in    string
		width int
		want  string
	}{
		{"不需要截断", "abc", 5, "abc"},
		{"ASCII 截断", "abcdef", 3, "abc"},
		{"宽字符刚好放下", "中文", 4, "中文"},
		{"不拆宽字符", "中文", 3, "中"},
		{"中英混排", "中文abc", 5, "中文a"},
		{"宽度为零", "abc", 0, ""},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Truncate(tc.in, tc.width)
			if got != tc.want {
				t.Fatalf("Truncate(%q, %d) = %q, 期望 %q", tc.in, tc.width, got, tc.want)
			}
			if Width(got) > tc.width {
				t.Fatalf("截断后宽度 %d 超过上限 %d", Width(got), tc.width)
			}
		})
	}
}

func TestTruncateEllipsis(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		in    string
		width int
		want  string
	}{
		{"不需要截断", "abc", 5, "abc"},
		{"保留省略号", "中文abc", 5, "中文…"},
		{"单列只剩省略号", "中文", 1, "…"},
		{"宽度为零", "abc", 0, ""},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := TruncateEllipsis(tc.in, tc.width)
			if got != tc.want {
				t.Fatalf("TruncateEllipsis(%q, %d) = %q, 期望 %q", tc.in, tc.width, got, tc.want)
			}
			if Width(got) > tc.width {
				t.Fatalf("截断后宽度 %d 超过上限 %d", Width(got), tc.width)
			}
		})
	}
}

func TestPadRight(t *testing.T) {
	t.Parallel()
	if got := PadRight("中", 4); got != "中  " {
		t.Fatalf("PadRight 补空格结果 = %q", got)
	}
	if got := PadRight("abc", 2); got != "abc" {
		t.Fatalf("已超宽时不应截断，得到 %q", got)
	}
}

func TestWrap(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		in    string
		width int
		want  []string
	}{
		{"单行", "abc", 5, []string{"abc"}},
		{"中英混排折行", "中文abc", 4, []string{"中文", "abc"}},
		{"保留显式换行", "ab\ncd", 5, []string{"ab", "cd"}},
		{"空串", "", 5, []string{""}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Wrap(tc.in, tc.width)
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("Wrap(%q, %d) = %q, 期望 %q", tc.in, tc.width, got, tc.want)
			}
			for _, line := range got {
				if Width(line) > tc.width {
					t.Fatalf("折行后 %q 宽度 %d 超过 %d", line, Width(line), tc.width)
				}
			}
		})
	}
}

// TestWrapNarrowerThanWideRune 锁定 BUG-004：width=1 时宽字符不得溢出。
func TestWrapNarrowerThanWideRune(t *testing.T) {
	t.Parallel()
	for _, width := range []int{1, 2, 3} {
		lines := Wrap("中文测试", width)
		for i, line := range lines {
			if Width(line) > width {
				t.Fatalf("width=%d 第 %d 行宽 %d 溢出: %q", width, i, Width(line), line)
			}
		}
	}
}

func TestSanitize(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want string
	}{
		{"abc", "abc"},
		{"中文\u001b[31m红色\u001b[0m", "中文[31m红色[0m"},
		{"a\nb\tc\rd", "a b c d"},
		{"\x00\x01\x7f", ""},
	}
	for _, tc := range cases {
		if got := Sanitize(tc.in); got != tc.want {
			t.Fatalf("Sanitize(%q) = %q, 期望 %q", tc.in, got, tc.want)
		}
	}
	if got := SanitizeLines("a\x1b[2J\nb"); got != "a[2J\nb" {
		t.Fatalf("SanitizeLines = %q", got)
	}
}

// TestWidthEmojiCluster 覆盖 emoji / 组合序列 / 国旗的近似宽度（字符簇不拆开）。
func TestWidthEmojiCluster(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"单个 emoji", "🚀", 2},
		{"星形符号", "⭐", 2},
		{"手表", "⌚", 2},
		{"日文符号带 VS16", "☀️", 2},
		{"红心带 VS16", "❤️", 2},
		{"家族 ZWJ 序列", "👨\u200d👩\u200d👧", 2},
		{"职业 ZWJ 序列", "👩\u200d💻", 2},
		{"肤色修饰符", "👍🏽", 2},
		{"国旗（成对区域指示符）", "🇨🇳", 2},
		{"中英混排 + emoji", "a🚀中", 1 + 2 + 2},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Width(tc.in); got != tc.want {
				t.Fatalf("Width(%q) = %d, 期望 %d", tc.in, got, tc.want)
			}
		})
	}
}

// TestTruncateKeepsCluster 确认截断不会把 ZWJ 组合序列从中间切开。
func TestTruncateKeepsCluster(t *testing.T) {
	t.Parallel()
	family := "👨\u200d👩\u200d👧"
	if got := Truncate(family+"x", 2); got != family {
		t.Fatalf("Truncate(%q,2) = %q, 期望完整 emoji 簇", family+"x", got)
	}
	if got := Truncate("中"+family, 2); got != "中" {
		t.Fatalf("Truncate 宽字符簇边界 = %q", got)
	}
	if got := Truncate(family, 1); got != "" {
		t.Fatalf("2 列簇不应被 1 列截断拆开，得到 %q", got)
	}
}

// TestWrapInvalidWidth 锁定 width<=0 时仍返回宽度受限的行（明确处理，不再原样返回）。
func TestWrapInvalidWidth(t *testing.T) {
	t.Parallel()
	for _, width := range []int{0, -1, -100} {
		for _, line := range Wrap("中文abc", width) {
			if got := Width(line); got > 1 {
				t.Fatalf("Wrap(width=%d) 行 %q 宽 %d，应 <= 1", width, line, got)
			}
		}
	}
}

// TestEastAsianWideTableSorted 宽度表必须按起点升序且区间互不重叠（isWide 用二分）。
func TestEastAsianWideTableSorted(t *testing.T) {
	t.Parallel()
	for i := 1; i < len(eastAsianWide); i++ {
		prev, cur := eastAsianWide[i-1], eastAsianWide[i]
		if cur[0] <= prev[1] {
			t.Fatalf("宽度表第 %d 项 [%X,%X] 与上一项 [%X,%X] 重叠或无序", i, cur[0], cur[1], prev[0], prev[1])
		}
		if cur[0] > cur[1] {
			t.Fatalf("宽度表第 %d 项区间非法: [%X,%X]", i, cur[0], cur[1])
		}
	}
}
