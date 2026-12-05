# 环境事实（ENV）— 已在本机实测，不要重新猜测

> 所有条目均为 **2026-12-04 在设备 XD-SEE00-2301（紫光展锐 T616 / Termux）实测**得到。
> 提示词凡涉及这些事实，直接引用编号（如「见 E-04」），不要重新推理。

## E-01 基本信息

| 项 | 实测值 |
|---|---|
| `$PREFIX` | `/data/data/com.termux/files/usr` |
| `uname -m` | `aarch64` |
| `dpkg --print-architecture` | `aarch64` |
| `$TERM` | `xterm-256color` |
| MCP 下终端尺寸 | 80x24（真机竖屏实际常见 45–52 列） |
| `bash` | 存在 |
| 默认 `sh` | `/data/data/com.termux/files/usr/bin/sh` |

## E-02 工具可用性（实测）

| 工具 | 状态 | 说明 |
|---|---|---|
| `go` | **不存在** | 编译只能在 GitHub Actions 做 |
| `dpkg-deb` | 存在 | 可在设备上手打包（但不推荐） |
| `unzip` | 存在，UnZip 6.00 | **不保证支持 `-O` 编码转换** → zip 必须用 Go `archive/zip` 自己解 |
| `tar` | GNU tar 1.35 | 支持 `--zstd` |
| `zstd` | 已安装 1.6.0 | |
| `libarchive` | 已安装 3.8.11 | `bsdtar` 未安装 |
| `7zip`（包名） | **已安装**（2026-12-05 复测） | `7zz` = 24.08+；包名是 **`7zip`**，**不是** `p7zip`（`p7zip` 无 Candidate）|
| `unrar` | **已安装**（2026-12-05 复测） | `unrar` 7.x |
| `termux-open` | **存在** | termux-api 已装 |
| `termux-clipboard-set` | **存在** | termux-api 已装 |
| `mpv` | 不存在 | 属附加包，不在主包范围 |
| `ffprobe` | 存在 | |

结论：
- **zip 用 Go 标准库 `archive/zip`**（依据本表第 3 行）。
- **7z 用 `7zz`、rar 用 `unrar`、tar.gz 用 `tar`**，全部走 `Depends`，不静态链接。
- `Recommends:` 写 `7zip, unrar`；缺失时按 SPEC AR-05 提示。

## E-03 存储

```
ls ~/storage  →  No such file or directory
```

**本机尚未执行 `termux-setup-storage`**。因此：
- 不能假设 `~/storage/shared` 存在。
- SPEC FM-11 / DL-04 的「未授权存储」分支**必须实现**，且要在本机真实测到该分支。
- 任何写 `/sdcard/...` 的路径，必须先检测目录可访问性。

## E-04 DNS 解析（最关键的一条）

```
$PREFIX/etc/resolv.conf  →  nameserver 8.8.8.8 / nameserver 8.8.4.4  （权限 600）
getprop net.dns1         →  空
```

含义：
- Termux 通过重定向把 `/etc/resolv.conf` 指向 `$PREFIX/etc/resolv.conf`。
- **静态 Go 二进制不走动态链接器，会去读 `/system/etc/resolv.conf`（通常空或不可读）→ DNS 全废。**
- 因此 Go 代码**必须**显式构造 resolver（示意）：

```go
path := os.Getenv("PREFIX") + "/etc/resolv.conf"
// 解析出 nameserver 列表 → servers
resolver := &net.Resolver{
    PreferGo: true,
    Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
        d := net.Dialer{Timeout: 3 * time.Second}
        return d.DialContext(ctx, "udp", servers[0]+":53")
    },
}
```

影响模块：**换源测速、Ping（域名解析）、DNS 查询、下载**。M0 必须先在真机验证这一条。

## E-05 权限能力

| 能力 | 状态 |
|---|---|
| ICMP raw socket | **不可用**（无 `CAP_NET_RAW`，`ping_group_range` 限 root 组） |
| TCP connect | 可用 |
| root | 无 |

结论：SPEC NP-03 的「ICMP 优先、失败回退 TCP」必须实现，且真机默认走 TCP 分支。

## E-06 打包

- Termux 的 `dpkg` **只允许**写入 `$PREFIX` 下路径；deb 内路径必须是 `./data/data/com.termux/files/usr/...`。
- `Architecture:` 必须是 **`aarch64`**（写 `arm64` 装不上）。
- Ubuntu 新版 `dpkg-deb` 默认压缩可能是 zstd，**必须显式 `-Zxz`**。
- 必须 `--root-owner-group`，否则 deb 内文件属主是 CI 用户 uid。
- 构建产物路径见 PACKAGING.md。

## E-07 CI

- 无本地 Go → 一切编译在 GitHub Actions（`ubuntu-latest`）。
- 交叉编译：`CGO_ENABLED=0 GOOS=android GOARCH=arm64`（**不得写 linux**，见 E-12）。
- 私有仓库的 Release 资产需登录才能下载（影响将来附加包分发，v0.1 不处理）。

## E-08 输入法（决定整套键位设计）

- 中文 IME 打开时，字母键先被输入法吞去组词，程序收不到。
- Termux 扩展键栏提供 `ESC ← → ↑ ↓ HOME END PGUP PGDN CTRL ALT` 等**原生键**，不过输入法。
- **但该设备的 Termux 侧栏没有 Tab**（用户实测）。因此 K-R2 只允许 `↑ ↓ ← → Enter Esc`。

