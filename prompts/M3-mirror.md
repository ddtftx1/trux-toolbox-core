# M3 — 换源

> 前置：M0 已通过（M1 可选，会更容易）。
> 本轮只做换源模块。

---

## 你的任务

实现 `internal/mirror`：多包管理器换源，含 TCP 测速排序、备份、写入、回滚、最后同步时间。

## 上下文（必须遵守）

- 需求：`docs/SPEC.md` 第 **8 节 MR-01..MR-10**。
- 键位：`docs/KEYMAP.md` 的 **K-MR**。
- 环境：`docs/ENV.md` **E-04**（必须用 M0 的 resolver，否则域名解析失败）、**E-05**（只能 TCP 测速）。
- 铁律：`AGENTS.md` A-11（不静默降级）、C-05（禁止 `net.DefaultResolver`）。

## 可改文件白名单

```
internal/mirror/**      (新建)
internal/ui/**          (可扩充)
internal/app/**         (接线)
docs/STATUS.md
```

---

## 具体要求

### 1. 目标清单（MR-02 / MR-03）

`internal/mirror/targets.go`，数据结构：

```go
type Target struct {
    ID         string   // "apt" / "pip" / "npm" ...
    Display    string   // "apt (pkg)"
    Cmd        string   // 可用性检测命令，如 "apt"
    ConfigPath string   // 配置文件，支持 $PREFIX / ~ 展开
    Kind       Kind     // KindAptSources / KindLineURL / KindKeyValue
    Mirrors    []Mirror
}

type Mirror struct {
    Name    string // "清华 TUNA"
    BaseURL string // "https://mirrors.tuna.tsinghua.edu.cn/termux"
    Probe   string // 测速用 host:port，如 "mirrors.tuna.tsinghua.edu.cn:443"
}
```

必须覆盖 8 个目标：

| ID | ConfigPath | Kind |
|---|---|---|
| `apt` | `$PREFIX/etc/apt/sources.list` + `sources.list.d/*.list` | KindAptSources |
| `pip` | `~/.config/pip/pip.conf` | KindKeyValue (`index-url`) |
| `npm` | `~/.npmrc` | KindKeyValue (`registry`) |
| `pnpm` | `~/.config/pnpm/rc` | KindKeyValue (`registry`) |
| `cargo` | `~/.cargo/config.toml` | KindKeyValue (`replace-with` + `[source.*]`) |
| `go` | `~/go/env` 或 `go env GOPROXY` | 特殊：走 `go env -w GOPROXY=` |
| `gem` | `~/.gemrc` | KindKeyValue (`:sources:`) |
| `yarn` | `~/.yarnrc.yml` | KindKeyValue (`npmRegistryServer`) |

**可用性判定（MR-03）**：

```go
// 命令存在 AND 配置文件（或其目录）存在
if _, err := exec.LookPath(t.Cmd); err != nil → "* 未安装"
if _, err := os.Stat(t.ConfigPath); err != nil → "* 无配置文件"
```

两种原因文案必须不同（U-04 + A-11）。

**镜像清单**（每目标 3–6 个）：
- apt：清华 TUNA、中科大 USTC、北外 BFSU、南京大学 NJU、阿里云
- 其余同理，写常用国内镜像；**不要写无法验证的 URL**

> 镜像 URL 请以官方帮助页为准（清华/中科大都有 termux 专页）。不确定的宁可不写，也不要写错的。

### 2. 测速（MR-04）

```go
// internal/mirror/probe.go
// ProbeTCP 做 4 次 TCP connect，返回算术平均 ms。
func ProbeTCP(ctx context.Context, addr string, times int) (float64, error)
```

- 用 `net.Dialer{Timeout: 2*time.Second}`，目标通常是 `:443` 或 `:80`
- 4 次全部超时 → 返回错误，该项显示 `超时`
- **必须并发**：所有镜像同时测，不要串行（8 目标 × 6 镜像 × 4 次串行 = 用户等到放弃）
- 并发上限 8（手机核少，别开太多）
- 进度回调：`已测 k/N`
- `Ctrl+C` 中断后**保留已完成结果**（K-MR-04）

