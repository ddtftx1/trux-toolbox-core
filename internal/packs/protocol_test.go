// protocol_test.go 覆盖请求编码默认值与结果行解析（PACKAGING 第 4 节）。
package packs

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestEncodeRequestDefaults(t *testing.T) {
	line, err := encodeRequestLine(Request{})
	if err != nil {
		t.Fatalf("编码空请求失败：%v", err)
	}
	if !strings.HasSuffix(string(line), "\n") {
		t.Fatalf("请求行必须以换行结尾：%q", line)
	}
	if strings.Count(strings.TrimSuffix(string(line), "\n"), "\n") != 0 {
		t.Fatalf("请求必须是单行 JSON：%q", line)
	}

	var decoded Request
	if err := json.Unmarshal(line, &decoded); err != nil {
		t.Fatalf("解码请求行失败：%v", err)
	}
	if decoded.Schema != schemaVersion {
		t.Errorf("Schema = %d，期望默认 %d", decoded.Schema, schemaVersion)
	}
	if decoded.Op != opInvoke {
		t.Errorf("Op = %q，期望默认 %q", decoded.Op, opInvoke)
	}
}

// TestRequestArgvEmptyArray 保证无参请求序列化为 "argv":[] 而不是 "argv":null。
//
// PACKAGING 第 4 节把 argv 列为必含字段（可能为空数组）；旧实现零值 Request 会让
// encoding/json 输出 null，旧附加包按数组解析时可能直接报错。normalized 统一补成
// 空切片，已有参数时保持不变。
func TestRequestArgvEmptyArray(t *testing.T) {
	t.Run("零值 Request", func(t *testing.T) {
		line, err := encodeRequestLine(Request{})
		if err != nil {
			t.Fatalf("编码空请求失败：%v", err)
		}
		text := string(line)
		if !strings.Contains(text, `"argv":[]`) {
			t.Errorf("请求 JSON 应包含 \"argv\":[]，实际：%q", text)
		}
		if strings.Contains(text, `"argv":null`) {
			t.Errorf("请求 JSON 不应出现 \"argv\":null，实际：%q", text)
		}

		// 解码后也应是空切片（而不是 nil），避免调用方再判 nil。
		decoded := decodeRequestLine(t, line)
		if decoded.Argv == nil {
			t.Error("Argv 解码后为 nil，期望空切片")
		}
		if len(decoded.Argv) != 0 {
			t.Errorf("Argv = %v，期望空", decoded.Argv)
		}
	})

	t.Run("没有参数的 Scan 包", func(t *testing.T) {
		// 真实调用路径与零值构造等价：包 manifest 未写 args 时 Argv 为 nil。
		pkg := Package{Manifest: Manifest{Name: "hello", Entry: "bin/hello"}}
		line, err := encodeRequestLine(Request{Schema: schemaVersion, Op: opInvoke, Argv: pkg.Args})
		if err != nil {
			t.Fatalf("编码请求失败：%v", err)
		}
		if strings.Contains(string(line), `"argv":null`) {
			t.Errorf("无参包的请求不应出现 \"argv\":null，实际：%q", line)
		}
		if !strings.Contains(string(line), `"argv":[]`) {
			t.Errorf("无参包的请求应包含 \"argv\":[]，实际：%q", line)
		}
	})

	t.Run("已有参数保持不变", func(t *testing.T) {
		line, err := encodeRequestLine(Request{Schema: schemaVersion, Op: opInvoke, Argv: []string{"--flag", "值"}})
		if err != nil {
			t.Fatalf("编码请求失败：%v", err)
		}
		if !strings.Contains(string(line), `"argv":["--flag","值"]`) {
			t.Errorf("已有参数应原样保持，实际：%q", line)
		}
		if strings.Contains(string(line), `"argv":[]`) {
			t.Errorf("不应把已有参数清空，实际：%q", line)
		}
	})
}

