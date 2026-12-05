// rewrite_test.go 覆盖 apt / pip / npm / cargo / gem / yarn 配置改写（SPEC MR-09）。
package mirror

import (
	"strings"
	"testing"
)

// 测试用镜像：与实际 targets.go 中的镜像一致（站点前缀不同是重点）。
func tunaAptMirror() Mirror {
	return newMirror("清华 TUNA", "https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main")
}

func ustcAptMirror() Mirror {
	return newMirror("中科大 USTC", "https://mirrors.ustc.edu.cn/termux/termux-main")
}

func aliyunAptMirror() Mirror {
	return newMirror("阿里云", "https://mirrors.aliyun.com/termux/termux-main")
}

func hostOnlyMirror() Mirror {
	return newMirror("示例", "https://mirror.example.org")
}

func TestRewriteAptLine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		line        string
		mirror      Mirror
		want        string
		wantChanged bool
	}{
		{
			name:        "默认源换清华保留 suite/component",
			line:        "deb https://packages.termux.dev/apt/termux-main stable main",
			mirror:      tunaAptMirror(),
			want:        "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main",
			wantChanged: true,
		},
		{
			name:        "deb-src 行也处理",
			line:        "deb-src https://packages.termux.dev/apt/termux-main stable main",
			mirror:      tunaAptMirror(),
			want:        "deb-src https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main",
			wantChanged: true,
		},
		{
			name:        "http 换成 https",
			line:        "deb http://packages.termux.dev/apt/termux-main stable main",
			mirror:      tunaAptMirror(),
			want:        "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main",
			wantChanged: true,
		},
		{
			name:        "注释行不动",
			line:        "# deb https://packages.termux.dev/apt/termux-main stable main",
			mirror:      tunaAptMirror(),
			want:        "# deb https://packages.termux.dev/apt/termux-main stable main",
			wantChanged: false,
		},
		{
			name:        "镜像间切换（清华→中科大，站点前缀不同）",
			line:        "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main",
			mirror:      ustcAptMirror(),
			want:        "deb https://mirrors.ustc.edu.cn/termux/termux-main stable main",
			wantChanged: true,
		},
		{
			name:        "镜像间切换（清华→阿里云）",
			line:        "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main",
			mirror:      aliyunAptMirror(),
			want:        "deb https://mirrors.aliyun.com/termux/termux-main stable main",
			wantChanged: true,
		},
		{
			name:        "行尾空格原样保留",
			line:        "deb https://packages.termux.dev/apt/termux-main stable main   ",
			mirror:      tunaAptMirror(),
			want:        "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main   ",
			wantChanged: true,
		},
		{
			name:        "termux-root channel 保留",
			line:        "deb https://packages.termux.dev/apt/termux-root root stable",
			mirror:      tunaAptMirror(),
			want:        "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-root root stable",
			wantChanged: true,
		},
		{
			name:        "非 Termux 仓库保持原样（真实镜像也不改）",
			line:        "deb https://example.com/repo stable main",
			mirror:      tunaAptMirror(),
			want:        "deb https://example.com/repo stable main",
			wantChanged: false,
		},
		{
			name:        "Debian 源保持原样",
			line:        "deb http://deb.debian.org/debian bookworm main",
			mirror:      tunaAptMirror(),
			want:        "deb http://deb.debian.org/debian bookworm main",
			wantChanged: false,
		},
		{
			name:        "tur-repo 保持原样",
			line:        "deb https://tur.kcubeterm.com tur-packages tur-packages",
			mirror:      tunaAptMirror(),
			want:        "deb https://tur.kcubeterm.com tur-packages tur-packages",
			wantChanged: false,
		},
		{
			name:        "泛化 channel termux-science",
			line:        "deb https://packages.termux.dev/apt/termux-science science stable",
			mirror:      tunaAptMirror(),
			want:        "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-science science stable",
			wantChanged: true,
		},
		{
			name:        "泛化 channel termux-games（中科大站点前缀不同）",
			line:        "deb https://packages.termux.dev/apt/termux-games games stable",
			mirror:      ustcAptMirror(),
			want:        "deb https://mirrors.ustc.edu.cn/termux/termux-games games stable",
			wantChanged: true,
		},
		{
			name:        "Termux 行 + 无 channel 镜像回退 MR-09 字面规则",
			line:        "deb https://packages.termux.dev/apt/termux-main stable main",
			mirror:      hostOnlyMirror(),
			want:        "deb https://mirror.example.org/apt/termux-main stable main",
			wantChanged: true,
		},
		{
			name:        "带 options 的行暂不处理（不破坏配置）",
			line:        "deb [arch=arm64] https://packages.termux.dev/apt/termux-main stable main",
			mirror:      tunaAptMirror(),
			want:        "deb [arch=arm64] https://packages.termux.dev/apt/termux-main stable main",
			wantChanged: false,
		},
		{
			name:        "不匹配的行原样返回",
			line:        "deb",
			mirror:      tunaAptMirror(),
			want:        "deb",
			wantChanged: false,
		},
		{
			name:        "空行原样返回",
			line:        "",
			mirror:      tunaAptMirror(),
			want:        "",
			wantChanged: false,
		},
		{
			name:        "CRLF 行尾保留",
			line:        "deb http://packages.termux.dev/apt/termux-main stable main\r",
			mirror:      tunaAptMirror(),
			want:        "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main\r",
			wantChanged: true,
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			got, changed := RewriteAptLine(testCase.line, testCase.mirror)
			if changed != testCase.wantChanged {
				t.Fatalf("changed = %v，期望 %v", changed, testCase.wantChanged)
			}
			if got != testCase.want {
				t.Fatalf("RewriteAptLine(%q) = %q，期望 %q", testCase.line, got, testCase.want)
			}
		})
	}
}

