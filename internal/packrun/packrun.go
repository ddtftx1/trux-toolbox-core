// Package packrun 在「融合模式」下调用附加包（M8/CHG-009，PACKAGING 4.4 PK-23）。
//
// 与 internal/packs 的交互式调用不同，融合模式约定：
//   - 不分配 TTY：stdin/stdout/stderr 全部是管道；
//   - stdin 只写一行 JSON 请求（packs.Request，schema=1，op=invoke），随后关闭；
//   - stdout 只读最后一行 JSON 结果（packs.Response，含 data 扩展字段）；
//   - stderr 只捕获，仅在失败时用于错误文案；
//   - 单次调用超时 300s；ctx 取消先 SIGTERM，3s 后由 os/exec 兜底 SIGKILL。
package packrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

const (
	// killGrace 是 SIGTERM 后等待进程退出的时间，超时由 os/exec 兜底 SIGKILL。
	killGrace = 3 * time.Second
	// maxStdoutBytes 是 stdout 尾部保留上限（只需最后一行结果）。
	maxStdoutBytes = 4 << 20
	// maxStderrBytes 是 stderr 尾部保留上限（错误文案）。
	maxStderrBytes = 64 << 10
)

// invokeTimeout 是融合模式单次调用超时（任务要求 300s）。
//
// 变量形式仅为包内测试可注入较短超时；生产代码不应修改。
var invokeTimeout = 300 * time.Second

// ErrTimeout 表示附加包在 300s 内没有返回结果（ctx 取消不算超时）。
var ErrTimeout = errors.New(errTimeoutMessage)

// InvokeContext 是主包传给附加包的界面上下文（M8 融合模式扩展 PK-19）。
type InvokeContext struct {
	// Source 是调用来源，例如 "xd" / "vf" / "fm" / "menu"。
	Source string
	// Action 是本次操作，例如 "unpack" / "pack" / "hash" / "storage"。
	Action string
	// Selected 是选中的文件/条目绝对路径（可空）。
	Selected []string
}

// Result 是一次附加包调用的结果。
type Result struct {
	// OK 对应结果行的 ok 字段。
	OK bool
	// Error 对应结果行的 error 字段（OK=false 时的用户可读原因）。
	Error string
	// Data 对应结果行的 data 对象（键值均为字符串）。
	Data map[string]string
	// Exit 是结果行的 exit 字段；为 0 时回退到子进程实际退出码。
	Exit int
}

// Run 以融合模式调用附加包 p，argv 透传给包，ictx 写入请求的 context。
//
// 返回错误的情形：ctx 取消/超时、入口缺失或无法启动、stdout 没有可解析的结果行、
// 包不可用（requires 缺失）。包自身返回 ok=false 不算调用错误——通过 Result 表达。
func Run(ctx context.Context, p packs.Package, argv []string, ictx InvokeContext) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if p.Unavailable {
		return Result{}, fmt.Errorf(errUnavailableFormat, strings.Join(p.Missing, missingSeparator))
	}
	entry := p.EntryPath()
	if entry == "" {
		return Result{}, errors.New(errMissingEntryMessage)
	}
	requestLine, err := buildRequestLine(argv, ictx)
	if err != nil {
		return Result{}, err
	}

	runCtx, cancel := context.WithTimeout(ctx, invokeTimeout)
	defer cancel()

	stdout := &tailBuffer{limit: maxStdoutBytes}
	stderr := &tailBuffer{limit: maxStderrBytes}
	cmd := exec.CommandContext(runCtx, entry, p.Args...)
	if p.Dir != "" {
		cmd.Dir = p.Dir
	}
	cmd.Stdin = bytes.NewReader(requestLine)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// 独立进程组：取消时向整组发 SIGTERM，包派生的孙进程也不会残留。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// 融合模式不分配 TTY：stdin/stdout/stderr 均为管道（*bytes.Reader / tailBuffer）。
	// ctx 结束先向进程组发 SIGTERM；3s 内未退出由 WaitDelay 兜底 SIGKILL。
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = killGrace

	runErr := cmd.Run()
	exitCode := 0
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		exitCode = exitErr.ExitCode()
	}
	// 调用方取消/内部超时优先返回上下文错误（进程已被终止）。
	if ctxErr := ctx.Err(); ctxErr != nil {
		return Result{Exit: exitCode}, ctxErr
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return Result{Exit: exitCode}, ErrTimeout
	}
	result, parseErr := parseOutput(stdout.String(), exitCode)
	if parseErr != nil {
		if runErr != nil {
			return result, fmt.Errorf(errInvokeFailedFormat, runErr, stderrTail(stderr.String()))
		}
		return result, fmt.Errorf(errResultMissingFormat, parseErr, stderrTail(stderr.String()))
	}
	return result, nil
}

