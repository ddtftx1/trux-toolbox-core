// invoke_test.go 覆盖子进程调用协议、超时、崩溃处理与 NewCommand（PK-02/PK-13/PK-14）。
package packs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInvokeProtocol(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "hello", `read -r req
case "$req" in
  *'"schema":1'*'"op":"invoke"'*'"--flag"'*)
    printf '{"schema":1,"ok":true,"exit":0}\n'
    ;;
  *)
    printf '{"schema":1,"ok":false,"exit":2,"error":"unexpected request"}\n'
    ;;
esac
`, 30)

	req := Request{
		Schema: schemaVersion,
		Op:     opInvoke,
		Argv:   []string{"--flag", "值"},
		Env:    map[string]string{"TERM": "xterm-256color"},
		Cwd:    root,
	}
	resp, stderrTail, err := Invoke(context.Background(), pkg, req)
	if err != nil {
		t.Fatalf("Invoke 失败：%v（stderr：%s）", err, stderrTail)
	}
	if !resp.OK {
		t.Errorf("Response.OK = false，error=%q", resp.Error)
	}
	if resp.Schema != schemaVersion {
		t.Errorf("Response.Schema = %d，期望 %d", resp.Schema, schemaVersion)
	}
	if resp.Exit != 0 {
		t.Errorf("Response.Exit = %d，期望 0", resp.Exit)
	}
	if stderrTail != "" {
		t.Errorf("stderr 尾部应为空，得到 %q", stderrTail)
	}
}

func TestInvokeTimeout(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "slow", "while :; do :; done\n", 30)

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, _, err := Invoke(ctx, pkg, Request{})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("超时调用应返回错误")
	}
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("期望 ErrTimeout，得到 %v", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("超时后进程未在 5s 内结束，耗时 %v", elapsed)
	}
}

// TestInvokeManifestTimeout 覆盖 manifest.timeout_sec 触发的超时（PK-13 的定时器路径）。
func TestInvokeManifestTimeout(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "slow-manifest", "while :; do :; done\n", 1)

	start := time.Now()
	_, _, err := Invoke(context.Background(), pkg, Request{})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("manifest 超时应返回错误")
	}
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("期望 ErrTimeout，得到 %v", err)
	}
	if elapsed < 500*time.Millisecond {
		t.Errorf("timeout_sec=1 却只耗时 %v，可能没有等到超时", elapsed)
	}
	if elapsed > 6*time.Second {
		t.Errorf("超时后未在 5s 宽限内结束，耗时 %v", elapsed)
	}
}

func TestInvokeCrashReportsStderr(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "crash", `i=1
while [ "$i" -le 25 ]; do
  printf 'stderr line %d\n' "$i" >&2
  i=$((i + 1))
done
exit 3
`, 30)

	_, stderrTail, err := Invoke(context.Background(), pkg, Request{})
	if err == nil {
		t.Fatal("无结果行且非 0 退出应返回错误")
	}
	message := err.Error()
	if !strings.Contains(message, "exit status 3") {
		t.Errorf("错误信息 = %q，应包含退出码", message)
	}
	if !strings.Contains(message, "stderr 尾部") {
		t.Errorf("错误信息 = %q，应包含 stderr 尾部小节", message)
	}
	if !strings.Contains(message, "stderr line 25") {
		t.Errorf("错误信息应包含最后一行 stderr：%q", message)
	}
	// 只保留尾部 20 行（第 6..25 行），第 5 行及更早的应被截掉。
	if !strings.Contains(message, "stderr line 6") {
		t.Errorf("错误信息应包含第 6 行 stderr：%q", message)
	}
	if strings.Contains(message, "stderr line 5") {
		t.Errorf("错误信息不应包含超出 20 行窗口的第 5 行：%q", message)
	}
	if len(strings.Split(stderrTail, "\n")) != MaxStderrTailLines {
		t.Errorf("stderr 尾部行数 = %d，期望 %d", len(strings.Split(stderrTail, "\n")), MaxStderrTailLines)
	}
}

