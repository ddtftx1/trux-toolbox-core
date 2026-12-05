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

### 2.4 `qr` 渲染（SPEC AB-04）

新增依赖：`github.com/skip2/go-qrcode`（纯 Go，无 CGO）。

```go
// 1) 生成矩阵（最低纠错 L，尺寸最小）
q, err := qrcode.New(payload, qrcode.Low)
q.DisableBorder = true          // 静区自己画，便于控制
grid := q.Bitmap()              // [][]bool

// 2) 半块字符渲染：每个字符 = 2×2 模块
//    左上 bit0 | 右上 bit1
//    左下 bit2 | 右下 bit3
//    映射: 0→" "  1→"▘"  2→"▝"  3→"▀"  4→"▖"  5→"▌"  6→"▞"  7→"▛" ... 按位组合用 █▀▄▌▐ 组合
```

要求：

| 项 | 规格 |
|---|---|
| 每字符覆盖 | 2×2 模块 |
| 静区 | 上下左右各 4 模块（用空白行/列补） |
| 宽度 | 33 模块 → 17 字符；≥57 模块不渲染，回退显示 `value` 原文 |
| 提示 | 码下方一行 `* 用另一台设备扫码` |
| 颜色 | 不使用 ANSI 反色，纯前景/背景 |

**自测方式**（实现时必做）：用 `qrcode.Encode(payload, qrcode.Low, 256)` 生成 PNG 写到临时文件，再用 `zbarimg --raw` 验证解码结果与 payload 完全一致。
已验证：`wxp://f2f0K3vmer28NF-_9cz0wK5UGDLGjk_Lydimm_16d0SWPIE` 重生成后可原样解出。

`termux-open` / `termux-open-url` / `termux-clipboard-set` 缺失 → 复用 A-11 全屏提示，**不静默失败**。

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
| 单测 | `qr`：payload → 矩阵尺寸为 33×33（version 4） |
| 单测 | `qr`：渲染行数 = 矩阵高/2 + 静区，宽度 = 矩阵宽/2 + 静区 |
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
