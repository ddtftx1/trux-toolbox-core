// format.go 实现归档格式识别（SPEC AR-01 / M2 第 1 节）。
package archive

import (
	"path/filepath"
	"strings"
)

// Format 是归档格式。
type Format int

// 本包支持的归档格式；Unknown 表示不是归档文件，UI 不应进入解压流程（FM-04 第 5 类）。
const (
	Unknown Format = iota
	SevenZ
	Zip
	Rar
	TarGz
)

// String 返回格式的展示名（供列表与详情页显示）。
func (f Format) String() string {
	switch f {
	case SevenZ:
		return formatNameSevenZ
	case Zip:
		return formatNameZip
	case Rar:
		return formatNameRar
	case TarGz:
		return formatNameTarGz
	default:
		return formatNameUnknown
	}
}

// DetectFormat 按扩展名识别格式，不做 magic 嗅探（M2 第 1 节：手机端读大文件头没必要）。
//
// 大小写不敏感；无法识别返回 Unknown。
func DetectFormat(path string) Format {
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		return TarGz
	}
	switch filepath.Ext(lower) {
	case ".7z":
		return SevenZ
	case ".zip":
		return Zip
	case ".rar":
		return Rar
	default:
		return Unknown
	}
}