func TestInvokeNoResult(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "quiet", "exit 0\n", 30)

	_, _, err := Invoke(context.Background(), pkg, Request{})
	if err == nil {
		t.Fatal("没有结果行应返回错误")
	}
	if !errors.Is(err, ErrNoResult) {
		t.Fatalf("期望 ErrNoResult，得到 %v", err)
	}
}

func TestInvokeBadResultLine(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "badline", "printf '这不是 JSON\\n'\nexit 0\n", 30)

	_, _, err := Invoke(context.Background(), pkg, Request{})
	if err == nil {
		t.Fatal("非法结果行应返回错误")
	}
	if errors.Is(err, ErrNoResult) {
		t.Fatalf("不应是 ErrNoResult，得到 %v", err)
	}
	if !strings.Contains(err.Error(), "结果行") {
		t.Errorf("错误信息 = %q，应说明结果行问题", err.Error())
	}
}

func TestInvokeUnavailable(t *testing.T) {
	pkg := Package{
		Manifest:    Manifest{Name: "needs", Entry: "bin/hello"},
		Dir:         t.TempDir(),
		Unavailable: true,
		Missing:     []string{"7zz"},
	}
	_, _, err := Invoke(context.Background(), pkg, Request{})
	if err == nil {
		t.Fatal("不可用包应返回错误")
	}
	if !strings.Contains(err.Error(), "7zz") {
		t.Errorf("错误信息 = %q，应包含缺失命令名", err.Error())
	}
}

func TestNewCommand(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "echo", "read -r req\nprintf '%s\\n' \"$req\"\n", 30)

	var sink bytes.Buffer
	cmd, err := NewCommand(context.Background(), pkg, Request{
		Schema: schemaVersion,
		Op:     opInvoke,
		Argv:   []string{"--flag"},
	}, &sink)
	if err != nil {
		t.Fatalf("NewCommand 失败：%v", err)
	}

	if cmd.Dir != pkg.Dir {
		t.Errorf("cmd.Dir = %q，期望包目录 %q", cmd.Dir, pkg.Dir)
	}
	if cmd.Stdin == nil {
		t.Error("cmd.Stdin 不能为 nil：附加包需要从 stdin 读请求")
	}
	if cmd.Cancel == nil {
		t.Error("cmd.Cancel 不能为 nil：PK-13 要求超时先 SIGTERM")
	}
	if cmd.WaitDelay != killGrace {
		t.Errorf("cmd.WaitDelay = %v，期望 %v", cmd.WaitDelay, killGrace)
	}

	// 覆盖 NewCommand 设置的「终端 + tee」，避免测试把子进程输出打到测试日志。
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		t.Fatalf("运行命令失败：%v（输出：%s）", err, output.String())
	}

	got := strings.TrimRight(output.String(), "\n")
	if got == "" {
		t.Fatal("子进程没有收到请求行")
	}
	if strings.Count(got, "\n") != 0 {
		t.Fatalf("请求必须恰好一行，实际输出：%q", got)
	}

	var decoded Request
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("请求行不是合法 JSON：%v（原文：%q）", err, got)
	}
	if decoded.Schema != schemaVersion || decoded.Op != opInvoke {
		t.Errorf("请求 = %+v，期望 schema=1/op=invoke", decoded)
	}
	if want := []string{"--flag"}; !reflect.DeepEqual(decoded.Argv, want) {
		t.Errorf("请求 Argv = %v，期望 %v", decoded.Argv, want)
	}

	// 子进程入口是包内绝对路径，不是当前目录下的同名文件。
	if want := filepath.Join(pkg.Dir, "bin", "hello"); pkg.EntryPath() != want {
		t.Errorf("EntryPath() = %q，期望 %q", pkg.EntryPath(), want)
	}
	// 命令已结束：释放计时器/context 与捕获状态。
	Release(cmd)
}

