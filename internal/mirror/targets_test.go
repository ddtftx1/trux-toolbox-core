// targets_test.go 覆盖目标清单、路径展开与可用性判定（SPEC MR-02 / MR-03）。
package mirror

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultTargets(t *testing.T) {
	t.Parallel()
	opts := testOptions(t)
	targets := DefaultTargets(opts)
	if len(targets) != 8 {
		t.Fatalf("目标数量 = %d，期望 8", len(targets))
	}
	wantIDs := []string{"apt", "pip", "npm", "pnpm", "cargo", "go", "gem", "yarn"}
	for index, want := range wantIDs {
		if targets[index].ID != want {
			t.Fatalf("第 %d 个目标 ID = %q，期望 %q", index, targets[index].ID, want)
		}
		if count := len(targets[index].Mirrors); count < 3 || count > 6 {
			t.Fatalf("%s 的镜像数量 = %d，期望 3..6", want, count)
		}
		for _, mirror := range targets[index].Mirrors {
			if mirror.Name == "" || mirror.BaseURL == "" || mirror.Probe == "" {
				t.Fatalf("%s 存在不完整的镜像: %+v", want, mirror)
			}
			if strings.HasSuffix(mirror.Probe, ":0") {
				t.Fatalf("%s 的测速地址缺少端口: %+v", want, mirror)
			}
		}
	}
	// 展开后不应残留 ~ 或 $PREFIX。
	for _, target := range targets {
		if strings.Contains(target.ConfigPath, "~") || strings.Contains(target.ConfigPath, "$PREFIX") {
			t.Fatalf("%s 的配置路径未展开: %q", target.ID, target.ConfigPath)
		}
	}
}

func TestExpandPath(t *testing.T) {
	t.Parallel()
	opts := Options{HomeDir: "/home/user", Prefix: "/data/usr"}
	cases := []struct {
		path string
		want string
	}{
		{"~/.config/pip/pip.conf", "/home/user/.config/pip/pip.conf"},
		{"$PREFIX/etc/apt/sources.list", "/data/usr/etc/apt/sources.list"},
		{"${PREFIX}/bin", "/data/usr/bin"},
		{"~", "/home/user"},
		{"relative/path", "relative/path"},
	}
	for _, testCase := range cases {
		if got := expandPath(testCase.path, opts); got != testCase.want {
			t.Fatalf("expandPath(%q) = %q，期望 %q", testCase.path, got, testCase.want)
		}
	}
}

