// paths.go 负责主目录解析、默认下载目录回退（DL-04）、URL 文件名与冲突避让。
package download

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// defaultFileName 是 URL 无法给出文件名时使用的兜底名。
const defaultFileName = "download"

// ResolveHomeDir 返回主目录；home 为空时取 os.UserHomeDir()。
func ResolveHomeDir(home string) (string, error) {
	if strings.TrimSpace(home) != "" {
		return home, nil
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf(errHomeDirText, err)
	}
	return dir, nil
}

// DefaultDownloadDir 返回默认下载目录与是否回退（DL-04）：
// 优先 <home>/storage/downloads，不可写时回退 <home>/ 并由 UI 提示未授权存储。
func DefaultDownloadDir(home string) (string, bool) {
	candidate := filepath.Join(home, "storage", "downloads")
	if isWritableDir(candidate) {
		return candidate, false
	}
	return home, true
}

// isWritableDir 判断目录存在且可写（ENV E-03：不能假设 ~/storage 存在）。
func isWritableDir(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	probe, err := os.CreateTemp(dir, ".trux-write-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

// parseDownloadURL 校验并解析 http/https 下载链接。
func parseDownloadURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New(errInvalidURLText)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return nil, errors.New(errInvalidURLText)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New(errUnsupportedSchemeText)
	}
	return parsed, nil
}

// FilenameFromURL 从 URL 推导安全的本地文件名；无法推导时返回 defaultFileName。
func FilenameFromURL(raw string) (string, error) {
	parsed, err := parseDownloadURL(raw)
	if err != nil {
		return "", err
	}
	if parsed.Path == "" || strings.HasSuffix(parsed.Path, "/") {
		return defaultFileName, nil
	}
	name := path.Base(parsed.Path)
	name = sanitizeFilename(name)
	if name == "" || name == "." || name == ".." || name == string(filepath.Separator) {
		return defaultFileName, nil
	}
	return name, nil
}

// sanitizeFilename 去掉路径分隔符与控制字符，避免写出目录之外或非法文件名。
func sanitizeFilename(name string) string {
	var builder strings.Builder
	for _, r := range name {
		switch {
		case r == '/' || r == '\\' || r == 0:
			continue
		case r < 0x20 || r == 0x7F:
			continue
		default:
			builder.WriteRune(r)
		}
	}
	return strings.TrimSpace(builder.String())
}

// uniqueDest 返回不冲突的目标路径；冲突时在扩展名前加「 (n)」。
//
// reserved 是引擎维护的「已被任务占用」路径集合（dest -> taskID）；属于 ownerID
// 自己的占用不算冲突。已存在的同名文件、`<dest>.truxpart`、`<dest>.truxmeta`
// 都视为冲突，避免新任务抢用其他任务的续传文件（DL-02）。
func uniqueDest(dir, name string, reserved map[string]string, ownerID string) string {
	candidate := func(candidateName string) (string, bool) {
		dest := filepath.Join(dir, candidateName)
		if reserved != nil {
			if holder, ok := reserved[dest]; ok && holder != ownerID {
				return "", false
			}
		}
		if pathExists(dest) || pathExists(partPath(dest)) || pathExists(metaPath(dest)) {
			return "", false
		}
		return dest, true
	}
	if dest, ok := candidate(name); ok {
		return dest
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for index := 1; ; index++ {
		if dest, ok := candidate(fmt.Sprintf("%s (%d)%s", base, index, ext)); ok {
			return dest
		}
	}
}

// pathExists 判断路径是否存在（含目录）。
func pathExists(target string) bool {
	_, err := os.Stat(target)
	return err == nil
}

// fileSize 返回文件大小与是否存在。
func fileSize(target string) (int64, bool) {
	info, err := os.Stat(target)
	if err != nil {
		return 0, false
	}
	return info.Size(), true
}