// TestNewCommandWithStderr 覆盖「交互式调用也要能拿到 stderr 尾部」的 PK-14 路径。
func TestNewCommandWithStderr(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "warn", `read -r req
printf '%s\n' "$req"
printf 'warning: 示例告警\n' >&2
printf '{"schema":1,"ok":true,"exit":0}\n'
`, 30)

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd, err := NewCommandWithStderr(
		context.Background(),
		pkg,
		Request{Schema: schemaVersion, Op: opInvoke},
		&stdoutBuf,
		&stderrBuf,
	)
	if err != nil {
		t.Fatalf("NewCommandWithStderr 失败：%v", err)
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("运行命令失败：%v（stderr：%s）", err, stderrBuf.String())
	}

	resp, err := ParseResult(stdoutBuf.String())
	if err != nil {
		t.Fatalf("从 tee 的 stdout 解析结果行失败：%v（stdout：%q）", err, stdoutBuf.String())
	}
	if !resp.OK || resp.Schema != schemaVersion {
		t.Errorf("Response = %+v，期望 ok/schema=1", resp)
	}

	if tail := StderrTail(stderrBuf.String()); !strings.Contains(tail, "warning: 示例告警") {
		t.Errorf("StderrTail() = %q，应包含子进程 stderr 内容", tail)
	}
	Release(cmd)
}

// requireFloodTools 要求测试机提供 dd/tr（用于快速生成大输出）。
func requireFloodTools(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"dd", "tr"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("本测试需要 %s：%v", tool, err)
		}
	}
}

// floodScript 生成「先刷 megabytes 兆字节 stdout，再按需输出结果行」的 sh 脚本。
func floodScript(t *testing.T, megabytes int, resultLine bool) string {
	t.Helper()
	requireFloodTools(t)

	script := fmt.Sprintf("dd if=/dev/zero bs=1048576 count=%d 2>/dev/null | tr '\\0' 'x'\n", megabytes)
	if resultLine {
		script += "printf '\\n{\"schema\":1,\"ok\":true,\"exit\":0}\\n'\n"
	} else {
		script += "exit 0\n"
	}
	return script
}

// TestInvokeFloodKeepsResult 覆盖 10MB 刷屏：只保留尾部，结果行仍能解析并提示截断。
func TestInvokeFloodKeepsResult(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "flood-result", floodScript(t, 10, true), 30)

	resp, stderrTail, err := Invoke(context.Background(), pkg, Request{Schema: schemaVersion, Op: opInvoke})
	if err != nil {
		t.Fatalf("刷屏 + 结果行应成功，得到错误：%v", err)
	}
	if !resp.OK {
		t.Errorf("Response.OK = false")
	}
	if !strings.Contains(stderrTail, outputTruncatedText) {
		t.Errorf("stderr 尾部 = %q，应包含「输出已截断」提示", stderrTail)
	}
}

// TestInvokeFloodWithoutResult 覆盖刷屏且无结果行：错误必须明确说明输出被截断。
func TestInvokeFloodWithoutResult(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "flood-bad", floodScript(t, 10, false), 30)

	_, stderrTail, err := Invoke(context.Background(), pkg, Request{Schema: schemaVersion, Op: opInvoke})
	if err == nil {
		t.Fatal("无结果行应返回错误")
	}
	if !strings.Contains(err.Error(), outputTruncatedText) {
		t.Errorf("错误信息 = %q，应包含「输出已截断」", err.Error())
	}
	if !strings.Contains(stderrTail, outputTruncatedText) {
		t.Errorf("stderr 尾部 = %q，应包含「输出已截断」", stderrTail)
	}
}