func TestParseResult(t *testing.T) {
	t.Run("跳过前置输出与尾部空行", func(t *testing.T) {
		output := "正在执行...\n\x1b[0m详情\n\n{\"schema\":1,\"ok\":true,\"exit\":0}\n\n"
		resp, err := ParseResult(output)
		if err != nil {
			t.Fatalf("解析结果行失败：%v", err)
		}
		if !resp.OK || resp.Schema != schemaVersion || resp.Exit != 0 {
			t.Errorf("Response = %+v，期望 ok/schema=1/exit=0", resp)
		}
	})

	t.Run("提示语与结果行合并同一行", func(t *testing.T) {
		// examples/pack-hello 的写法：printf 提示语后没有换行，捕获的 stdout 里
		// 提示语和结果 JSON 会落在同一物理行。
		output := "示例附加包\n\n收到请求：{\"schema\":1}\n\n按回车返回...{\"schema\":1,\"ok\":true,\"exit\":0}\n"
		resp, err := ParseResult(output)
		if err != nil {
			t.Fatalf("应兼容提示语与结果行同行：%v", err)
		}
		if !resp.OK || resp.Schema != schemaVersion {
			t.Errorf("Response = %+v，期望 ok/schema=1", resp)
		}
	})

	t.Run("没有结果行", func(t *testing.T) {
		if _, err := ParseResult("  \n\n"); err == nil {
			t.Fatal("没有结果行应返回错误")
		} else if !errors.Is(err, ErrNoResult) {
			t.Fatalf("期望 ErrNoResult，得到 %v", err)
		}
	})

	t.Run("最后一行不是 JSON", func(t *testing.T) {
		_, err := ParseResult("只有普通输出\n")
		if err == nil {
			t.Fatal("非 JSON 结果行应返回错误")
		}
		if errors.Is(err, ErrNoResult) {
			t.Fatalf("不应是 ErrNoResult，得到 %v", err)
		}
		if !strings.Contains(err.Error(), "结果行") {
			t.Errorf("错误信息 = %q，应说明结果行问题", err.Error())
		}
	})

	t.Run("结果行不是 JSON", func(t *testing.T) {
		_, err := ParseResult("not a json line\n")
		if err == nil {
			t.Fatal("非 JSON 结果行应返回错误")
		}
		if !strings.Contains(err.Error(), "结果行") {
			t.Errorf("错误信息 = %q，应说明结果行问题", err.Error())
		}
	})

	t.Run("schema 不匹配", func(t *testing.T) {
		_, err := ParseResult("{\"schema\":2,\"ok\":true}\n")
		if err == nil {
			t.Fatal("schema != 1 应返回错误")
		}
		if !strings.Contains(err.Error(), "schema") {
			t.Errorf("错误信息 = %q，应说明 schema 问题", err.Error())
		}
	})
}

// TestParseResultTrailingANSI 覆盖结果行尾部 ANSI reset/空白容错。
func TestParseResultTrailingANSI(t *testing.T) {
	cases := []string{
		"{\"schema\":1,\"ok\":true,\"exit\":0}\x1b[0m\n",
		"{\"schema\":1,\"ok\":true,\"exit\":0}\x1b[0m \r\n",
		"{\"schema\":1,\"ok\":true,\"exit\":0}\x1b[0m\x1b[?25h\n",
		"提示...{\"schema\":1,\"ok\":true,\"exit\":0}\x1b[0m\n",
	}
	for _, output := range cases {
		resp, err := ParseResult(output)
		if err != nil {
			t.Errorf("ParseResult(%q) 失败：%v", output, err)
			continue
		}
		if !resp.OK || resp.Schema != schemaVersion {
			t.Errorf("ParseResult(%q) = %+v，期望 ok/schema=1", output, resp)
		}
	}
}

// TestParseResultBraceInsideJSON 覆盖「结果 JSON 字符串里本身含 {」时的尾部回退。
func TestParseResultBraceInsideJSON(t *testing.T) {
	output := "提示...{\"schema\":1,\"ok\":false,\"exit\":1,\"error\":\"bad { token {{{\"}\n"
	resp, err := ParseResult(output)
	if err != nil {
		t.Fatalf("含 { 的 error 字段应能回退解析：%v", err)
	}
	if resp.OK {
		t.Errorf("Response.OK = true，期望 false")
	}
	if resp.Error != "bad { token {{{" {
		t.Errorf("Response.Error = %q", resp.Error)
	}
}

