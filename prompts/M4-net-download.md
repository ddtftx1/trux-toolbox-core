# M4 — 网络（Ping / DNS）+ 下载

> 前置：M0 已通过（`internal/app/netresolver.go` 必须已存在并验证过）。
> 本轮做三个独立模块：网络 Ping、网络 DNS、下载。

---

## 你的任务

实现 `internal/netprobe`（Ping、DNS）与 `internal/download`（断点续传下载器）。

## 上下文（必须遵守）

- 需求：`docs/SPEC.md` 第 **9 节 NP-01..NP-04**、第 **10 节 ND-01..ND-03**、第 **11 节 DL-01..DL-04**。
- 键位：`docs/KEYMAP.md` 的 **K-NP / K-ND**、**K-DL**。
- 环境：`docs/ENV.md` **E-04**（resolver）、**E-05**（ICMP 不可用，必走 TCP 分支）、**E-03**（下载默认目录可能不存在）。
- 铁律：`AGENTS.md` C-02（ctx）、C-03（exec 带超时）、C-05（禁止 `net.DefaultResolver`）、A-11。

## 可改文件白名单

```
internal/netprobe/**    (新建)
internal/download/**    (新建)
internal/ui/**          (可扩充)
internal/app/**         (接线)
docs/STATUS.md
```

---

## 一、网络 Ping（NP）

### 1.1 ICMP 优先、TCP 回退（NP-03）

```go
// internal/netprobe/ping.go
type PingResult struct {
    Seq int
    RTT time.Duration
    TTL int      // TCP 无 TTL，填 -1
    Err error
}

// Ping 优先 ICMP，无权限则自动回退 TCP。
// 返回实际使用的方式，UI 必须展示（A-11）。
func Ping(ctx context.Context, host string, cfg PingConfig, onResult func(PingResult)) (Method, error)
```

- **ICMP**：**只用标准库手写**（`net.ListenPacket("ip4:icmp", "")`），报文与 checksum 自己算。
  - 若返回 `EPERM` / `operation not permitted` → 记录 `ErrNoRawSocket` → 自动转 TCP
- **TCP**：`net.Dialer.DialContext("tcp", host:port)` 计时，端口取配置（默认 443）
- **DNS 解析必须用 `app.NewResolver()`**（C-05），解析失败 → 在结果区首行打印具体错误
- 结果区首行必须显示：`方式：ICMP` 或 `方式：TCP（ICMP 不可用：Operation not permitted）`

> ⚠️ **依赖硬约束**：不得引入 `golang.org/x/net/icmp`（不在 `SPEC NG-09` 白名单，且你无权改文档）。
> 必须**手写 ICMP echo**：8 字节 ICMP header（type/code/checksum/id/seq）+ payload，checksum 为 16 位反码和。约 80 行，只用标准库。
> 本机实测 ICMP 必然失败（ENV E-05），手写部分只在有权限环境生效；M4 的主要价值是「TCP 分支 + 明确告知原因」。若你认为手写风险过高，**停下来问我**。

### 1.2 选项（NP-02）

| 选项 | 取值 |
|---|---|
| 协议 | `ICMP`（自动回退） / `TCP` |
| 次数 | `1` / `4` / `10` / `20` |
| 间隔 | `0.2s` / `0.5s` / `1s` / `2s` |
| TCP 端口 | `80` / `443` / `8080` / 自定义 |

`Enter` 在当前项上切换取值（K-NP 表格）。

### 1.3 结果与统计（NP-04）

```
方式：TCP（ICMP 不可用：Operation not permitted）
seq=1  rtt=38.2ms
seq=2  rtt=41.0ms
seq=3  rtt=39.5ms  (timeout)
seq=4  rtt=37.8ms
--- 统计 ---
4 次，成功 3，丢包 25%
min=37.8ms  avg=39.5ms  max=41.0ms  mdev=1.3ms
```

- `mdev` = 平均绝对偏差（不要用标准差，用户预期是 `mdev`）
- 边跑边刷（`PingResult` 回调 → `tea.Msg`）

---

## 二、网络 DNS（ND）

### 2.1 Go 原生实现（ND-03）

**不许**调 `dig`/`nslookup`。用标准库 `net.Resolver` + 手写报文。

- `A` / `AAAA` / `NS` / `CNAME` / `MX` / `TXT` / `SRV` 用 `net.Resolver.LookupXxx`（记得传 `context`）
- `SOA` 标准库不支持 → **手写 DNS 查询报文**：
  - 构造 header（12 字节）+ QNAME（label 编码）+ QTYPE=6 + QCLASS=1
  - 发送到 `127.0.0.1:53`？不对——发到配置的服务器
  - 解析 ANSWER 段中 SOA 的 7 个字段（mname, rname, serial, refresh, retry, expire, minimum）
  - 约 120 行，只用标准库
- **DoH**：`POST https://<server>/dns-query`，`Content-Type: application/dns-message`，body 是原始 DNS 报文（RFC 8484）。默认 `https://223.5.5.5/dns-query`（阿里）和 `https://1.12.12.12/dns-query`（腾讯）任选，做成选项。
- UDP 报文超过 512 字节要处理 TC 标志 → 自动重试 TCP（经典坑，不做会有记录被截断）

### 2.2 选项（ND-02）

| 选项 | 取值 |
|---|---|
| 记录类型 | `A` / `AAAA` / `MX` / `TXT` / `NS` / `CNAME` / `SOA` / `SRV` |
| 服务器 | `默认（系统）` / `阿里 223.5.5.5` / `腾讯 119.29.29.29` / `自定义` |
| 传输 | `UDP` / `TCP` / `DoH` |

选「自定义」→ 展开第二输入框（K-ND-02）。

### 2.3 结果

按类型格式化，TTL 也显示：

