# M9 — 虚拟文件系统 `saf:/`（主包侧）

> 前置：M8 / PK-23 融合接入已完成（`6ed92cc` 及以后）。
> 本提示词对应的 SPEC 条款已定稿：**第 17 章 V-01~V-11**、**FM-11 / FM-17 / FM-18**、**PACKAGING 4.5（PK-24）**。
> **不得修改 `docs/`**（规格方负责）。

## 0 目标一句话

让「本地存储」在文件管理器里**看起来就是几个普通目录**：能点进去、能看文件、能复制进出、能新建删除；
不能做的事（重命名/改权限/预览）**灰显并说明原因**，而不是消失、更不是跳转到另一个界面。

## 1 现状

| 现状 | 问题 |
|---|---|
| `本地存储` 只能从主菜单进入 | 用户要的是在文件管理器里当目录用 |
| 进去是插件自绘的行式菜单 | 与主包 TUI 不一致 |
| 文件管理器所有 IO 直接调 `os.*` | 无法支持非 POSIX 路径 |

## 1.5 边界（先读这条，写错就白写）

**本地存储是附加包的功能，不是主包的功能**（SPEC V-04 / P-01）。

主包在本轮只提供**机制**，不提供**功能**：

| 属于主包（可写） | 属于插件（主包一行都不许写） |
|---|---|
| `saf:/` 前缀识别与分发 | `termux-saf-*` 任一子命令调用 |
| 把 `saf:/D/a` 原样当 `--path` 传给插件 | `content://` URI 解析/拼装 |
| 把插件返回的 entries 渲染成列表 | `label ↔ uri` 映射与持久化 |
| 按 Capability 灰显菜单项（FM-18） | 目录增删、授权管理、管理界面 |
| 跨类型复制走 packrun 转发 | SAF 目录列表缓存 |

> `SAFFS` 的准确定位是 **dumb proxy**：它的每个方法 = 一次 `packrun` 调用，
> 输入 `saf:/...`、输出 JSON，中间**没有任何 SAF 语义**。
> 如果实现时你想在 `SAFFS` 里“顺手把 URI 解析一下”——那就错了，那是插件的事。

**自查**：`grep -rn 'content://\|termux-saf' internal/` 必须**零命中**。

## 2 任务 A：新建 `internal/vfs`

### 2.1 接口

```go
type Scheme string

const (
    SchemeOS  Scheme = "os"   // POSIX 绝对路径
    SchemeSAF Scheme = "saf"  // saf:/<root>/<sub>
)

type Entry struct {
    Name    string
    Dir     bool
    Size    int64
    Mode    os.FileMode // SAF: 仅用于判断可读写，不展示权限位
    ModTime time.Time
    Link    string      // 空表示非软链；SAF 永为空（FM-18）
}

type FS interface {
    Scheme() Scheme
    List(ctx context.Context, path string) ([]Entry, error)
    Stat(ctx context.Context, path string) (Entry, error)
    ReadFile(ctx context.Context, path string) ([]byte, error)   // 小于 8MB 走它
    OpenRead(ctx context.Context, path string) (io.ReadCloser, error)
    WriteFile(ctx context.Context, path string, data []byte) error
    Create(ctx context.Context, path string) (io.WriteCloser, error)
    Mkdir(ctx context.Context, path string) error
    Remove(ctx context.Context, path string, recursive bool) error
    Capabilities() Capability   // 见 2.3
}

type Capability struct {
    Preview, Rename, Chmod, Symlink bool
}
```

### 2.2 两个实现

| 实现 | 文件 | 说明 |
|---|---|---|
| `OSFS` | `os_fs.go` | 包装现有 `os.*`，**行为必须与今天完全一致** |
| `SAFFS` | `saf_fs.go` | 全部转 `packrun` 调插件（PK-24 argv） |

`SAFFS` 构造需要：`packrun.Runner` + 提供 storage 能力的 `packs.Package`。
没有可用包时，`saf:/` 根**不存在**（V-02）。

### 2.3 Capability 按 FM-18 固定返回

```go
// OSFS
Capability{Preview: true, Rename: true, Chmod: true, Symlink: true}
// SAFFS
Capability{Preview: false, Rename: false, Chmod: false, Symlink: false}
```

### 2.4 SAF 参数映射

| 接口方法 | argv |
|---|---|
| `List(saf:/D)` | `--op saf-list --path saf:/D` |
| `ReadFile / OpenRead` | 先 `--op saf-read --src saf:/D/a --dest $TMPDIR/trux-saf-xxx`，再读临时文件，`Close` 时删 |
| `WriteFile / Create` | 写临时文件，`Close` 时 `--op saf-write` |
| `Mkdir` | `--op saf-mkdir --path ...` |
| `Remove` | `--op saf-rm --path ...`（递归由插件做） |
| 根目录 `saf:/` 的 `List` | `--op saf-roots` |

