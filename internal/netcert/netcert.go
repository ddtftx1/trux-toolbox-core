// Package netcert 提供在 Termux 上可用的 TLS 根证书池（BUG-010 / docs/ENV.md E-05）。
//
// CGO 关闭的静态 Go 二进制不经过 Android 动态链接器，因此不会走 Termux 对 /etc 的
// 路径重定向：/etc 指向 /system/etc，其中没有 ssl/certs。Termux 的真实 CA 在
// $PREFIX/etc/tls/cert.pem，而 Termux profile 不设置 SSL_CERT_FILE。任何 HTTPS
// 客户端都必须显式注入本包的根证书池，不能依赖 x509.SystemCertPool() 在真机上可用。
package netcert

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"sync"
)

const (
	// termuxPrefix 是 Termux 的默认安装前缀；应用由 Termux 启动时 PREFIX 一定存在，
	// 这里作为静态兜底，覆盖 PREFIX 被清空或从 adb shell 直接启动的情况。
	termuxPrefix = "/data/data/com.termux/files/usr"
	// pemBundle 是常见的 PEM 证书包文件名（Termux/常见 Linux 发行版）。
	pemBundle = "cert.pem"
	// caBundle 是 Debian/Ubuntu 风格的证书包路径。
	caBundle = "ca-certificates.crt"
)

var (
	once sync.Once
	pool *x509.CertPool
)

// Pool 返回带 Termux CA 的根证书池；任何错误都退化为系统池（不 panic）。
// 返回值永不为 nil。
func Pool() *x509.CertPool {
	once.Do(func() {
		pool = loadPool(candidatePaths())
	})
	return pool
}

// TLSConfig 返回已注入根证书池的 TLS 配置。
//
// 每次调用返回新的 *tls.Config；不要设置 InsecureSkipVerify，证书校验必须保留。
func TLSConfig() *tls.Config {
	return &tls.Config{RootCAs: Pool()}
}

// candidatePaths 按优先级列出可能的 CA 证书文件（去重）。
func candidatePaths() []string {
	var paths []string
	if env := os.Getenv("SSL_CERT_FILE"); env != "" {
		paths = append(paths, env)
	}
	prefixes := make([]string, 0, 2)
	if prefix := os.Getenv("PREFIX"); prefix != "" {
		prefixes = append(prefixes, prefix)
	}
	prefixes = append(prefixes, termuxPrefix)
	for _, prefix := range prefixes {
		paths = append(paths,
			filepath.Join(prefix, "etc", "tls", pemBundle),
			filepath.Join(prefix, "etc", "ssl", "certs", caBundle),
		)
	}
	paths = append(paths,
		"/etc/ssl/certs/"+caBundle,
		"/etc/pki/tls/certs/ca-bundle.crt",
		"/etc/ssl/cert.pem",
	)
	return dedupe(paths)
}

// loadPool 从候选文件加载根证书；先保留系统池（开发机/非 Termux），再追加 PEM 文件。
// 读取失败或文件里没有有效证书时继续尝试下一个候选，不返回错误。
func loadPool(paths []string) *x509.CertPool {
	base, err := x509.SystemCertPool()
	if err != nil || base == nil {
		base = x509.NewCertPool()
	}
	for _, path := range paths {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			continue
		}
		if base.AppendCertsFromPEM(data) {
			// 第一个有效证书包已覆盖典型场景（Termux 只有一个 cert.pem）。
			break
		}
	}
	return base
}

// dedupe 按出现顺序去重，避免同一路径被反复读取。
func dedupe(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	result := make([]string, 0, len(paths))
	for _, path := range paths {
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		result = append(result, path)
	}
	return result
}
