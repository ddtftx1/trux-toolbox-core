// command_test.go 覆盖外部工具解压路径与结构化错误（SPEC AR-04 / AR-05）。
package archive

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMissingToolError(t *testing.T) {
	// 替换包级 lookPath，不能与其它用例并行。
	orig := lookPath
	lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { lookPath = orig })

	dir := t.TempDir()
	cases := []struct {
		archive string
		tool    string
		pkg     string
	}{
		{"demo.7z", "7zz", "7zip"},
		{"demo.rar", "unrar", "unrar"},
		{"demo.tar.gz", "tar", "tar"},
	}
	for _, tc := range cases {
		t.Run(tc.archive, func(t *testing.T) {
			err := Extract(context.Background(), filepath.Join(dir, tc.archive), filepath.Join(dir, "out"), nil)
			if err == nil {
				t.Fatalf("缺少 %s 时未返回错误", tc.tool)
			}
			var missing ErrToolMissing
			if !errors.As(err, &missing) {
				t.Fatalf("错误类型 = %T, want ErrToolMissing: %v", err, err)
			}
			if missing.Tool != tc.tool {
				t.Fatalf("ErrToolMissing.Tool = %q, want %q", missing.Tool, tc.tool)
			}
			if missing.Pkg != tc.pkg {
				t.Fatalf("ErrToolMissing.Pkg = %q, want %q", missing.Pkg, tc.pkg)
			}
			// 文案供 UI 显示（AR-05）。
			if !strings.Contains(missing.Error(), tc.tool) || !strings.Contains(missing.Error(), "pkg install "+tc.pkg) {
				t.Fatalf("ErrToolMissing.Error() = %q, 缺少工具名或安装提示", missing.Error())
			}
		})
	}
}

func TestExtractUnsupportedFormat(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	err := Extract(context.Background(), filepath.Join(dir, "note.txt"), filepath.Join(dir, "out"), nil)
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("错误 = %v, want ErrUnsupportedFormat", err)
	}
}

func TestExternalToolSuccess(t *testing.T) {
	// 用系统自带的 true 命令充当「已安装的外部工具」，验证命令能跑通。
	truePath, err := exec.LookPath("true")
	if err != nil {
		t.Skip("环境缺少 true 命令，跳过外部工具成功路径测试")
	}
	orig := lookPath
	lookPath = func(string) (string, error) { return truePath, nil }
	t.Cleanup(func() { lookPath = orig })

	dir := t.TempDir()
	var progresses [][2]int
	err = Extract(context.Background(), filepath.Join(dir, "demo.7z"), filepath.Join(dir, "out"), func(done, total int) {
		progresses = append(progresses, [2]int{done, total})
	})
	if err != nil {
		t.Fatalf("外部工具解压失败: %v", err)
	}
	// 外部工具无法精确统计：只报一次 total=0（未知）。
	if len(progresses) != 1 || progresses[0] != [2]int{0, 0} {
		t.Fatalf("外部工具进度 = %v, want [[0 0]]", progresses)
	}
}

func TestExternalToolExitError(t *testing.T) {
	falsePath, err := exec.LookPath("false")
	if err != nil {
		t.Skip("环境缺少 false 命令，跳过外部工具失败路径测试")
	}
	orig := lookPath
	lookPath = func(string) (string, error) { return falsePath, nil }
	t.Cleanup(func() { lookPath = orig })

	dir := t.TempDir()
	err = Extract(context.Background(), filepath.Join(dir, "demo.tar.gz"), filepath.Join(dir, "out"), nil)
	if err == nil {
		t.Fatal("外部工具退出码非 0 时未返回错误")
	}
	var missing ErrToolMissing
	if errors.As(err, &missing) {
		t.Fatalf("工具存在但执行失败，不应返回 ErrToolMissing: %v", err)
	}
	if !strings.Contains(err.Error(), "tar") {
		t.Fatalf("错误信息未包含工具名: %v", err)
	}
}