func TestRewritePipConf(t *testing.T) {
	t.Parallel()
	content := `[global]
index-url = https://pypi.org/simple
trusted-host = pypi.org
timeout = 60

[install]
trusted-host = pypi.org
`
	const newURL = "https://pypi.tuna.tsinghua.edu.cn/simple"
	got := RewritePipConf(content, newURL)
	if !strings.Contains(got, "index-url = "+newURL) {
		t.Fatalf("没有写入新的 index-url：\n%s", got)
	}
	if strings.Contains(got, "https://pypi.org/simple") {
		t.Fatalf("旧的 index-url 仍然存在：\n%s", got)
	}
	if strings.Count(got, "trusted-host = pypi.org") != 2 {
		t.Fatalf("trusted-host 未被保留（[global] 与 [install] 各一条）：\n%s", got)
	}
	if !strings.Contains(got, "timeout = 60") || !strings.Contains(got, "[install]") {
		t.Fatalf("其他键/段被破坏：\n%s", got)
	}

	t.Run("无 global 段时追加", func(t *testing.T) {
		t.Parallel()
		got := RewritePipConf("[install]\ntrusted-host = a\n", newURL)
		if !strings.Contains(got, "[global]") || !strings.Contains(got, "index-url = "+newURL) {
			t.Fatalf("未追加 [global] 配置：\n%s", got)
		}
	})

	t.Run("global 段无 index-url 时插入", func(t *testing.T) {
		t.Parallel()
		got := RewritePipConf("[global]\ntrusted-host = a\n", newURL)
		indexPosition := strings.Index(got, "index-url")
		trustedPosition := strings.Index(got, "trusted-host")
		if indexPosition < 0 || trustedPosition < 0 || indexPosition > trustedPosition {
			t.Fatalf("index-url 未插入到 [global] 段内：\n%s", got)
		}
	})
}

func TestRewriteKeyValue(t *testing.T) {
	t.Parallel()
	content := "registry=https://registry.npmjs.org/\n@types:registry=https://custom.example/\n"
	got := RewriteKeyValue(content, "registry", "https://registry.npmmirror.com")
	if !strings.Contains(got, "registry=https://registry.npmmirror.com") {
		t.Fatalf("registry 未改写：\n%s", got)
	}
	if !strings.Contains(got, "@types:registry=https://custom.example/") {
		t.Fatalf("带 scope 的 registry 被误改：\n%s", got)
	}
	if strings.Contains(got, "registry.npmjs.org") {
		t.Fatalf("旧 registry 仍然存在：\n%s", got)
	}
}

