// client.go 构造不依赖 net.DefaultResolver 的 HTTP 客户端（C-05 / ENV E-04）：
// DialContext 先用注入的 Resolver 做 LookupHost，再对解析出的 IP 拨号；
// URL 里是字面 IP 时直接拨号，避免任何 DNS 查询。
package download

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/netcert"
)

const (
	// fallbackDNSServer 是 Options.Resolver 为空时的兜底 DNS（ENV E-04）。
	fallbackDNSServer = "8.8.8.8:53"
	// dnsDialTimeout 是连接 DNS 服务器的超时。
	dnsDialTimeout = 3 * time.Second
	// dialTimeout 是连接目标主机的超时。
	dialTimeout = 10 * time.Second
	// tlsHandshakeTimeout 是 TLS 握手超时。
	tlsHandshakeTimeout = 15 * time.Second
	// responseHeaderTimeout 是等待响应头的超时；不限制整体下载时长。
	responseHeaderTimeout = 30 * time.Second
	// idleConnTimeout 是空闲连接回收时间。
	idleConnTimeout = 90 * time.Second
)

// newHTTPClient 按 Options 构造 HTTP 客户端；测试可注入自己的 client。
func newHTTPClient(opts Options) *http.Client {
	if opts.HTTPClient != nil {
		return opts.HTTPClient
	}
	resolver := opts.Resolver
	if resolver == nil {
		resolver = fallbackResolver()
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           newDialContext(resolver),
		TLSClientConfig:       &tls.Config{RootCAs: netcert.Pool()},
		ForceAttemptHTTP2:     true,
		DisableCompression:    true, // 下载必须是字节一致的原始实体，不能自动解压
		MaxIdleConns:          16,
		IdleConnTimeout:       idleConnTimeout,
		TLSHandshakeTimeout:   tlsHandshakeTimeout,
		ResponseHeaderTimeout: responseHeaderTimeout,
	}
	return &http.Client{Transport: transport}
}

// fallbackResolver 构造指向 8.8.8.8 的 Go resolver（禁止 net.DefaultResolver）。
func fallbackResolver() *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			dialer := net.Dialer{Timeout: dnsDialTimeout}
			return dialer.DialContext(ctx, network, fallbackDNSServer)
		},
	}
}

// newDialContext 返回用 resolver 解析主机名的拨号函数。
func newDialContext(resolver *net.Resolver) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil {
			dialer := net.Dialer{Timeout: dialTimeout}
			return dialer.DialContext(ctx, network, address)
		}
		addresses, err := resolver.LookupHost(ctx, host)
		if err != nil {
			return nil, fmt.Errorf(errResolveHostText, host, err)
		}
		var lastErr error
		for _, resolvedIP := range addresses {
			dialer := net.Dialer{Timeout: dialTimeout}
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(resolvedIP, port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			lastErr = errors.New(errNoDialAddressText)
		}
		return nil, lastErr
	}
}
