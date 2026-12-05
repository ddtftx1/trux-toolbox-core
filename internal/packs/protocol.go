// protocol.go 定义附加包 JSON-over-stdio 的请求/响应结构与结果行解析（PACKAGING 第 4 节）。
package packs

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// opInvoke 是当前唯一支持的请求操作。
const opInvoke = "invoke"

// InvokeContext.Source 的合法取值（PK-19）。
const (
	// InvokeSourceMenu 表示从主菜单独立入口（extra_menu）进入。
	InvokeSourceMenu = "menu"
	// InvokeSourceFM 表示从文件管理器「扩展…」进入。
	InvokeSourceFM = "fm"
	// InvokeSourceXD 表示融合调用的解压/压缩入口（PK-23）。
	InvokeSourceXD = "xd"
	// InvokeSourceVF 表示融合调用的校验入口（PK-23）。
	InvokeSourceVF = "vf"
)

const (
	// maxTrailingScanBytes 限制 decodeTrailingResponse 的向前回退窗口（字节），
	// 避免超长行上对每个 '{' 都尝试 JSON 解码导致 O(n²)。
	maxTrailingScanBytes = 64 << 10
	// maxTrailingCandidates 是一次回退最多尝试的 '{' 个数。
	maxTrailingCandidates = 16
	// maxANSITrimRounds 是结果行尾部 ANSI 序列的连续剥离轮数上限。
	maxANSITrimRounds = 8
)