// TestRequestContextJSON 覆盖 context 的 JSON 往返、omitempty、nil 安全与旧请求兼容（PK-19）。
func TestRequestContextJSON(t *testing.T) {
	fullReq := Request{
		Schema: schemaVersion,
		Op:     opInvoke,
		Argv:   []string{"--flag"},
		Env:    map[string]string{"TERM": "xterm-256color"},
		Cwd:    "/data/data/com.termux/files/home",
		Context: &InvokeContext{
			Source:   InvokeSourceFM,
			Dir:      "/sdcard/Download",
			Selected: []string{"/sdcard/Download/a.csv"},
		},
	}

	t.Run("带 context 往返", func(t *testing.T) {
		line, err := encodeRequestLine(fullReq)
		if err != nil {
			t.Fatalf("编码带 context 的请求失败：%v", err)
		}
		if !strings.Contains(string(line), `"context"`) {
			t.Fatalf("请求 JSON 应包含 context：%q", line)
		}
		if !strings.HasSuffix(string(line), "\n") || strings.Count(strings.TrimSuffix(string(line), "\n"), "\n") != 0 {
			t.Fatalf("请求必须是单行 JSON：%q", line)
		}

		decoded := decodeRequestLine(t, line)
		if decoded.Schema != schemaVersion || decoded.Op != opInvoke {
			t.Errorf("编解码后 schema/op 被改变：%+v", decoded)
		}
		if decoded.Cwd != fullReq.Cwd {
			t.Errorf("Cwd = %q，期望 %q", decoded.Cwd, fullReq.Cwd)
		}
		if !reflect.DeepEqual(decoded.Argv, fullReq.Argv) {
			t.Errorf("Argv = %v，期望 %v", decoded.Argv, fullReq.Argv)
		}
		if !reflect.DeepEqual(decoded.Env, fullReq.Env) {
			t.Errorf("Env = %v，期望 %v", decoded.Env, fullReq.Env)
		}
		if decoded.Context == nil {
			t.Fatal("Context 不应为 nil")
		}
		if decoded.Context.Source != InvokeSourceFM {
			t.Errorf("Context.Source = %q，期望 %q", decoded.Context.Source, InvokeSourceFM)
		}
		if decoded.Context.Dir != "/sdcard/Download" {
			t.Errorf("Context.Dir = %q", decoded.Context.Dir)
		}
		if want := []string{"/sdcard/Download/a.csv"}; !reflect.DeepEqual(decoded.Context.Selected, want) {
			t.Errorf("Context.Selected = %v，期望 %v", decoded.Context.Selected, want)
		}
		if decoded.Context.Multi {
			t.Error("Context.Multi = true，期望 false")
		}
		// Multi=false 走 omitempty，不应出现在 JSON 里。
		if strings.Contains(string(line), `"multi"`) {
			t.Errorf("Multi=false 时应省略 multi 字段：%q", line)
		}
	})

	t.Run("菜单来源与多选", func(t *testing.T) {
		req := Request{
			Schema: schemaVersion,
			Op:     opInvoke,
			Cwd:    "/tmp",
			Context: &InvokeContext{
				Source: InvokeSourceMenu,
				Multi:  true,
			},
		}
		line, err := encodeRequestLine(req)
		if err != nil {
			t.Fatalf("编码失败：%v", err)
		}
		if !strings.Contains(string(line), `"source":"menu"`) {
			t.Errorf("应包含 menu 来源：%q", line)
		}
		if !strings.Contains(string(line), `"multi":true`) {
			t.Errorf("多选时 Multi 应出现且为 true：%q", line)
		}
		if strings.Contains(string(line), `"dir"`) || strings.Contains(string(line), `"selected"`) {
			t.Errorf("空 Dir/Selected 应被省略：%q", line)
		}
	})

	t.Run("未设置 context 时省略", func(t *testing.T) {
		line, err := encodeRequestLine(Request{Schema: schemaVersion, Op: opInvoke})
		if err != nil {
			t.Fatalf("编码失败：%v", err)
		}
		if strings.Contains(string(line), `"context"`) {
			t.Errorf("Context 为 nil 时不应输出 context 字段：%q", line)
		}
	})

	t.Run("旧主包请求（无 context 字段）兼容", func(t *testing.T) {
		const oldRequest = `{"schema":1,"op":"invoke","argv":[],"env":{},"cwd":"/tmp"}`
		decoded := decodeRequestLine(t, []byte(oldRequest))
		if decoded.Context != nil {
			t.Errorf("旧请求的 Context = %+v，期望 nil", decoded.Context)
		}
		if decoded.Schema != schemaVersion || decoded.Op != opInvoke {
			t.Errorf("旧请求解析结果异常：%+v", decoded)
		}
	})

	t.Run("normalized 不改变 schema 与 context", func(t *testing.T) {
		normalized := fullReq.normalized()
		if normalized.Schema != schemaVersion {
			t.Errorf("normalized.Schema = %d，期望 %d", normalized.Schema, schemaVersion)
		}
		if normalized.Context == nil {
			t.Fatal("normalized 不应丢弃 Context")
		}
		if normalized.Context.Source != InvokeSourceFM {
			t.Errorf("normalized.Context.Source = %q", normalized.Context.Source)
		}

		empty := Request{}.normalized()
		if empty.Schema != schemaVersion || empty.Op != opInvoke {
			t.Errorf("空请求 normalized = %+v", empty)
		}
		if empty.Context != nil {
			t.Errorf("空请求的 Context = %+v，期望 nil", empty.Context)
		}
	})
}

