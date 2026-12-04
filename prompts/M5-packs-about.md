# M5 — 附加包骨架 + 关于页 + 设置

> 前置：M0 已通过。
> 本轮做三件事：附加包机制（只做骨架 + 示例）、关于页（含第三方组件）、设置屏。

---

## 你的任务

1. `internal/packs`：发现 `$PREFIX/share/trux-toolbox/packs/*/manifest.json`，校验，调用，超时处理。
2. `internal/about`：关于页数据 + UI（含「第三方组件」子菜单）。
3. 设置屏：v0.1 只有一项（IME 提示开关）。

## 上下文（必须遵守）

- 需求：`docs/SPEC.md` 第 **12 节 AB-01..AB-03**、第 **13 节 PK-01..PK-06**。
- 打包：`docs/PACKAGING.md` 第 **4 节**（manifest 规范 + JSON-over-stdio 协议，**逐字实现**）。
- 键位：`docs/KEYMAP.md` 的 **K-AB**、**K-SET**、**K-MODAL**。
- 环境：`docs/ENV.md` **E-02**（`termux-open` / `termux-clipboard-set` 存在，但仍要处理缺失）。
- 铁律：`AGENTS.md` A-11（不静默降级）。

## 可改文件白名单

```
internal/packs/**       (新建)
internal/about/**       (新建/替换占位)
internal/app/**         (接线：关于、设置、附加包菜单项)
internal/ui/**          (可扩充)
docs/STATUS.md
examples/pack-hello/**  (新建示例包，含源码)
```

---

## 一、附加包机制（PK-01..PK-06）

### 1.1 发现与校验

```go
// internal/packs/scan.go
type Manifest struct {
    Schema     int      `json:"schema"`
    Name       string   `json:"name"`
    Display    string   `json:"display"`
    Version    string   `json:"version"`
    Entry      string   `json:"entry"`
    Args       []string `json:"args"`
    TimeoutSec int      `json:"timeout_sec"`
    Order      int      `json:"order"`
    Requires   []string `json:"requires"`
}

// Scan 扫描 packs 目录，返回合法清单。非法项返回错误列表供 UI 展示。
func Scan(packsDir string) ([]Manifest, []ScanError)
```

校验规则（一条都不能省）：

| 检查 | 失败处理 |
|---|---|
| `schema == 1` | 跳过，记 `ScanError{Name, Reason}` |
| `name` 匹配 `^[a-z][a-z0-9-]{1,31}$` | 跳过 |
| `entry` 不含 `..` 且解析后仍在包目录内 | 跳过（防路径穿越） |
| `entry` 文件存在且可执行 | 跳过 |
| `requires` 中每个命令 `exec.LookPath` 通过 | 保留但标记 `Unavailable` + 缺哪个 |

- **PK-05**：所有跳过都必须在 UI 有入口能看到（关于页或附加包列表里显示「已跳过 N 个包」+ 原因），不能静默。
- `Scan` 必须容错：单个包目录损坏不影响其他包。
- `packsDir` 为 `<PREFIX>/share/trux-toolbox/packs`，不存在时返回空 + 不报错（干净的 Termux 首次安装就是这个状态）。

### 1.2 调用（PK-02）

```go
// internal/packs/invoke.go
// Invoke 启动附加包并等待结果行。
func Invoke(ctx context.Context, pkgDir string, m Manifest, argv []string) error
```

协议（严格按 PACKAGING 第 4 节）：

1. `exec.CommandContext(ctx, entryPath, m.Args...)`，`Dir = pkgDir`
2. 向子进程 **stdin 写一行 JSON**（请求），然后**关闭 stdin**
3. 子进程继承父进程的 `Stdout`/`Stderr`（它需要真实 TTY）→ **这要求 TUI 先挂起**（`tea.ExecProcess`）
4. 子进程必须最后输出一行 JSON 结果
5. 超时（默认 30s）→ `SIGTERM`，5s 后 `SIGKILL`（PK-13）
6. 非 0 退出且无结果行 → 错误屏，含 stderr 尾部 20 行（PK-14）

**关键实现难点**：`tea.ExecProcess` 只能挂起并等待，不能同时往 stdin 写 JSON。两个方案：