// trailingANSIPattern 匹配行尾的 ANSI CSI 序列（例如 \x1b[0m、\x1b[?25l）。
var trailingANSIPattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]$`)

// ErrNoResult 表示附加包退出前没有输出结果行（协议不完整，PK-14）。
var ErrNoResult = errors.New(noResultText)

// Request 是主包写给附加包 stdin 的一行 JSON（PACKAGING 第 4 节）。
type Request struct {
	Schema int               `json:"schema"`
	Op     string            `json:"op"`
	Argv   []string          `json:"argv"`
	Env    map[string]string `json:"env"`
	Cwd    string            `json:"cwd"`
	// Context 是主包当前界面上下文（PK-19），可能整体缺席（从主菜单进入时）。
	// 指针 + omitempty：旧主包不发该字段，旧附加包忽略该字段，schema 保持 1。
	Context *InvokeContext `json:"context,omitempty"`
}

// InvokeContext 是主包传给附加包的界面上下文（PACKAGING 第 4 节 / PK-19）。
//
// 可能整体缺席（Request.Context == nil）：从主菜单进入、或旧主包调用时。
// 附加包必须把 nil 当作「从主菜单进入、无选中文件」降级处理。
type InvokeContext struct {
	// Source 是调用来源："menu"（主菜单独立入口）或 "fm"（文件管理器「扩展…」）。
	Source string `json:"source"`
	// Dir 是文件管理器当前浏览目录的绝对路径；source=="fm" 时必有。
	Dir string `json:"dir,omitempty"`
	// Selected 是被选中的条目绝对路径；multi==true 时为多选集合，否则长度为 1。
	Selected []string `json:"selected,omitempty"`
	// Multi 表示调用时是否处于多选状态。
	Multi bool `json:"multi,omitempty"`
	// Action 是融合调用的动作（PK-23），例如 "unpack" / "pack" / "hash" / "storage"；
	// 从主菜单/文件管理器「扩展…」进入的传统调用不带该字段。
	Action string `json:"action,omitempty"`
}

// Response 是附加包写到 stdout 最后一行的一行 JSON（PACKAGING 第 4 节）。
type Response struct {
	Schema int    `json:"schema"`
	OK     bool   `json:"ok"`
	Exit   int    `json:"exit"`
	Error  string `json:"error"`
	// Data 是融合调用（PK-23）的可选结构化结果，例如 hash 的
	// {"algo":"MD5","value":"..."}；旧附加包不返回该字段时为空。
	Data map[string]string `json:"data,omitempty"`
}

// normalized 为缺省字段补上协议默认值：schema 固定 1，op 默认 invoke。
//
// 新增可选字段（context）不改变 schema，保证新旧主包/附加包双向兼容。
func (r Request) normalized() Request {
	if r.Schema == 0 {
		r.Schema = schemaVersion
	}
	if r.Op == "" {
		r.Op = opInvoke
	}
	// PACKAGING 第 4 节：argv 是必含字段，无参数时必须是 [] 而不是 null。
	// 调用方可能用零值构造 Request（Argv == nil），这里统一补成空切片；
	// 已有参数时保持不变。只影响编码结果，不改变 schema。
	if r.Argv == nil {
		r.Argv = []string{}
	}
	return r
}

// encodeRequestLine 把请求编码成恰好一行 JSON（含结尾换行）。
func encodeRequestLine(req Request) ([]byte, error) {
	encoded, err := json.Marshal(req.normalized())
	if err != nil {
		return nil, fmt.Errorf(requestEncodeFailure, err)
	}
	return append(encoded, '\n'), nil
}

// ParseResult 从附加包的整段 stdout 中解析结果 JSON。
//
// 按协议结果行必须是输出的最后一行；这里跳过尾部空行，取最后一个非空行解析，
// 并校验 schema == 1。错误直接返回给调用方展示（PK-05/PK-14）。
// 结果行尾部的空白与 ANSI reset（例如 \x1b[0m）会被剥离后再解析。
//
// 交互式附加包有一个常见情况：先 printf 提示语（没有换行），等用户按回车后再输出
// 结果行。终端回显会把光标移到下一行，但捕获到的 stdout 里提示语与结果 JSON
// 落在同一物理行（examples/pack-hello 就是这种写法）。因此严格整行解析失败时，
// 还会从该行末尾向前找可完整解析的 JSON 对象，兼容这种「提示语 + 结果行」合并。
func ParseResult(output string) (Response, error) {
	line := trimResultLine(lastNonEmptyLine(output))
	if line == "" {
		return Response{}, ErrNoResult
	}

	if resp, err := decodeResponse(line); err == nil {
		return resp, nil
	} else if resp, ok := decodeTrailingResponse(line); ok {
		return resp, nil
	} else {
		return Response{}, err
	}
}

// decodeResponse 严格解码一行结果 JSON 并校验 schema。
func decodeResponse(line string) (Response, error) {
	var resp Response
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		return Response{}, fmt.Errorf(badResultLine, err)
	}
	if resp.Schema != schemaVersion {
		return Response{}, fmt.Errorf(badResultSchemaFormat, resp.Schema)
	}
	return resp, nil
}

// trimResultLine 去掉结果行尾部的空白与连续 ANSI CSI 序列（如 \x1b[0m）。
func trimResultLine(line string) string {
	for i := 0; i < maxANSITrimRounds; i++ {
		trimmed := strings.TrimRight(line, " \t\r")
		loc := trailingANSIPattern.FindStringIndex(trimmed)
		if loc == nil {
			return trimmed
		}
		line = trimmed[:loc[0]]
	}
	return strings.TrimRight(line, " \t\r")
}

// decodeTrailingResponse 从一行末尾向前尝试有限个 '{' 起的后缀，
// 兼容「提示语和结果 JSON 在同一行」的附加包。
//
// 只扫描行尾 maxTrailingScanBytes 窗口、最多尝试 maxTrailingCandidates 个候选，
// 避免在超长行（输出上限 4 MiB）上退化成 O(n²)。
func decodeTrailingResponse(line string) (Response, bool) {
	start := len(line) - maxTrailingScanBytes
	if start < 0 {
		start = 0
	}
	attempts := 0
	for i := len(line) - 1; i >= start; i-- {
		if line[i] != '{' {
			continue
		}
		if attempts >= maxTrailingCandidates {
			break
		}
		attempts++
		candidate := strings.TrimRight(line[i:], " \t\r")
		if resp, err := decodeResponse(candidate); err == nil {
			return resp, true
		}
	}
	return Response{}, false
}

// lastNonEmptyLine 返回 output 中最后一个非空行（去掉首尾空白）。
func lastNonEmptyLine(output string) string {
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}
