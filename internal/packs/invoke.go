// invoke.go 负责构造并执行附加包子进程：JSON 请求走 stdin，超时 SIGTERM/SIGKILL（PK-02/PK-13/PK-14）。
package packs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	// killGrace 是发出 SIGTERM 后等待进程退出的时间，超时后由 exec 兜底 SIGKILL（PK-13）。
	killGrace = 5 * time.Second
	// MaxStderrTailLines 是错误屏保留的 stderr 尾部行数（PK-14）。
	MaxStderrTailLines = 20
)

// ErrTimeout 表示附加包调用在超时时间内没有结束（errors.Is 可判定）。
var ErrTimeout = errors.New(timeoutText)

// NewCommand 构造一个可交给 bubbletea tea.ExecProcess 执行的命令（PK-02）。
//
// 机制说明（对应 M5 提示词的方案 A）：
//   - 子进程 stdin 是一个只含「一行请求 JSON」的 Reader：os/exec 负责把它写入管道，
//     写完后关闭写端，子进程读完这一行立即看到 EOF，不会挂住等待输入；
//   - 子进程 stdout 直通终端，同时按「只留尾部、最多 4 MiB」捕获（output.go），
//     供命令结束后用 ParseResult 读结果行；
//   - stderr 直通终端，实时可见，同样限长捕获；
//   - ctx 叠加 manifest 的 timeout_sec：到点先 SIGTERM，killGrace 后由 exec 兜底 SIGKILL。
//
// 重要：命令结束后必须调用 Release(cmd) 释放 manifest 超时定时器/context，并取回限长
// 捕获结果（Release 会把被截断时保留的尾部补写回 out/stderrOut，保持旧调用方兼容）。
// 不调用 Release 会让定时器与捕获状态滞留到 timeout_sec 到点为止。
//
// 典型用法：
//
//	var captured bytes.Buffer
//	cmd, err := packs.NewCommand(ctx, pkg, req, &captured)
//	// 在 tea.ExecProcess 的 callback 里：
//	//   cap := packs.Release(cmd)
//	//   fmt.Println(cap.StdoutTruncated) // 是否发生截断
//	//   resp, perr := packs.ParseResult(captured.String())
//
// 需要在错误屏展示 stderr 尾部（PK-14）时用 NewCommandWithStderr；
// 非交互/测试场景直接用 Invoke。
func NewCommand(ctx context.Context, pkg Package, req Request, out io.Writer) (*exec.Cmd, error) {
	return newCommand(ctx, pkg, req, out, nil)
}

// NewCommandWithStderr 与 NewCommand 相同，但额外把子进程 stderr tee 一份到 stderrOut，
// 以便命令结束后用 StderrTail 展示 PK-14 要求的 stderr 尾部。
//
// stderr 仍然直通终端；stderrOut 传 nil 时等价于 NewCommand。
// 典型用法（错误屏带 stderr 尾部）：
//
//	var stdoutBuf, stderrBuf bytes.Buffer
//	cmd, err := packs.NewCommandWithStderr(ctx, pkg, req, &stdoutBuf, &stderrBuf)
//	// tea.ExecProcess 的 callback 里：
//	//   resp, perr := packs.ParseResult(stdoutBuf.String())
//	//   tail := packs.StderrTail(stderrBuf.String())
func NewCommandWithStderr(ctx context.Context, pkg Package, req Request, out, stderrOut io.Writer) (*exec.Cmd, error) {
	return newCommand(ctx, pkg, req, out, stderrOut)
}

// newCommand 是 NewCommand/NewCommandWithStderr 的公共实现。
func newCommand(ctx context.Context, pkg Package, req Request, out, stderrOut io.Writer) (*exec.Cmd, error) {
	runCtx, stop := boundedContext(ctx, pkg)
	// 终端保留完整交互输出；captureWriter 只留尾部并限长，防止附加包刷屏拖垮主包（PK-05）。
	stdoutCapture := newCaptureWriter(maxCapturedOutputBytes, out)
	stderrCapture := newCaptureWriter(maxCapturedOutputBytes, stderrOut)
	cmd, err := buildCommand(
		runCtx,
		pkg,
		req,
		io.MultiWriter(commandStdout, stdoutCapture),
		io.MultiWriter(commandStderr, stderrCapture),
	)
	if err != nil {
		stop()
		return nil, err
	}
	commandCaptures.Store(cmd, &commandCapture{
		stop:   stop,
		stdout: stdoutCapture,
		stderr: stderrCapture,
		out:    out,
		errOut: stderrOut,
	})
	return cmd, nil
}

