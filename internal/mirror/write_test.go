// write_test.go 覆盖写入细节：.sources 不支持提示、go env 写入与回滚。
package mirror

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyAptSourcesWarning(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	prefix := filepath.Join(t.TempDir(), "prefix")
	aptDir := filepath.Join(prefix, "etc", "apt")
	sourcesDir := filepath.Join(aptDir, "sources.list.d")
	if err := os.MkdirAll(sourcesDir, 0o755); err != nil {
		t.Fatalf("创建 apt 目录失败: %v", err)
	}
	sourcesList := filepath.Join(aptDir, "sources.list")
	if err := os.WriteFile(sourcesList, []byte("deb https://packages.termux.dev/apt/termux-main stable main\n"), 0o644); err != nil {
		t.Fatalf("写 sources.list 失败: %v", err)
	}
	// 模拟新版 deb822 格式：只提示、不处理（A-11）。
	if err := os.WriteFile(filepath.Join(sourcesDir, "custom.sources"), []byte("Types: deb\nURIs: https://example.com\n"), 0o644); err != nil {
		t.Fatalf("写 .sources 失败: %v", err)
	}
	opts := Options{
		HomeDir:  home,
		Prefix:   prefix,
		LookPath: missingLookPath,
		Now:      increasingNow(),
	}
	var aptTarget Target
	for _, target := range DefaultTargets(opts) {
		if target.ID == "apt" {
			aptTarget = target
		}
	}
	report, err := Apply(context.Background(), aptTarget, tunaAptMirror(), opts)
	if err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if len(report.Files) != 1 {
		t.Fatalf("修改文件数 = %d，期望 1", len(report.Files))
	}
	if len(report.Warnings) == 0 {
		t.Fatal("遇到 .sources 必须给出提示（A-11）")
	}
	found := false
	for _, warning := range report.Warnings {
		if strings.Contains(warning, ".sources") && strings.Contains(warning, "暂不支持") {
			found = true
		}
	}
	if !found {
		t.Fatalf("警告内容不明确: %v", report.Warnings)
	}
}

func TestApplyAptOnlySourcesFails(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	prefix := filepath.Join(t.TempDir(), "prefix")
	sourcesDir := filepath.Join(prefix, "etc", "apt", "sources.list.d")
	if err := os.MkdirAll(sourcesDir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourcesDir, "custom.sources"), []byte("Types: deb\n"), 0o644); err != nil {
		t.Fatalf("写 .sources 失败: %v", err)
	}
	opts := Options{
		HomeDir:  home,
		Prefix:   prefix,
		LookPath: missingLookPath,
		Now:      increasingNow(),
	}
	var aptTarget Target
	for _, target := range DefaultTargets(opts) {
		if target.ID == "apt" {
			aptTarget = target
		}
	}
	_, err := Apply(context.Background(), aptTarget, tunaAptMirror(), opts)
	if err == nil || !strings.Contains(err.Error(), "暂不支持") {
		t.Fatalf("只有 .sources 时应明确报错，实际 err = %v", err)
	}
}

func TestApplyAptSameMirrorIsNoop(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	prefix := filepath.Join(t.TempDir(), "prefix")
	aptDir := filepath.Join(prefix, "etc", "apt")
	if err := os.MkdirAll(aptDir, 0o755); err != nil {
		t.Fatalf("创建 apt 目录失败: %v", err)
	}
	sourcesList := filepath.Join(aptDir, "sources.list")
	content := "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main\n"
	if err := os.WriteFile(sourcesList, []byte(content), 0o644); err != nil {
		t.Fatalf("写 sources.list 失败: %v", err)
	}
	opts := Options{
		HomeDir:  home,
		Prefix:   prefix,
		LookPath: missingLookPath,
		Now:      increasingNow(),
	}
	var aptTarget Target
	for _, target := range DefaultTargets(opts) {
		if target.ID == "apt" {
			aptTarget = target
		}
	}
	report, err := Apply(context.Background(), aptTarget, tunaAptMirror(), opts)
	if err != nil {
		t.Fatalf("已是目标镜像时不应失败: %v", err)
	}
	if len(report.Files) != 0 {
		t.Fatalf("已是目标镜像时不应再改写文件: %v", report.Files)
	}
	found := false
	for _, warning := range report.Warnings {
		if strings.Contains(warning, "已是目标镜像") {
			found = true
		}
	}
	if !found {
		t.Fatalf("应提示已是目标镜像: %v", report.Warnings)
	}
	if got := readFileString(t, sourcesList); got != content {
		t.Fatalf("文件不应被修改:\n%s", got)
	}
}

