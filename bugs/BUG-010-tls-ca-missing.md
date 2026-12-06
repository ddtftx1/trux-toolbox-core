# BUG-010：静态 Go 二进制在 Termux 上读不到 CA 根证书，全部 HTTPS 失败

| 字段 | 值 |
|---|---|
| 级别 | **P0（阻塞 M3/M4 全部网络功能）** |
| 状态 | ✅ 已修（复核 2026-12-06：`internal/netcert` + 三处 `RootCAs`）|
| 类型 | 环境适配 / 静态链接副作用 |
| 责任人 | 实现方（但 `docs/ENV.md` 也有遗漏） |
| 发现方式 | 真机跑 TUI 实测，不是单测 |

## 现象

在真机 TUI 里下载任意 HTTPS 文件，全部失败：

```
[06:16:41] Release 第 1 次重试（1s 后）：Head "https://mirr…
[06:16:42] Release 第 2 次重试（2s 后）：Head "https://mirr…
[06:16:44] Release 第 3 次重试（4s 后）：Head "https://mirr…
[06:16:48] Release 下载失败：获取远端文件信息失败
```

同一条 URL，`curl -sI` 在同一台设备上返回 `HTTP/2 200`、`content-length: 13133`。

## 银标准证据（关键）

我用与 `internal/download/client.go` 完全相同的 Transport 参数写了一个最小程序，分别在有/无环境变量的情况下跑：

```
$ ./hcheck
[dial] mirrors.tuna.tsinghua.edu.cn -> [101.6.15.130 ...]
HTTP2=true  HEAD 失败(159ms): tls: failed to verify certificate:
                                x509: certificate signed by unknown authority
HTTP2=false HEAD 失败(134ms): tls: failed to verify certificate:
                                x509: certificate signed by unknown authority

$ SSL_CERT_FILE=/data/data/com.termux/files/usr/etc/tls/cert.pem ./hcheck
HTTP2=true  HEAD ok(251ms): 200 OK len=13133 proto=HTTP/2.0
HTTP2=false HEAD ok(220ms): 200 OK len=13133 proto=HTTP/1.1
```

**同一个二进制、同一个 URL，只加一个环境变量就从全挂变成全通。**

## 根因

| 事实 | 值 |
|---|---|
| `/etc` 是什么 | 符号链接 → `/system/etc`（Android 系统目录） |
| `/etc/ssl/certs` 存在吗 | **不存在** |
| Go 脚本默认找的 CA 路径 | `/etc/ssl/certs/ca-certificates.crt` 等（Linux 发行版路径） |
| Termux 真实 CA 位置 | **`$PREFIX/etc/tls/cert.pem`**（189475 字节） |
| `SSL_CERT_FILE` 环境变量 | Termux 的 profile **不设置** |
| `/system/etc/security/cacerts` | 存在，但是 Android 的 per-cert DER 目录，Go 不读 |

CGO disabled 的静态二进制不经过 Android 的 bionic 动态链接器，因此拿不到 Termux 重定向后的路径。这与 `docs/ENV.md` 里 **E-04（DNS resolver）** 是**完全同源的失效机制**：静态链接绕过了动态链接器做的路径重定向。

DNS 那条我（Operit）在写 ENV.md 时抓到了，**但 CA 证书这条漏了**。所以：

- 实现方按 ENV.md 做了 netresolver，但无从得知还要处理证书。
- 单测全绿，因为所有测试都用 `httptest.NewServer`（HTTP，不校验证书），`grep -rn NewTLSServer` 零命中。
- proot Ubuntu 里跑 `go test` 也全绿，因为 **Ubuntu 有完整的 `/etc/ssl/certs`**。

**这是一个只能在真机跑二进制才能发现的缺陷。**

## 影响面（三处，全部失效）

| 文件 | 用途 | 后果 |
|---|---|---|
| `internal/download/client.go:39` | 下载引擎 HTTP 客户端 | **所有 HTTPS 下载必然失败**（下载模块基本全废） |
| `internal/mirror/synctime.go:60` | 镜像「最后同步时间」 | 同步时间列始终为空（功能缺失，不报错） |
| `internal/netprobe/dns.go:612` | DoH（DNS over HTTPS） | DoH 传输方式必然失败 |

`grep -c RootCAs`：三个文件全是 `0`。

## 为什么 M3 的换源看起来是好的

换源测速走的是 **裸 TCP 拨号**（只测 connect 延迟），不建 TLS，所以完全不受影响——实测 15 个镜像全部测出了延迟，排序和自动选择都正确。

**但「最后同步时间」列是 HTTPS，会在用户真正切换后暴露为空白。**

## 修复建议

### 第 1 步：先补 `docs/ENV.md`（走 A-13 流程）

在 E-04 后新增一条 E-05：

