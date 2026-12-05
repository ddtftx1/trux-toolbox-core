// styles_test.go 覆盖 SPEC U-04 / U-04a 的样式辅助：不可用项红色 `* ` 与灰显文本。
package ui

import (
	"strings"
	"testing"
)

// sgrParams 提取字符串中所有 SGR 序列的参数（"1;31" -> ["1","31"]）。
func sgrParams(s string) []string {
	var params []string
	for _, seq := range sgrRe.FindAllString(s, -1) {
		body := strings.TrimSuffix(strings.TrimPrefix(seq, "\x1b["), "m")
		if body == "" {
			continue
		}
		params = append(params, strings.Split(body, ";")...)
	}
	return params
}

// hasANSIColor9 判断 SGR 参数里是否含 256 色索引 9（亮红）：不同 profile 下
// 可能编码为 91 或 38;5;9。
func hasANSIColor9(params []string) bool {
	for i := 0; i+2 < len(params); i++ {
		if params[i] == "38" && params[i+1] == "5" && params[i+2] == "9" {
			return true
		}
	}
	for _, param := range params {
		if param == "91" {
			return true
		}
	}
	return false
}

// hasFaint 判断 SGR 参数里是否含 Faint 属性（2）。
func hasFaint(params []string) bool {
	for _, param := range params {
		if param == "2" {
			return true
		}
	}
	return false
}

// TestUnavailableMarkStyle U-04：`* ` 用 256 色 9（红）且不参与灰显。
func TestUnavailableMarkStyle(t *testing.T) {
	forceANSI256(t)
	mark := UnavailableMark()
	if got := stripSGR(mark); got != "* " {
		t.Fatalf("剥色后文案 = %q, want %q", got, "* ")
	}
	if !strings.Contains(mark, "\x1b[") {
		t.Fatalf("UnavailableMark 应含着色序列: %q", mark)
	}
	params := sgrParams(mark)
	if !hasANSIColor9(params) {
		t.Fatalf("UnavailableMark 未使用 256 色 9（红）: %q params=%v", mark, params)
	}
	if hasFaint(params) {
		t.Fatalf("`* ` 不参与灰显（U-04）: %q params=%v", mark, params)
	}
	if w := Width(stripSGR(mark)); w != 2 {
		t.Fatalf("`* ` 显示宽度 = %d, want 2", w)
	}
}

// TestFaintTextStyle U-04：正文灰显（Faint），宽度语义不变。
func TestFaintTextStyle(t *testing.T) {
	forceANSI256(t)
	const text = "缺少 7zz，请执行 pkg install 7zip"
	got := FaintText(text)
	if visible := stripSGR(got); visible != text {
		t.Fatalf("剥色后文本 = %q, want %q", visible, text)
	}
	if !strings.Contains(got, "\x1b[") {
		t.Fatalf("FaintText 应含着色序列: %q", got)
	}
	if params := sgrParams(got); !hasFaint(params) {
		t.Fatalf("FaintText 未使用 Faint 属性: %q params=%v", got, params)
	}
	if Width(stripSGR(got)) != Width(text) {
		t.Fatalf("FaintText 改变了显示宽度")
	}
}

// TestUnavailableLineComposition U-04 组合：红色 `* ` + 灰显正文，剥色后为纯文本，
// 且按「先截断后着色」的调用约定不超宽。
func TestUnavailableLineComposition(t *testing.T) {
	forceANSI256(t)
	reason := "未授权存储（先运行 termux-setup-storage）"
	line := UnavailableMark() + FaintText(reason)
	if got, want := stripSGR(line), "* "+reason; got != want {
		t.Fatalf("剥色后行 = %q, want %q", got, want)
	}
	if params := sgrParams(line); !hasANSIColor9(params) || !hasFaint(params) {
		t.Fatalf("组合行缺少 U-04 样式: %q params=%v", line, params)
	}

	// 调用方约定：先在纯文本上截断「不可用原因」，再拼红色 `* `、再对正文 Faint。
	for _, width := range []int{2, 4, 10, 40, 60} {
		body := TruncateEllipsis(reason, width-2)
		styled := UnavailableMark() + FaintText(body)
		visible := stripSGR(styled)
		if w := Width(visible); w > width {
			t.Fatalf("width=%d 着色后可见宽度 %d 超限: %q", width, w, visible)
		}
		if !strings.HasPrefix(visible, "* ") {
			t.Fatalf("width=%d 截断后应保留 `* ` 前缀: %q", width, visible)
		}
	}
	// width<2 连前缀都放不下：调用方应回退为纯省略号，本辅助不拼接 mark。
	if visible := stripSGR(FaintText(TruncateEllipsis(reason, 1))); Width(visible) > 1 {
		t.Fatalf("极窄 fallback 超宽: %q", visible)
	}
}
