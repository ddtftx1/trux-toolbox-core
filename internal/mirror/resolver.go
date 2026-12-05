// resolver.go 提供 Termux 可用的 DNS resolver 与「先解析再拨 IP」工具，
// 保证网络路径不经过 net.DefaultResolver（AGENTS C-05 / ENV E-04）。
package mirror

import (
	"context"
	"fmt"
	"net"
	"time"
)

const (
	// fallbackNameserver 是最终兜底 DNS（与 internal/app/netresolver.go 一致，ENV E-04）。
	fallbackNameserver = "8.8.8.8"
	// dnsTimeout 是连接 nameserver 的超时。
	dnsTimeout = 3 * time.Second
)

// fallbackResolver 在调用方没有注入 resolver 时使用：显式走 8.8.8.8，
// 不使用 net.DefaultResolver（AGENTS C-05）。
func fallbackResolver() *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			dialer := net.Dialer{Timeout: dnsTimeout}
			return dialer.DialContext(ctx, network, net.JoinHostPort(fallbackNameserver, "53"))
		},
	}
}

// resolveHost 用注入的 resolver 解析主机名；IP 字面量直接返回，避免无谓 DNS。
func resolveHost(ctx context.Context, resolver *net.Resolver, host string) ([]string, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []string{host}, nil
	}
	if resolver == nil {
		resolver = fallbackResolver()
	}
	addrs, err := resolver.LookupHost(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf(errMsgNoResolvedFormat, host)
	}
	return addrs, nil
}

// dialResolved 先解析域名，再对解析出的 IP 逐个拨号（不把主机名交给 net.Dialer，
// 从而避免它内部回退到 net.DefaultResolver）。timeout 作用于每次拨号尝试。
func dialResolved(ctx context.Context, resolver *net.Resolver, network, address string, timeout time.Duration) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addrs, err := resolveHost(ctx, resolver, host)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: timeout}
	var lastErr error
	for _, ip := range addrs {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip, port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		lastErr = fmt.Errorf(errMsgNoResolvedFormat, host)
	}
	return nil, lastErr
}