func TestAvailabilityReasons(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	opts := Options{
		HomeDir:  home,
		Prefix:   filepath.Join(t.TempDir(), "prefix"),
		LookPath: missingLookPath,
		Now:      func() time.Time { return fixedTime },
	}
	ctx := context.Background()

	// 1) 命令缺失 → 未安装
	notInstalled := Target{
		ID:         "demo",
		Display:    "demo",
		Cmd:        "demo",
		Kind:       KindKeyValue,
		ConfigPath: filepath.Join(home, "demo.conf"),
	}
	if got := DetectAvailability(ctx, notInstalled, opts); got != NotInstalled {
		t.Fatalf("命令缺失时 = %v，期望 NotInstalled", got)
	}
	if got := availabilityReason(NotInstalled); got != reasonNotInstalled {
		t.Fatalf("未安装文案 = %q，期望 %q", got, reasonNotInstalled)
	}

	// 两种原因文案必须不同（A-11）。
	if reasonNotInstalled == reasonNoConfig {
		t.Fatalf("未安装与无配置文件文案相同：%q", reasonNotInstalled)
	}

	// 2) 命令存在但配置与目录都不存在 → 无配置文件
	opts.LookPath = func(string) (string, error) { return "/usr/bin/demo", nil }
	noConfig := Target{
		ID:         "demo",
		Display:    "demo",
		Cmd:        "demo",
		Kind:       KindKeyValue,
		ConfigPath: filepath.Join(home, "missing", "demo.conf"),
		ConfigDir:  filepath.Join(home, "missing"),
	}
	if got := DetectAvailability(ctx, noConfig, opts); got != NoConfigFile {
		t.Fatalf("配置缺失时 = %v，期望 NoConfigFile", got)
	}
	if got := availabilityReason(NoConfigFile); got != reasonNoConfig {
		t.Fatalf("无配置文件文案 = %q，期望 %q", got, reasonNoConfig)
	}

	// 3) 配置目录存在也算可用（SPEC MR-03「配置文件或其所在目录」）
	configDir := filepath.Join(home, "config")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("创建配置目录失败: %v", err)
	}
	withDir := Target{
		ID:         "demo",
		Display:    "demo",
		Cmd:        "demo",
		Kind:       KindKeyValue,
		ConfigPath: filepath.Join(configDir, "demo.conf"),
		ConfigDir:  configDir,
	}
	if got := DetectAvailability(ctx, withDir, opts); got != Available {
		t.Fatalf("配置目录存在时 = %v，期望 Available", got)
	}

	// 4) 配置文件存在也算可用
	configFile := filepath.Join(home, "demo.conf")
	if err := os.WriteFile(configFile, []byte("key=value\n"), 0o644); err != nil {
		t.Fatalf("创建配置文件失败: %v", err)
	}
	withFile := Target{
		ID:         "demo",
		Display:    "demo",
		Cmd:        "demo",
		Kind:       KindKeyValue,
		ConfigPath: configFile,
	}
	if got := DetectAvailability(ctx, withFile, opts); got != Available {
		t.Fatalf("配置文件存在时 = %v，期望 Available", got)
	}

	// 5) go 特殊：配置由 `go env -w` 自管理，命令存在即可用。
	goTarget := Target{
		ID:         "go",
		Display:    "go",
		Cmd:        "go",
		Kind:       KindGoEnv,
		ConfigPath: filepath.Join(home, "missing", "go", "env"),
		ConfigDir:  filepath.Join(home, "missing", "go"),
	}
	if got := DetectAvailability(ctx, goTarget, opts); got != Available {
		t.Fatalf("go 命令存在时 = %v，期望 Available", got)
	}
}

func TestAptMirrorSiteRoot(t *testing.T) {
	t.Parallel()
	cases := []struct {
		baseURL string
		want    string
		ok      bool
	}{
		{"https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main", "https://mirrors.tuna.tsinghua.edu.cn/termux/apt", true},
		{"https://mirrors.ustc.edu.cn/termux/termux-main", "https://mirrors.ustc.edu.cn/termux", true},
		{"https://mirrors.aliyun.com/termux/termux-main", "https://mirrors.aliyun.com/termux", true},
		{"https://mirror.example.org", "", false},
	}
	for _, testCase := range cases {
		got, ok := aptSiteRoot(testCase.baseURL)
		if ok != testCase.ok || got != testCase.want {
			t.Fatalf("aptSiteRoot(%q) = (%q,%v)，期望 (%q,%v)",
				testCase.baseURL, got, ok, testCase.want, testCase.ok)
		}
	}
}

func TestAvailabilityNoPrefix(t *testing.T) {
	t.Setenv("PREFIX", "")
	home := t.TempDir()
	opts := Options{
		HomeDir:  home,
		LookPath: func(string) (string, error) { return "/usr/bin/apt", nil },
		Now:      func() time.Time { return fixedTime },
	}
	var aptTarget Target
	for _, target := range DefaultTargets(opts) {
		if target.ID == "apt" {
			aptTarget = target
		}
	}
	if got := DetectAvailability(context.Background(), aptTarget, opts); got != NoPrefix {
		t.Fatalf("$PREFIX 未设置时可用性 = %v，期望 NoPrefix", got)
	}
	if got := availabilityReason(NoPrefix); got == reasonNotInstalled || got == reasonNoConfig {
		t.Fatalf("NoPrefix 原因文案未区分：%q", got)
	}
}