- 方案 A（**推荐**）：用 `tea.ExecProcess` 的 `tea.ExecCallback`，在 callback 里包装一个 `io.Reader`，它的第一次 `Read` 返回请求 JSON + `\n`，之后返回 `io.EOF`。这样 stdin 有内容且能正常关闭。
- 方案 B：不用 `tea.ExecProcess`，自己 `syscall.Syscall(SYS_IOCTL, TCGETS/TCSETS)` 做 raw mode 切换（复杂，不推荐）。

选 A，并在代码注释里说明为什么。

### 1.3 主菜单接入（PK-03）

- 附加包项在主菜单**追加**，排在 `设置` 之前，按 `order` 升序，同 order 按 `name` 排序。
- 不可用（缺 requires）的项：`* <display>（缺少 7zz）`，灰显，`Enter` 弹提示。
- **不得覆盖主包 7 个模块的名字**。

### 1.4 示例包（PK-06 + examples/pack-hello）

`examples/pack-hello/` 内容：

```
examples/pack-hello/
├── manifest.json
├── bin/hello         # sh 脚本，演示协议
└── README.md
```

`bin/hello`：

```sh
#!/data/data/com.termux/files/usr/bin/sh
# 读一行请求 JSON（本示例不解析，仅演示协议）
read -r req
printf '示例附加包\n'
printf '\n'
printf '收到请求：%s\n' "$req"
printf '\n按回车返回...'
read -r _
# 结果行必须是最后一行
printf '{"schema":1,"ok":true,"exit":0}\n'
exit 0
```

`manifest.json`：

```json
{
  "schema": 1,
  "name": "hello",
  "display": "示例附加包",
  "version": "0.1.0",
  "entry": "bin/hello",
  "args": [],
  "timeout_sec": 30,
  "order": 100,
  "requires": []
}
```

`README.md` 说明：如何装（`cp -r examples/pack-hello $PREFIX/share/trux-toolbox/packs/`）、协议要求、结果行必须最后一行。

---

## 二、关于页（AB-01..AB-03）

### 2.1 数据（常量）

`internal/about/data.go`：

```go
const (
    ProjectName = "TruxToolbox"
    Author      = "AdroitHare8579(ddtftx1)"
    Homepage    = "https://github.com/ddtftx1"
    Email       = "ddtftx1@outlook.com"
    License     = "Apache-2.0"
)

type Component struct {
    Name    string
    Version string
    License string
    Note    string
}

var Components = []Component{
    {"charmbracelet/bubbletea", "v1.x", "MIT", ""},
    {"charmbracelet/lipgloss",  "v1.x", "MIT", ""},
    {"charmbracelet/bubbles",   "v0.x", "MIT", ""},
    {"golang.org/x/text",       "v0.x", "BSD-3-Clause", ""},
    {"Go runtime",              "1.22.x", "BSD-3-Clause", ""},
    {"7-Zip (7zz)",             "外部命令", "LGPL-2.1 + unRAR restriction", "仅通过命令行调用，未链接"},
    {"UnRAR",                   "外部命令", "unRAR restriction", "仅解压，不可用于压缩"},
    {"mpv",                     "外部命令", "GPL-2.0+", "附加包使用，非主包依赖"},
    {"FFmpeg",                  "外部命令", "LGPL/GPL", "附加包使用，非主包依赖"},
}
```

`Version` 用编译期注入的 `main.version` 传入（不要复制一份）。

### 2.2 UI

```
┌────────────────────────────────────────────────┐
│ TruxToolbox v0.1.0                    关于       │
├────────────────────────────────────────────────┤
│ 项目名      TruxToolbox                        │
│ 版本        v0.1.0                             │
│ 作者        AdroitHare8579(ddtftx1)            │
│ 个人主页    https://github.com/ddtftx1    ⏎打开 │
│ 反馈邮箱    ddtftx1@outlook.com           ⏎复制 │
│ 许可证      Apache-2.0                         │
│ 第三方组件  >                                  │
│ 致谢        —                                  │
├────────────────────────────────────────────────┤
│ ↑↓ 选择  ⏎ 操作  esc 返回                      │
└────────────────────────────────────────────────┘
```

- `Enter` 在「个人主页」→ 打开浏览器（K-AB）
- `Enter` 在「反馈邮箱」→ 复制（K-AB）
- `Enter` 在「第三方组件」→ 子菜单（每项一屏或滚动列表，显示 Name/Version/License/Note）
- 底栏显示操作反馈 `已复制到剪贴板`，3 秒淡出（K-AB）

