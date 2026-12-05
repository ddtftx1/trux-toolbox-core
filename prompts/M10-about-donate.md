# M10 — 关于页捐赠入口（AB-04）

> 契约：**SPEC AB-04**（已写入 docs/SPEC.md）。
> 资源已就位：`donate/donate.json`、`donate/wechat-reward.png`，`scripts/build-deb.sh` 已把 `donate/` 装到 `$PREFIX/share/trux-toolbox/donate/`。
> **不得修改 `docs/`**（规格方负责）。

## 0 目标

在「关于」页加一行 `捐赠`，点进去能看到可捐赠的渠道，Enter 执行对应动作。
**没配置就不显示**，不影响任何现有字段顺序。

## 1 新建 `internal/donate`

```go
type Config struct {
    Intro    string    `json:"intro"`
    Channels []Channel `json:"channels"`
}

type Channel struct {
    Name  string `json:"name"`
    Type  string `json:"type"`  // url | text | image
    Value string `json:"value"`
    Note  string `json:"note"`
}
```

### 1.1 加载

```go
// Load 按 AB-04 优先级读取：
//   1. ~/.config/trux-toolbox/donate.json
//   2. $PREFIX/share/trux-toolbox/donate/donate.json
// 两者都不存在 → 返回 nil, nil（不是错误）
// JSON 语法错误 → 返回 nil, err（调用方忽略错误、不显示捐赠行）
func Load(homeDir, shareDir string) (*Config, error)
```

注意：两个路径都要能注入（测试用 `t.TempDir()`）。`shareDir` 由 app 层传 `$PREFIX/share/trux-toolbox/donate`。

### 1.2 渠道过滤（非法渠道只跳过，不影响其他）

```go
type Resolved struct {
    Name  string
    Note  string
    Kind  Kind   // KindURL / KindText / KindImage
    Value string // image 已解析为绝对路径
}

func (c *Config) Resolve(shareDir string) []Resolved
```

| 条件 | 处理 |
|---|---|
| `type` 不是 url/text/image | 跳过该渠道 |
| `value` 为空 | 跳过 |
| `type=image` 且文件不存在 | 跳过 |
| `name` 为空 | 用 `type` 作默认名 |

### 1.3 value 解析（AB-04）

```go
// builtin:wechat-reward.png → <shareDir>/wechat-reward.png
// ~/a.png                   → <homeDir>/a.png
// /abs/a.png                → 原样
// 其他                       → 原样（仅 url/text 适用）
```

## 2 关于页接入

### 2.1 字段位置

`about.go` 的 `fields()` 里，在 `aboutFieldComponents` 之后、`aboutFieldThanks` 之前插入：

```go
{label: "捐赠", value: 值列, action: aboutActionEnter}   // 仅当 Resolve() 非空时插入
```

值列：

| 情况 | 值 |
|---|---|
| 0 个渠道 | **不插入该行** |
| 1 个渠道 | 渠道名（如 `微信赞赏码`） |
| ≥2 个渠道 | `N 个渠道 >` |

### 2.2 子菜单

新增 `donateModel`（与 `components` 子页同款骨架）：

```
顶栏 1 行：TruxToolbox 捐赠
（若有 intro，在列表上方 1-2 行换行显示，灰色）

› 微信赞赏码    打开图片后截图/转发，用另一台设备微信扫
  ？？？        …

⏎ 打开 esc 返回
```

按键：`↑↓` 移动、`Enter` 执行、`Esc` 返回关于页（**不返回主菜单**）。

### 2.3 动作分发

| Kind | 实现 |
|---|---|
| `KindURL` | 复用 `openHomepage` 的 `termux-open-url` 逻辑（已有 `lookPath` + 超时） |
| `KindText` | `termux-clipboard-set`，成功后在底栏显示 `* 已复制到剪贴板` |
| `KindImage` | `termux-open <abs path>` |
| `KindQR` | **终端内渲染**：`go-qrcode` 生成矩阵 → 半块字符渲染（见 2.4） |

### 2.4 `qr` 渲染（SPEC AB-04，实测结论已写入）

#### 选型：`github.com/mdp/qrterminal/v3` v3.2.1

```
go.mod: go 1.22     ← 主包当前版本
qrterminal/v3.2.1  → 要求 go >= 1.20  ✅
qrterminal/v4.0.0  → 要求 go >= 1.25  ❌ 不可用
```

依赖链：`qrterminal/v3` → `rsc.io/qr v0.2.0` + `golang.org/x/term v0.13.0`

```go
import "github.com/mdp/qrterminal/v3"

cfg := qrterminal.Config{
    Level:      qrterminal.L,
    HalfBlocks: true,   // 垂直半块：每字符 = 2×1 模块
    QuietZone:  4,
    Writer:     &buf,
}
qrterminal.GenerateWithConfig(payload, cfg)
```

