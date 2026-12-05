// qr_test.go 覆盖 SPEC AB-04 的二维码渲染：黄金样本、尺寸、字符集与超长回退。
package donate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// goldenPath 是 M10 提供的 qrterminal v3 黄金样本。
func goldenPath() string {
	return filepath.Join("..", "..", "prompts", "testdata", "qr-golden-wxp.txt")
}

// qrGoldenPayload 是黄金样本对应的 payload（SPEC AB-04）。
const qrGoldenPayload = "wxp://f2f0K3vmer28NF-_9cz0wK5UGDLGjk_Lydimm_16d0SWPIE"

// TestRenderQRGolden 与 qrterminal v3.2.1 实际输出逐字符相等。
func TestRenderQRGolden(t *testing.T) {
	raw, err := os.ReadFile(goldenPath())
	if err != nil {
		t.Fatalf("读取黄金样本失败: %v", err)
	}
	want := strings.TrimSuffix(string(raw), "\n")
	got, err := RenderQR(qrGoldenPayload)
	if err != nil {
		t.Fatalf("RenderQR 失败: %v", err)
	}
	if got == want {
		return
	}
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	t.Fatalf("QR 输出与黄金样本不一致：got %d 行 / want %d 行；首个差异：%s",
		len(gotLines), len(wantLines), firstLineDiff(gotLines, wantLines))
}

// firstLineDiff 返回首个不同的行索引描述。
func firstLineDiff(got, want []string) string {
	for i := 0; i < len(got) && i < len(want); i++ {
		if got[i] != want[i] {
			return "第 " + itoa(i+1) + " 行\ngot : " + got[i] + "\nwant: " + want[i]
		}
	}
	return "长度不同"
}

// itoa 是测试内的简单十进制转换（避免额外 import）。
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 4)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// TestRenderQRDimensionsAndCharset 验证黄金 payload 输出 37 列 × 19 行、
// 字符仅限半块四字符、无 ANSI。
func TestRenderQRDimensionsAndCharset(t *testing.T) {
	output, err := RenderQR(qrGoldenPayload)
	if err != nil {
		t.Fatalf("RenderQR 失败: %v", err)
	}
	if strings.Contains(output, "\x1b") {
		t.Fatalf("输出不得含 ANSI: %q", output)
	}
	lines := strings.Split(output, "\n")
	if len(lines) != 19 {
		t.Fatalf("行数 = %d, want 19", len(lines))
	}
	allowed := map[rune]bool{' ': true, '▀': true, '▄': true, '█': true}
	for index, line := range lines {
		if width := utf8.RuneCountInString(line); width != 37 {
			t.Fatalf("第 %d 行宽度 = %d, want 37", index+1, width)
		}
		for _, r := range line {
			if !allowed[r] {
				t.Fatalf("第 %d 行出现非法字符 %q", index+1, r)
			}
		}
	}
}

// TestRenderQRSmallPayloadCharset 其它 payload 也必须是无 ANSI 的半块字符。
func TestRenderQRSmallPayloadCharset(t *testing.T) {
	output, err := RenderQR("https://example.com/donate")
	if err != nil {
		t.Fatalf("RenderQR 失败: %v", err)
	}
	if strings.Contains(output, "\x1b") {
		t.Fatalf("输出不得含 ANSI")
	}
	lines := strings.Split(output, "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatalf("输出为空")
	}
	for _, line := range lines {
		for _, r := range line {
			switch r {
			case ' ', '▀', '▄', '█':
			default:
				t.Fatalf("非法字符 %q", r)
			}
		}
	}
}

// TestRenderQRTooLarge 超长 payload（version 10+，57 模块起）返回 ErrQRTooLarge。
func TestRenderQRTooLarge(t *testing.T) {
	for _, payload := range []string{
		strings.Repeat("A", 1000), // 模块数明显超过 57
		strings.Repeat("A", 6000), // 编码器直接报 text too long
	} {
		output, err := RenderQR(payload)
		if !errors.Is(err, ErrQRTooLarge) {
			t.Fatalf("payload 长度 %d：错误 = %v, want ErrQRTooLarge", len(payload), err)
		}
		if output != "" {
			t.Fatalf("超长 payload 不应输出内容，得到 %q", output)
		}
	}
}
