// output.go 负责附加包子进程输出的限长捕获、命令生命周期登记与 Release。
//
// 背景：附加包可以往 stdout/stderr 自由输出（甚至刷屏）。主包只需要「最后一行 JSON」
// 与「stderr 尾部 20 行」，不能把子进程的全部输出无上限留在内存里，否则一个出错的
// 附加包就能把主 TUI 拖到 OOM（SPEC PK-05）。
//
// 这里用只保留尾部的 captureWriter 捕获输出；NewCommand/NewCommandWithStderr 构造的
// 命令登记在 commandCaptures 中，命令结束后调用 Release 停止 manifest 超时定时器、
// 释放 context，并把被截断时保留的尾部补写回调用方 writer。
package packs

import (
	"io"
	"os"
	"os/exec"
	"sync"
)

const (
	// maxCapturedOutputBytes 是单路（stdout 或 stderr）内部保留的输出上限（4 MiB）。
	maxCapturedOutputBytes = 4 << 20
)

// commandStdout/commandStderr 是交互式附加包输出直通的目标；测试可临时替换以避免刷屏。
var (
	commandStdout io.Writer = os.Stdout
	commandStderr io.Writer = os.Stderr
)

// Capture 是一次 NewCommand/NewCommandWithStderr 调用的限长输出捕获结果。
//
// Stdout/Stderr 只包含尾部（最多 maxCapturedOutputBytes）；被截断时对应布尔值为 true，
// 且 Stderr 末尾会附带「输出已截断」提示，便于错误屏直接展示。
type Capture struct {
	Stdout          string
	Stderr          string
	StdoutTruncated bool
	StderrTruncated bool
}

// captureWriter 是只保留尾部的限长 writer。
//
//   - 内部只保留最近 limit 字节，供结果行/stderr 尾部解析；
//   - forward 非空时，在未超过上限前把输出原样转发给调用方（兼容既有调用方），
//     超过上限后不再转发，避免调用方 buffer 无上限增长；
//   - Write 恒返回成功，避免下游 writer 的错误中断子进程输出（os/exec 会因此提前
//     关闭管道、让附加包收到 SIGPIPE）。
type captureWriter struct {
	limit         int
	forward       io.Writer
	buf           []byte
	total         int64
	forwarded     int
	forwardFailed bool
}

// newCaptureWriter 创建限长捕获器；forward 为 nil 表示不转发。
func newCaptureWriter(limit int, forward io.Writer) *captureWriter {
	return &captureWriter{limit: limit, forward: forward}
}

// Write 实现 io.Writer：保留尾部、按上限转发，永不返回错误。
func (w *captureWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.total += int64(len(p))

	// 追加到尾部缓冲；超过 2 倍上限时丢弃前段，摊还 O(n)，峰值内存约 2*limit。
	w.buf = append(w.buf, p...)
	if len(w.buf) > 2*w.limit {
		drop := len(w.buf) - w.limit
		copy(w.buf, w.buf[drop:])
		w.buf = w.buf[:w.limit]
	}

	if w.forward != nil && !w.forwardFailed && w.forwarded < w.limit {
		remain := w.limit - w.forwarded
		chunk := p
		if len(chunk) > remain {
			chunk = chunk[:remain]
		}
		if _, err := w.forward.Write(chunk); err != nil {
			w.forwardFailed = true
		} else {
			w.forwarded += len(chunk)
		}
	}
	return len(p), nil
}

// Truncated 报告是否发生过截断（总量超过上限，或转发写入失败）。
func (w *captureWriter) Truncated() bool {
	return w.total > int64(w.limit) || w.forwardFailed
}

// String 返回保留的尾部内容。
func (w *captureWriter) String() string {
	if w.total <= 0 {
		return ""
	}
	buf := w.buf
	if len(buf) > w.limit {
		buf = buf[len(buf)-w.limit:]
	}
	return string(buf)
}

// commandCapture 记录一次 NewCommand 调用的限长捕获与超时释放函数。
type commandCapture struct {
	stop           func() bool
	stdout, stderr *captureWriter
	out, errOut    io.Writer
}

// commandCaptures 记录尚未 Release 的命令；键是 NewCommand 返回的 *exec.Cmd。
var commandCaptures sync.Map

// Release 停止 NewCommand/NewCommandWithStderr 命令的 manifest 超时定时器、释放其
// context，并返回限长捕获结果。
//
// 必须在命令结束后调用（例如 tea.ExecProcess 的 callback 里）。重复调用安全：
// 对未登记/已 Release 的 cmd 返回零值 Capture。旧调用方仍可通过传给 NewCommand 的
// writer 读取输出；当输出超过上限时，Release 会把保留的尾部补写回该 writer，
// 保证结果行/stderr 尾部仍可解析。
func Release(cmd *exec.Cmd) Capture {
	if cmd == nil {
		return Capture{}
	}
	value, ok := commandCaptures.LoadAndDelete(cmd)
	if !ok {
		return Capture{}
	}
	state := value.(*commandCapture)
	if state.stop != nil {
		// 停止 time.AfterFunc 计时器并取消 context（命令已结束，cancel 幂等）。
		state.stop()
	}

	capture := Capture{
		Stdout:          state.stdout.String(),
		Stderr:          state.stderr.String(),
		StdoutTruncated: state.stdout.Truncated(),
		StderrTruncated: state.stderr.Truncated(),
	}
	truncated := capture.StdoutTruncated || capture.StderrTruncated

	// 兼容既有调用方：被截断时把保留的尾部补写回传入的 writer。
	if capture.StdoutTruncated && state.out != nil {
		_, _ = io.WriteString(state.out, capture.Stdout)
	}
	if capture.StderrTruncated && state.errOut != nil {
		_, _ = io.WriteString(state.errOut, capture.Stderr)
	}
	if truncated {
		capture.Stderr = appendTruncationNotice(capture.Stderr)
		if state.errOut != nil {
			_, _ = io.WriteString(state.errOut, "\n"+outputTruncatedText)
		}
	}
	return capture
}

// registeredCommandCount 返回当前尚未 Release 的命令数（测试用）。
func registeredCommandCount() int {
	count := 0
	commandCaptures.Range(func(_, _ any) bool {
		count++
		return true
	})
	return count
}

// appendTruncationNotice 在尾部文本后追加「输出已截断」提示；空文本时只留提示。
func appendTruncationNotice(text string) string {
	if text == "" {
		return outputTruncatedText
	}
	return text + "\n" + outputTruncatedText
}
