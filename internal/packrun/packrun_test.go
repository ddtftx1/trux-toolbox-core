// packrun_test.go 用临时 shell 脚本充当附加包入口，覆盖融合模式调用协议：
// 请求/上下文到达、结果与 data 解析、无 TTY、失败/非法输出、超时与取消。
package packrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

// writeFakePackage 在临时目录写一个假附加包入口脚本，返回可调用的 packs.Package。
func writeFakePackage(t *testing.T, body string, args ...string) packs.Package {
	t.Helper()
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("创建 bin 目录失败: %v", err)
	}
	entry := filepath.Join(binDir, "fake")
	if err := os.WriteFile(entry, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("写假附加包入口失败: %v", err)
	}
	return packs.Package{
		Dir:      dir,
		Manifest: packs.Manifest{Name: "fake", Entry: "bin/fake", Args: args},
	}
}

// waitFile 轮询等待文件出现（最长 timeout）。
func waitFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待文件 %s 超时", path)
}

// TestRunSuccessRequestAndData 校验请求内容（argv/context/env/cwd）、data 解析与无 TTY。
func TestRunSuccessRequestAndData(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	requestFile := filepath.Join(dir, "request.json")
	argsFile := filepath.Join(dir, "args.txt")
	body := fmt.Sprintf(`req=$(cat)
printf '%%s' "$req" > '%s'
printf '%%s\n' "$@" > '%s'
if [ -t 0 ] || [ -t 1 ] || [ -t 2 ]; then
  printf '%%s\n' '{"schema":1,"ok":false,"error":"tty-allocated"}'
  exit 0
fi
printf 'diagnostic-noise\n' >&2
printf '%%s\n' '{"schema":1,"ok":true,"exit":0,"error":"","data":{"value":"abc","algo":"MD5"}}'
`, requestFile, argsFile)
	pkg := writeFakePackage(t, body, "--pkg-arg")

	result, err := Run(context.Background(), pkg, []string{"unpack", "--", "/tmp/a.tar.zst"}, InvokeContext{
		Source:   "xd",
		Action:   "unpack",
		Selected: []string{"/tmp/a.tar.zst"},
	})
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if !result.OK {
		t.Fatalf("Result.OK = false（错误 = %q）", result.Error)
	}
	if result.Data["value"] != "abc" || result.Data["algo"] != "MD5" {
		t.Fatalf("Result.Data = %+v", result.Data)
	}
	if result.Exit != 0 {
		t.Fatalf("Result.Exit = %d, want 0", result.Exit)
	}

	raw, err := os.ReadFile(requestFile)
	if err != nil {
		t.Fatalf("读取请求失败: %v", err)
	}
	var req struct {
		Schema  int               `json:"schema"`
		Op      string            `json:"op"`
		Argv    []string          `json:"argv"`
		Env     map[string]string `json:"env"`
		Cwd     string            `json:"cwd"`
		Context struct {
			Source   string   `json:"source"`
			Action   string   `json:"action"`
			Selected []string `json:"selected"`
		} `json:"context"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatalf("请求不是合法 JSON: %v（%q）", err, string(raw))
	}
	if req.Schema != 1 || req.Op != "invoke" {
		t.Fatalf("请求 schema/op = %d/%q", req.Schema, req.Op)
	}
	if strings.Join(req.Argv, " ") != "unpack -- /tmp/a.tar.zst" {
		t.Fatalf("argv = %v", req.Argv)
	}
	if req.Context.Source != "xd" || req.Context.Action != "unpack" {
		t.Fatalf("context = %+v", req.Context)
	}
	if len(req.Context.Selected) != 1 || req.Context.Selected[0] != "/tmp/a.tar.zst" {
		t.Fatalf("context.selected = %v", req.Context.Selected)
	}
	if req.Env["TERM"] == "" {
		t.Fatalf("env.TERM 为空: %+v", req.Env)
	}
	if wantCwd, _ := os.Getwd(); req.Cwd != wantCwd {
		t.Fatalf("cwd = %q, want %q", req.Cwd, wantCwd)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("读取进程参数失败: %v", err)
	}
	if strings.TrimSpace(string(args)) != "--pkg-arg" {
		t.Fatalf("进程参数 = %q，期望 --pkg-arg", string(args))
	}
}

// TestRunOkFalse 包返回 ok:false 不算调用错误，Result 携带 error/exit。
func TestRunOkFalse(t *testing.T) {
	t.Parallel()
	pkg := writeFakePackage(t, `cat >/dev/null
printf '无法解压\n' >&2
printf '%s\n' '{"schema":1,"ok":false,"exit":2,"error":"unsupported archive"}'
`)
	result, err := Run(context.Background(), pkg, []string{"unpack"}, InvokeContext{Source: "xd", Action: "unpack"})
	if err != nil {
		t.Fatalf("ok:false 不应返回调用错误: %v", err)
	}
	if result.OK {
		t.Fatal("Result.OK 应为 false")
	}
	if result.Error != "unsupported archive" || result.Exit != 2 {
		t.Fatalf("Result = %+v", result)
	}
}

// TestRunInvalidStdout 非 JSON 输出 → 错误，且错误文案包含 stderr 最后一行。
func TestRunInvalidStdout(t *testing.T) {
	t.Parallel()
	pkg := writeFakePackage(t, `cat >/dev/null
printf '这是错误日志\n' >&2
printf 'not-json-at-all\n'
`)
	_, err := Run(context.Background(), pkg, nil, InvokeContext{Source: "xd", Action: "unpack"})
	if err == nil {
		t.Fatal("非 JSON 输出应返回错误")
	}
	if !strings.Contains(err.Error(), "这是错误日志") {
		t.Fatalf("错误文案未包含 stderr 尾部: %v", err)
	}
}

// TestRunEmptyStdout 空 stdout → 错误。
func TestRunEmptyStdout(t *testing.T) {
	t.Parallel()
	pkg := writeFakePackage(t, "cat >/dev/null\nexit 0\n")
	if _, err := Run(context.Background(), pkg, nil, InvokeContext{Source: "xd", Action: "unpack"}); err == nil {
		t.Fatal("空 stdout 应返回错误")
	}
}

// TestRunResultAfterNoisyStdout 结果行在大量输出之后仍能被正确读取（尾部保留）。
func TestRunResultAfterNoisyStdout(t *testing.T) {
	t.Parallel()
	pkg := writeFakePackage(t, `cat >/dev/null
i=0
while [ $i -lt 2000 ]; do
  printf 'noise-line-%s\n' "$i"
  i=$((i+1))
done
printf '%s\n' '{"schema":1,"ok":true,"exit":0,"data":{"value":"tail-ok"}}'
`)
	result, err := Run(context.Background(), pkg, nil, InvokeContext{Source: "xd", Action: "hash"})
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if !result.OK || result.Data["value"] != "tail-ok" {
		t.Fatalf("Result = %+v", result)
	}
}

// TestRunTimeout 内部 300s 超时可被包内测试注入缩短，返回 ErrTimeout 且进程被杀。
func TestRunTimeout(t *testing.T) {
	orig := invokeTimeout
	invokeTimeout = 100 * time.Millisecond
	t.Cleanup(func() { invokeTimeout = orig })

	// exec 让 shell 自身被 sleep 替换：SIGTERM 直接结束进程，不会留下孙进程持有管道。
	pkg := writeFakePackage(t, "cat >/dev/null\nexec sleep 30\n")
	start := time.Now()
	_, err := Run(context.Background(), pkg, nil, InvokeContext{Source: "xd", Action: "unpack"})
	elapsed := time.Since(start)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("错误 = %v, want ErrTimeout", err)
	}
	if elapsed > 8*time.Second {
		t.Fatalf("超时退出耗时 %v，疑似未终止子进程", elapsed)
	}
}

// TestRunCancel 调用方取消：先 SIGTERM，3s 兜底 SIGKILL，返回 context.Canceled。
func TestRunCancel(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "started")
	pkg := writeFakePackage(t, fmt.Sprintf(`cat >/dev/null
: > '%s'
exec sleep 30
`, marker))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Run(ctx, pkg, nil, InvokeContext{Source: "xd", Action: "unpack"})
		done <- err
	}()
	waitFile(t, marker, 5*time.Second)
	start := time.Now()
	cancel()
	var err error
	select {
	case err = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("取消后 Run 未返回（子进程可能残留）")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("错误 = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 8*time.Second {
		t.Fatalf("取消耗时 %v", elapsed)
	}
}

// TestRunMissingEntry 入口不存在 → 错误。
func TestRunMissingEntry(t *testing.T) {
	t.Parallel()
	pkg := packs.Package{Dir: t.TempDir(), Manifest: packs.Manifest{Name: "fake", Entry: "bin/missing"}}
	if _, err := Run(context.Background(), pkg, nil, InvokeContext{Source: "xd", Action: "unpack"}); err == nil {
		t.Fatal("入口缺失应返回错误")
	}
}

// TestRunUnavailable 附加包不可用（requires 缺失）→ 错误。
func TestRunUnavailable(t *testing.T) {
	t.Parallel()
	pkg := packs.Package{
		Dir:         t.TempDir(),
		Manifest:    packs.Manifest{Name: "fake", Entry: "bin/fake"},
		Unavailable: true,
		Missing:     []string{"7zz"},
	}
	_, err := Run(context.Background(), pkg, nil, InvokeContext{Source: "xd", Action: "unpack"})
	if err == nil || !strings.Contains(err.Error(), "附加包不可用") || !strings.Contains(err.Error(), "7zz") {
		t.Fatalf("错误 = %v", err)
	}
}

// TestRunDataAbsent data 缺失时 Result.Data 为 nil，不报错。
func TestRunDataAbsent(t *testing.T) {
	t.Parallel()
	pkg := writeFakePackage(t, `cat >/dev/null
printf '%s\n' '{"schema":1,"ok":true,"exit":0}'
`)
	result, err := Run(context.Background(), pkg, nil, InvokeContext{Source: "xd", Action: "pack"})
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if result.Data != nil {
		t.Fatalf("Data = %+v, want nil", result.Data)
	}
}

// TestRunCancelKillsGrandchildren 取消时向进程组发 SIGTERM，包派生的孙进程不得残留。
func TestRunCancelKillsGrandchildren(t *testing.T) {
	dir := t.TempDir()
	childPIDFile := filepath.Join(dir, "child.pid")
	started := filepath.Join(dir, "started")
	pkg := writeFakePackage(t, fmt.Sprintf(`cat >/dev/null
sleep 30 &
echo $! > '%s'
: > '%s'
wait
`, childPIDFile, started))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Run(ctx, pkg, nil, InvokeContext{Source: "xd", Action: "unpack"})
		done <- err
	}()
	waitFile(t, started, 5*time.Second)
	raw, err := os.ReadFile(childPIDFile)
	if err != nil {
		t.Fatalf("读取孙进程 PID 失败: %v", err)
	}
	var childPID int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &childPID); err != nil || childPID <= 0 {
		t.Fatalf("孙进程 PID 非法: %q", string(raw))
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("错误 = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("取消后 Run 未返回")
	}
	// 给 SIGTERM 一点生效时间，然后确认孙进程已消失。
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := syscall.Kill(childPID, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("孙进程 %d 仍存活（err=%v）", childPID, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestRunRawDataRootsArray M9：data 可为 {"roots":[...]} 数组，RawData 原样保留，
// Data（map[string]string）不强行填充、旧行为不变。
func TestRunRawDataRootsArray(t *testing.T) {
	t.Parallel()
	pkg := writeFakePackage(t, `cat >/dev/null
printf '%s\n' '{"schema":1,"ok":true,"exit":0,"data":{"roots":[{"label":"Download"},{"label":"Documents"}]}}'
`)
	result, err := Run(context.Background(), pkg, []string{"--op", "saf-roots"}, InvokeContext{Source: "vfs", Action: "storage"})
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if !result.OK {
		t.Fatalf("Result.OK = false")
	}
	if len(result.RawData) == 0 {
		t.Fatal("RawData 为空，应保留 data 原始 JSON")
	}
	var payload struct {
		Roots []struct {
			Label string `json:"label"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(result.RawData, &payload); err != nil {
		t.Fatalf("RawData 不是合法 JSON: %v（%q）", err, string(result.RawData))
	}
	if len(payload.Roots) != 2 || payload.Roots[0].Label != "Download" || payload.Roots[1].Label != "Documents" {
		t.Fatalf("roots = %+v", payload.Roots)
	}
	if result.Data != nil {
		t.Fatalf("数组 data 不应填充 map[string]string，得到 %+v", result.Data)
	}
}

// TestRunRawDataEntriesArray M9：saf-list 的 entries 数组。
func TestRunRawDataEntriesArray(t *testing.T) {
	t.Parallel()
	pkg := writeFakePackage(t, `cat >/dev/null
printf '%s\n' '{"schema":1,"ok":true,"exit":0,"data":{"entries":[{"name":"a.txt","dir":false,"size":123,"mtime":1700000000},{"name":"sub","dir":true,"size":0,"mtime":0}]}}'
`)
	result, err := Run(context.Background(), pkg, []string{"--op", "saf-list", "--path", "saf:/Download"}, InvokeContext{Source: "vfs", Action: "storage"})
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	var payload struct {
		Entries []struct {
			Name  string `json:"name"`
			Dir   bool   `json:"dir"`
			Size  int64  `json:"size"`
			Mtime int64  `json:"mtime"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(result.RawData, &payload); err != nil {
		t.Fatalf("RawData 解析失败: %v（%q）", err, string(result.RawData))
	}
	if len(payload.Entries) != 2 {
		t.Fatalf("entries = %+v", payload.Entries)
	}
	if payload.Entries[0].Name != "a.txt" || payload.Entries[0].Dir || payload.Entries[0].Size != 123 || payload.Entries[0].Mtime != 1700000000 {
		t.Fatalf("entries[0] = %+v", payload.Entries[0])
	}
	if !payload.Entries[1].Dir || payload.Entries[1].Name != "sub" {
		t.Fatalf("entries[1] = %+v", payload.Entries[1])
	}
}

// TestRunRawDataStringObject M9：data 为字符串对象时 Data 与 RawData 同时可用（旧行为不变）。
func TestRunRawDataStringObject(t *testing.T) {
	t.Parallel()
	pkg := writeFakePackage(t, `cat >/dev/null
printf '%s\n' '{"schema":1,"ok":true,"exit":0,"data":{"algo":"SHA-512","value":"deadbeef"}}'
`)
	result, err := Run(context.Background(), pkg, []string{"--op", "hash", "--algo", "SHA-512"}, InvokeContext{Source: "vf", Action: "hash"})
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if result.Data["algo"] != "SHA-512" || result.Data["value"] != "deadbeef" {
		t.Fatalf("Data = %+v", result.Data)
	}
	if len(result.RawData) == 0 {
		t.Fatal("RawData 为空")
	}
	var raw map[string]string
	if err := json.Unmarshal(result.RawData, &raw); err != nil || raw["value"] != "deadbeef" {
		t.Fatalf("RawData = %q（err=%v）", string(result.RawData), err)
	}
}
