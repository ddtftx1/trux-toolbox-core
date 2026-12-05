// netresolver_test.go 覆盖 ENV E-04：resolv.conf 解析的正常与异常路径。
package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseNameservers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{
			name: "正常两行",
			in:   "nameserver 8.8.8.8\nnameserver 8.8.4.4\n",
			want: []string{"8.8.8.8", "8.8.4.4"},
		},
		{
			name: "空文件",
			in:   "",
			want: nil,
		},
		{
			name: "无 nameserver 行",
			in:   "search example.com\noptions ndots:1\n",
			want: nil,
		},
		{
			name: "非法行被跳过",
			in: strings.Join([]string{
				"nameserver",
				"nameserver not-an-ip",
				"nameserver 999.1.1.1",
				"nameservers 1.1.1.1",
				"# nameserver 9.9.9.9",
				"; nameserver 9.9.9.9",
				"nameserver 8.8.8.8",
			}, "\n"),
			want: []string{"8.8.8.8"},
		},
		{
			name: "IPv6 与去重",
			in:   "nameserver 2001:4860:4860::8888\nnameserver 2001:4860:4860::8888\n",
			want: []string{"2001:4860:4860::8888"},
		},
		{
			name: "行内多余字段仍接受",
			in:   "  nameserver   1.1.1.1   \n",
			want: []string{"1.1.1.1"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := parseNameservers([]byte(tc.in))
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("parseNameservers = %v, 期望 %v", got, tc.want)
			}
		})
	}
}

func TestNameserversFromFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	normal := filepath.Join(dir, "normal.conf")
	if err := os.WriteFile(normal, []byte("nameserver 8.8.8.8\nnameserver 8.8.4.4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := nameserversFromFile(normal)
	if err != nil {
		t.Fatalf("正常文件解析失败: %v", err)
	}
	if len(got) != 2 || got[0] != "8.8.8.8" || got[1] != "8.8.4.4" {
		t.Fatalf("解析结果 = %v", got)
	}

	empty := filepath.Join(dir, "empty.conf")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := nameserversFromFile(empty); err == nil {
		t.Fatal("空文件应返回错误")
	}

	noServer := filepath.Join(dir, "no-server.conf")
	if err := os.WriteFile(noServer, []byte("options ndots:1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := nameserversFromFile(noServer); err == nil {
		t.Fatal("无 nameserver 应返回错误")
	}

	if _, err := nameserversFromFile(filepath.Join(dir, "missing.conf")); err == nil {
		t.Fatal("文件不存在应返回错误")
	}
}

func TestDiscoverNameservers(t *testing.T) {
	t.Parallel()
	prefix := t.TempDir()
	if err := os.MkdirAll(filepath.Join(prefix, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prefix, "etc", "resolv.conf"), []byte("nameserver 1.1.1.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := discoverNameserversWith(prefix, func() string { return "9.9.9.9" })
	if len(got) != 1 || got[0] != "1.1.1.1" {
		t.Fatalf("应优先使用 resolv.conf，得到 %v", got)
	}

	emptyPrefix := t.TempDir()
	got = discoverNameserversWith(emptyPrefix, func() string { return "9.9.9.9" })
	if len(got) != 1 || got[0] != "9.9.9.9" {
		t.Fatalf("resolv.conf 缺失应回退 getprop，得到 %v", got)
	}

	got = discoverNameserversWith(emptyPrefix, func() string { return "" })
	if len(got) != 1 || got[0] != fallbackNameserver {
		t.Fatalf("最终兜底应为 %s，得到 %v", fallbackNameserver, got)
	}
}

func TestNewResolver(t *testing.T) {
	t.Parallel()
	r := NewResolver()
	if r == nil {
		t.Fatal("NewResolver 返回 nil")
	}
	if !r.PreferGo {
		t.Fatal("PreferGo 必须为 true（ENV E-04）")
	}

	r = newResolver(nil)
	if r == nil || !r.PreferGo {
		t.Fatal("空 nameserver 列表也必须返回可用 resolver")
	}
}

func TestResolveHostHonorsContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ResolveHost(ctx, "example.com"); err == nil {
		t.Fatal("已取消的 ctx 必须返回错误")
	}
}