// decodeRequestLine 把请求行解码为 Request。
func decodeRequestLine(t *testing.T, line []byte) Request {
	t.Helper()
	var req Request
	if err := json.Unmarshal(line, &req); err != nil {
		t.Fatalf("解码请求失败：%v（原文：%q）", err, line)
	}
	return req
}

// TestParseResultLongLine 覆盖超长行（大量 {）下仍能解析，且回退有界。
func TestParseResultLongLine(t *testing.T) {
	prefix := strings.Repeat("x{", 100000) // 200 KB，含大量 '{'
	output := prefix + "{\"schema\":1,\"ok\":true,\"exit\":0}\n"

	resp, err := ParseResult(output)
	if err != nil {
		t.Fatalf("超长行解析失败：%v", err)
	}
	if !resp.OK || resp.Schema != schemaVersion {
		t.Errorf("Response = %+v，期望 ok/schema=1", resp)
	}
}

// TestResponseData 覆盖融合调用结果的可选 data 字段（PK-23）。
func TestResponseData(t *testing.T) {
	t.Run("解析 hash 的 data", func(t *testing.T) {
		resp, err := ParseResult(`{"schema":1,"ok":true,"exit":0,"data":{"algo":"MD5","value":"d41d8cd98f00b204e9800998ecf8427e"}}`)
		if err != nil {
			t.Fatalf("解析带 data 的结果行失败：%v", err)
		}
		if !resp.OK {
			t.Errorf("Response.OK = false")
		}
		want := map[string]string{"algo": "MD5", "value": "d41d8cd98f00b204e9800998ecf8427e"}
		if !reflect.DeepEqual(resp.Data, want) {
			t.Errorf("Data = %v，期望 %v", resp.Data, want)
		}
	})

	t.Run("旧包不返回 data 时为 nil", func(t *testing.T) {
		resp, err := ParseResult(`{"schema":1,"ok":true,"exit":0}`)
		if err != nil {
			t.Fatalf("解析旧结果行失败：%v", err)
		}
		if resp.Data != nil {
			t.Errorf("Data = %v，期望 nil", resp.Data)
		}
	})

	t.Run("空 data 序列化时省略", func(t *testing.T) {
		encoded, err := json.Marshal(Response{Schema: schemaVersion, OK: true})
		if err != nil {
			t.Fatalf("编码 Response 失败：%v", err)
		}
		if strings.Contains(string(encoded), `"data"`) {
			t.Errorf("Data 为空时应省略字段：%s", encoded)
		}

		encoded, err = json.Marshal(Response{Schema: schemaVersion, OK: true, Data: map[string]string{"algo": "MD5"}})
		if err != nil {
			t.Fatalf("编码带 data 的 Response 失败：%v", err)
		}
		if !strings.Contains(string(encoded), `"data"`) {
			t.Errorf("Data 非空时应输出字段：%s", encoded)
		}
	})
}

// TestInvokeContextAction 覆盖 InvokeContext.Action（PK-23）：编码、省略与旧 context 兼容。
func TestInvokeContextAction(t *testing.T) {
	req := Request{
		Schema: schemaVersion,
		Op:     opInvoke,
		Context: &InvokeContext{
			Source:   InvokeSourceXD,
			Selected: []string{"/sdcard/a.tar.zst"},
			Action:   "unpack",
		},
	}
	line, err := encodeRequestLine(req)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	if !strings.Contains(string(line), `"action":"unpack"`) {
		t.Errorf("请求 JSON 应包含 action：%q", line)
	}
	decoded := decodeRequestLine(t, line)
	if decoded.Context == nil {
		t.Fatal("Context 不应为 nil")
	}
	if decoded.Context.Action != "unpack" {
		t.Errorf("Action = %q，期望 unpack", decoded.Context.Action)
	}
	if decoded.Context.Source != InvokeSourceXD {
		t.Errorf("Source = %q，期望 %q", decoded.Context.Source, InvokeSourceXD)
	}

	// Action 为空时省略，不影响传统调用。
	line, err = encodeRequestLine(Request{
		Schema:  schemaVersion,
		Op:      opInvoke,
		Context: &InvokeContext{Source: InvokeSourceMenu},
	})
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	if strings.Contains(string(line), `"action"`) {
		t.Errorf("Action 为空时应省略：%q", line)
	}

	// 旧主包发出的 context 没有 action 字段，解析后应为空串。
	old := decodeRequestLine(t, []byte(`{"schema":1,"op":"invoke","context":{"source":"fm","dir":"/tmp"}}`))
	if old.Context == nil {
		t.Fatal("旧 context 解析失败")
	}
	if old.Context.Action != "" {
		t.Errorf("旧 context 的 Action = %q，期望空", old.Context.Action)
	}
}