#### 实测尺寸（payload `wxp://f2f0K3vmer28NF-_9cz0wK5UGDLGjk_Lydimm_16d0SWPIE`）

| 输出方式 | 尺寸 | 结论 |
|---|---|---|
| `qrencode -t ASCII`（`██`）| 74×37 字符 | 太宽 |
| **`qrterminal` HalfBlocks** | **37 列 × 19 行** | ✅ 采用 |
| `qrencode -t ANSIUTF8` | 37×19 + ESC | 多一层反色，可选 |
| 2×2 四象限（`▟▙`）| 19×10 | ❌ 字体有缝，不用 |

#### 字符映射（必须一致）

| 字符 | 含义 |
|---|---|
| `█` | 上下两个模块都白 |
| `▀` | 上白、下黑 |
| `▄` | 上黑、下白 | `␠` | 上下都黑 |

即输出假设**深色终端**。不做自动反色、不做主题适配。

#### 验收方式（重要，别写错）

❌ **不要**拿 `qrencode -t UTF8` 输出逐行比对：两者**掩码不同**，图案本就不同。
✅ 验收标准是**解码内容一致**。已提供黄金样本与验证脚本：

```
prompts/testdata/qr-golden-wxp.txt     # 19 行 × 37 列，qrterminal v3 实际输出
```

验证步骤（CI 或无 GUI 环境可做）：

1. 读黄金样本，按上表映射还原成位图（每字符 2 像素高）
2. 用 `zbarimg --raw` 解码，结果为：
   `wxp://f2f0K3vmer28NF-_9cz0wK5UGDLGjk_Lydimm_16d0SWPIE`

**本仓库已实测通过**：qrterminal v3 输出 → 还原为 370×380 PNG → zbarimg 解码，内容完全一致。

#### 实现约束

| 项 | 要求 |
|---|---|
| 字符集 | 仅 `␠ ▀ ▄ █` + 换行 |
| 静区 | 4 模块 |
| 宽度 | 37 列；终端宽度 < 37 → 提示「终端太窄」不截断 |
| ANSI | 默认不加 |
| 超高 | >57 模块 → 回退显示 `value` 原文 |
| 提示 | 码下方 `* 用另一台设备扫码` |

## 3 边界

| 场景 | 行为 |
|---|---|
| 配置文件不存在 | 捐赠行不显示 |
| JSON 语法错 | 捐赠行不显示（不报错、不打断关于页） |
| `channels` 为空数组 | 捐赠行不显示 |
| 图片被删 | 该渠道不显示 |
| 1 个渠道且非法 | 捐赠行不显示 |
| 路径含空格/中文 | 正常（单引号/直接传 argv，不经 shell） |

## 4 测试

| 类型 | 必测 |
|---|---|
| 单测 | `Load`：home 优先于 share |
| 单测 | `Load`：都不存在 → `nil, nil` |
| 单测 | `Load`：坏 JSON → 返回 err，调用方不显示 |
| 单测 | `Resolve`：`builtin:` 解析到 shareDir |
| 单测 | `Resolve`：`~/` 展开 |
| 单测 | `Resolve`：未知 type / 空 value / 图片不存在 → 跳过 |
| 单测 | 关于页：0 渠道 → 无 `捐赠` 行；1 渠道 → 值=渠道名；2 渠道 → 值=`2 个渠道 >` |
| 单测 | 子菜单：`Enter` 对 url 调用 `termux-open-url`（fake runner 校验 argv） |
| 单测 | `qr`：payload → 渲染结果 37 列 × 19 行 |
| 单测 | `qr`：输出字符仅含 `␠ ▀ ▄ █` 与换行 |
| 单测 | `qr`：与 `prompts/testdata/qr-golden-wxp.txt` 逐字符完全相等（同库同版本应稳定）|
| 单测 | `qr`：超长 payload（>57 模块）→ 回退显示原文，不渲染 |
| 回归 | 现有 723 个测试函数全绿 |

## 5 完成定义

- [ ] 未放配置时，「关于」页与今天**完全一样**（无捐赠行）
- [ ] 放配置后，出现 `捐赠  微信赞赏码`，`Enter` 进子菜单
- [ ] 子菜单 `Enter` 用系统看图器打开赞赏码图片
- [ ] `~/.config/trux-toolbox/donate.json` 能覆盖 deb 内置配置
- [ ] 新增捐赠渠道**只需改 JSON**，不需要改代码
- [ ] `qr` 渠道在终端内渲染出可扫的二维码（另一台设备实测）
- [ ] 关于页「第三方组件」含 `go-qrcode`
- [ ] `go test ./...` / `vet` / `gofmt` 全绿
- [ ] 构建 `GOOS=android GOARCH=arm64`
