// name.go 实现新建/重命名时的名称校验（FM-09, FD-05）。
package files

import (
	"errors"
	"strings"
)

// maxNameBytes 是 Linux 单层文件名的最大字节数。
const maxNameBytes = 255

// 名称校验错误；文案统一来自 strings.go（C-04）。
var (
	errNameEmpty     = errors.New(nameEmptyMsg)
	errNameNUL       = errors.New(nameNULMsg)
	errNameSlash     = errors.New(nameSlashMsg)
	errNameDot       = errors.New(nameDotMsg)
	errNameTooLong   = errors.New(nameTooLongMsg)
	errNameConflict  = errors.New(errNameConflictMsg)
	errUnsupported   = errors.New(errUnsupportedMsg)
	errPasteIntoSelf = errors.New(errPasteIntoSelfMsg)
)

// ParseName 校验用户输入的文件/目录名，返回可用的名称。
//
// 拒绝：空、含 NUL、含 "/"、"." 或 ".."、超过 255 字节（FM-09）。
func ParseName(name string) (string, error) {
	switch {
	case name == "":
		return "", errNameEmpty
	case strings.ContainsRune(name, 0):
		return "", errNameNUL
	case strings.Contains(name, "/"):
		return "", errNameSlash
	case name == "." || name == "..":
		return "", errNameDot
	case len(name) > maxNameBytes:
		return "", errNameTooLong
	}
	return name, nil
}
