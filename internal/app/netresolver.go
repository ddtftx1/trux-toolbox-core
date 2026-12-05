// netresolver.go 构造 Termux 上可用的 DNS resolver（ENV E-04）。
//
// 静态链接的 Go 二进制不会经过动态链接器，读不到 Termux 重定向的
// /etc/resolv.conf，因此必须显式从 $PREFIX/etc/resolv.conf 取 nameserver。
package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
)

const (
	// fallbackNameserver 是最终兜底 DNS（ENV E-04）。
	fallbackNameserver = "8.8.8.8"
	// dnsDialTimeout 是连接 nameserver 的超时。
	dnsDialTimeout = 3 * time.Second
	// getpropTimeout 是执行 getprop 的超时，避免命令挂死。
	getpropTimeout = 2 * time.Second
)

// errNoNameserver 表示文件里没有任何可用的 nameserver 行。
var errNoNameserver = errors.New("resolv.conf 中没有可用的 nameserver")

// NewResolver 返回一个在 Termux 上可用的 resolver（详情见 docs/ENV.md E-04）。
func NewResolver() *net.Resolver {
	return newResolver(discoverNameservers())
}

// ResolveHost 用 Termux 可用的 resolver 解析 host，返回 A/AAAA 地址列表。
// 调用方的 ctx 必须被尊重（C-02）。
func ResolveHost(ctx context.Context, host string) ([]string, error) {
	return NewResolver().LookupHost(ctx, host)
}

// newResolver 用给定 nameserver 列表构造 resolver。
func newResolver(servers []string) *net.Resolver {
	if len(servers) == 0 {
		servers = []string{fallbackNameserver}
	}
	targets := append([]string(nil), servers...)
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var lastErr error
			for _, server := range targets {
				dialer := net.Dialer{Timeout: dnsDialTimeout}
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(server, "53"))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr == nil {
				lastErr = errNoNameserver
			}
			return nil, lastErr
		},
	}
}

// discoverNameservers 按 E-04 的顺序找 nameserver：
// $PREFIX/etc/resolv.conf → getprop net.dns1 → 8.8.8.8。
//
// resolv.conf 每次重新读取（手机切换网络后内容会变，读小文件成本很低）；
// getprop 是外部命令，只在文件不可用时执行一次，避免每次创建模块都阻塞
// UI 线程最多 2 秒。
func discoverNameservers() []string {
	return discoverNameserversWith(os.Getenv("PREFIX"), getpropDNSOnce)
}

// getpropOnce/cachedGetpropDNS 缓存进程内 getprop 兜底结果。
var (
	getpropOnce      sync.Once
	cachedGetpropDNS string
)

// getpropDNSOnce 只执行一次 getprop 兜底（resolv.conf 不可用时）。
func getpropDNSOnce() string {
	getpropOnce.Do(func() {
		cachedGetpropDNS = getpropDNS()
	})
	return cachedGetpropDNS
}

// discoverNameserversWith 是 discoverNameservers 的可测试版本。
func discoverNameserversWith(prefix string, getprop func() string) []string {
	if prefix != "" {
		servers, err := nameserversFromFile(filepath.Join(prefix, "etc", "resolv.conf"))
		if err == nil && len(servers) > 0 {
			return servers
		}
	}
	if getprop != nil {
		if server := getprop(); server != "" {
			return []string{server}
		}
	}
	return []string{fallbackNameserver}
}

// getpropDNS 通过 getprop net.dns1 兜底读取 DNS；失败或格式非法返回空串。
func getpropDNS() string {
	ctx, cancel := context.WithTimeout(context.Background(), getpropTimeout)
	defer cancel()
	binary, err := executil.LookPath("getprop")
	if err != nil {
		return ""
	}
	out, err := exec.CommandContext(ctx, binary, "net.dns1").Output()
	if err != nil {
		return ""
	}
	value := strings.TrimSpace(string(out))
	if ip := net.ParseIP(value); ip == nil {
		return ""
	}
	return value
}

// nameserversFromFile 从指定 resolv.conf 读取 nameserver 列表。
func nameserversFromFile(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	servers := parseNameservers(data)
	if len(servers) == 0 {
		return nil, errNoNameserver
	}
	return servers, nil
}

// parseNameservers 解析 resolv.conf 内容：跳过空行、注释与非法行，去重保序。
func parseNameservers(data []byte) []string {
	var servers []string
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		ip := net.ParseIP(fields[1])
		if ip == nil {
			continue
		}
		key := ip.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		servers = append(servers, key)
	}
	return servers
}
