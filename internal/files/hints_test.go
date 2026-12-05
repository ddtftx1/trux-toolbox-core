package files

import "testing"

// TestListHintsNoMoveArrowHasQuit \u9a8c\u8bc1\u6587\u4ef6\u5217\u8868\u5e95\u680f\uff1a
//  1. \u4e0d\u518d\u51fa\u73b0 `\u2191\u2193 \u79fb\u52a8`\uff082026-12-05 \u7528\u6237\uff1a\u5e38\u8bc6\uff0c\u767d\u5360\u7a7a\u95f4\uff09
//  2. \u5fc5\u987b\u51fa\u73b0 `q \u9000\u51fa`\uff0c\u4e14\u5728\u524d 3 \u6761\u5185\uff08U-02 \u5c3e\u90e8\u4e22\u5f03\uff09
func TestListHintsNoMoveArrowHasQuit(t *testing.T) {
	hints := listHints(false, 0)
	for i, h := range hints {
		if h.Keys == "\u2191\u2193" {
			t.Fatalf("\u7b2c %d \u6761\u4e0d\u5e94\u51fa\u73b0 \u2191\u2193 \u79fb\u52a8\u63d0\u793a", i)
		}
		if h.Keys == "q" && h.Desc != "\u9000\u51fa" {
			t.Fatalf("q \u7684\u63cf\u8ff0\u5e94\u4e3a\u300c\u9000\u51fa\u300d\uff0c\u5b9e\u4e3a %q", h.Desc)
		}
	}
	if len(hints) < 3 {
		t.Fatalf("\u63d0\u793a\u6761\u6570\u8fc7\u5c11\uff1a%d", len(hints))
	}
	if hints[2].Keys != "q" {
		t.Fatalf("q \u9000\u51fa\u5e94\u5728\u7b2c 3 \u6761\uff08\u5bbd\u5ea6\u4e0d\u8db3\u65f6\u4fdd\u7559\u524d 3 \u6761\uff09\uff0c\u5b9e\u4e3a %q", hints[2].Keys)
	}
}

// TestMultiHintsNoMoveArrow \u9a8c\u8bc1\u591a\u9009\u6a21\u5f0f\u5e95\u680f\u540c\u6837\u4e0d\u542b \u2191\u2193 \u79fb\u52a8\u3002
func TestMultiHintsNoMoveArrow(t *testing.T) {
	for i, h := range listHints(true, 2) {
		if h.Keys == "\u2191\u2193" {
			t.Fatalf("\u591a\u9009\u5e95\u680f\u7b2c %d \u6761\u4e0d\u5e94\u51fa\u73b0 \u2191\u2193", i)
		}
	}
}