### 3. 排序与「自动」（MR-01）

- 列表首项固定 `自动（最低延迟）`
- 测速完成后按平均延迟**升序**排；超时项排最后并灰显
- 选「自动」= 全量测速 → 取最低 → 二次确认 → 写入
- 用户手动选某个镜像也走二次确认（K-MR-01）

### 4. 写入（MR-05 / MR-09 / MR-10）

**备份（MR-05）**：

```
~/.local/state/trux-toolbox/backup/mirror/
├── 20261204-190102_apt/
│   ├── sources.list
│   └── sources.list.d/
├── 20261204-185530_pip/
│   └── pip.conf
└── ...
```

- 备份**整个文件或整个目录**，不存 diff
- 保留 5 份，超出淘汰最旧（MR-06），按目录名时间戳排序

**写入（MR-09 最容易做错）**：

apt 的 `sources.list` 行形如：

```
deb https://packages.termux.dev/apt/termux-main stable main
```

替换规则：**只换 scheme+host，保留 path/suite/component**。

```go
// 伪代码
old := "https://packages.termux.dev"
newURL := "https://mirrors.tuna.tsinghua.edu.cn"
// 结果：deb https://mirrors.tuna.tsinghua.edu.cn/apt/termux-main stable main
```

- 用正则匹配 `^(deb|deb-src)\s+(\S+)\s+(.*)$`，只替换第 2 组的 scheme+host
- **不要**整体替换 URL（那会把 `/apt/termux-main` 也换掉，源就废了）
- 同时处理 `sources.list.d/*.list`（新版 Termux 用 `.sources` 格式时另算，先按 `.list` 处理，遇到 `.sources` 显示 `* 暂不支持 .sources 格式`，A-11）

**其他目标**：直接改对应配置键的值（`pip.conf` 的 `index-url` 等），保留其余行。

**写入后（MR-10）**：显示 `已切换为 <镜像名>，需执行 pkg update 生效`。**不自动执行**。

### 5. 最后同步时间（MR-08）

```go
// internal/mirror/synctime.go
func FetchSyncTime(ctx context.Context, m Mirror, kind Kind) (time.Time, error)
```

- apt 类：`GET <BaseURL>/dists/stable/Release`（或 `.../apt/termux-main/dists/stable/Release`），解析 `Date: ` 行（RFC1123Z）
- 其他：`HEAD <BaseURL>` 取 `Last-Modified`
- 3s 超时，失败返回零值，UI 显示 `—`
- **必须用 M0 的 `app.NewResolver()`**（C-05）；同时**不要**对每个镜像都拉，只在用户进入镜像页时拉一次，带 5 分钟内存缓存

### 6. UI（K-MR）

主屏：

```
┌────────────────────────────────────────────────┐
│ TruxToolbox v0.1.0                    换源       │
├────────────────────────────────────────────────┤
│ > 自动（最低延迟）                              │
│   apt (pkg)           清华 TUNA      38ms      │
│   pip                 阿里云         51ms      │
│ * npm                 未安装                    │
│ * pnpm                无配置文件                │
│   cargo               清华 TUNA      44ms      │
│   go                  阿里云         61ms      │
│   gem                 清华 TUNA      40ms      │
│   yarn                超时           —         │
│   EOF                                          │
│ [ 重新测速 ] [ 备份与回滚 ] [ 刷新列表 ] [ 返回 ] │
├────────────────────────────────────────────────┤
│ ↑↓ 选择  ⏎ 进入/确认  esc 返回                 │
└────────────────────────────────────────────────┘
```

- 不可用项前缀 `* ` + 原因（U-04）
- 首次进入**不自动测速**（省流量/省时间），显示 `—`；用户按「重新测速」或选「自动」才测
- 测速中：进度条 + `已测 12/48`