// TestInvokeStderrFlood 覆盖 stderr 刷屏：返回的 stderr 尾部有界且带截断提示。
func TestInvokeStderrFlood(t *testing.T) {
	requireFloodTools(t)
	root := t.TempDir()
	script := "dd if=/dev/zero bs=1048576 count=10 2>/dev/null | tr '\\0' 'x' >&2\n" +
		"printf '\\n{\"schema\":1,\"ok\":true,\"exit\":0}\\n'\n"
	pkg := writeTestPack(t, root, "flood-stderr", script, 30)

	resp, stderrTail, err := Invoke(context.Background(), pkg, Request{Schema: schemaVersion, Op: opInvoke})
	if err != nil {
		t.Fatalf("stderr 刷屏但 stdout 有结果行时应成功：%v", err)
	}
	if !resp.OK {
		t.Errorf("Response.OK = false")
	}
	if !strings.Contains(stderrTail, outputTruncatedText) {
		t.Errorf("stderr 尾部 = %q，应包含截断提示", stderrTail)
	}
	if lines := len(strings.Split(stderrTail, "\n")); lines > MaxStderrTailLines+1 {
		t.Errorf("stderr 尾部行数 = %d，应不超过 %d（含截断提示）", lines, MaxStderrTailLines+1)
	}
}

// TestBoundedContextStop 覆盖 boundedContext 的 stop：未触发时返回 false，且取消内部 context。
func TestBoundedContextStop(t *testing.T) {
	ctx, stop := boundedContext(context.Background(), Package{Manifest: Manifest{TimeoutSec: maxTimeoutSec}})
	if stop() {
		t.Fatal("刚创建的定时器 stop 应返回 false（未触发）")
	}
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("stop 之后内部 context 应已取消")
	}
}

// TestNewCommandReleaseLifecycle 覆盖 Release 停止计时器、清空登记表且不影响后续调用。
func TestNewCommandReleaseLifecycle(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "release", "read -r req\nprintf '{\"schema\":1,\"ok\":true,\"exit\":0}\\n'\n", maxTimeoutSec)

	baseline := registeredCommandCount()

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd, err := NewCommandWithStderr(context.Background(), pkg, Request{Schema: schemaVersion, Op: opInvoke}, &stdoutBuf, &stderrBuf)
	if err != nil {
		t.Fatalf("NewCommandWithStderr 失败：%v", err)
	}
	if got := registeredCommandCount(); got != baseline+1 {
		t.Fatalf("命令应被登记：count=%d，期望 %d", got, baseline+1)
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("运行命令失败：%v（stderr：%s）", err, stderrBuf.String())
	}

	capture := Release(cmd)
	if capture.StdoutTruncated || capture.StderrTruncated {
		t.Errorf("小输出不应截断：%+v", capture)
	}
	if capture.Stdout == "" {
		t.Error("Release 应返回捕获到的 stdout")
	}
	if _, err := ParseResult(stdoutBuf.String()); err != nil {
		t.Fatalf("Release 后调用方 buffer 应能解析结果行：%v", err)
	}
	if got := registeredCommandCount(); got != baseline {
		t.Errorf("Release 后登记表应清空：count=%d，期望 %d", got, baseline)
	}
	if again := Release(cmd); again != (Capture{}) {
		t.Errorf("重复 Release 应返回零值 Capture，得到 %+v", again)
	}

	// 第二次调用不受前一个命令的定时器/context 影响。
	var stdoutBuf2 bytes.Buffer
	cmd2, err := NewCommand(context.Background(), pkg, Request{Schema: schemaVersion, Op: opInvoke}, &stdoutBuf2)
	if err != nil {
		t.Fatalf("第二次 NewCommand 失败：%v", err)
	}
	if err := cmd2.Run(); err != nil {
		t.Fatalf("第二次运行命令失败：%v", err)
	}
	Release(cmd2)
	if _, err := ParseResult(stdoutBuf2.String()); err != nil {
		t.Fatalf("第二次调用结果行解析失败：%v", err)
	}
}