// Invoke 以管道 stdio 同步执行附加包，直到拿到结果行、进程失败或超时。
//
// 返回解析后的 Response、stderr 尾部（最多 20 行）与错误。错误语义：
//   - 超时：errors.Is(err, ErrTimeout)；
//   - 有结果行：认为协议完成，返回 Response 和 nil（即使子进程退出码非 0，
//     PK-14 只把「非 0 退出且无结果行」视为崩溃）；
//   - 无结果行但子进程非 0 退出：错误中含退出原因与 stderr 尾部（PK-14）；
//   - 无结果行且子进程正常退出：errors.Is(err, ErrNoResult)。
//
// stdout/stderr 都只保留尾部（上限 4 MiB）。发生截断时，stderr 尾部会追加
// 「输出已截断」提示，解析错误也会带上该提示。
//
// Invoke 不提供真实 TTY，供测试与非交互场景使用；交互式调用请用 NewCommand。
func Invoke(ctx context.Context, pkg Package, req Request) (Response, string, error) {
	stdoutCapture := newCaptureWriter(maxCapturedOutputBytes, nil)
	stderrCapture := newCaptureWriter(maxCapturedOutputBytes, nil)

	runCtx, stop := boundedContext(ctx, pkg)
	cmd, err := buildCommand(runCtx, pkg, req, stdoutCapture, stderrCapture)
	if err != nil {
		stop()
		return Response{}, "", err
	}

	runErr := cmd.Run()
	// stop 返回 true 表示 manifest 超时的定时器已经触发；无论结果如何都要释放 context。
	timedOut := stop()
	truncated := stdoutCapture.Truncated() || stderrCapture.Truncated()
	stderrTail := tailLines(stderrCapture.String(), MaxStderrTailLines)
	if truncated {
		stderrTail = appendTruncationNotice(stderrTail)
	}

	switch {
	case timedOut || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return Response{}, stderrTail, newTimeoutError(stderrTail)
	case ctx.Err() != nil:
		return Response{}, stderrTail, newCanceledError(stderrTail)
	}

	resp, parseErr := ParseResult(stdoutCapture.String())
	if parseErr != nil {
		if runErr != nil {
			return Response{}, stderrTail, newCrashError(runErr, stderrTail)
		}
		if truncated {
			// 保留 errors.Is 语义（例如 ErrNoResult），同时明确告知输出被截断。
			return Response{}, stderrTail, fmt.Errorf("%w（%s）", parseErr, outputTruncatedText)
		}
		return Response{}, stderrTail, parseErr
	}
	return resp, stderrTail, nil
}

// boundedContext 在调用方 ctx 之上叠加 manifest 超时（timeout_sec，默认 30s）。
//
// 返回的 stop 必须且只能调用一次：停止定时器并释放 context，
// 返回值表示超时定时器是否已触发（即是否由 manifest 超时导致调用结束）。
func boundedContext(ctx context.Context, pkg Package) (context.Context, func() bool) {
	timeout := pkg.Timeout()
	if timeout <= 0 {
		return ctx, func() bool { return false }
	}

	runCtx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(timeout, cancel)
	stop := func() bool {
		fired := !timer.Stop()
		cancel()
		return fired
	}
	return runCtx, stop
}

// buildCommand 装配子进程：入口、参数、工作目录、stdio、超时信号策略。
func buildCommand(ctx context.Context, pkg Package, req Request, stdout, stderr io.Writer) (*exec.Cmd, error) {
	if pkg.Unavailable {
		return nil, newUnavailableError(pkg.Missing)
	}
	entry := pkg.EntryPath()
	if entry == "" {
		return nil, errors.New(missingEntryText)
	}
	requestLine, err := encodeRequestLine(req)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, entry, pkg.Args...)
	cmd.Dir = pkg.Dir
	// 请求只有一行；bytes.Reader 读完后由 os/exec 关闭 stdin 写端，子进程读到 EOF。
	cmd.Stdin = bytes.NewReader(requestLine)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	// PK-13：ctx 结束后先发 SIGTERM；若进程在 WaitDelay 内仍未退出，
	// os/exec 会自动补发 SIGKILL（见 (*Cmd).watchCtx），无需自行等待。
	cmd.Cancel = func() error { return signalTerm(cmd) }
	cmd.WaitDelay = killGrace
	return cmd, nil
}

// signalTerm 向子进程发送 SIGTERM；进程已结束时返回 os.ErrProcessDone，
// 由 os/exec 按「正常的取消竞态」处理，不额外报错。
func signalTerm(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	return cmd.Process.Signal(syscall.SIGTERM)
}

// StderrTail 返回 text 末尾最多 MaxStderrTailLines 行，供错误屏展示 stderr 尾部（PK-14）。
func StderrTail(text string) string {
	return tailLines(text, MaxStderrTailLines)
}

// tailLines 返回 text 末尾最多 n 行，用于错误信息里的 stderr 尾部（PK-14）。
func tailLines(text string, n int) string {
	trimmed := strings.TrimRight(text, "\r\n")
	if strings.TrimSpace(trimmed) == "" || n <= 0 {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// newTimeoutError 组装超时错误，附带可用的 stderr 尾部。
func newTimeoutError(stderrTail string) error {
	if stderrTail == "" {
		return ErrTimeout
	}
	return fmt.Errorf("%w\n%s", ErrTimeout, stderrTailBlock(stderrTail))
}

// newCanceledError 组装调用方主动取消（非超时）的错误。
func newCanceledError(stderrTail string) error {
	if stderrTail == "" {
		return errors.New(canceledText)
	}
	return fmt.Errorf("%s\n%s", canceledText, stderrTailBlock(stderrTail))
}

// newCrashError 组装 PK-14 崩溃错误：退出原因 + stderr 尾部。
func newCrashError(runErr error, stderrTail string) error {
	if stderrTail == "" {
		return fmt.Errorf(crashErrorFormat, runErr)
	}
	return fmt.Errorf(crashErrorTailFormat, runErr, MaxStderrTailLines, stderrTail)
}

// newUnavailableError 组装「缺少 requires」错误。
func newUnavailableError(missing []string) error {
	return fmt.Errorf(unavailableFormat, strings.Join(missing, missingCommandsSeparator))
}

// stderrTailBlock 渲染 stderr 尾部小节。
func stderrTailBlock(stderrTail string) string {
	return fmt.Sprintf(stderrTailFormat, MaxStderrTailLines, stderrTail)
}