## E-09 用户环境

- 用户无 PC，仅手机 + Termux。
- 用户另有 AI 工具链；本仓库的**提示词是交付物**，实现由用户在别处完成。

## E-10 TLS 根证书（与 E-04 同源，最容易被漏掉的一条）

静态链接的 Go 二进制**同样拿不到 CA 证书**，失效机制和 E-04 完全一样：不经过 Android 的 bionic 动态链接器，因此不走 Termux 对 `/etc` 的路径重定向。

| 事实 | 实测值 |
|---|---|
| `/etc` 是什么 | 符号链接 → `/system/etc` |
| `/etc/ssl/certs` 是否存在 | **不存在** |
| Termux 真实 CA 位置 | **`$PREFIX/etc/tls/cert.pem`**（189475 字节） |
| `SSL_CERT_FILE` 环境变量 | Termux 的 profile **不设置** |
| `/system/etc/security/cacerts` | 存在，但为 Android per-cert DER 目录，Go 不读 |
| `x509.SystemCertPool()` 在真机上的结果 | 空池 → 一切 TLS 握手报 `x509: certificate signed by unknown authority` |

**后果**：任何走 HTTPS 的功能（下载、镜像同步时间、DoH）在真机上全部失败，而 `curl` 因为读得到 `$PREFIX/etc/tls/cert.pem` 却一切正常。**用 curl 验证会误判为「网络没问题、是程序 bug」**，反过来也容易误判成「网络问题」。

**约束**：所有 `&http.Transport{}` 必须显式注入 `TLSClientConfig: &tls.Config{RootCAs: netcert.Pool()}`，**不得依赖 `x509.SystemCertPool()` 返回可用根证书**。实现见 `internal/netcert`。

**为什么测试抓不到**：单测全用 `httptest.NewServer`（明文 HTTP），proot Ubuntu 又有完整的 `/etc/ssl/certs`，因此 CI 与本地 `go test` 永远绿。**只有真机跑二进制并发一次真实 HTTPS 请求才能暴露。**

### E-11 `lz4` 在当前镜像下装不上（2026-12-05 实测）

真机执行 `pkg install -y lz4` 失败：

```
lz4 : Depends: liblz4 (= 1.10.0-1) but 1.11.1 is to be installed
E: Unable to correct problems, you have held broken packages.
```

根因：

| 项 | 实际情况 |
|---|---|
| 当前镜像 | `https://mirror.iscas.ac.cn/termux/apt/termux-main` |
| 源内 `lz4` | 仅 `1.10.0-1`，精确依赖 `liblz4 (= 1.10.0-1)` |
| 已装 `liblz4` | `1.11.1`（本地 dpkg status，源里没有这个版本）|
| `apt update` | 已是最新，改不了这个错位 |

两个可行解（均需用户授权）：

1. 降级 `liblz4`：`pkg install -y liblz4=1.10.0-1 lz4=1.10.0-1`（可能连带影响已依赖 1.11 的包）
2. 换成官方源（`termux-main` 官方镜像）拉 `lz4` 的新版本

**对代码的要求**：`lz4` 属**可选依赖**，装不上时附加包必须优雅降级（该项灰显或跳过），**不得**因缺 lz4 而崩溃。自动代装失败时的报错文案需能直接看出是「依赖版本冲突」而不是「没网」。

### E-12 编译目标必须是 `GOOS=android`（否则真机 SIGSYS 崩）（2026-12-05 实测）

**现象**：附加包二进制在主包里能拉起菜单、能识别格式，**一选解压就崩**：

```
SIGSYS: bad system call
PC=0x12f80 m=4 sigcode=1
syscall.Syscall6(0x1b7, ...)   // 0x1b7 = faccessat2
go1.22.12
```

**根因**：二进制是 `GOOS=linux` 编译的（`go version -m` 可见 `build GOOS=linux`）。
Android 的 seccomp 对 `faccessat2`（syscall 439 / 0x1b7）不放行，进程被 SIGSYS 直接杀死，
Go 的 panic 输出都来不及——表现为「静默崩溃 + 无结果行」。

**修法**（已验证有效）：

```sh
GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build -o filemanager-ext .
```

换二进制后同一台机、同一命令序列：`.tar.zst` 解压成功、内容逐字节正确。

**修复状态（2026-12-05）**：

| 位置 | 状态 |
|---|---|
| `.github/workflows/build-deb.yml` | 已改 `GOOS=android` |
| `docs/PACKAGING.md` 第 5 节编译命令 | 已改 |
| 主包插件 `scripts/build-deb.sh` | 已改（CHG-EXT-003）|
| 本机已安装二进制 | `2026.12.07-1`，`GOOS=android` |

> 历史：0.1.0 及更早的 deb 均为 `GOOS=linux`，崩溃隐患仍存于那些老包里，升级即可。

**验收方式（推荐）**：CI 不光跑 `go test`，还要在真机做一次「装包 → 调起 → 完成一次解压 → 看到结果行」的冒烟，
因为纯 Go 测试是在 host 上跑的，永远碰不到这条 seccomp 差异。