// buildRequestLine 构造一行 JSON 请求（packs.Request，schema=1，op=invoke）。
//
// context.action 不在当前 packs.InvokeContext 结构里（其字段为 source/dir/selected/
// multi），这里在编码后的 JSON 上补一个 action 字段：schema 仍为 1，旧包忽略未知
// 字段，新包可读取 context.action。
func buildRequestLine(argv []string, ictx InvokeContext) ([]byte, error) {
	if argv == nil {
		argv = []string{}
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	term := os.Getenv("TERM")
	if term == "" {
		term = "dumb"
	}
	request := packs.Request{
		Schema: 1,
		Op:     opInvoke,
		Argv:   append([]string(nil), argv...),
		Env:    map[string]string{"TERM": term},
		Cwd:    cwd,
		Context: &packs.InvokeContext{
			Source:   ictx.Source,
			Selected: append([]string(nil), ictx.Selected...),
		},
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf(errEncodeRequestFormat, err)
	}
	if ictx.Action == "" {
		return append(encoded, '\n'), nil
	}

	var payload map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &payload); err != nil {
		return nil, fmt.Errorf(errEncodeRequestFormat, err)
	}
	contextPayload := make(map[string]json.RawMessage)
	if raw, ok := payload["context"]; ok {
		_ = json.Unmarshal(raw, &contextPayload)
	}
	if contextPayload == nil {
		contextPayload = make(map[string]json.RawMessage)
	}
	action, err := json.Marshal(ictx.Action)
	if err != nil {
		return nil, fmt.Errorf(errEncodeRequestFormat, err)
	}
	contextPayload["action"] = action
	contextJSON, err := json.Marshal(contextPayload)
	if err != nil {
		return nil, fmt.Errorf(errEncodeRequestFormat, err)
	}
	payload["context"] = contextJSON
	encoded, err = json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf(errEncodeRequestFormat, err)
	}
	return append(encoded, '\n'), nil
}

// parseOutput 解析子进程 stdout 的最后一行 JSON 结果。
func parseOutput(stdout string, exitCode int) (Result, error) {
	response, err := packs.ParseResult(stdout)
	if err != nil {
		return Result{Exit: exitCode}, err
	}
	data := extractData(stdout)
	exit := response.Exit
	if exit == 0 {
		exit = exitCode
	}
	return Result{
		OK:    response.OK,
		Error: response.Error,
		Data:  data,
		Exit:  exit,
	}, nil
}

// extractData 从结果行中读取可选的 data 对象（packs.Response 当前未声明该字段，
// 融合模式协议要求它存在；这里独立解析，不影响 packs 包）。
//
// 融合模式硬约束「stdout 只有结果行」，因此只解析最后一个非空行；解析失败时返回
// nil Data（调用本身仍以 packs.ParseResult 的协议校验为准）。
func extractData(stdout string) map[string]string {
	line := lastNonEmptyLine(stdout)
	if line == "" {
		return nil
	}
	var envelope struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &envelope); err != nil {
		return nil
	}
	if len(envelope.Data) == 0 {
		return nil
	}
	return envelope.Data
}

// lastNonEmptyLine 返回输出中最后一个非空行（去掉行尾 \r）。
func lastNonEmptyLine(output string) string {
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSuffix(lines[i], "\r")
		if strings.TrimSpace(line) != "" {
			return line
		}
	}
	return ""
}

// stderrTail 取 stderr 最后一行非空内容，用于错误文案。
func stderrTail(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	return lastNonEmptyLine(trimmed)
}

// tailBuffer 是只保留尾部 limit 字节的 io.Writer（stdout 只需最后一行结果）。
type tailBuffer struct {
	limit int
	buf   []byte
}

// Write 实现 io.Writer：始终返回 len(p)，避免下游错误中断子进程输出。
func (b *tailBuffer) Write(p []byte) (int, error) {
	b.buf = append(b.buf, p...)
	if b.limit > 0 && len(b.buf) > b.limit {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-b.limit:]...)
	}
	return len(p), nil
}

// String 返回已保留的输出尾部。
func (b *tailBuffer) String() string { return string(b.buf) }
