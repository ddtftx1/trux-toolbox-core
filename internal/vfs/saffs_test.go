// saffs_test.go 覆盖 SAFFS 哑转发：roots/list/read/write/mkdir/rm、临时文件清理、
// 错误映射与不可用降级；另含一条真实 fake 插件脚本的端到端用例。
package vfs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddtftx1/trux-toolbox-core/internal/packrun"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

// argAfter 返回 argv 中 flag 之后的值。
func argAfter(argv []string, flag string) string {
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == flag {
			return argv[i+1]
		}
	}
	return ""
}

// fakeSAFRunner 是可注入的假附加包：按 --op 返回固定 data 或记录副作用。
type fakeSAFRunner struct {
	calls        [][]string
	contexts     []packrun.InvokeContext
	roots        json.RawMessage
	entries      map[string]json.RawMessage
	readContents map[string][]byte
	writes       map[string][]byte
	mkdirs       []string
	removes      []string
	failOp       string
	failMessage  string
	runErr       error
}

// run 实现 runner。
func (f *fakeSAFRunner) run(_ context.Context, _ packs.Package, argv []string, ictx packrun.InvokeContext) (packrun.Result, error) {
	f.calls = append(f.calls, append([]string(nil), argv...))
	f.contexts = append(f.contexts, ictx)
	if f.runErr != nil {
		return packrun.Result{}, f.runErr
	}
	op := argAfter(argv, "--op")
	if f.failOp == op {
		return packrun.Result{OK: false, Error: f.failMessage}, nil
	}
	switch op {
	case "saf-roots":
		return packrun.Result{OK: true, RawData: f.roots}, nil
	case "saf-list":
		path := argAfter(argv, "--path")
		raw := f.entries[path]
		if raw == nil {
			raw = json.RawMessage(`{"entries":[]}`)
		}
		return packrun.Result{OK: true, RawData: raw}, nil
	case "saf-read":
		src := argAfter(argv, "--src")
		dest := argAfter(argv, "--dest")
		if err := os.WriteFile(dest, f.readContents[src], 0o644); err != nil {
			return packrun.Result{}, err
		}
		return packrun.Result{OK: true}, nil
	case "saf-write":
		src := argAfter(argv, "--src")
		dest := argAfter(argv, "--dest")
		data, err := os.ReadFile(src)
		if err != nil {
			return packrun.Result{}, err
		}
		if f.writes == nil {
			f.writes = map[string][]byte{}
		}
		f.writes[dest] = append([]byte(nil), data...)
		return packrun.Result{OK: true}, nil
	case "saf-mkdir":
		f.mkdirs = append(f.mkdirs, argAfter(argv, "--path"))
		return packrun.Result{OK: true}, nil
	case "saf-rm":
		f.removes = append(f.removes, argAfter(argv, "--path"))
		return packrun.Result{OK: true}, nil
	default:
		return packrun.Result{OK: true}, nil
	}
}

// newFakeSAFFS 构造注入了假 runner 的 SAFFS。
func newFakeSAFFS(t *testing.T) (*SAFFS, *fakeSAFRunner) {
	t.Helper()
	pkg := packs.Package{
		Dir:      t.TempDir(),
		Manifest: packs.Manifest{Name: "storage-fake", Entry: "bin/fake"},
	}
	runner := &fakeSAFRunner{readContents: map[string][]byte{}}
	return &SAFFS{pkg: pkg, run: runner.run}, runner
}

// tempDirEntries 返回目录下的条目名（用于确认临时文件已清理）。
func tempDirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取临时目录失败: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestSAFSSchemeAndCapabilities(t *testing.T) {
	t.Parallel()
	fs, _ := newFakeSAFFS(t)
	if fs.Scheme() != SchemeSAF {
		t.Fatalf("Scheme = %v", fs.Scheme())
	}
	caps := fs.Capabilities()
	if caps.Preview || caps.Rename || caps.Chmod || caps.Symlink {
		t.Fatalf("SAF Capabilities 应全 false，得到 %+v", caps)
	}
}

