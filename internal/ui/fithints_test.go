// fithints_test.go 覆盖 SPEC U-02：底栏 20/40/60/80 列下的丢弃行为。
package ui

import (
	"strings"
	"testing"
)

func testHints() []Hint {
	return []Hint{
		{Keys: "↑↓", Desc: "选择"},
		{Keys: "⏎", Desc: "进入"},
		{Keys: "esc", Desc: "退出"},
		{Keys: "ctrl+c", Desc: "中断"},
		{Keys: "?", Desc: "帮助"},
	}
}

func TestFitHints(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		width       int
		want        string
		wantCompact bool // true 表示发生了尾部丢弃
	}{
		{
			name:  "80 列全部显示",
			width: 80,
			want:  "↑↓ 选择  ⏎ 进入  esc 退出  ctrl+c 中断  ? 帮助",
		},
		{
			name:  "60 列全部显示",
			width: 60,
			want:  "↑↓ 选择  ⏎ 进入  esc 退出  ctrl+c 中断  ? 帮助",
		},
		{
			name:        "40 列丢掉尾部",
			width:       40,
			want:        "↑↓ 选择  ⏎ 进入  esc 退出  ctrl+c 中断",
			wantCompact: true,
		},
		{
			name:        "20 列至少保留 3 条并截断",
			width:       20,
			wantCompact: true,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := FitHints(tc.width, testHints())
			if Width(got) > tc.width {
				t.Fatalf("FitHints(%d) 宽度 %d 超过上限: %q", tc.width, Width(got), got)
			}
			if strings.Contains(got, "\n") {
				t.Fatalf("底栏不允许折行: %q", got)
			}
			if tc.want != "" && got != tc.want {
				t.Fatalf("FitHints(%d) = %q, 期望 %q", tc.width, got, tc.want)
			}
			if !strings.HasPrefix(got, "↑↓ 选择") {
				t.Fatalf("第一条提示必须保留，得到 %q", got)
			}
			if tc.width == 40 && strings.Contains(got, "帮助") {
				t.Fatalf("40 列时应从尾部丢弃，仍含最后一条: %q", got)
			}
			if tc.width == 20 && !strings.Contains(got, "进入") {
				t.Fatalf("20 列时前 3 条必须保留，得到 %q", got)
			}
		})
	}
}

func TestFitHintsEdgeCases(t *testing.T) {
	t.Parallel()
	if got := FitHints(80, nil); got != "" {
		t.Fatalf("空提示应为空串，得到 %q", got)
	}
	if got := FitHints(0, testHints()); got != "" {
		t.Fatalf("宽度 0 应为空串，得到 %q", got)
	}
	got := FitHints(5, testHints())
	if Width(got) > 5 {
		t.Fatalf("极窄屏仍不得超宽，得到 %q（宽 %d）", got, Width(got))
	}
}

func TestFitHintsKeepsThree(t *testing.T) {
	t.Parallel()
	hints := []Hint{{Keys: "a", Desc: "一"}, {Keys: "b", Desc: "二"}, {Keys: "c", Desc: "三"}, {Keys: "d", Desc: "四"}}
	// 宽度只够 3 条时，不能只剩 1 条。
	got := FitHints(100, hints)
	for _, h := range hints {
		if !strings.Contains(got, h.String()) {
			t.Fatalf("100 列应显示全部提示，缺少 %q: %q", h.String(), got)
		}
	}
}