func TestExtractTarGzWithSystemTar(t *testing.T) {
	t.Parallel()
	tarPath, err := exec.LookPath("tar")
	if err != nil {
		t.Skip("环境缺少 tar，跳过 tar.gz 解压测试")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "demo.tar.gz")

	// 用系统 tar 现造一个 tar.gz，不往仓库放二进制样本。
	payload := filepath.Join(dir, "payload")
	if err := os.MkdirAll(payload, 0o755); err != nil {
		t.Fatalf("创建 payload 目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(payload, "hello.txt"), []byte("hello tar"), 0o644); err != nil {
		t.Fatalf("写入 payload 失败: %v", err)
	}
	if out, err := exec.Command(tarPath, "-czf", src, "-C", payload, "hello.txt").CombinedOutput(); err != nil {
		t.Fatalf("构造 tar.gz 失败: %v (%s)", err, out)
	}

	dst := filepath.Join(dir, "out")
	if err := Extract(context.Background(), src, dst, nil); err != nil {
		t.Fatalf("tar.gz 解压失败: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "hello.txt"))
	if err != nil {
		t.Fatalf("读取解压结果失败: %v", err)
	}
	if string(got) != "hello tar" {
		t.Fatalf("解压内容 = %q, want %q", got, "hello tar")
	}
}

func TestLineWriter(t *testing.T) {
	t.Parallel()
	var got []string
	w := newLineWriter(func(line string) { got = append(got, line) })
	if _, err := w.Write([]byte("第一行\n第二行\r\npart")); err != nil {
		t.Fatalf("Write 失败: %v", err)
	}
	if _, err := w.Write([]byte("ial\n\n")); err != nil {
		t.Fatalf("Write 失败: %v", err)
	}
	w.Flush()
	want := []string{"第一行", "第二行", "partial"}
	if len(got) != len(want) {
		t.Fatalf("日志行 = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("日志第 %d 行 = %q, want %q", i, got[i], want[i])
		}
	}

	// nil 回调只消费输出，不 panic。
	quiet := newLineWriter(nil)
	if _, err := quiet.Write([]byte("ignore me\n")); err != nil {
		t.Fatalf("nil 回调 Write 失败: %v", err)
	}
	quiet.Flush()
}

// TestArchivePathArg 以 "-" 开头的相对归档路径要被前置 "./"，避免被工具当成选项。
func TestArchivePathArg(t *testing.T) {
	t.Parallel()
	if got := archivePathArg("/abs/-evil.zip"); got != "/abs/-evil.zip" {
		t.Fatalf("绝对路径不应改动: %q", got)
	}
	if got := archivePathArg("normal.zip"); got != "normal.zip" {
		t.Fatalf("普通相对路径不应改动: %q", got)
	}
	if got, want := archivePathArg("-evil.zip"), "."+string(filepath.Separator)+"-evil.zip"; got != want {
		t.Fatalf("archivePathArg(-evil.zip) = %q, want %q", got, want)
	}
	// 各工具参数都经过 archivePathArg。
	args := specTarGz.args("-evil.tar.gz", "/tmp/out")
	found := false
	for _, arg := range args {
		if arg == "."+string(filepath.Separator)+"-evil.tar.gz" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tar 参数未保护以 - 开头的归档路径: %v", args)
	}
}

// TestLookupToolDistinguishesFailure 工具存在但不可执行（权限等）不能被误报为
// ErrToolMissing（A-11：错误提示不能误导用户去 pkg install）。
func TestLookupToolDistinguishesFailure(t *testing.T) {
	orig := lookPath
	lookPath = func(string) (string, error) { return "", errors.New("permission denied") }
	t.Cleanup(func() { lookPath = orig })

	err := Extract(context.Background(), "demo.7z", filepath.Join(t.TempDir(), "out"), nil)
	if err == nil {
		t.Fatal("应返回错误")
	}
	var missing ErrToolMissing
	if errors.As(err, &missing) {
		t.Fatalf("权限错误不应映射为 ErrToolMissing: %v", err)
	}
	if !strings.Contains(err.Error(), "查找外部工具 7zz 失败") {
		t.Fatalf("错误文案应说明查找失败: %v", err)
	}
}

// TestConfigureProcess 外部工具进程配置：WaitDelay 必须有值；Unix 下必须独立进程组。
func TestConfigureProcess(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(context.Background(), "/bin/sh", "-c", "true")
	configureProcess(cmd)
	if cmd.WaitDelay <= 0 {
		t.Fatalf("WaitDelay = %v, 应 > 0", cmd.WaitDelay)
	}
	if runtime.GOOS != "windows" && !usesProcessGroup(cmd) {
		t.Fatal("Unix 平台应设置独立进程组（防 tar 子进程残留）")
	}
}