func TestSAFFSListRoots(t *testing.T) {
	t.Parallel()
	fs, runner := newFakeSAFFS(t)
	runner.roots = json.RawMessage(`{"roots":[{"label":"Download"},{"label":"Documents"}]}`)
	entries, err := fs.List(context.Background(), SAFRoot)
	if err != nil {
		t.Fatalf("List 根失败: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("根条目 = %+v", entries)
	}
	for index, want := range []string{"Download", "Documents"} {
		entry := entries[index]
		if entry.Name != want || !entry.Dir || entry.Size != -1 || entry.Mode != 0o755 {
			t.Fatalf("根条目[%d] = %+v", index, entry)
		}
	}
	if len(runner.calls) != 1 || strings.Join(runner.calls[0], " ") != "--op saf-roots" {
		t.Fatalf("argv = %v", runner.calls)
	}
	if runner.contexts[0].Source != "vfs" || runner.contexts[0].Action != "storage" {
		t.Fatalf("context = %+v", runner.contexts[0])
	}
}

func TestSAFFSListEntries(t *testing.T) {
	t.Parallel()
	fs, runner := newFakeSAFRunnerWithEntries(t)
	entries, err := fs.List(context.Background(), "saf:/Download")
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	file := entries[0]
	if file.Name != "a.txt" || file.Dir || file.Size != 123 || file.Mode != 0o644 {
		t.Fatalf("a.txt = %+v", file)
	}
	if file.ModTime.Unix() != 1700000000 {
		t.Fatalf("a.txt mtime = %v", file.ModTime)
	}
	dir := entries[1]
	if dir.Name != "sub" || !dir.Dir || dir.Mode != 0o755 || !dir.ModTime.IsZero() {
		t.Fatalf("sub = %+v", dir)
	}
	wantArgv := []string{"--op", "saf-list", "--path", "saf:/Download"}
	if strings.Join(runner.calls[0], "\x00") != strings.Join(wantArgv, "\x00") {
		t.Fatalf("argv = %v, want %v", runner.calls[0], wantArgv)
	}
}

// newFakeSAFRunnerWithEntries 构造带 saf-list 数据的假 SAFFS。
func newFakeSAFRunnerWithEntries(t *testing.T) (*SAFFS, *fakeSAFRunner) {
	t.Helper()
	fs, runner := newFakeSAFFS(t)
	runner.entries = map[string]json.RawMessage{
		"saf:/Download": json.RawMessage(`{"entries":[{"name":"a.txt","dir":false,"size":123,"mtime":1700000000},{"name":"sub","dir":true,"size":0,"mtime":0}]}`),
	}
	return fs, runner
}

func TestSAFFSPathPassedUnchanged(t *testing.T) {
	t.Parallel()
	fs, runner := newFakeSAFFS(t)
	runner.entries = map[string]json.RawMessage{"saf:/Download/a b.txt": json.RawMessage(`{"entries":[]}`)}
	if _, err := fs.List(context.Background(), "saf:/Download/a b.txt"); err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if got := argAfter(runner.calls[0], "--path"); got != "saf:/Download/a b.txt" {
		t.Fatalf("--path = %q, 应原样传递", got)
	}
}

func TestSAFFSStat(t *testing.T) {
	t.Parallel()
	fs, runner := newFakeSAFRunnerWithEntries(t)
	root, err := fs.Stat(context.Background(), SAFRoot)
	if err != nil || !root.Dir || root.Size != -1 {
		t.Fatalf("Stat 根 = %+v, err=%v", root, err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("Stat 根不应调用附加包: %v", runner.calls)
	}
	file, err := fs.Stat(context.Background(), "saf:/Download/a.txt")
	if err != nil || file.Name != "a.txt" || file.Size != 123 {
		t.Fatalf("Stat 文件 = %+v, err=%v", file, err)
	}
	if _, err := fs.Stat(context.Background(), "saf:/Download/missing"); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("Stat 缺失错误 = %v", err)
	}
}

func TestSAFFSReadFileCleansTemp(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	fs, runner := newFakeSAFFS(t)
	runner.readContents["saf:/Download/a.txt"] = []byte("content")
	data, err := fs.ReadFile(context.Background(), "saf:/Download/a.txt")
	if err != nil || string(data) != "content" {
		t.Fatalf("ReadFile = %q, %v", data, err)
	}
	if got := argAfter(runner.calls[0], "--src"); got != "saf:/Download/a.txt" {
		t.Fatalf("saf-read --src = %q", got)
	}
	dest := argAfter(runner.calls[0], "--dest")
	if !strings.HasPrefix(dest, tmp) || !strings.Contains(filepath.Base(dest), "trux-saf-") {
		t.Fatalf("saf-read --dest = %q, 应位于 $TMPDIR/trux-saf-*", dest)
	}
	if left := tempDirEntries(t, tmp); len(left) != 0 {
		t.Fatalf("ReadFile 后临时文件残留: %v", left)
	}
}

func TestSAFFSReadFileFailureCleansTemp(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	fs, runner := newFakeSAFFS(t)
	runner.failOp = "saf-read"
	runner.failMessage = "需重新授权"
	_, err := fs.ReadFile(context.Background(), "saf:/Download/a.txt")
	if err == nil || !strings.Contains(err.Error(), "需重新授权") {
		t.Fatalf("错误 = %v", err)
	}
	if left := tempDirEntries(t, tmp); len(left) != 0 {
		t.Fatalf("saf-read 失败后临时文件残留: %v", left)
	}
}

func TestSAFFSOpenReadCleansTempOnClose(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	fs, runner := newFakeSAFFS(t)
	runner.readContents["saf:/Download/a.txt"] = []byte("stream")
	reader, err := fs.OpenRead(context.Background(), "saf:/Download/a.txt")
	if err != nil {
		t.Fatalf("OpenRead 失败: %v", err)
	}
	if left := tempDirEntries(t, tmp); len(left) != 1 {
		t.Fatalf("OpenRead 后临时文件数 = %v", left)
	}
	buf := make([]byte, 6)
	if n, _ := reader.Read(buf); n != 6 || string(buf) != "stream" {
		t.Fatalf("读取 = %q", buf)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}
	if left := tempDirEntries(t, tmp); len(left) != 0 {
		t.Fatalf("Close 后临时文件残留: %v", left)
	}
}

func TestSAFFSWriteFileUsesTempAndCleans(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	fs, runner := newFakeSAFFS(t)
	if err := fs.WriteFile(context.Background(), "saf:/Download/new.txt", []byte("new-data")); err != nil {
		t.Fatalf("WriteFile 失败: %v", err)
	}
	if got := string(runner.writes["saf:/Download/new.txt"]); got != "new-data" {
		t.Fatalf("saf-write 内容 = %q", got)
	}
	src := argAfter(runner.calls[0], "--src")
	if !strings.HasPrefix(src, tmp) {
		t.Fatalf("saf-write --src = %q, 应位于 $TMPDIR", src)
	}
	if left := tempDirEntries(t, tmp); len(left) != 0 {
		t.Fatalf("WriteFile 后临时文件残留: %v", left)
	}
}

func TestSAFFSCreateCommitsOnClose(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	fs, runner := newFakeSAFFS(t)
	writer, err := fs.Create(context.Background(), "saf:/Download/create.txt")
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if _, err := writer.Write([]byte("created")); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("Close 前不应调用附加包: %v", runner.calls)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}
	if got := string(runner.writes["saf:/Download/create.txt"]); got != "created" {
		t.Fatalf("saf-write 内容 = %q", got)
	}
	if left := tempDirEntries(t, tmp); len(left) != 0 {
		t.Fatalf("Create.Close 后临时文件残留: %v", left)
	}
}

