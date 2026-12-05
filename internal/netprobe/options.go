// options.go 定义网络模块的注入依赖，并构造不依赖 net.DefaultResolver 的兜底解析器（AGENTS C-05）。
//
// 这两个网络模块不直接执行外部命令：LookPath 仅为将来「检测系统工具」保留，
// 不得用于 ping/dig/nslookup（SPEC NG-09 / M4 约束）。
package netprobe

import (
	"context"
	"errors"
	"net"
	"time"
)

// fallbackDNSServer 是 Resolver 缺失时的兜底 nameserver（ENV E-04）。
const fallbackDNSServer = "8.8.8.8"

// fallbackDNSDialTimeout 是兜底解析器的连接超时。
const fallbackDNSDialTimeout = 3 * time.Second

// dnsTargetDialTimeout 是连接 DNS 服务器（或 DoH 端点）的超时。
const dnsTargetDialTimeout = 3 * time.Second

// Options 是根模型注入给网络模块的依赖。
//
// Resolver 由 internal/app.NewResolver() 构造（ENV E-04）；为 nil 时本包用
// 8.8.8.8 自建 resolver，绝不使用 net.DefaultResolver（C-05）。
type Options struct {
	Resolver *net.Resolver
	LookPath func(string) (string, error)
}

// resolver 返回可用解析器：优先注入值，否则自建。
func (o Options) resolver() *net.Resolver {
	if o.Resolver != nil {
		return o.Resolver
	}
	return fallbackResolver()
}

// fallbackResolver 用固定 nameserver 构造 resolver，避免 DefaultResolver 读取
// 静态链接二进制下不可见的 /etc/resolv.conf（ENV E-04）。
func fallbackResolver() *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			dialer := net.Dialer{Timeout: fallbackDNSDialTimeout}
			return dialer.DialContext(ctx, network, net.JoinHostPort(fallbackDNSServer, "53"))
		},
	}
}

// dialWithResolver 解析并连接 address。
//
// 字面 IP 直接拨号；域名必须用注入的 resolver 解析（C-05 / ENV E-04），
// 绝不回退到 net.DefaultResolver。返回第一个可连通的地址。
func dialWithResolver(ctx context.Context, resolver *net.Resolver, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); ip != nil {
		dialer := net.Dialer{Timeout: dnsTargetDialTimeout}
		return dialer.DialContext(ctx, network, address)
	}
	if resolver == nil {
		resolver = fallbackResolver()
	}
	ips, err := resolver.LookupHost(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, errors.New(errDNSNoAddress)
	}
	var lastErr error
	for _, resolvedIP := range ips {
		dialer := net.Dialer{Timeout: dnsTargetDialTimeout}
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(resolvedIP, port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		lastErr = errors.New(errDNSNoAddress)
	}
	return nil, lastErr
}
