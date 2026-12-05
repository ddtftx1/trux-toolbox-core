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
	// Data 对应结果行的 data 对象（仅当所有值都是字符串时填充，hash 等场景用）。
	Data map[string]string
	// RawData 是结果行 data 字段的原始 JSON（数组/对象皆可，不要求值都是字符串）。
	//
	// 新增于 M9（SAF 虚拟路径等场景 data 可能是 {"roots":[...]} / {"entries":[...]}）；
	// 旧调用方继续用 Data 即可，行为不变。
	RawData json.RawMessage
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
// packs.InvokeContext 已包含 source/action/selected 等字段（PK-23），直接使用。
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
			Action:   ictx.Action,
			Selected: append([]string(nil), ictx.Selected...),
		},
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf(errEncodeRequestFormat, err)
	}
	return append(encoded, '\n'), nil
}

// rawResponse 是宽容的结果行视图：data 原样保留，不要求值都是字符串。
type rawResponse struct {
	Schema int             `json:"schema"`
	OK     bool            `json:"ok"`
	Exit   int             `json:"exit"`
	Error  string          `json:"error"`
	Data   json.RawMessage `json:"data"`
}

// parseOutput 解析子进程 stdout 的最后一行 JSON 结果。
//
// 正常路径用 packs.ParseResult 做协议校验（schema/ANSI/提示语合并兼容）；当 data
// 含数组等非字符串值时 packs.Response 的 map[string]string 无法解码，此时回退到
// 宽容的 rawResponse 解析（M9：RawData 支持数组/对象）。
func parseOutput(stdout string, exitCode int) (Result, error) {
	response, respErr := packs.ParseResult(stdout)
	raw, rawOK := decodeRawResult(stdout)
	if respErr != nil && !rawOK {
		return Result{Exit: exitCode}, respErr
	}
	if respErr == nil {
		result := Result{
			OK:    response.OK,
			Error: response.Error,
			Data:  response.Data,
			Exit:  response.Exit,
		}
		if rawOK {
			result.RawData = raw.Data
			if data, ok := decodeStringData(raw.Data); ok {
				result.Data = data
			}
			if result.Exit == 0 {
				result.Exit = raw.Exit
			}
		}
		if result.Exit == 0 {
			result.Exit = exitCode
		}
		return result, nil
	}

	result := Result{
		OK:      raw.OK,
		Error:   raw.Error,
		RawData: raw.Data,
		Exit:    raw.Exit,
	}
	if data, ok := decodeStringData(raw.Data); ok {
		result.Data = data
	}
	if result.Exit == 0 {
		result.Exit = exitCode
	}
	return result, nil
}

// decodeStringData 把 RawData 解码为 map[string]string；非对象或含非字符串值时返回 false。
func decodeStringData(raw json.RawMessage) (map[string]string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, false
	}
	var data map[string]string
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, false
	}
	if len(data) == 0 {
		return nil, false
	}
	return data, true
}

// decodeRawResult 宽容解析结果行：返回 data 原始 JSON（数组/对象均可）。
//
// 与 packs.ParseResult 相同的「最后一行 + 尾部 ANSI/提示语合并」策略的简化版：
// 先尝试最后一个非空行，失败后从行尾向前有限次尝试 '{' 起始的后缀。
func decodeRawResult(stdout string) (rawResponse, bool) {
	line := lastNonEmptyLine(stdout)
	if line == "" {
		return rawResponse{}, false
	}
	if response, ok := decodeRawLine(line); ok {
		return response, true
	}
	// 兼容「提示语和结果 JSON 在同一行」：从尾部向前有限尝试。
	const (
		maxScanBytes  = 64 << 10
		maxCandidates = 16
	)
	start := len(line) - maxScanBytes
	if start < 0 {
		start = 0
	}
	attempts := 0
	for i := len(line) - 1; i >= start; i-- {
		if line[i] != '{' {
			continue
		}
		if attempts >= maxCandidates {
			break
		}
		attempts++
		candidate := strings.TrimRight(line[i:], " \t\r")
		if response, ok := decodeRawLine(candidate); ok {
			return response, true
		}
	}
	return rawResponse{}, false
}

// decodeRawLine 解码单行结果 JSON 并校验 schema。
func decodeRawLine(line string) (rawResponse, bool) {
	var response rawResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &response); err != nil {
		return rawResponse{}, false
	}
	if response.Schema != 1 {
		return rawResponse{}, false
	}
	return response, true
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
