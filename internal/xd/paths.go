// paths.go 负责压缩包路径/目标路径的展开与默认目录推导（SPEC XD-04）。
package xd

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
)

// resolveHome 返回 ~ 展开使用的主目录：优先 Options.HomeDir，其次 os.UserHomeDir。
func (m *Model) resolveHome() string {
	if m.opts.HomeDir != "" {
		return m.opts.HomeDir
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return ""
}

// expandPath 展开 ~ 与相对路径（与文件管理器位置屏语义一致）。
func (m *Model) expandPath(value string) string {
	home := m.resolveHome()
	switch {
	case value == "~":
		if home == "" {
			return value
		}
		return home
	case strings.HasPrefix(value, "~/"):
		if home == "" {
			return value
		}
		return filepath.Join(home, value[2:])
	case filepath.IsAbs(value):
		return filepath.Clean(value)
	default:
		return filepath.Join(home, value)
	}
}

// resolveArchivePath 把用户输入展开成压缩包路径；返回空串时 errText 是可直接展示的红字文案。
func (m *Model) resolveArchivePath(raw string) (string, string) {
	value := strings.TrimSpace(raw)
	switch {
	case value == "":
		return "", errPathEmpty
	case strings.ContainsRune(value, 0):
		return "", errPathInvalidChar
	default:
		return m.expandPath(value), ""
	}
}

// resolveTargetPath 把用户输入展开成解压目标路径；返回空串时 errText 是可直接展示的红字文案。
func (m *Model) resolveTargetPath(raw string) (string, string) {
	value := strings.TrimSpace(raw)
	switch {
	case value == "":
		return "", errTargetEmpty
	case strings.ContainsRune(value, 0):
		return "", errPathInvalidChar
	default:
		return m.expandPath(value), ""
	}
}

// defaultTargetDir 返回压缩包同目录下的同名子目录（去掉归档扩展名，SPEC XD-04）：
// .tar.gz 去两段，.7z/.zip/.rar（以及 .tgz）各去一段。
func defaultTargetDir(archivePath string) string {
	dir := filepath.Dir(archivePath)
	base := filepath.Base(archivePath)
	lower := strings.ToLower(base)

	var stem string
	switch {
	case strings.HasSuffix(lower, ".tar.gz"):
		stem = base[:len(base)-len(".tar.gz")]
	case archive.DetectFormat(archivePath) == archive.TarGz:
		// .tgz：去一段。
		stem = strings.TrimSuffix(base, filepath.Ext(base))
	default:
		stem = strings.TrimSuffix(base, filepath.Ext(base))
	}

	stem = strings.TrimSpace(stem)
	if stem == "" || stem == "." || stem == ".." {
		stem = fallbackTargetName
	}
	return filepath.Join(dir, stem)
}
