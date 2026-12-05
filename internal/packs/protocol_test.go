// protocol_test.go 覆盖请求编码默认值与结果行解析（PACKAGING 第 4 节）。
package packs

import (
	"encoding/json"
	"errors"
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