func TestSAFFSMkdirAndRemove(t *testing.T) {
	t.Parallel()
	fs, runner := newFakeSAFFS(t)
	if err := fs.Mkdir(context.Background(), "saf:/Download/new"); err != nil {
		t.Fatalf("Mkdir 失败: %v", err)
	}
	if len(runner.mkdirs) != 1 || runner.mkdirs[0] != "saf:/Download/new" {
		t.Fatalf("mkdir 记录 = %v", runner.mkdirs)
	}
	wantMkdir := []string{"--op", "saf-mkdir", "--path", "saf:/Download/new"}
	if strings.Join(runner.calls[0], "\x00") != strings.Join(wantMkdir, "\x00") {
		t.Fatalf("mkdir argv = %v", runner.calls[0])
	}
	if err := fs.Remove(context.Background(), "saf:/Download/old", true); err != nil {
		t.Fatalf("Remove 失败: %v", err)
	}
	if len(runner.removes) != 1 || runner.removes[0] != "saf:/Download/old" {
		t.Fatalf("rm 记录 = %v", runner.removes)
	}
}

func TestSAFFSPluginError(t *testing.T) {
	t.Parallel()
	fs, runner := newFakeSAFFS(t)
	runner.failOp = "saf-rm"
	runner.failMessage = "需重新授权"
	err := fs.Remove(context.Background(), "saf:/Download/x", false)
	if err == nil || !strings.Contains(err.Error(), "需重新授权") {
		t.Fatalf("错误 = %v", err)
	}
}

func TestSAFFSRunnerError(t *testing.T) {
	t.Parallel()
	fs, runner := newFakeSAFFS(t)
	runner.runErr = errors.New("network down")
	if _, err := fs.List(context.Background(), SAFRoot); err == nil || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("错误 = %v", err)
	}
}

