// editor_test.go 覆盖编辑器缺失提示与外部编辑器命令构造（ED-01..ED-03）。
package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEditorMissing 验证编辑器不存在时进入提示屏并显示安装命令（ED-02）。
func TestEditorMissing(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, root)
	model.cursor = entryIndex(model, "a.txt")
	update(model, keyEnter)
	if model.screen != screenEditorMissing {
		t.Fatalf("编辑器缺失应进入提示屏，screen=%v", model.screen)
	}
	if model.editorMissing == nil || model.editorMissing.editor != defaultEditorName {
		t.Fatalf("提示屏应记录编辑器名，实际 %+v", model.editorMissing)
	}
	text := rowsJoined(model.editorMissingRows(80, 10))
	for _, want := range []string{
		"* 未找到编辑器 nano",
		"pkg install nano",
		"EDITOR=你的编辑器",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("提示屏缺少 %q，实际:\n%s", want, text)
		}
	}
	// Esc 回列表，不出现空屏。
	update(model, keyEsc)
	if model.screen != screenList {
		t.Fatalf("Esc 应回列表，screen=%v", model.screen)
	}
}

// TestWebModalEditOpensEditor 验证网页弹窗的「编辑」走同一编辑器路径（ED-01）。
func TestWebModalEditOpensEditor(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "demo.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatalf("写入网页文件失败: %v", err)
	}
	model := newTestModel(t, root)
	model.cursor = entryIndex(model, "demo.html")
	update(model, keyEnter)
	if model.modal == nil || model.modal.kind != modalWeb {
		t.Fatalf("网页 Enter 应弹出操作选择")
	}
	// 右移到「编辑」并执行；LookPath 注入缺失，应进入编辑器缺失屏。
	update(model, keyRight)
	update(model, keyEnter)
	if model.screen != screenEditorMissing {
		t.Fatalf("网页弹窗编辑应走编辑器流程，screen=%v", model.screen)
	}
}

// TestEditorCommand 验证使用 LookPath 的绝对路径并传入文件路径参数（ED-01）。
func TestEditorCommand(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-editor")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("写入假编辑器失败: %v", err)
	}
	lookPath := func(string) (string, error) { return script, nil }
	target := filepath.Join(t.TempDir(), "note.txt")

	t.Run("default editor", func(t *testing.T) {
		command, err := buildEditorCommand(lookPath, "", target)
		if err != nil {
			t.Fatalf("buildEditorCommand 失败: %v", err)
		}
		if command.Path != script {
			t.Fatalf("命令路径 = %q, want %q（必须是 LookPath 绝对路径）", command.Path, script)
		}
		if len(command.Args) == 0 || command.Args[len(command.Args)-1] != target {
			t.Fatalf("命令参数应包含文件路径，实际 %v", command.Args)
		}
	})

	t.Run("editor with args", func(t *testing.T) {
		command, err := buildEditorCommand(lookPath, "fake-editor -u NONE", target)
		if err != nil {
			t.Fatalf("buildEditorCommand 失败: %v", err)
		}
		if command.Path != script {
			t.Fatalf("命令路径 = %q, want %q", command.Path, script)
		}
		want := []string{script, "-u", "NONE", target}
		if strings.Join(command.Args, "\x00") != strings.Join(want, "\x00") {
			t.Fatalf("命令参数 = %v, want %v", command.Args, want)
		}
	})
}

// TestEditorCommandMissing 验证 LookPath 失败时返回带包名的结构化错误。
func TestEditorCommandMissing(t *testing.T) {
	lookPath := func(name string) (string, error) {
		return "", &editorLookupError{editor: name, pkg: name}
	}
	_, err := buildEditorCommand(lookPath, "nano", "/tmp/x")
	if err == nil {
		t.Fatalf("应返回编辑器缺失错误")
	}
	if !strings.Contains(err.Error(), "nano") {
		t.Fatalf("错误应包含编辑器名: %v", err)
	}
}

// TestSplitEditorCommand 验证 $EDITOR 解析规则。
func TestSplitEditorCommand(t *testing.T) {
	name, extra := splitEditorCommand("")
	if name != defaultEditorName || len(extra) != 0 {
		t.Fatalf("空 EDITOR 应回退 %s，实际 %q %v", defaultEditorName, name, extra)
	}
	name, extra = splitEditorCommand("vim -u NONE")
	if name != "vim" || len(extra) != 2 {
		t.Fatalf("解析 = %q %v", name, extra)
	}
	if got := editorPackage("/data/data/com.termux/files/usr/bin/nano"); got != "nano" {
		t.Fatalf("editorPackage = %q, want nano", got)
	}
}
