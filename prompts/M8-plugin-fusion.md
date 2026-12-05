# M8 — 附加包融合式接入（主包侧，PK-23）

> 前置：M0–M6 + FIX-01/02 + CHG-006/007 均已完成。
> `docs/` 已于 2026-12-05 更新完毕，**本提示词不得再改 docs**。
> 目标：安装「文件扩展」包后，用户在**主包原有模块里**就能用扩展格式/算法，**看不到包的存在**。

## 0 先读

1. `docs/PACKAGING.md` **4.4 能力声明与融合接入（PK-23）** —— 本节是全部契约
2. `docs/SPEC.md`：AR-01（内置仅 4 种）、AR-09、XC-02、VF-03、**MM-01 / MM-01a**
3. `changes/CHG-009-plugin-fusion-integration.md`

## 1 三条硬约束（读懂再动手）

1. **主包不得硬编码任何扩展格式/算法**。今天能解 `.tar.zst` 是因为装了包，不是因为代码里写了。
2. **包未装/未启用 → 该项不出现**（不灰显、不占位），但格式屏底部留一行灰字：
   `*部分文件格式需安装附加包`
3. **融合模式下包的 stdout 只有结果行**，不得透传 ANSI（与 PK-12 的交互包区分）。

## 2 任务拆分

### 任务 A：`internal/packs` 解析 capabilities

```go
type Capability struct {
    Kind    string   // "archive" | "hash" | "storage"
    Ops     []string // archive: "unpack" / "pack"
    Formats []string // archive: [".tar.zst", ".gz", ...]
    Algos   []string // hash: ["MD5","SHA-1","SHA-512"]
}

type Pack struct {
    Name         string
    Display      string
    Enabled      bool
    Capabilities []Capability
    // 已有字段保持不变
}
```

要求：

- `Scan()` 已读 manifest，**只多解析一个 `capabilities` 字段**；旧 manifest 无此字段 → 空切片，行为完全不变
- 停用的包（`packs.json` disabled）不参与能力聚合
- manifest 里出现非法值（未知 kind、格式不以 `.` 开头、`algos` 含 `SHA-256`）→ **跳过该项并记一行日志**，不阻断启动

产出 API：

```go
func (s *Store) ArchiveFormats(op string) []FormatProvider // op = "unpack"/"pack"
func (s *Store) HashAlgos() []AlgoProvider
func (s *Store) StorageProvider() (Pack, bool)

type FormatProvider struct { Pack string; Entry string; Ext string }
type AlgoProvider   struct { Pack string; Entry string; Algo string }
```

### 任务 B：`internal/archive` 格式表变动态

1. `Format` 结构加字段：

```go
type Format struct {
    Name  string // "zip" "7z" "tar.gz" "tar.zst"...
    Exts  []string
    Owner string // 空 = 主包内置；否则 = 包名
}
```

2. 保留现有内置 4 种常量不变（它们是 AR-01 的硬基线）
3. 新增：

```go
func FormatsFor(kind Kind, providers []packs.FormatProvider) []Format  // 内置在前，包提供在后
func DetectWith(path string, extra []Format) (Format, error)          // 最长后缀优先，需能识别 .tar.zst
```

4. **不得**改动现有 `Detect()` 语义（旧测试必须继续绿）

### 任务 C：`internal/xd` 接入

| 位置 | 改动 |
|---|---|
| 格式屏 | 列表 = `archive.FormatsFor(pack)`；包提供项不灰显 |
| 底部 | 加一行灰字 `*部分文件格式需安装附加包`（仅当本地无任何 archive 能力包时） |
| 选中包提供项 | 不调 `internal/archive` 的内置实现，改为 `packrun` 转交 |
| AR-09 屏 | 文案改为 `该格式需要安装附加包` |

### 任务 D：`internal/vf` 接入

- 算法列表：`SHA-256` + `packs.HashAlgos()`
- 只有 SHA-256 → 不出算法选择屏，直接计算（与当前行为一致）
- 选到包提供算法 → `packrun` 转交，拿回 `data.value` 显示

### 任务 E：新建 `internal/packrun`

```go
func Run(ctx context.Context, p packs.Pack, argv []string, in Context) (Result, error)
```

- spawn `p.Entry`（相对包目录，已做路径校验）
- stdin 写**一行** JSON 请求，然后关闭 stdin
- 读 stdout 最后一行 JSON（`ok` / `error` / `data`）
- 超时 300s；`Esc`/`Ctrl+C` → cancel + 等子进程退出（必要时 3s 后 Kill）
- **不分配 TTY**（融合模式）——但 `--op storage` 例外：走 `tea.ExecProcess` 让出终端

### 任务 F：`internal/app` 本地存储入口

按 **MM-01a**：

```go
if p, ok := packStore.StorageProvider(); ok {
    fileItems = append(fileItems, "本地存储")   // 追加在「解压缩文件」之后
}
// 未装 → 不追加，不灰显，不占位
```

点入 → `tea.ExecProcess` spawn 包 `--op storage`，退出后回主菜单

## 3 测试要求

| 类型 | 必测 |
|---|---|
| 单测 | 无 capabilities 的 manifest → 格式表与当前**逐项相等** |
| 单测 | 停用包不参与聚合 |
| 单测 | 非法 capabilities（未知 kind / `algos` 含 SHA-256）→ 跳过、不影响其他项 |
| 单测 | `.tar.zst` 最长后缀优先于 `.zst` |
| 单测 | 包提供格式 `packrun` 参数拼接正确（fake 包脚本） |
| 单测 | 包返回 `ok:false` → 主包显示 `error` 文案，不崩 |
| 回归 | **现有 620 个测试全部继续绿** |

## 4 完成定义

- [ ] `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全绿
- [ ] 不装包：格式屏只有 zip/7z/tar.gz + 底部灰字；VF 无算法屏
- [ ] 装包后：格式屏多出扩展项；选 `.tar.zst` 直接解开，**全程无附加包菜单**
- [ ] 主菜单不出现「文件扩展」栏目；文件管理器「扩展…」菜单不出现该包
- [ ] 「文件」栏目出现「本地存储」，点进去是包画的界面
- [ ] `git diff docs/` 为空
- [ ] **构建必须 `GOOS=android`**（见 ENV E-12）