```
;; 服务器 223.5.5.5  传输 UDP  类型 A
;; 状态 NOERROR  耗时 23ms
example.com.   300   IN   A   93.184.216.34
```

---

## 三、下载（DL）

### 3.1 引擎（DL-02）

```go
// internal/download/engine.go
type Task struct {
    ID       string
    URL      string
    Dest     string
    Total    int64
    Done     int64
    Status   Status  // Pending/Running/Paused/Done/Failed/Canceled
    Err      error
    Speed    int64   // B/s，滑动窗口算
}
```

要求：

- **Range 续传**：先 `HEAD` 取 `Content-Length` + `ETag`/`Last-Modified`，存到 `<dest>.truxmeta`（JSON）
- 续传时校验 `ETag` 一致，不一致 → 提示「远端文件已变化，是否重新下载？」
- **并发分段**：默认 4 段，每段独立 `Range: bytes=a-b`
- 写临时文件 `<dest>.truxpart`，**全部完成后 `os.Rename`** 到 `dest`（避免半成品被当成完整文件）
- 重试：默认 3 次，指数退避（1s/2s/4s），仅对 5xx 与网络错误重试；4xx 直接失败
- 暂停/恢复：`ctx` cancel + 保留 `.truxpart` 与 meta
- **默认目录**：`~/storage/downloads`，不存在 → 回退 `~/` 并提示未授权（DL-04）

### 3.2 UI（K-DL）

```
┌────────────────────────────────────────────────┐
│ TruxToolbox v0.1.0                    下载       │
├────────────────────────────────────────────────┤
│ demo.iso    45.2MB/120MB   38%   1.2MB/s  运行  │
│ song.mp3    4.1MB/4.1MB   100%   —        完成  │
│ big.7z      0B/2.0GB       0%    —        暂停  │
│ EOF                                            │
├────────────────────────────────────────────────┤
│ 日志（默认展开）                                │
│ [19:01:02] demo.iso 段 0/4 开始                 │
│ [19:01:03] demo.iso 收到 206 Partial Content    │
│ ...                                            │
├────────────────────────────────────────────────┤
│ [新增] [开始/暂停] [取消] [清除已完成] [日志全屏] │
└────────────────────────────────────────────────┘
```

- 日志**默认展开**（DL-01），占下半屏
- 进度刷新频率 **10Hz**（不要每 chunk 刷新，会闪）
- `日志全屏` 切换布局（K-DL-02）

---

## 必须新增的测试

| 测试 | 覆盖 |
|---|---|
| `TestPingTCPFallback` | 模拟 ICMP 不可用，断言 Method 返回 TCP 且结果区首行含原因 |
| `TestPingStats` | 给定 rtt 序列 + 丢包，验证 min/avg/max/mdev 计算 |
| `TestDNSPacketBuild` | 构造 `example.com` A 查询报文，断言字节长度与关键字段 |
| `TestDNSNameEncode` | 域名 label 编码，含单段、多段、最大长度、非法（空 label） |
| `TestSOAParse` | 给定一段 SOA 应答报文（构造），验证 7 字段解析正确 |
| `TestDownloadRangeResume` | 用 `httptest.Server` 返回 206，断言从断点继续且最终内容正确 |
| `TestDownloadETagMismatch` | 换了 ETag，断言返回「需确认」错误 |
| `TestDownloadConcurrentSegments` | 4 段下载，断言合并后字节序正确（用不同内容的段） |
| `TestDownloadNoStorageFallback` | `~/storage/downloads` 不存在 → Dest 落在 `~/` |

`TestDownloadRangeResume` 是核心，必须真的用 `httptest.Server` 做端到端。

---

## 验收

```sh
gofmt -l .
go vet ./...
go test ./...
go build ./...
```

**真机手测清单**（用户执行）：

| # | 动作 | 期望 |
|---|---|---|
| 1 | Ping `223.5.5.5` | 首行显示「方式：TCP（ICMP 不可用：Operation not permitted）」 |
| 2 | Ping 一个域名 | 能解析（验证 E-04 resolver 生效） |
| 3 | 把次数改成 10 | 跑 10 次，统计正确 |
| 4 | Ping 中 Ctrl+C | 立即停，显示已完成的统计 |
| 5 | DNS 查 A `example.com` | 显示 IP + TTL |
| 6 | DNS 查 MX `qq.com` | 显示多条 MX 带优先级 |
| 7 | DNS 查 SOA `example.com` | 显示 7 个字段 |
| 8 | DNS 换 DoH | 同样能出结果 |
| 9 | 下载一个 50MB 文件 | 有进度 + 速度 + 日志 |
| 10 | 下载到一半暂停，再开始 | 从断点续（日志显示 Range 起始非 0） |
| 11 | 下载完成后 | 目标文件存在，无 `.truxpart` 残留 |
| 12 | 下载时 Ctrl+C | 停止但 `.truxpart` 保留，可再续 |

## 完成定义

1. 上述 12 条全过。
2. 九个单测全部存在且通过。
3. Ping 在真机上**走的是 TCP 分支且明确告知用户**（E-05 的唯一正确表现）。
4. DNS 不调用任何外部命令（用 `grep -r "exec.Command" internal/netprobe` 自查，只允许 `getprop` 那类兜底且不在 DNS 路径上）。
5. 无 `TODO` 未登记。

## 不要做的事

- 不要新增 `golang.org/x/net/icmp` 依赖（NG-09）。要么手写 ICMP，要么停下问我。
- 不要用 `net.DefaultResolver`（C-05）。
- 不要用 `ping` / `dig` / `nslookup` 外部命令。
- 不要直接写 `dest`，必须 `.truxpart` + rename。
- 不要在下载完成前删除 meta 文件（会导致无法续传）。