func TestRewriteYarnrc(t *testing.T) {
	t.Parallel()
	content := "nodeLinker: node-modules\nnpmRegistryServer: \"https://registry.yarnpkg.com\"\n"
	got := RewriteYarnrc(content, "https://registry.npmmirror.com")
	if !strings.Contains(got, `npmRegistryServer: "https://registry.npmmirror.com"`) {
		t.Fatalf("npmRegistryServer 未改写：\n%s", got)
	}
	if !strings.Contains(got, "nodeLinker: node-modules") {
		t.Fatalf("其他键被破坏：\n%s", got)
	}
}

func TestRewriteGemrc(t *testing.T) {
	t.Parallel()
	content := "---\n:sources:\n- https://rubygems.org/\n:benchmark: false\n"
	got := RewriteGemrc(content, "https://mirrors.tuna.tsinghua.edu.cn/rubygems/")
	if !strings.Contains(got, "- https://mirrors.tuna.tsinghua.edu.cn/rubygems/") {
		t.Fatalf(":sources: 未改写：\n%s", got)
	}
	if strings.Contains(got, "rubygems.org") {
		t.Fatalf("旧 source 仍然存在：\n%s", got)
	}
	if !strings.Contains(got, ":benchmark: false") {
		t.Fatalf("其他键被破坏：\n%s", got)
	}
}

func TestRewriteCargoConfig(t *testing.T) {
	t.Parallel()
	content := `[net]
git-fetch-with-cli = true

[source.crates-io]
replace-with = "old"

[source.old]
registry = "sparse+https://old.example/"
`
	const registry = "sparse+https://mirrors.tuna.tsinghua.edu.cn/crates.io-index/"
	got := RewriteCargoConfig(content, "tuna", registry)
	if !strings.Contains(got, `replace-with = "tuna"`) {
		t.Fatalf("replace-with 未改写：\n%s", got)
	}
	if !strings.Contains(got, `registry = "`+registry+`"`) {
		t.Fatalf("[source.tuna].registry 未写入：\n%s", got)
	}
	if !strings.Contains(got, "[net]") || !strings.Contains(got, "git-fetch-with-cli = true") {
		t.Fatalf("其他段被破坏：\n%s", got)
	}

	t.Run("空配置也能生成完整段", func(t *testing.T) {
		t.Parallel()
		got := RewriteCargoConfig("", "tuna", registry)
		if !strings.Contains(got, "[source.crates-io]") || !strings.Contains(got, "[source.tuna]") {
			t.Fatalf("缺少必要段：\n%s", got)
		}
	})
}

func TestRewriteAptContent(t *testing.T) {
	t.Parallel()
	content := "deb https://packages.termux.dev/apt/termux-main stable main\n# 注释\n"
	got := rewriteAptContent(content, tunaAptMirror())
	if got.Changed != 1 {
		t.Fatalf("changed = %d，期望 1", got.Changed)
	}
	if got.Matched != 1 {
		t.Fatalf("matched = %d，期望 1", got.Matched)
	}
	if got.Skipped != 0 {
		t.Fatalf("skipped = %d，期望 0", got.Skipped)
	}
	if !strings.Contains(got.Content, "mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main") {
		t.Fatalf("URL 未改写：\n%s", got.Content)
	}
	if !strings.Contains(got.Content, "# 注释") {
		t.Fatalf("注释被破坏：\n%s", got.Content)
	}
}

func TestRewriteAptContentSkipsForeign(t *testing.T) {
	t.Parallel()
	content := "deb https://packages.termux.dev/apt/termux-main stable main\n" +
		"deb https://example.com/repo stable main\n" +
		"deb https://tur.kcubeterm.com tur-packages tur-packages\n"
	got := rewriteAptContent(content, tunaAptMirror())
	if got.Changed != 1 {
		t.Fatalf("changed = %d，期望 1", got.Changed)
	}
	if got.Matched != 1 {
		t.Fatalf("matched = %d，期望 1", got.Matched)
	}
	if got.Skipped != 2 {
		t.Fatalf("skipped = %d，期望 2", got.Skipped)
	}
	for _, foreign := range []string{
		"deb https://example.com/repo stable main",
		"deb https://tur.kcubeterm.com tur-packages tur-packages",
	} {
		if !strings.Contains(got.Content, foreign) {
			t.Fatalf("非 Termux 行被改写：\n%s", got.Content)
		}
	}
	if !strings.Contains(got.Content, "mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main") {
		t.Fatalf("Termux 行未改写：\n%s", got.Content)
	}
}