// TestNewCommandReleaseTruncated 覆盖 NewCommand 路径的限长捕获与 Release 尾部回填。
func TestNewCommandReleaseTruncated(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "flood-cmd", floodScript(t, 10, true), maxTimeoutSec)

	// 避免测试把 10MB 打到测试日志/终端。
	originalStdout := commandStdout
	originalStderr := commandStderr
	commandStdout = io.Discard
	commandStderr = io.Discard
	t.Cleanup(func() {
		commandStdout = originalStdout
		commandStderr = originalStderr
	})

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd, err := NewCommandWithStderr(context.Background(), pkg, Request{Schema: schemaVersion, Op: opInvoke}, &stdoutBuf, &stderrBuf)
	if err != nil {
		t.Fatalf("NewCommandWithStderr 失败：%v", err)
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("运行命令失败：%v", err)
	}
	// Release 前调用方 buffer 只应收到上限内的前段，不能无上限增长。
	if stdoutBuf.Len() > maxCapturedOutputBytes {
		t.Fatalf("Release 前调用方 buffer = %d 字节，应不超过上限 %d", stdoutBuf.Len(), maxCapturedOutputBytes)
	}

	capture := Release(cmd)
	if !capture.StdoutTruncated {
		t.Fatal("10MB 输出应标记 stdout 截断")
	}
	if !strings.Contains(capture.Stderr, outputTruncatedText) {
		t.Errorf("Release 返回的 Stderr = %q，应带截断提示", capture.Stderr)
	}
	if !strings.Contains(stderrBuf.String(), outputTruncatedText) {
		t.Errorf("stderr writer 应收到截断提示，得到 %q", stderrBuf.String())
	}
	resp, err := ParseResult(stdoutBuf.String())
	if err != nil {
		t.Fatalf("Release 回填尾部后应能解析结果行：%v", err)
	}
	if !resp.OK {
		t.Errorf("Response.OK = false")
	}
}

// TestInvokeWithContext 端到端验证 context 真的随请求行到达附加包（PK-19）。
func TestInvokeWithContext(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "ctx", `read -r req
case "$req" in
  *'"context":{"source":"fm","dir":"/sdcard/Download","selected":'*)
    printf '{"schema":1,"ok":true,"exit":0}\n'
    ;;
  *)
    printf '{"schema":1,"ok":false,"exit":2,"error":"unexpected context"}\n'
    ;;
esac
`, 30)

	req := Request{
		Schema: schemaVersion,
		Op:     opInvoke,
		Cwd:    root,
		Context: &InvokeContext{
			Source:   InvokeSourceFM,
			Dir:      "/sdcard/Download",
			Selected: []string{"/sdcard/Download/a.csv", "/sdcard/Download/b.csv"},
		},
	}
	resp, stderrTail, err := Invoke(context.Background(), pkg, req)
	if err != nil {
		t.Fatalf("Invoke 失败：%v（stderr：%s）", err, stderrTail)
	}
	if !resp.OK {
		t.Fatalf("附加包未收到预期 context：error=%q", resp.Error)
	}
}

// TestInvokeFusionData 端到端覆盖融合调用：context.action 到达包，data 随结果行返回（PK-23）。
func TestInvokeFusionData(t *testing.T) {
	root := t.TempDir()
	pkg := writeTestPack(t, root, "hash-pack", `read -r req
case "$req" in
  *'"source":"vf"'*'"action":"hash"'*)
    printf '{"schema":1,"ok":true,"exit":0,"data":{"algo":"MD5","value":"d41d8cd98f00b204e9800998ecf8427e"}}\n'
    ;;
  *)
    printf '{"schema":1,"ok":false,"exit":2,"error":"missing fusion context"}\n'
    ;;
esac
`, 30)

	req := Request{
		Schema: schemaVersion,
		Op:     opInvoke,
		Cwd:    root,
		Context: &InvokeContext{
			Source:   InvokeSourceVF,
			Action:   "hash",
			Selected: []string{"/sdcard/a.bin"},
		},
	}
	resp, stderrTail, err := Invoke(context.Background(), pkg, req)
	if err != nil {
		t.Fatalf("Invoke 失败：%v（stderr：%s）", err, stderrTail)
	}
	if !resp.OK {
		t.Fatalf("附加包未收到预期融合 context：error=%q", resp.Error)
	}
	if resp.Data["algo"] != "MD5" {
		t.Errorf("Data[algo] = %q，期望 MD5（data=%v）", resp.Data["algo"], resp.Data)
	}
	if len(resp.Data["value"]) != 32 {
		t.Errorf("Data[value] = %q，期望 32 位 MD5", resp.Data["value"])
	}
}