func TestSAFFSUnavailable(t *testing.T) {
	t.Parallel()
	fs := NewSAFFS(packs.Package{})
	ctx := context.Background()
	checks := map[string]error{
		"List":      nil,
		"Stat":      nil,
		"ReadFile":  nil,
		"OpenRead":  nil,
		"WriteFile": nil,
		"Mkdir":     nil,
		"Remove":    nil,
		"Create":    nil,
	}
	_, checks["List"] = fs.List(ctx, SAFRoot)
	_, checks["Stat"] = fs.Stat(ctx, SAFRoot)
	_, checks["ReadFile"] = fs.ReadFile(ctx, "saf:/Download/a.txt")
	_, checks["OpenRead"] = fs.OpenRead(ctx, "saf:/Download/a.txt")
	checks["WriteFile"] = fs.WriteFile(ctx, "saf:/Download/a.txt", nil)
	checks["Mkdir"] = fs.Mkdir(ctx, "saf:/Download")
	checks["Remove"] = fs.Remove(ctx, "saf:/Download/a.txt", false)
	_, checks["Create"] = fs.Create(ctx, "saf:/Download/a.txt")
	for name, err := range checks {
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s 错误 = %v, want ErrUnavailable", name, err)
		}
	}
	// requires 缺失的包同样不可用。
	unavailable := NewSAFFS(packs.Package{Manifest: packs.Manifest{Name: "storage-fake", Entry: "bin/fake"}, Unavailable: true, Missing: []string{"missing-cmd"}})
	if _, err := unavailable.List(ctx, SAFRoot); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("requires 缺失时错误 = %v", err)
	}
}

func TestSAFFSNotSAFPath(t *testing.T) {
	t.Parallel()
	fs, _ := newFakeSAFFS(t)
	ctx := context.Background()
	if _, err := fs.List(ctx, "/tmp"); !errors.Is(err, ErrNotSAF) {
		t.Fatalf("List 错误 = %v", err)
	}
	if err := fs.WriteFile(ctx, "/tmp/a.txt", nil); !errors.Is(err, ErrNotSAF) {
		t.Fatalf("WriteFile 错误 = %v", err)
	}
	if _, err := fs.ReadFile(ctx, "/tmp/a.txt"); !errors.Is(err, ErrNotSAF) {
		t.Fatalf("ReadFile 错误 = %v", err)
	}
}

// TestSAFFSWithFakePlugin 用真实 fake 插件脚本走完整 packrun 管线：
// 验证 roots/entries 数组 RawData、saf-read 中转与临时文件清理。
func TestSAFFSWithFakePlugin(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 融合模式下 argv 在 stdin 请求 JSON 里（不是进程参数）：脚本读一行请求，
	// 用子串判断 --op，用 sed 提取 --dest。
	script := `#!/bin/sh
req=$(cat)
case "$req" in
  *saf-roots*)
    printf '%s\n' '{"schema":1,"ok":true,"exit":0,"data":{"roots":[{"label":"Download"}]}}'
    ;;
  *saf-list*)
    printf '%s\n' '{"schema":1,"ok":true,"exit":0,"data":{"entries":[{"name":"a.txt","dir":false,"size":3,"mtime":1700000000}]}}'
    ;;
  *saf-read*)
    dest=$(printf '%s' "$req" | sed -n 's/.*"--dest","\([^"]*\)".*/\1/p')
    printf 'abc' > "$dest"
    printf '%s\n' '{"schema":1,"ok":true,"exit":0,"data":{}}'
    ;;
  *)
    printf '%s\n' '{"schema":1,"ok":false,"error":"unknown-op"}'
    ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "fake"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := packs.Package{Dir: dir, Manifest: packs.Manifest{Name: "storage-fake", Entry: "bin/fake"}}
	fs := NewSAFFS(pkg)
	ctx := context.Background()

	roots, err := fs.List(ctx, SAFRoot)
	if err != nil || len(roots) != 1 || roots[0].Name != "Download" || !roots[0].Dir {
		t.Fatalf("fake 插件 roots = %+v, err=%v", roots, err)
	}
	entries, err := fs.List(ctx, "saf:/Download")
	if err != nil || len(entries) != 1 || entries[0].Name != "a.txt" || entries[0].Size != 3 {
		t.Fatalf("fake 插件 entries = %+v, err=%v", entries, err)
	}
	data, err := fs.ReadFile(ctx, "saf:/Download/a.txt")
	if err != nil || string(data) != "abc" {
		t.Fatalf("fake 插件 ReadFile = %q, %v", data, err)
	}
	if left := tempDirEntries(t, tmp); len(left) != 0 {
		t.Fatalf("fake 插件 ReadFile 后临时文件残留: %v", left)
	}
}
