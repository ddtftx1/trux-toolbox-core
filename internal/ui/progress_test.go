// progress_test.go 覆盖进度条不超宽与百分比夹取。
package ui

import (
	"math"
	"strings"
	"testing"
)

func TestRenderProgress(t *testing.T) {
	t.Parallel()
	cases := []struct {
		ratio float64
		label string
		width int
	}{
		{0, "", 40},
		{0.5, "已扫描 12 项 / 3.4 MB", 40},
		{1.2, "", 20},
		{-0.3, "x", 10},
		{0.3, "", 0},
	}
	for _, tc := range cases {
		got := RenderProgress(tc.ratio, tc.label, tc.width)
		if tc.width > 0 && Width(got) > tc.width {
			t.Fatalf("ratio=%v width=%d 超宽: %q", tc.ratio, tc.width, got)
		}
		if tc.width == 0 && got != "" {
			t.Fatalf("width=0 应返回空串，得到 %q", got)
		}
	}
}

// TestRenderProgressNonFinite 锁定 NaN/Inf 不 panic、不 overflow（amd64 上
// int(NaN) 为负会导致 strings.Repeat panic，本测试跨平台均可复现防护）。
func TestRenderProgressNonFinite(t *testing.T) {
	t.Parallel()
	for _, ratio := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		for _, width := range []int{0, 1, 5, 20, 80} {
			got := RenderProgress(ratio, "x", width)
			if width <= 0 {
				if got != "" {
					t.Fatalf("width=%d 应返回空串，得到 %q", width, got)
				}
				continue
			}
			if Width(got) > width {
				t.Fatalf("ratio=%v width=%d 超宽: %q", ratio, width, got)
			}
			if strings.Contains(got, "NaN") || strings.Contains(got, "Inf") {
				t.Fatalf("ratio=%v 未夹取为有限值: %q", ratio, got)
			}
		}
	}
}
