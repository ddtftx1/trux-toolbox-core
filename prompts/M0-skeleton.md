# M0 — 骨架与打包

> 前置：无。这是第一个里程碑。
> 本轮**不做任何业务功能**，只把「能装、能跑、能交叉编译」这条链打通。

---

## 你的任务

在空仓库 `trux-toolbox-core` 中建立 Go 项目骨架，产出一个能在 Termux 上安装并启动的 deb。

## 上下文（必须遵守）

- 读 `AGENTS.md`，全部禁令与完成定义都适用。
- 需求见 `docs/SPEC.md`：本轮只实现 **U-01 / U-02 / U-03 / U-06 / U-09 / U-10** 和 **MM-01 / MM-02 / MM-03** 的「能显示能按键」程度；菜单项点了先显示「未实现」占位屏。
- 键位见 `docs/KEYMAP.md`：本轮只实现 **K-0 三条铁律** + **K-G** 全局键 + **K-MM** 主菜单。
- 环境限制见 `docs/ENV.md`：**E-04（DNS）必须在 M0 就验证**，否则后面四个网络模块全白做。
- 打包见 `docs/PACKAGING.md`：本轮要落地第 2/3/5 节。

## 可改文件白名单

```
cmd/trux/main.go
internal/app/**        (新建)
internal/ui/**         (新建)
internal/about/about.go (只放占位常量)
pkgroot/**             (新建)
scripts/build-deb.sh   (新建)
.github/workflows/build-deb.yml (新建)
go.mod
docs/STATUS.md         (新建)
LICENSE
README.md
```

**不得**新建 `internal/files|archive|mirror|netprobe|download|packs`（后续里程碑才建）。

---

## 具体要求

### 1. 项目骨架

- `go.mod` 模块名 `github.com/ddtftx1/trux-toolbox-core`，`go 1.22`。
- 依赖只允许 `bubbletea`、`lipgloss`、`bubbles`（SPEC NG-09）。
- `cmd/trux/main.go`：
  - `var version = "dev"`
  - 支持 `--version` / `-v` 打印 `TruxToolbox v<version>` 后退出
  - 否则启动 TUI

### 2. TUI 外壳（本轮核心）

按 SPEC U-01/02/03 实现三段式布局：

```
┌──────────────────────────────────────────────┐
│ TruxToolbox v0.1.0               主菜单        │  顶栏 1 行
├──────────────────────────────────────────────┤
│                                              │
│   文件管理                                   │  内容区
│   换源                                       │
│   网络 Ping                                  │
│   网络 DNS                                   │
│   下载                                       │
│   设置                                       │
│   关于                                       │
│   退出                                       │
│                                              │
├──────────────────────────────────────────────┤
│ ↑↓ 选择  ⏎ 进入  esc 退出                     │  底栏 1 行
└──────────────────────────────────────────────┘
```

必须做到：

- **U-01**：右侧上下文在窄屏时先截断，左侧永不截断。
- **U-02**：底栏窄屏时从尾部丢弃条目，至少保留前 3 条。写一个 `ui.FitHints(width int, hints []Hint) string`，并用表驱动测试覆盖 20/40/60/80 列四个宽度。
- **U-03**：内容区高度 = 总高度 − 2，任何情况不许溢出。
- **U-10**：写 `ui.Width(s string) int`（东亚宽度），并用测试覆盖中英混排。**不要** `len()`、**不要** `utf8.RuneCountInString()`。
- 菜单项 `Enter` → 进入占位屏，屏中央显示 `<模块名>（未实现）`，`Esc` 返回主菜单。
- `Esc` 在主菜单 → 弹「退出 TruxToolbox?」`y/n`。
- 窗口尺寸变化必须正确重排（`WindowSizeMsg`）。

### 3. 首次启动提示（U-06）

- 配置路径 `~/.config/trux-toolbox/config.json`（PACKAGING PK-09）。
- 结构体只定义这一个字段，字段名固定为 `ui.ime_hint_enabled`（M5 会读写它，**不要改名**）：
  ```json
  {"ui":{"ime_hint_enabled":true}}
  ```
- 首次启动或字段缺失（视为 `true`）→ 内容区上方显示提示条：
  `建议切换到英文输入法，否则字母快捷键会失效（Enter 关闭）`
- `Enter`/`Esc` 关闭并写入 `{"ui":{"ime_hint_enabled":false}}`。
- 配置文件损坏/不存在时不得报错退出，按默认值处理。

### 4. **DNS resolver（E-04，本轮最高风险项）**

新建 `internal/app/netresolver.go`：

```go
// Package app ...
// NewResolver 返回一个在 Termux 上可用的 resolver。
// 见 docs/ENV.md E-04：静态 Go 二进制读不到 Termux 的 resolv.conf，
// 必须显式从 $PREFIX/etc/resolv.conf 读 nameserver。
func NewResolver() *net.Resolver
```