镜像页：

```
┌────────────────────────────────────────────────┐
│ TruxToolbox v0.1.0              换源 / apt      │
├────────────────────────────────────────────────┤
│   清华 TUNA           38ms      2026-12-04      │
│   中科大 USTC         42ms      2026-12-03      │
│   北外 BFSU           55ms      2026-11-28      │
│   南京大学 NJU        49ms      2026-12-04      │
│   阿里云              61ms      —              │
│   EOF                                          │
├────────────────────────────────────────────────┤
│ ↑↓ 选择  ⏎ 切换  esc 返回                      │
└────────────────────────────────────────────────┘
```

`Enter` → 二次确认（显示「将修改 <文件>，原文件已备份」）→ `y/n`

备份与回滚屏：

```
┌────────────────────────────────────────────────┐
│ TruxToolbox v0.1.0            备份与回滚        │
├────────────────────────────────────────────────┤
│ 2026-12-04 19:01:02   apt                      │
│ 2026-12-04 18:55:30   apt                      │
│ 2026-12-03 21:10:11   pip                      │
│ EOF                                            │
├────────────────────────────────────────────────┤
│ ↑↓ 选择  ⏎ 回滚  esc 返回                      │
└────────────────────────────────────────────────┘
```

---

## 必须新增的测试

| 测试 | 覆盖 |
|---|---|
| `TestRewriteAptLine` | 只换 host 保留 path/suite/component；`deb-src` 也处理；注释行不动 |
| `TestRewritePipConf` | 只改 `index-url`，其余键（如 `trusted-host`）保留 |
| `TestBackupRotate` | 写 7 份，断言只剩最新 5 份且最旧的被删 |
| `TestRollbackRestores` | 备份 → 改坏 → 回滚 → 内容与原始一致 |
| `TestProbeAvg` | 用一个本地 `net.Listen` 起的 server，断言平均值在合理区间 |
| `TestProbeTimeout` | 连不上时返回错误且不为 0 |
| `TestAvailabilityReasons` | 命令缺失 vs 配置缺失返回不同文案 |
| `TestSorterOrder` | 排序：可用→延迟升序→超时→不可用 |

`TestRewriteAptLine` 用表驱动，至少 8 个用例。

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
| 1 | 进换源屏 | 首项「自动（最低延迟）」，未安装项有 `*`，延迟显示 `—` |
| 2 | 按「重新测速」 | 有进度条，数字跳动，几十秒内完成 |
| 3 | 测速中断（Ctrl+C） | 保留已完成项，未测的仍是 `—` |
| 4 | 进 apt 镜像页 | 有延迟列 + 最后同步时间列 |
| 5 | 选一个镜像回车 | 二次确认框显示将修改的文件路径 |
| 6 | 确认后 | 提示「已切换为 X，需执行 pkg update 生效」 |
| 7 | `cat $PREFIX/etc/apt/sources.list` | host 变了，`/apt/termux-main stable main` 还在 |
| 8 | `pkg update` | 能正常拉取（这是终点验证） |
| 9 | 备份与回滚屏 | 能看到刚才的备份 |
| 10 | 回滚 | 文件恢复原样，`pkg update` 仍正常 |
| 11 | 连续切换 7 次 | 备份只剩 5 份 |

## 完成定义

1. 上述 11 条全过，**特别是第 7 和第 8 条**——这是换源是否真的有效的唯一判据。
2. 八个单测全部存在且通过。
3. 测速是并发的（用 `time` 计时验证：48 个镜像不该串行等 48×4×2s）。
4. 无 `TODO` 未登记。

## 不要做的事

- 不要用 ICMP 测速（E-05）。
- 不要整体替换 URL（MR-09，会把 path 换掉）。
- 不要自动执行 `pkg update`（MR-10）。
- 不要在进入屏幕时自动全量测速（浪费用户流量）。
- 不要硬编码镜像 URL 却不做注释说明来源。