```markdown
- **E-05** 静态 Go 二进制读不到 CA 证书。Termux 的 `/etc` 指向 `/system/etc`，其中无
  `ssl/certs`；真实 CA 在 `$PREFIX/etc/tls/cert.pem`（189475 字节）。`SSL_CERT_FILE`
  未被 Termux profile 设置。任何走 TLS 的代码必须显式加载该证书，或使用 `SSL_CERT_FILE`
  未设时的兜底路径。**不得依赖 `x509.SystemCertPool()` 返回可用根证书。**
```

### 第 2 步：新增 `internal/netcert`（或其他统一位置）

```go
// Package netcert 提供在 Termux 上可用的 TLS 根证书池（ENV E-05）。
//
// 静态链接的 Go 二进制不经过 Android 动态链接器，因此不会走 Termux 对 /etc 的
// 路径重定向：/etc 指向 /system/etc，其中没有 ssl/certs。真实 CA 在
// $PREFIX/etc/tls/cert.pem。
package netcert

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"sync"
)

var (
	once sync.Once
	pool *x509.CertPool
)

// Pool 返回带 Termux CA 的根证书池；任何错误都退化为系统池（不 panic）。
func Pool() *x509.CertPool {
	once.Do(func() {
		base, err := x509.SystemCertPool()
		if err != nil || base == nil {
			base = x509.NewCertPool()
		}
		for _, path := range candidatePaths() {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			if base.AppendCertsFromPEM(data) {
				break // 找到有效证书包即停止
			}
		}
		pool = base
	})
	return pool
}

// TLSConfig 返回已注入根证书的 TLS 配置。
func TLSConfig() *tls.Config {
	return &tls.Config{RootCAs: Pool()}
}

// candidatePaths 按优先级列出可能的 CA 证书文件。
func candidatePaths() []string {
	var paths []string
	if env := os.Getenv("SSL_CERT_FILE"); env != "" {
		paths = append(paths, env)
	}
	if prefix := os.Getenv("PREFIX"); prefix != "" {
		paths = append(paths,
			filepath.Join(prefix, "etc", "tls", "cert.pem"),
			filepath.Join(prefix, "etc", "ssl", "certs", "ca-certificates.crt"),
		)
	}
	return append(paths, "/etc/ssl/certs/ca-certificates.crt")
}
```

### 第 3 步：三处 Transport 全部接上

```go
// internal/download/client.go
transport := &http.Transport{
	Proxy:               nil,
	DialContext:         newDialContext(resolver),
	TLSClientConfig:     netcert.TLSConfig(),   // ← 新增
	ForceAttemptHTTP2:   true,
	...
}

// internal/mirror/synctime.go
return &http.Transport{
	Proxy:           nil,
	DialContext:     ...,
	TLSClientConfig: netcert.TLSConfig(),       // ← 新增
	...
}

// internal/netprobe/dns.go（DoH）
transport := &http.Transport{
	Proxy:           nil,
	DialContext:     ...,
	TLSClientConfig: netcert.TLSConfig(),       // ← 新增
	...
}
```

注意：如果将来加了 `VerifyConnection` 或 `InsecureSkipVerify`，**不要**在这里做——证书校验必须保留。

### 第 4 步：必须加的测试（否则下次还会漏）

现有测试全是 `httptest.NewServer`（明文 HTTP），永远碰不到证书。至少加一条：

```go
// internal/netcert/netcert_test.go
func TestPoolLoadsTermuxCA(t *testing.T) {
	// 用真实 env 探测：能读到证书文件则 Pool 非空。
	if _, err := os.Stat(filepath.Join(os.Getenv("PREFIX"), "etc", "tls", "cert.pem")); err != nil {
		t.Skip("非 Termux 环境，跳过")
	}
	if Pool() == nil {
		t.Fatal("Pool() 返回 nil")
	}
}

// 更强的验证：用 TLS 服务器 + 自签 CA，断言客户端能用注入池连通。
func TestTLSConfigTrustsCustomCA(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	cfg := &tls.Config{RootCAs: pool}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("信任注入 CA 后应连通: %v", err)
	}
	resp.Body.Close()
}
```

### 第 5 步（可选但推荐）：CI 加一条真机冒烟

GitHub Actions 跑在 ubuntu 上，**永远测不出这条**。建议在 `docs/PACKAGING.md` 加一条发布前检查项：

> 发布前必须在真机执行一次 HTTPS 下载（例如 `https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main/dists/stable/Release`），确认能取到大小而非 x509 错误。

## 验收判据

1. 真机 TUI → 下载 → 输入任一 `https://` 地址 → 能看到 `200`/`206`、有 content-length、能写盘。
2. 真机换源页 ≥80 列能看到「同步时间」列有值，而不是空白。
3. 真机 DNS → 传输切到 `DoH` → 能解析 `example.com`。
4. `grep -rn 'RootCAs' internal/` 至少 4 处命中（netcert 自身 + 三个 Transport）。
5. 不设 `SSL_CERT_FILE` 时也能工作（代码自己找 `$PREFIX/etc/tls/cert.pem`）。

## 附带发现（P3，写在这里避免丢）

换源二次确认弹窗中「备份」提示重复了一次（见 BUG-011）。
