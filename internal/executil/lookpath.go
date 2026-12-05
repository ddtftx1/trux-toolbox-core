// Package executil 提供 Termux/Android 上安全的可执行文件查找。
//
// 背景：Go 1.22 的 os/exec.LookPath 在 Linux 上通过 faccessat2(AT_EACCESS)
// 判断可执行位；部分 Android 内核的 seccomp 策略没有放行 faccessat2，
// 进程会直接收到 SIGSYS 并被杀死（本机 T616 实测）。这里改用 os.Stat +
// 权限位判断，完全不触发该 syscall。
//
// 与标准库的差异（有意为之）：
//   - PATH 搜索结果一律返回绝对路径：绝不把裸相对名交给 exec.Command，
//     否则 exec.Command 会再次调用标准库 LookPath（重新触发 faccessat2）。
//   - 权限判断基于 mode 位而非 Eaccess：不感知 ACL 与目录属主；二者不一致时
//     以本包为准（避免 Android SIGSYS 是本包存在的唯一理由）。
package executil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrNotFound 表示在 PATH 中找不到可执行文件。
var ErrNotFound = errors.New("executable file not found in $PATH")

// LookPath 在 PATH 中查找可执行文件。
//
// 含路径分隔符时只检查该路径（原样返回，允许显式相对路径，与 exec.LookPath 一致）；
// 否则遍历 PATH，找到可执行文件后返回其绝对路径。
func LookPath(file string) (string, error) {
	if strings.ContainsRune(file, os.PathSeparator) {
		return findExecutable(file)
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			// Unix shell 语义：空 PATH 元素等价于 "."
			dir = "."
		}
		candidate, err := findExecutable(filepath.Join(dir, file))
		if err != nil {
			continue
		}
		if filepath.IsAbs(candidate) {
			return candidate, nil
		}
		// 相对 PATH 元素：转换为绝对路径，避免调用方把裸相对名交给
		// exec.Command（那会触发标准库 LookPath → faccessat2 → SIGSYS）。
		abs, err := filepath.Abs(candidate)
		if err != nil {
			return "", fmt.Errorf("%w: %s", ErrNotFound, file)
		}
		return abs, nil
	}
	return "", fmt.Errorf("%w: %s", ErrNotFound, file)
}

// findExecutable 检查单个路径是否是带执行位的非目录普通文件（跟随符号链接）。
func findExecutable(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() || info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("%w: %s", ErrNotFound, path)
	}
	return path, nil
}