func TestApplyGoEnvWritesAndRollback(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("创建 bin 目录失败: %v", err)
	}
	capturePath := filepath.Join(home, "goproxy.txt")
	t.Setenv("TRUX_TEST_OUT", capturePath)
	scriptPath := filepath.Join(binDir, "go")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"env\" ] && [ \"$2\" = \"GOPROXY\" ]; then\n" +
		"  echo \"https://old.example\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"env\" ] && [ \"$2\" = \"-w\" ]; then\n" +
		"  printf '%s' \"$3\" > \"$TRUX_TEST_OUT\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 1\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("写 go 测试脚本失败: %v", err)
	}
	opts := Options{
		HomeDir: home,
		Prefix:  filepath.Join(t.TempDir(), "prefix"),
		LookPath: func(name string) (string, error) {
			if name == goCommand {
				return scriptPath, nil
			}
			return "", os.ErrNotExist
		},
		Now: increasingNow(),
	}
	target := Target{ID: "go", Display: "go", Cmd: goCommand, Kind: KindGoEnv}
	mirror := newMirror("七牛 goproxy.cn", "https://goproxy.cn")

	report, err := Apply(context.Background(), target, mirror, opts)
	if err != nil {
		t.Fatalf("写入 GOPROXY 失败: %v", err)
	}
	if report.BackupDir == "" {
		t.Fatal("写入前必须备份")
	}
	if got := readFileString(t, capturePath); got != "GOPROXY=https://goproxy.cn,direct" {
		t.Fatalf("写入的 GOPROXY = %q", got)
	}

	backups, err := ListBackups(context.Background(), opts)
	if err != nil || len(backups) != 1 {
		t.Fatalf("备份列表异常: %+v err=%v", backups, err)
	}
	if _, err := Restore(context.Background(), backups[0], opts); err != nil {
		t.Fatalf("回滚 GOPROXY 失败: %v", err)
	}
	if got := readFileString(t, capturePath); got != "GOPROXY=https://old.example" {
		t.Fatalf("回滚后的 GOPROXY = %q", got)
	}
}

// readFileString 读取文件内容，失败时终止测试。
func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(data)
}

