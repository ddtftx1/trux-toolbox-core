// Package pkgmgr 封装 Termux 包管理器 `pkg` 的检测与安装调用（SPEC AR-05）。
//
// 职责边界：只负责「能不能装 / 装什么包 / 怎么执行并流式回显」，不处理 UI 状态。
// 安装命令固定为 `pkg install -y <pkg>`；非 Termux 环境（PATH 中无 pkg）返回
// ErrPkgUnavailable，由 UI 提示「非 Termux 环境，无法自动安装」。
package pkgmgr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
)

const (
	// pkgCommand 是 Termux 包管理器命令名。
	pkgCommand = "pkg"
	// InstallTimeout 是单次 pkg install 的超时（SPEC AR-05：300s）。
	InstallTimeout = 300 * time.Second
	// streamChunkSize 是流式回显的分块大小（分块读，避免一次性缓冲整段输出）。
	streamChunkSize = 4096
	// waitDelay 是 ctx 取消/进程退出后等待输出管道关闭的最长时间（防孙进程持有管道）。
	waitDelay = 5 * time.Second
)

var (
	// ErrPkgUnavailable 表示 PATH 中没有 pkg 命令（非 Termux 环境，无法自动安装）。
	ErrPkgUnavailable = errors.New(errPkgUnavailableMessage)
	// ErrInvalidPackage 表示包名为空或含空白/控制字符。
	ErrInvalidPackage = errors.New(errInvalidPackageMessage)
)

// Options 是包管理操作的依赖注入点。
type Options struct {
	// LookPath 是可执行文件查找；nil 时使用 executil.LookPath（Android 安全实现）。
	LookPath func(string) (string, error)
	// Run 是命令执行的测试注入点：返回合并后的 stdout+stderr。
	// nil 时用 exec.CommandContext 真实执行，并按块把输出实时写入 out。
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
}

// packageForTools 是工具名 → Termux 包名对照（SPEC AR-05 / ENV E-02）。
var packageForTools = map[string]string{
	"7zz":   "7zip", // 7-Zip 的包名是 7zip，不是 p7zip
	"7z":    "7zip",
	"unrar": "unrar", // 只能解压；rar 创建需要 rar 命令（AR-07）
	"tar":   "tar",
}

// lookPath 返回注入的 LookPath，缺省使用 executil.LookPath。
func lookPath(opts Options) func(string) (string, error) {
	if opts.LookPath != nil {
		return opts.LookPath
	}
	return executil.LookPath
}

// Available 报告当前环境是否存在 pkg 包管理器（Termux）。
func Available(opts Options) bool {
	_, err := lookPath(opts)(pkgCommand)
	return err == nil
}

// PackageFor 返回安装指定命令所需的 Termux 包名；未知工具返回 ok=false。
func PackageFor(tool string) (pkg string, ok bool) {
	pkg, ok = packageForTools[strings.TrimSpace(tool)]
	return pkg, ok
}

// Command 返回安装指定包的完整命令文本（供 UI 确认与失败提示展示）。
func Command(pkg string) string {
	return pkgCommand + " install -y " + pkg
}

// Install 执行 `pkg install -y <pkg>`，把 stdout+stderr 合流后按块写入 out。
//
// 超时 300s（父 ctx 的更短期限优先）；调用方取消 ctx（如用户 Esc）时尽快返回
// ctx 错误。pkg 不在 PATH 时返回 ErrPkgUnavailable；包名非法返回 ErrInvalidPackage。
func Install(ctx context.Context, opts Options, pkg string, out io.Writer) error {
	pkg = strings.TrimSpace(pkg)
	if !validPackageName(pkg) {
		return ErrInvalidPackage
	}
	if out == nil {
		out = io.Discard
	}
	bin, err := lookPath(opts)(pkgCommand)
	if err != nil {
		return ErrPkgUnavailable
	}
	installCtx, cancel := context.WithTimeout(ctx, InstallTimeout)
	defer cancel()
	args := []string{"install", "-y", pkg}

	if opts.Run != nil {
		data, runErr := opts.Run(installCtx, bin, args...)
		if len(data) > 0 {
			if writeErr := writeChunked(out, data); writeErr != nil {
				return writeErr
			}
		}
		return runErr
	}
	return runStreaming(installCtx, bin, args, out)
}

// validPackageName 校验包名：只允许常见的 Termux 包名字符（命令以参数数组
// 传递、不经 shell，但拒绝空格/元字符可避免把明显错误的输入交给包管理器）。
func validPackageName(pkg string) bool {
	if pkg == "" || len(pkg) > 128 {
		return false
	}
	for _, r := range pkg {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '+', r == '-', r == '.', r == '_':
		default:
			return false
		}
	}
	return true
}

// writeChunked 把 data 分块写入 out（保留流式语义并验证分块写入）。
func writeChunked(out io.Writer, data []byte) error {
	for len(data) > 0 {
		size := streamChunkSize
		if len(data) < size {
			size = len(data)
		}
		if _, err := out.Write(data[:size]); err != nil {
			return err
		}
		data = data[size:]
	}
	return nil
}

// runStreaming 真实执行命令，用 io.Pipe 把 stdout+stderr 合流后分块写入 out。
func runStreaming(ctx context.Context, bin string, args []string, out io.Writer) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = waitDelay
	reader, writer := io.Pipe()
	cmd.Stdout = writer
	cmd.Stderr = writer
	startErr := cmd.Start()
	// Linux/Android 上脚本刚写完就被执行时可能短暂返回 ETXTBSY；
	// pkg 是普通可执行文件，不会出现该错误，这里只做短重试兜底。
	for attempt := 0; attempt < 3 && errors.Is(startErr, syscall.ETXTBSY); attempt++ {
		time.Sleep(20 * time.Millisecond)
		startErr = cmd.Start()
	}
	if startErr != nil {
		_ = writer.Close()
		_ = reader.Close()
		return fmt.Errorf(installStartFailedFormat, startErr)
	}

	copyErr := make(chan error, 1)
	go func() {
		// defer Close(reader) 在 out.Write 失败时也会关闭读端，让 cmd 的输出
		// 拷贝 goroutine 尽快结束，避免 Wait 死锁。
		defer reader.Close()
		buf := make([]byte, streamChunkSize)
		for {
			n, err := reader.Read(buf)
			if n > 0 {
				if _, writeErr := out.Write(buf[:n]); writeErr != nil {
					copyErr <- writeErr
					return
				}
			}
			if err != nil {
				copyErr <- nil
				return
			}
		}
	}()

	waitErr := cmd.Wait()
	_ = writer.Close()
	if err := <-copyErr; err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return waitErr
}
