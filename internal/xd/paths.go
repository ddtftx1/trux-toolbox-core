// paths.go 负责压缩包/压缩源/目标/输出路径的展开、默认值推导与校验（SPEC XD-04）。
package xd

import (
	"errors"
	"io/fs"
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

// defaultCompressOutput 返回压缩源的默认输出路径：源同目录 + basename + 格式扩展名。
func defaultCompressOutput(source string, format compressFormat) string {
	return filepath.Join(filepath.Dir(source), filepath.Base(source)+format.ext)
}

// resolveCompressSource 展开压缩源路径；返回空串时 errText 为红字文案。
func (m *Model) resolveCompressSource(raw string) (string, string) {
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

// validateCompressSource 校验压缩源：必须存在、不是符号链接、是普通文件或目录、且可读。
func validateCompressSource(path string) string {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errSourceNotExist
		}
		return errSourceNotExist
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errSourceSymlink
	}
	switch {
	case info.IsDir():
		if _, readErr := os.ReadDir(path); readErr != nil {
			return errSourceNotReadable
		}
	case info.Mode().IsRegular():
		file, openErr := os.Open(path)
		if openErr != nil {
			return errSourceNotReadable
		}
		_ = file.Close()
	default:
		return errSourceNotFile
	}
	return ""
}

// resolveCompressOutput 展开并规范化输出路径：空/NUL/目录路径报错，缺扩展名时按所选格式补；
// 扩展名决定实际格式（SPEC XC-03）：无法识别报错；与所选不同时返回提示并按扩展名执行，
// 但该格式的工具不可用时拒绝。
func (m *Model) resolveCompressOutput(raw string, selected compressFormat) (string, string, string) {
	value := strings.TrimSpace(raw)
	switch {
	case value == "":
		return "", "", errOutputEmpty
	case strings.ContainsRune(value, 0):
		return "", "", errPathInvalidChar
	case strings.HasSuffix(value, string(filepath.Separator)):
		return "", "", errOutputIsDir
	}
	path := m.expandPath(value)
	// 缺扩展名时按所选格式自动补（例如 "a" → "a.zip"）。
	if filepath.Ext(path) == "" {
		path += selected.ext
	}
	// rar 只能解压、不能压缩（AR-07）：压缩输出用 .rar 扩展名直接拒绝。
	if archive.DetectFormat(path) == archive.Rar {
		return "", "", errOutputRarUnsupported
	}
	// 扩展名决定实际执行格式（M8/XC-03）：附加包格式优先按最长后缀匹配，其次内置。
	spec, ok := m.detectPackExecution(path)
	if !ok {
		return "", "", errOutputExtUnknown
	}
	notice := ""
	if !m.sameCompressTarget(selected, spec) {
		notice = sprintf(compressByExtFormat, specPrimaryExt(spec))
	}
	// 内置格式仍沿用 AR-05 工具可用性校验；附加包格式始终可用（M8）。
	if spec.Owner == "" {
		actualFormat := m.compressFormatFor(formatForSpecName(spec.Name))
		if actualFormat.tool != "" && !actualFormat.available {
			return "", "", compressUnavailableText(actualFormat.tool, actualFormat.pkg)
		}
	}
	return path, notice, ""
}

// sameCompressTarget 判断「当前所选格式」与「输出扩展名命中的格式」是否同一目标。
func (m *Model) sameCompressTarget(selected compressFormat, spec archive.FormatSpec) bool {
	if selected.provider || spec.Owner != "" {
		return selected.provider && spec.Owner != "" &&
			selected.owner == spec.Owner &&
			normalizeExt(selected.ext) == specPrimaryExt(spec)
	}
	return selected.format == formatForSpecName(spec.Name)
}

// dirWritable 判断目录可写：在目录内创建并删除一个临时探针文件。
func dirWritable(dir string) bool {
	probe, err := os.CreateTemp(dir, ".trux-xd-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

// isWithinDir 报告 child 是否位于 parent 目录内部（child==parent 返回 false）。
func isWithinDir(parent, child string) bool {
	parentAbs, err := filepath.Abs(parent)
	if err != nil {
		return false
	}
	childAbs, err := filepath.Abs(child)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(parentAbs, childAbs)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
