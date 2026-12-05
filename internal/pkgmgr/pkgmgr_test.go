// pkgmgr_test.go 覆盖 pkg 检测、包名映射、命令参数、流式输出、失败与超时/取消。
package pkgmgr

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// writeFakePkg 在 dir 下写一个假 pkg 脚本（模拟真实 exec 路径）。
func writeFakePkg(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "pkg")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("写假 pkg 失败: %v", err)
	}
	return path
}

// fakeLookPath 返回只认 pkg 的 LookPath。
func fakeLookPath(bin string) func(string) (string, error) {
	return func(name string) (string, error) {
		if name != pkgCommand {
			return "", exec.ErrNotFound
		}
		return bin, nil
	}
}

// recordWriter 记录写入次数与完整内容。
type recordWriter struct {
	mu     sync.Mutex
	writes int
	buf    bytes.Buffer
}

func (w *recordWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writes++
	return w.buf.Write(p)
}

func (w *recordWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func (w *recordWriter) Writes() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writes
}

func TestPackageFor(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"7zz":   "7zip",
		"7z":    "7zip",
		"unrar": "unrar",
		"tar":   "tar",
	}
	for tool, want := range cases {
		got, ok := PackageFor(tool)
		if !ok || got != want {
			t.Fatalf("PackageFor(%q) = (%q,%v), want (%q,true)", tool, got, ok, want)
		}
	}
	if _, ok := PackageFor("rar"); ok {
		t.Fatal("rar 不应有可安装包（AR-07）")
	}
	if _, ok := PackageFor("unknown"); ok {
		t.Fatal("未知工具应返回 ok=false")
	}
	// 空白容忍。
	if got, ok := PackageFor(" 7zz "); !ok || got != "7zip" {
		t.Fatalf("PackageFor 应 TrimSpace: %q %v", got, ok)
	}
}

func TestAvailable(t *testing.T) {
	t.Parallel()
	if !Available(Options{LookPath: func(string) (string, error) { return "/usr/bin/pkg", nil }}) {
		t.Fatal("pkg 存在时 Available 应为 true")
	}
	if Available(Options{LookPath: func(string) (string, error) { return "", exec.ErrNotFound }}) {
		t.Fatal("pkg 缺失时 Available 应为 false")
	}
}

func TestInstallInjectedArgsAndChunks(t *testing.T) {
	t.Parallel()
	var gotName string
	var gotArgs []string
	data := []byte(strings.Repeat("安装输出行\n", 3000)) // 远大于 streamChunkSize，验证分块
	var out recordWriter
	err := Install(context.Background(), Options{
		LookPath: fakeLookPath("/usr/bin/pkg"),
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			gotName, gotArgs = name, append([]string(nil), args...)
			return data, nil
		},
	}, "7zip", &out)
	if err != nil {
		t.Fatalf("Install 失败: %v", err)
	}
	if gotName != "/usr/bin/pkg" {
		t.Fatalf("命令 = %q, want /usr/bin/pkg（必须是 LookPath 绝对路径）", gotName)
	}
	if want := []string{"install", "-y", "7zip"}; strings.Join(gotArgs, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("参数 = %v, want %v", gotArgs, want)
	}
	if out.String() != string(data) {
		t.Fatalf("输出内容不一致（len %d vs %d）", len(out.String()), len(data))
	}
	if out.Writes() < 2 {
		t.Fatalf("应分块写入（写入次数 %d）", out.Writes())
	}
}

func TestInstallRealExecStreamsMergedOutput(t *testing.T) {
	t.Parallel()
	pkg := writeFakePkg(t, t.TempDir(), "echo stdout-line\n echo stderr-line >&2\n")
	var out recordWriter
	if err := Install(context.Background(), Options{LookPath: fakeLookPath(pkg)}, "7zip", &out); err != nil {
		t.Fatalf("Install 失败: %v", err)
	}
	content := out.String()
	for _, want := range []string{"stdout-line", "stderr-line"} {
		if !strings.Contains(content, want) {
			t.Fatalf("合流输出缺少 %q：%q", want, content)
		}
	}
}

func TestInstallRealExitError(t *testing.T) {
	t.Parallel()
	pkg := writeFakePkg(t, t.TempDir(), "echo fail-line\nexit 3\n")
	var out recordWriter
	err := Install(context.Background(), Options{LookPath: fakeLookPath(pkg)}, "7zip", &out)
	if err == nil {
		t.Fatal("退出码非 0 应返回错误")
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("错误类型 = %T, want *exec.ExitError: %v", err, err)
	}
	if !strings.Contains(out.String(), "fail-line") {
		t.Fatalf("失败输出未回显: %q", out.String())
	}
}

func TestInstallFailureInjected(t *testing.T) {
	t.Parallel()
	boom := errors.New("network down")
	var out recordWriter
	err := Install(context.Background(), Options{
		LookPath: fakeLookPath("/usr/bin/pkg"),
		Run: func(context.Context, string, ...string) ([]byte, error) {
			return []byte("错误输出\n"), boom
		},
	}, "7zip", &out)
	if !errors.Is(err, boom) {
		t.Fatalf("错误 = %v, want %v", err, boom)
	}
	if !strings.Contains(out.String(), "错误输出") {
		t.Fatalf("失败前输出未回显: %q", out.String())
	}
}

func TestInstallPkgMissing(t *testing.T) {
	t.Parallel()
	called := false
	err := Install(context.Background(), Options{
		LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
		Run: func(context.Context, string, ...string) ([]byte, error) {
			called = true
			return nil, nil
		},
	}, "7zip", nil)
	if !errors.Is(err, ErrPkgUnavailable) {
		t.Fatalf("错误 = %v, want ErrPkgUnavailable", err)
	}
	if !strings.Contains(err.Error(), "非 Termux 环境，无法自动安装") {
		t.Fatalf("文案 = %q", err.Error())
	}
	if called {
		t.Fatal("pkg 缺失时不得执行命令")
	}
}

func TestInstallRespectsParentContext(t *testing.T) {
	t.Parallel()
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := Install(ctx, Options{
		LookPath: fakeLookPath("/usr/bin/pkg"),
		Run: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
			<-ctx.Done()
			return []byte("被取消\n"), ctx.Err()
		},
	}, "7zip", &bytes.Buffer{})
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("错误 = %v, want deadline/canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("取消未及时返回: %v", elapsed)
	}
}

func TestInstallInvalidPackage(t *testing.T) {
	t.Parallel()
	for _, pkg := range []string{"", "   ", "7 zip", "7zip;rm", "a\nb"} {
		if err := Install(context.Background(), Options{LookPath: fakeLookPath("/usr/bin/pkg")}, pkg, nil); !errors.Is(err, ErrInvalidPackage) {
			t.Fatalf("包名 %q 应返回 ErrInvalidPackage，得到 %v", pkg, err)
		}
	}
}

func TestCommand(t *testing.T) {
	t.Parallel()
	if got := Command("7zip"); got != "pkg install -y 7zip" {
		t.Fatalf("Command = %q", got)
	}
}

// TestInstallNilOut pkg 缺失时的错误不应因 out=nil 而 panic。
func TestInstallNilOut(t *testing.T) {
	t.Parallel()
	err := Install(context.Background(), Options{LookPath: func(string) (string, error) { return "", exec.ErrNotFound }}, "7zip", nil)
	if !errors.Is(err, ErrPkgUnavailable) {
		t.Fatalf("err = %v", err)
	}
}