### 2.3 打开浏览器 / 复制（AB-03）

```go
// 打开浏览器：必须先挂起 TUI
if _, err := exec.LookPath("termux-open"); err != nil {
    // 降级：显示完整 URL + 提示
}
```

- `termux-open <url>` 必须通过 `tea.ExecProcess`（否则浏览器起来了但 TUI 还占着屏幕）
- 复制：`termux-clipboard-set`，**通过 stdin 传内容**（不要放命令行参数，邮箱含 `@` 某些 shell 会出问题，虽然这里不走 shell，但统一用 stdin 更稳）
- 任一命令缺失 → 全屏提示：
  ```
  * 未找到 termux-clipboard-set
    请安装 Termux:API 应用并执行：pkg install termux-api
    当前邮箱：ddtftx1@outlook.com
  [ 确定 ]
  ```
- **绝不静默失败**（A-11）

---

## 三、设置（K-SET）

```
┌────────────────────────────────────────────────┐
│ TruxToolbox v0.1.0                    设置       │
├────────────────────────────────────────────────┤
│ 启动时提示切换英文输入法       开    ← →        │
│ EOF                                            │
├────────────────────────────────────────────────┤
│ ↑↓ 选择  ←→ 切换  esc 返回                     │
└────────────────────────────────────────────────┘
```

- 存 `~/.config/trux-toolbox/config.json` 的 `ui.ime_hint_enabled`（字段名由 M0 定义，**不要改名**）。
- `true` → 启动时显示 IME 提示；`false` → 不显示。字段缺失视为 `true`（与 M0 一致）。

---

## 必须新增的测试

| 测试 | 覆盖 |
|---|---|
| `TestScanValid` | 1 个合法包 → 返回 1 条 |
| `TestScanBadSchema` | `schema: 2` → 进 ScanError |
| `TestScanBadName` | 大写名 / 含空格 / 超长 → 进 ScanError |
| `TestScanEntryEscape` | `entry: "../../evil"` → 进 ScanError |
| `TestScanMissingRequires` | `requires: ["nonexistent"]` → 保留但标记不可用 + 缺哪个 |
| `TestScanNoDir` | packsDir 不存在 → 空 + 无错误 |
| `TestSortPacks` | order 相同按 name；不同按 order |
| `TestAboutFieldsOrder` | 渲染出的字段顺序与 AB-01 一致 |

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
| 1 | 装好 deb，进主菜单 | 「示例附加包」出现在「设置」之前 |
| 2 | 进示例附加包 | 显示请求 JSON 原文 + 「按回车返回」 |
| 3 | 回车 | 回主菜单，TUI 正常（没有花屏/光标错位） |
| 4 | 把 manifest 的 `entry` 改成 `../../evil` | 该包消失，且关于页能看到「已跳过 1 个包」 |
| 5 | 进关于页 | 8 个字段顺序与 AB-01 一致，作者显示 `AdroitHare8579(ddtftx1)` |
| 6 | 在「个人主页」按回车 | 浏览器打开 GitHub，返回后 TUI 正常 |
| 7 | 在「反馈邮箱」按回车 | 底栏显示「已复制到剪贴板」；粘贴到别处验证内容正确 |
| 8 | 进第三方组件 | 9 项都能看到，UnRAR 备注含「仅解压」 |
| 9 | 进设置关闭 IME 提示，删配置重开 | 提示不再出现（或按兼容规则表现正确） |

## 完成定义

1. 上述 9 条全过。
2. 八个单测全部存在且通过。
3. 示例包能被真实调用，且**执行完后 TUI 没有残留 raw mode 问题**（光标可见、按键正常）。
4. 非法包不崩溃，且有可见入口说明跳过原因（PK-05 + A-11）。
5. 无 `TODO` 未登记。

## 不要做的事

- 不要实现任何「真实附加功能」（PK-06）。
- 不要让附加包直接 `exec` 主包二进制（会递归）。
- 不要在关于页放手机号/住址（用户数据最小化）。
- 不要静默忽略损坏的 manifest。
- 不要改 `docs/PACKAGING.md` 的协议（那是跨仓库契约）。