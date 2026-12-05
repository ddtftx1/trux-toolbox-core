// layout_test.go 覆盖 VisibleWindow/OverlayLines/Wrap 等布局工具的边界契约。
package ui

import (
	"strings"
	"testing"
)

// TestOverlayLinesNormalizesBase 未叠加行也要归一到恰好 width 列（纯文本）。
func TestOverlayLinesNormalizesBase(t *testing.T) {
	t.Parallel()
	base := []string{"aaaaaa", "bbbbbb", "cccccc"}
	out := OverlayLines(base, []string{"X"}, 3, 3)
	for i, line := range out {
		if w := Width(line); w != 3 {
			t.Fatalf("第 %d 行宽 %d, 期望 3: %q", i, w, line)
		}
	}
	// 不足 width 的未覆盖行也应补齐。
	out = OverlayLines([]string{"a", "b", "c"}, []string{"X"}, 4, 3)
	for i, line := range out {
		if w := Width(line); w != 4 {
			t.Fatalf("第 %d 行宽 %d, 期望 4: %q", i, w, line)
		}
	}
}

// TestOverlayLinesKeepsAnsiBase 已着色（含 ANSI）的 base 行不得被宽度归一化截断，
// 否则会切断转义序列（着色文本宽度由调用方保证）。
func TestOverlayLinesKeepsAnsiBase(t *testing.T) {
	t.Parallel()
	styled := "\x1b[2mabcdef\x1b[0m"
	out := OverlayLines([]string{styled, "plain", styled}, []string{"X"}, 3, 3)
	if out[0] != styled || out[2] != styled {
		t.Fatalf("ANSI base 行被改动: %q / %q", out[0], out[2])
	}
	if w := Width(out[1]); w != 3 {
		t.Fatalf("纯文本 base 行未归一: %q", out[1])
	}
}

// TestBoxLinesWidth Box 每行必须恰好 width 列（含边框）。
func TestBoxLinesWidth(t *testing.T) {
	t.Parallel()
	for _, width := range []int{4, 6, 10, 20} {
		box := Box([]string{"中文abc", "", "x"}, width)
		for _, line := range box {
			if w := Width(line); w != width {
				t.Fatalf("Box(width=%d) 行宽 %d: %q", width, w, line)
			}
		}
	}
}

// TestNormalizeLinesWidth 每行不超过 width 且恰好 height 行。
func TestNormalizeLinesWidth(t *testing.T) {
	t.Parallel()
	lines := NormalizeLines("中文abc\nsecond", 4, 3)
	if len(lines) != 3 {
		t.Fatalf("行数 = %d", len(lines))
	}
	for i, line := range lines {
		if w := Width(line); w > 4 {
			t.Fatalf("第 %d 行宽 %d: %q", i, w, line)
		}
	}
	if strings.Contains(strings.Join(lines, ""), "\x1b") {
		t.Fatal("不应含 ANSI")
	}
}
