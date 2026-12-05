// sanitize.go 提供面向终端的文本净化：外部来源（文件名、DNS 应答、日志、
// 附加包 manifest 等）进入 TUI 前必须经过 Sanitize，避免 ANSI/控制字符注入。
package ui

import "strings"

// Sanitize 去掉 C0/C1 控制字符与 ESC 序列起始符，并把换行/回车/制表符替换为空格。
//
// 该函数只处理终端控制字符，不改变可打印字符与宽字符；用于所有外部字符串在
// 拼入界面之前的统一净化。
func Sanitize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteRune(' ')
		case r == 0x1b, r < 0x20, r >= 0x7f && r < 0xa0:
			// ESC 与其余控制字符直接丢弃。
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SanitizeLines 对多行文本逐行净化后重新拼接（保留原有换行结构）。
func SanitizeLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = Sanitize(line)
	}
	return strings.Join(lines, "\n")
}