要求：

1. 读 `os.Getenv("PREFIX") + "/etc/resolv.conf"`，解析所有 `nameserver` 行。
2. 解析失败或文件不存在 → 兜底 `getprop net.dns1`（`exec.Command("getprop", "net.dns1")`），再兜底 `8.8.8.8`。
3. 用 `PreferGo: true` + 自定义 `Dial` 指向第一个可用 nameserver:53，超时 3s。
4. 提供 `ResolveHost(ctx, host) ([]string, error)` 供后续模块使用。
5. **单元测试**：用临时文件构造 resolv.conf，验证解析出正确 server 列表；空文件、无 nameserver、非法行三种情况都要有测试。

### 5. deb 打包

- `scripts/build-deb.sh <version>`：严格按 PACKAGING 第 5 节 5 步实现。
- `postinst` / `prerm`：按 PACKAGING 第 3 节原文实现。
- `control` 字段按 PACKAGING 第 1 节。
- `.github/workflows/build-deb.yml`：按 PACKAGING 第 5 节的 YAML 实现，**必须含 `go test ./...` 步骤，且测试失败不产物**。

### 6. 杂项

- `LICENSE` = Apache-2.0 全文。
- `README.md`：项目名、一句话简介、安装命令、指向 `docs/`。
- `docs/STATUS.md`：按下方模板新建。

---

## STATUS.md 模板

```markdown
# 实现状态

> 每轮交付必须更新本文件。`[x]` 表示已完成并有测试覆盖。

## M0 骨架与打包
- [ ] Go 模块与 main 入口
- [ ] 三段式布局（顶栏/内容/底栏）
- [ ] ui.Width 宽字符宽度
- [ ] ui.FitHints 窄屏丢弃
- [ ] 主菜单导航 + 占位屏
- [ ] 退出确认弹窗
- [ ] 首次启动 IME 提示
- [ ] internal/app/netresolver.go + 测试
- [ ] scripts/build-deb.sh
- [ ] GitHub Actions workflow
- [ ] deb 真机安装验证

## M1 文件管理器
（未开始）

## M2 归档与预览
（未开始）

## M3 换源
（未开始）

## M4 网络与下载
（未开始）

## M5 附加包与关于
（未开始）
```

---

## 验收（必须全部通过才算完成）

```sh
# 1. 静态检查
gofmt -l .            # 必须为空
go vet ./...          # 必须无输出
go build ./...        # 必须成功

# 2. 测试
go test ./...         # 必须全绿，且包含 ui 与 netresolver 的测试

# 3. 交叉编译（模拟 CI）
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath \
  -ldflags="-s -w -X main.version=0.1.0" -o build/bin/TruxToolbox ./cmd/trux
file build/bin/TruxToolbox    # 必须显示 ARM aarch64, statically linked

# 4. 打包
./scripts/build-deb.sh 0.1.0
dpkg-deb -I build/trux-toolbox-core_0.1.0-1_aarch64.deb   # 检查 Architecture: aarch64
dpkg-deb -c build/trux-toolbox-core_0.1.0-1_aarch64.deb   # 所有路径必须 ./data/data/com.termux/files/usr/...

# 5. 真机（这一步由用户执行，你只需在报告里提醒）
#    apt install ./trux-toolbox-core_0.1.0-1_aarch64.deb
#    TruxToolbox   → 应看到三段式界面
#    trux --version → 应输出 TruxToolbox v0.1.0
```

## 完成定义（逐条判定）

| # | 判据 |
|---|---|
| 1 | `dpkg-deb -c` 输出里所有路径以 `./data/data/com.termux/files/usr/` 开头 |
| 2 | `dpkg-deb -I` 里 `Architecture: aarch64` 且 `Installed-Size` 非 0 |
| 3 | `file` 命令显示 `ARM aarch64` 且 `statically linked` |
| 4 | 把终端缩到 40 列，底栏不折行、不溢出 |
| 5 | 顶栏右侧路径很长时，是右侧被截断而不是整行折行 |
| 6 | 中文文件名在列表中列对齐正确（不是按字节数算的） |
| 7 | `netresolver` 测试覆盖：正常 / 空文件 / 无 nameserver / 非法行 |
| 8 | 无任何 `TODO` 未登记到 STATUS.md |

## 不要做的事

- 不要实现文件列表、换源、网络等任何业务功能。
- 不要引入额外依赖。
- 不要修改 `docs/SPEC.md`、`docs/KEYMAP.md`、`docs/ENV.md`、`docs/PACKAGING.md`。
- 不要在 M0 里做「顺手先搭个文件列表」——那是 M1，会打乱验收。