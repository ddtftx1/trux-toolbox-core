// progress.go 提供长任务进度条渲染（SPEC U-05）。
package ui

import (
	"fmt"
	"math"
	"strings"
)

const (
	progressFilled = "█"
	progressEmpty  = "░"
	// progressMinBar 是进度条最小宽度。
	progressMinBar = 8
)

// RenderProgress 渲染「进度条 + 百分比 + 附加文案」，宽度不超过 width。
//
// ratio 会被夹到 [0,1]；NaN/Inf 视为 0，避免跨平台整型转换差异导致的
// 负长度 Repeat panic（amd64 上 int(NaN) 为负）。
func RenderProgress(ratio float64, label string, width int) string {
	if width <= 0 {
		return ""
	}
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		ratio = 0
	}
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	percent := fmt.Sprintf("%3.0f%%", ratio*100)
	labelWidth := 0
	labelPart := ""
	if label != "" {
		labelPart = "  " + label
		labelWidth = Width(labelPart)
	}
	reserved := Width(percent) + 3 // 空格 + "[" + "]"
	barWidth := width - reserved - labelWidth
	if barWidth < progressMinBar {
		labelPart = ""
		labelWidth = 0
		barWidth = width - reserved
	}
	if barWidth < 2 {
		return TruncateEllipsis(percent+" "+label, width)
	}
	filled := int(float64(barWidth)*ratio + 0.5)
	if filled < 0 {
		filled = 0
	}
	if filled > barWidth {
		filled = barWidth
	}
	bar := "[" + strings.Repeat(progressFilled, filled) + strings.Repeat(progressEmpty, barWidth-filled) + "]"
	line := percent + " " + bar + labelPart
	return TruncateEllipsis(line, width)
}
