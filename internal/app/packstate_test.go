// packstate_test.go 覆盖 packs.json 的读取/写入、损坏降级与未知字段保留（PK-20）。
package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPackStateMissing(t *testing.T) {
	t.Parallel()
	state, warning := loadPackState(t.TempDir())
	if len(state) != 0 || warning != "" {
		t.Fatalf("文件不存在应为空状态且无警告: %#v / %q", state, warning)
	}
}

func TestLoadPackStateCorrupt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, packStateFileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, warning := loadPackState(dir)
	if len(state) != 0 {
		t.Fatalf("损坏文件应按全部启用处理: %#v", state)
	}
	if warning == "" {
		t.Fatal("损坏文件必须返回降级提示（A-11）")
	}
}

func TestPackStateRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := savePackState(dir, map[string]bool{"foo": true, "bar": false}); err != nil {
		t.Fatal(err)
	}
	state, warning := loadPackState(dir)
	if warning != "" {
		t.Fatalf("读取状态警告 = %q", warning)
	}
	if !state["foo"] || state["bar"] {
		t.Fatalf("状态往返错误: %#v", state)
	}
}

// TestPackStatePreservesUnknownFields 锁定写入只改 disabled，未知顶层字段保留。
func TestPackStatePreservesUnknownFields(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seed := `{"disabled":["foo"],"future":{"keep":true}}`
	if err := os.WriteFile(filepath.Join(dir, packStateFileName), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := savePackState(dir, map[string]bool{"bar": true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, packStateFileName))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("packs.json 非法: %v\n%s", err, data)
	}
	if _, ok := doc["future"]; !ok {
		t.Fatalf("未知顶层字段被覆盖: %s", data)
	}
	var disabled []string
	if err := json.Unmarshal(doc["disabled"], &disabled); err != nil {
		t.Fatal(err)
	}
	if len(disabled) != 1 || disabled[0] != "bar" {
		t.Fatalf("disabled = %v, 期望 [bar]", disabled)
	}
}

// TestPackStatePermissions 锁定 packs.json 新文件 0600、既有权限保留。
func TestPackStatePermissions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := savePackState(dir, map[string]bool{"foo": true}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, packStateFileName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("新 packs.json 权限 = %04o, 期望 0600", got)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := savePackState(dir, map[string]bool{"bar": true}); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Fatalf("既有权限未保留: %04o", got)
	}
}
