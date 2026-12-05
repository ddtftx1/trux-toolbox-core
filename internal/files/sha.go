// sha.go 实现 SHA-256 输入校验与比对（FD-04）。
package files

import (
	"errors"
	"strings"
)

// errSHAInvalid 表示输入不是合法的 SHA-256 十六进制串。
var errSHAInvalid = errors.New(shaInvalidMsg)

// ValidateSHA256Input 校验用户输入的 SHA-256：恰好 64 个十六进制字符。
//
// 先 TrimSpace 再校验长度：终端粘贴常带首尾空格/换行，不能因此误报
// 「不是有效的 SHA-256」（FD-04）。
func ValidateSHA256Input(value string) error {
	value = strings.TrimSpace(value)
	if len(value) != 64 {
		return errSHAInvalid
	}
	for _, r := range value {
		if !isHexRune(r) {
			return errSHAInvalid
		}
	}
	return nil
}

// SHA256Matches 比较目标值与实际值（大小写不敏感）。
func SHA256Matches(expected, actual string) bool {
	return strings.EqualFold(strings.TrimSpace(expected), actual)
}

// isHexRune 判断 rune 是否为十六进制字符。
func isHexRune(r rune) bool {
	switch {
	case r >= '0' && r <= '9':
		return true
	case r >= 'a' && r <= 'f':
		return true
	case r >= 'A' && r <= 'F':
		return true
	default:
		return false
	}
}