**临时文件**：`$TMPDIR/trux-saf-*`，`Close`/取消/进程退出都要清（V-10）。

## 3 任务 B：文件管理器接入

### 3.1 路径分发

`internal/files` 的 `Model` 增加 `fs vfs.FS` 字段；路径为空或 POSIX → `OSFS`；以 `saf:/` 开头 → `SAFFS`。

**所有 `os.*` 直接调用点必须换成 `m.fs.*`**。改动范围（用 `grep -n 'os\.' internal/files/*.go` 全找）：

`list.go` `scan.go` `ops.go` `preview.go` `sha.go` `archive_ui.go` `detail.go` `editor.go` `location.go` `model.go`

> 允许保留 `os.*` 的场景：`$TMPDIR` 中转本身、`os.Getenv`、`os.Stat("/")` 这类与当前浏览路径无关的判断。

### 3.2 位置屏

`FM-11`：`本地存储` 追加在 `~/storage/dcim` 之后、`输入路径…` 之前，**仅当 `SAFFS` 可用时出现**。
选中 → `m.dir = "saf:/"`，`Esc` 回**位置屏**（不是上级目录，V-05）。

### 3.3 灰显（FM-18）

操作菜单构建时按 `m.fs.Capabilities()` 逐项判断，不支持的项：

```
* 本地存储不支持重命名
```

**灰显不隐藏**（V-09）。受影响的菜单项：`重命名`、`权限`、`修改时间`、`启动/预览`。

### 3.4 跨类型复制

| 源 → 目标 | 做法 |
|---|---|
| OS → OS | 现状 |
| OS → SAF | `saf-write` |
| SAF → OS | `saf-read` |
| SAF → SAF | `saf-read` 到 TMPDIR 再 `saf-write`（V-07 无守护进程，只能这样） |

进度显示：单文件未知总长时显示已传输字节；已知总长显示百分比（复用现有 DL 的进度组件）。

## 4 任务 C：主菜单入口处置

**MM-01a 修改**（已定稿）：`文件` 栏目**不再**追加 `本地存储`（入口统一到文件管理器位置屏）。
→ 任务 C 实际是**删除** MM-01a 的菜单项（保留 `StorageProvider` 判断能力给位置屏用）。

## 5 任务 D：失败与边界

| 场景 | 行为 |
|---|---|
| 插件返回 `ok:false` | 顶栏下方一行红字 `error` 原文 + 底栏不变；不退出、不清列表 |
| 插件不存在/被停用（运行中卸包） | 直接提示 `本地存储不可用（附加包已移除）`，退到位置屏 |
| `saf:/` 根为空（一个目录都没加） | 列表显示一行灰字 `尚未添加目录，按 Enter 打开管理界面`；`Enter` → `--op storage` |
| URI 失效 | 插件 `error` 含「需重新授权」→ 原样显示 |
| >100MB 文件预览/校验/解压 | 先弹确认（V-10） |

## 6 测试要求

| 类型 | 必测 |
|---|---|
| 单测 | `OSFS` 与原 `os.*` 行为逐项等价（现有文件管理器测试**全部继续绿**） |
| 单测 | `SAFFS` 用 fake 插件脚本：List/Read/Write/Mkdir/Remove 各一条 |
| 单测 | 路径分发：`saf:/D/a` → `SAFFS`；`/sdcard/a` → `OSFS` |
| 单测 | 无 storage 包时 `本地存储` 不出现在位置屏 |
| 单测 | 有 storage 包时出现在 `dcim` 之后 |
| 单测 | FM-18：SAF 下操作菜单里 `重命名` 项灰显且带原因 |
| 单测 | SAF → SAF 复制走两次调用（read 后 write） |
| 回归 | 现有 678 个测试函数全绿 |

## 7 完成定义

- [ ] 位置屏有 `本地存储`；进入后能列出插件已添加的目录
- [ ] 在 `saf:/Download` 里能看文件、能复制到 `~/`、能新建目录、能删除
- [ ] `重命名`/`权限`/`修改时间`/`预览` 在 SAF 下**灰显并写原因**
- [ ] 主菜单 `文件` 栏目**不再**有 `本地存储`
- [ ] 全程**没有**任何插件自绘界面（除 `--op storage` 管理页）
- [ ] `go test ./...` / `vet` / `gofmt` 全绿
- [ ] 构建 `GOOS=android`（ENV E-12）
- [ ] `grep -rn 'content://\|termux-saf' internal/` **零命中**（V-04a）