func TestApplyAptSkipsForeignLines(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	prefix := filepath.Join(t.TempDir(), "prefix")
	aptDir := filepath.Join(prefix, "etc", "apt")
	sourcesDir := filepath.Join(aptDir, "sources.list.d")
	if err := os.MkdirAll(sourcesDir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	mainLine := "deb https://mirror.iscas.ac.cn/termux/apt/termux-main stable main\n"
	debianLine := "deb http://deb.debian.org/debian bookworm main\n"
	foreign := "deb https://tur.kcubeterm.com tur-packages tur-packages\n"
	if err := os.WriteFile(filepath.Join(aptDir, "sources.list"), []byte(mainLine+debianLine), 0o644); err != nil {
		t.Fatalf("写 sources.list 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourcesDir, "tur.list"), []byte(foreign), 0o644); err != nil {
		t.Fatalf("写 tur.list 失败: %v", err)
	}
	opts := Options{HomeDir: home, Prefix: prefix, LookPath: missingLookPath, Now: increasingNow()}
	var aptTarget Target
	for _, target := range DefaultTargets(opts) {
		if target.ID == "apt" {
			aptTarget = target
		}
	}
	report, err := Apply(context.Background(), aptTarget, tunaAptMirror(), opts)
	if err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	mainData := readFileString(t, filepath.Join(aptDir, "sources.list"))
	wantMain := "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main\n" + debianLine
	if mainData != wantMain {
		t.Fatalf("sources.list 改写结果不符合预期：\n got: %q\nwant: %q", mainData, wantMain)
	}
	if len(report.Files) != 1 {
		t.Fatalf("只应写入 sources.list 一个文件，实际 %v", report.Files)
	}
	if got := readFileString(t, filepath.Join(sourcesDir, "tur.list")); got != foreign {
		t.Fatalf("第三方源不应被改写：\n got: %q\nwant: %q", got, foreign)
	}
	found := false
	for _, warning := range report.Warnings {
		if strings.Contains(warning, "已跳过未识别的源行") {
			found = true
		}
	}
	if !found {
		t.Fatalf("跳过非 Termux 源必须给出 warning: %v", report.Warnings)
	}
}

func TestApplyAptExtraChannel(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	prefix := filepath.Join(t.TempDir(), "prefix")
	aptDir := filepath.Join(prefix, "etc", "apt")
	if err := os.MkdirAll(aptDir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	content := "deb https://packages.termux.dev/apt/termux-main stable main\n" +
		"deb https://packages.termux.dev/apt/termux-science science stable\n"
	if err := os.WriteFile(filepath.Join(aptDir, "sources.list"), []byte(content), 0o644); err != nil {
		t.Fatalf("写 sources.list 失败: %v", err)
	}
	opts := Options{HomeDir: home, Prefix: prefix, LookPath: missingLookPath, Now: increasingNow()}
	var aptTarget Target
	for _, target := range DefaultTargets(opts) {
		if target.ID == "apt" {
			aptTarget = target
		}
	}
	if _, err := Apply(context.Background(), aptTarget, tunaAptMirror(), opts); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	got := readFileString(t, filepath.Join(aptDir, "sources.list"))
	if !strings.Contains(got, "mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-science science stable") {
		t.Fatalf("termux-science channel 未正确映射：\n%s", got)
	}
}

func TestApplyKeyValuePreservesSymlink(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := pipTargetIn(home)
	if err := os.MkdirAll(target.ConfigDir, 0o755); err != nil {
		t.Fatalf("创建配置目录失败: %v", err)
	}
	realPath := filepath.Join(home, "dotfiles", "pip.conf")
	if err := os.MkdirAll(filepath.Dir(realPath), 0o755); err != nil {
		t.Fatalf("创建 dotfiles 目录失败: %v", err)
	}
	if err := os.WriteFile(realPath, []byte("[global]\nindex-url = https://old/\n"), 0o644); err != nil {
		t.Fatalf("写真实配置失败: %v", err)
	}
	if err := os.Symlink(realPath, target.ConfigPath); err != nil {
		t.Fatalf("创建符号链接失败: %v", err)
	}
	opts := Options{HomeDir: home, LookPath: missingLookPath, Now: increasingNow()}
	if _, err := Apply(context.Background(), target, newMirror("清华 TUNA", "https://pypi.tuna.tsinghua.edu.cn/simple"), opts); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	info, err := os.Lstat(target.ConfigPath)
	if err != nil {
		t.Fatalf("检查链接失败: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("写入后配置符号链接被替换成了普通文件")
	}
	data := readFileString(t, realPath)
	if !strings.Contains(data, "https://pypi.tuna.tsinghua.edu.cn/simple") {
		t.Fatalf("符号链接真实目标未更新：\n%s", data)
	}
}

func TestApplyRejectsUnexpandedPrefix(t *testing.T) {
	t.Setenv("PREFIX", "")
	home := t.TempDir()
	opts := Options{HomeDir: home, LookPath: missingLookPath, Now: increasingNow()}
	var aptTarget Target
	for _, target := range DefaultTargets(opts) {
		if target.ID == "apt" {
			aptTarget = target
		}
	}
	if !strings.Contains(aptTarget.ConfigPath, "$PREFIX") {
		t.Fatalf("Prefix 为空时 apt 配置路径应保留 $PREFIX 占位符，实际 %q", aptTarget.ConfigPath)
	}
	if _, err := Apply(context.Background(), aptTarget, tunaAptMirror(), opts); err == nil ||
		!strings.Contains(err.Error(), "$PREFIX") {
		t.Fatalf("Prefix 未设置时应明确报错，实际 err = %v", err)
	}
}

func TestApplyPreservesFileMode(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := pipTargetIn(home)
	if err := os.MkdirAll(target.ConfigDir, 0o755); err != nil {
		t.Fatalf("创建配置目录失败: %v", err)
	}
	if err := os.WriteFile(target.ConfigPath, []byte("[global]\nindex-url = https://old/\n"), 0o600); err != nil {
		t.Fatalf("写配置失败: %v", err)
	}
	opts := Options{HomeDir: home, LookPath: missingLookPath, Now: increasingNow()}
	if _, err := Apply(context.Background(), target, newMirror("x", "https://new.example/simple"), opts); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	info, err := os.Stat(target.ConfigPath)
	if err != nil {
		t.Fatalf("读取配置信息失败: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("已有配置文件权限被改变：%v，期望 0600", info.Mode().Perm())
	}

	// 新建配置不应固定为 0644（可能含 token）。
	newTarget := Target{ID: "npm", Display: "npm", Cmd: "npm", Kind: KindKeyValue,
		ConfigPath: filepath.Join(home, ".npmrc"), ConfigDir: home}
	if _, err := Apply(context.Background(), newTarget, newMirror("x", "https://registry.npmmirror.com"), opts); err != nil {
		t.Fatalf("新建 npmrc 失败: %v", err)
	}
	newInfo, err := os.Stat(newTarget.ConfigPath)
	if err != nil {
		t.Fatalf("读取新建配置信息失败: %v", err)
	}
	if newInfo.Mode().Perm() != 0o600 {
		t.Fatalf("新建配置文件权限 = %v，期望 0600", newInfo.Mode().Perm())
	}
}

func TestApplyKeyValueTargets(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		target       Target
		content      string
		wantContains []string
	}{
		{
			name: "npm 保留 token",
			target: Target{ID: "npm", Display: "npm", Cmd: "npm", Kind: KindKeyValue,
				ConfigPath: "~/.npmrc", ConfigDir: "~"},
			content: "registry=https://registry.npmjs.org/\n//registry.npmjs.org/:_authToken=secret\n",
			wantContains: []string{
				"registry=https://registry.npmmirror.com",
				"//registry.npmjs.org/:_authToken=secret",
			},
		},
		{
			name: "pnpm 保留其余键",
			target: Target{ID: "pnpm", Display: "pnpm", Cmd: "pnpm", Kind: KindKeyValue,
				ConfigPath: "~/.config/pnpm/rc", ConfigDir: "~/.config/pnpm"},
			content: "registry=https://registry.npmjs.org/\nstrict-peer-dependencies=false\n",
			wantContains: []string{
				"registry=https://registry.npmmirror.com",
				"strict-peer-dependencies=false",
			},
		},
		{
			name: "cargo 保留 net 段并写 sparse 源",
			target: Target{ID: "cargo", Display: "cargo", Cmd: "cargo", Kind: KindKeyValue,
				ConfigPath: "~/.cargo/config.toml", ConfigDir: "~/.cargo"},
			content: "[net]\ngit-fetch-with-cli = true\n\n[source.crates-io]\nreplace-with = \"old\"\n",
			wantContains: []string{
				"git-fetch-with-cli = true",
				`replace-with = "tuna"`,
				`registry = "sparse+https://mirrors.tuna.tsinghua.edu.cn/crates.io-index/"`,
			},
		},
		{
			name: "gem 保留其他键",
			target: Target{ID: "gem", Display: "gem", Cmd: "gem", Kind: KindKeyValue,
				ConfigPath: "~/.gemrc", ConfigDir: "~"},
			content: "---\n:benchmark: false\n:sources:\n- https://rubygems.org/\n",
			wantContains: []string{
				"- https://mirrors.tuna.tsinghua.edu.cn/rubygems/",
				":benchmark: false",
			},
		},
		{
			name: "yarn 保留其他键",
			target: Target{ID: "yarn", Display: "yarn", Cmd: "yarn", Kind: KindKeyValue,
				ConfigPath: "~/.yarnrc.yml", ConfigDir: "~"},
			content: "nodeLinker: node-modules\nnpmRegistryServer: \"https://registry.yarnpkg.com\"\n",
			wantContains: []string{
				`npmRegistryServer: "https://registry.npmmirror.com"`,
				"nodeLinker: node-modules",
			},
		},
	}
	mirrors := map[string]Mirror{
		"npm":   newMirror("淘宝 npmmirror", "https://registry.npmmirror.com"),
		"pnpm":  newMirror("淘宝 npmmirror", "https://registry.npmmirror.com"),
		"cargo": newCargoMirror("清华 TUNA", "tuna", "https://mirrors.tuna.tsinghua.edu.cn/crates.io-index/"),
		"gem":   newMirror("清华 TUNA", "https://mirrors.tuna.tsinghua.edu.cn/rubygems/"),
		"yarn":  newMirror("淘宝 npmmirror", "https://registry.npmmirror.com"),
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			home := t.TempDir()
			opts := Options{HomeDir: home, LookPath: missingLookPath, Now: increasingNow()}
			target := testCase.target
			target.ConfigPath = expandPath(target.ConfigPath, opts)
			target.ConfigDir = expandPath(target.ConfigDir, opts)
			if testCase.content != "" {
				if err := os.MkdirAll(filepath.Dir(target.ConfigPath), 0o755); err != nil {
					t.Fatalf("创建配置目录失败: %v", err)
				}
				if err := os.WriteFile(target.ConfigPath, []byte(testCase.content), 0o644); err != nil {
					t.Fatalf("写配置失败: %v", err)
				}
			}
			if _, err := Apply(context.Background(), target, mirrors[target.ID], opts); err != nil {
				t.Fatalf("写入失败: %v", err)
			}
			data := readFileString(t, target.ConfigPath)
			for _, want := range testCase.wantContains {
				if !strings.Contains(data, want) {
					t.Fatalf("缺少 %q：\n%s", want, data)
				}
			}
		})
	}
}
