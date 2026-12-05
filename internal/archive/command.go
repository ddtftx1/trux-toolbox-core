// command.go 通过子进程调用 7zz / unrar / tar 解压（SPEC AR-04 / AR-05）。
//
// 只允许 exec，不静态链接、不复制任何第三方解压代码（AGENTS A-06）。
package archive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
)

const (
	// 可执行文件名与对应 Termux 包名（ENV E-02：7z 的包名是 7zip，不是 p7zip）。
	tool7z    = "7zz"
	pkg7z     = "7zip"
	toolUnrar = "unrar"
	pkgUnrar  = "unrar"
	toolTar   = "tar"
	pkgTar    = "tar"
	toolRar   = "rar"
	pkgRar    = "rar"

	// maxLogLineBytes 是单行日志缓冲上限，超出直接截断成一行输出，防止输出撑爆内存。
	maxLogLineBytes = 64 * 1024
)

// lookPath 是 Termux 安全的可执行文件查找（避免 faccessat2 触发 SIGSYS），
// 测试用它模拟「工具未安装」（TestMissingToolError）。
var lookPath = executil.LookPath

// toolSpec 描述一个外部解压工具。
type toolSpec struct {
	// tool 是可执行文件名，例如 7zz。
	tool string
	// pkg 是缺失时提示安装的 Termux 包名（AR-05）。
	pkg string
	// args 生成参数；dst 为绝对目标目录，src 为归档路径。
	args func(src, dst string) []string
}

var (
	// spec7z：7zz x -y -o<dst> <src>（M2 第 3 节）。
	spec7z = toolSpec{
		tool: tool7z,
		pkg:  pkg7z,
		args: func(src, dst string) []string {
			return []string{"x", "-y", "-o" + dst, archivePathArg(src)}
		},
	}
	// specRar：unrar x -y -o+ <src> <dst>/（M2 第 3 节）。
	specRar = toolSpec{
		tool: toolUnrar,
		pkg:  pkgUnrar,
		args: func(src, dst string) []string {
			return []string{"x", "-y", "-o+", archivePathArg(src), dst + string(filepath.Separator)}
		},
	}
	// specTarGz：tar -xzf <src> -C <dst>（M2 第 3 节）。
	specTarGz = toolSpec{
		tool: toolTar,
		pkg:  pkgTar,
		args: func(src, dst string) []string {
			return []string{"-xzf", archivePathArg(src), "-C", dst}
		},
	}
)

// archivePathArg 让以 "-" 开头的相对归档路径不会被外部工具当成选项。
//
// 绝对路径（UI 的常规输入）原样返回；相对路径若以 "-" 开头则前置 "./"。
func archivePathArg(src string) string {
	if filepath.IsAbs(src) {
		return src
	}
	if strings.HasPrefix(src, "-") {
		return "." + string(filepath.Separator) + src
	}
	return src
}

// lookupTool 检查外部工具是否存在，返回可执行文件路径；缺失时返回 ErrToolMissing（AR-05）。
//
// 只有「确实找不到」才返回 ErrToolMissing；权限等其它失败返回普通错误，
// 避免误导用户去 pkg install（A-11）。
func lookupTool(spec toolSpec) (string, error) {
	bin, err := lookPath(spec.tool)
	if err == nil {
		return bin, nil
	}
	if errors.Is(err, executil.ErrNotFound) || errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return "", ErrToolMissing{Tool: spec.tool, Pkg: spec.pkg}
	}
	return "", fmt.Errorf(toolLookupFailedFormat, spec.tool, err)
}

// extractExternal 先确认工具存在，再以子进程解压；缺失时返回 ErrToolMissing。
func extractExternal(ctx context.Context, src, dst string, spec toolSpec, opts Options) error {
	bin, err := lookupTool(spec)
	if err != nil {
		return err
	}
	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return fmt.Errorf(resolvePathFailedFormat, err)
	}
	if err := os.MkdirAll(dstAbs, defaultDirMode); err != nil {
		return fmt.Errorf(createDirFailedFormat, dstAbs, err)
	}

	cmd := exec.CommandContext(ctx, bin, spec.args(src, dstAbs)...)
	configureProcess(cmd)
	lines := newLineWriter(opts.Log)
	cmd.Stdout = lines
	cmd.Stderr = lines
	// 外部工具无法给出可靠的条目总数：total=0 表示未知（M2 第 3 节）。
	reportProgress(opts.Progress, 0, 0)
	runErr := cmd.Run()
	lines.Flush()
	if runErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf(externalFailedFormat, spec.tool, runErr)
	}
	return nil
}

// lineWriter 把外部工具输出按行交给日志回调。
//
// exec 会为 stdout / stderr 各起一个拷贝 goroutine，可能并发调用 Write，故加锁。
type lineWriter struct {
	mu  sync.Mutex
	log func(line string)
	buf []byte
}

// newLineWriter 创建行写入器；log 可为 nil（此时只消费输出，不回调）。
func newLineWriter(log func(line string)) *lineWriter {
	return &lineWriter{log: log}
}

// Write 累积字节并在换行处回调，返回 len(p)（不把日志回调的失败当作命令失败）。
func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		w.emit(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
	}
	if len(w.buf) > maxLogLineBytes {
		w.emit(string(w.buf))
		w.buf = nil
	}
	return len(p), nil
}

// Flush 输出最后一段没有换行结尾的残留内容。
func (w *lineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 {
		w.emit(string(w.buf))
		w.buf = nil
	}
}

// emit 去掉行尾 \r 后回调；空行不回调。
func (w *lineWriter) emit(line string) {
	if w.log == nil {
		return
	}
	line = strings.TrimSuffix(line, "\r")
	if line == "" {
		return
	}
	w.log(line)
}
