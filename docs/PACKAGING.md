# 打包规范（PACKAGING）— deb 结构与构建流程

> 依据 ENV E-06 的实测限制。任何违反本文的打包脚本，**dpkg 会直接拒绝安装或装完不能运行**。

---

## 1. 包信息

| 项 | 值 |
|---|---|
| 包名 | `trux-toolbox-core` |
| 版本 | `0.1.0`，deb 版本串 `0.1.0-1` |
| 架构 | `aarch64`（**不是** arm64） |
| 分区 | `utils` |
| 维护者 | `AdroitHare8579 <ddtftx1@outlook.com>` |
| 主页 | `https://github.com/ddtftx1` |
| 许可 | `Apache-2.0` |

### Depends / Recommends

```
Depends: bash, coreutils, tar, gzip
Recommends: 7zip, unrar, nano, termux-api
```

- `tar`/`gzip` 必需：tar.gz 解压走外部命令（SPEC AR-04）。
- `7zip`/`unrar` 放 `Recommends`：缺失时降级提示（SPEC AR-05），不阻断安装。
- `nano` 放 `Recommends`：编辑功能用（SPEC ED-01/02），用户可能已装 `vim`。
- **`termux-api` 放 `Recommends` 而不是 `Depends`**：它是 Termux 的 APK 配套包，部分用户环境装不上，阻断安装会劝退。缺失时按 SPEC AB-03 降级。

---

## 2. 目录布局

```
pkgroot/
└── data/data/com.termux/files/usr/
    ├── bin/
    │   ├── TruxToolbox          # 主二进制（0755）
    │   └── trux -> TruxToolbox  # 小写别名软链
    └── share/
        └── trux-toolbox/
            ├── packs/           # 附加包发现目录（SPEC PK-01）
            │   └── .keep
            └── licenses/        # 第三方许可全文
                ├── UnRAR.txt
                └── Apache-2.0.txt
```

**DEBIAN 目录（不进 pkgroot 的内容区）：**

```
DEBIAN/
├── control
├── postinst
├── prerm
└── conffiles      # 无，本项目不装配置文件到 $PREFIX
```

### 关键约束

- **PK-07** deb 内所有路径必须以 `./data/data/com.termux/files/usr/` 开头（ENV E-06）。写到 `./usr/bin` 会装到 `/usr/bin`，Termux 无权写。
- **PK-08** 二进制必须 `0755`，且 `package-data` 目录 `0755`。
- **PK-09** 用户配置一律落 `~/.config/trux-toolbox/`、状态落 `~/.local/state/trux-toolbox/`，**绝不写 `$PREFIX`**（保证卸载不丢配置、升级不覆盖）。
- **PK-10** 命令名 `TruxToolbox`（大小写不敏感是用户诉求，但 Linux 文件系统敏感，故用软链 `trux` 兜底，见 SPEC DEB-06）。

---

## 3. 维护脚本

### postinst

```sh
#!/data/data/com.termux/files/usr/bin/sh
set -e
PREFIX=/data/data/com.termux/files/usr
chmod 0755 "$PREFIX/bin/TruxToolbox"
# 别名软链（幂等）
ln -sf TruxToolbox "$PREFIX/bin/trux"
mkdir -p "$PREFIX/share/trux-toolbox/packs"
exit 0
```

### prerm

```sh
#!/data/data/com.termux/files/usr/bin/sh
set -e
PREFIX=/data/data/com.termux/files/usr
[ -L "$PREFIX/bin/trux" ] && rm -f "$PREFIX/bin/trux"
exit 0
```

**PK-11** 禁止在 postinst 里做联网、装包、改 `sources.list`。用户环境可能离线。

---

## 4. 附加包 manifest 规范

路径：`$PREFIX/share/trux-toolbox/packs/<name>/manifest.json`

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
  "requires": [],
  "accepts": [],
  "accepts_kind": "file",
  "extra_menu": false,
  "summary": "演示附加包的骨架示例"
}
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `schema` | 是 | 固定 `1`，不匹配则主包跳过并记日志 |
| `name` | 是 | 唯一标识，正则 `^[a-z][a-z0-9-]{1,31}$` |
| `display` | 是 | 主菜单 / 管理列表第 1 行的显示名（可中文）|
| `version` | 是 | 语义化版本 |
| `entry` | 是 | **相对包目录**的可执行文件路径，不得含 `..` |
| `args` | 否 | 启动参数数组 |
| `timeout_sec` | 否 | 默认 30 |
| `order` | 否 | 主菜单排序，默认 100，升序 |
| `requires` | 否 | 依赖的外部命令名数组，缺失时该项灰显 `* 缺少 <cmd>` |
| `accepts` | 否 | 扩展名数组（小写带点，如 `[".apk", ".apks"]`），决定它出现在文件管理器「扩展…」菜单里哪些文件上（PK-09）。`[]` 或省略 = 不进「扩展…」菜单 |
| `accepts_kind` | 否 | `"file"`（默认）或 `"dir"`。为 `dir` 时 `accepts` 匹配的是目录名后缀（如 `[".apk"]` 匹配 `xxx.apk/` 这种目录形式）|
| `extra_menu` | 否 | `true` 时额外在主菜单一级追加独立入口（PK-08），默认 `false` |
| `summary` | 否 | **一句话用途说明**，显示在「附加包管理」列表第 2 行（PN-01）。中文，**建议 ≤ 18 个汉字**；超宽按 PN-01 截断。省略或空字符串 → 该行不渲染 |

**`summary` 的写法要求：**

| 要求 | 反例 | 正例 |
|---|---|---|
| 说「能做什么」而不是「是什么」 | 文件管理器扩展 | 十六进制编辑与 APK 信息面板 |
| 不重复 `display` | 文件扩展：文件扩展 | 解包 APK、查询 Smali 指令 |
| ≤ 18 汉字（40 列下第 2 行可容纳）| 提供十六进制编辑、文本对比、翻译、播放音乐等多种文件处理能力 | 十六进制编辑 · 文本对比 · 翻译 |

**`accepts` 的匹配规则（必须与代码一字不差）：**

1. 只取文件名的**最后一段扩展名**，小写比较：`a.tar.gz` → `.gz`，不是 `.tar.gz`
2. 无扩展名的文件（`README`、`Makefile`）永远不匹配任何 `accepts`
3. 隐藏文件 `.env` 的扩展名按「无扩展名」处理，不匹配 `.env`
4. 匹配是**字符串相等**，不支持通配符；要覆盖一类请逐个列出
5. 已停用的包（`packs.json` 里 `disabled` 命中）**不参与匹配**

### 调用协议（JSON over stdio）

请求（主包 → 附加包，写一行）：

```json
{"schema":1,"op":"invoke","argv":["--flag"],"env":{"TERM":"xterm-256color"},"cwd":"/data/data/com.termux/files/home","context":{"source":"fm","dir":"/sdcard/Download","selected":["a.csv"],"multi":false}}
```

| 字段 | 必含 | 说明 |
|---|---|---|
| `schema` | 是 | 固定 `1`。**新增 `context` 不升 schema**——旧包忽略未知字段即可，保持向后兼容 |
| `op` | 是 | 目前只有 `invoke` |
| `argv` | 是 | manifest 的 `args` + 主包追加参数，可能为空数组 |
| `env` | 是 | 主包透传的环境变量（至少 `TERM`）|
| `cwd` | 是 | 进程工作目录 = **主包启动时的 `os.Getwd()`**（注意：不是文件管理器当前目录，见下）|
| `context` | 否 | 调用上下文，**可能整体缺席**（从主菜单进入时）。旧主包不发此字段 |

**`context` 结构（PK-19）：**

| 字段 | 类型 | 说明 |
|---|---|---|
| `source` | string | `"fm"` = 从文件管理器「扩展…」进来；`"menu"` = 从主菜单独立入口进来 |
| `dir` | string | 文件管理器**当前浏览目录**的绝对路径。`source=="fm"` 时必有 |
| `selected` | string[] | 被选中的文件绝对路径。`multi==true` 时为多选集合，否则长度为 1 |
| `multi` | bool | 是否处于多选状态 |

**为什么需要 `context.dir`：** `cwd` 固定是主包进程的启动目录，附加包拿不到「用户此刻在文件管理器里看的哪个目录、选了哪几个文件」。这是 PK-19 存在的唯一理由。**凡是需要知道「用户选中了什么」的包，必须读 `context`，不得读 `cwd`。**

**兼容约法：**
- 旧主包（不发 `context`）→ 新包必须能降级：`context==nil` 时按「从主菜单进入、无选中文件」处理
- 新主包（发 `context`）→ 旧包忽略该字段，行为不变
- `schema` 持续为 `1`，**不因新增可选字段而升版本**

响应（附加包 → 主包，写一行）：

```json
{"schema":1,"ok":true,"exit":0}
```

或

```json
{"schema":1,"ok":false,"exit":1,"error":"invalid uuid"}
```

- **PK-12** 附加包可以通过 stdout 自由输出 ANSI 内容（它会拿到真实 TTY），但**必须**在退出前输出最后一行 JSON 作为结果行。
- **PK-13** 主包必须在超时后 `SIGTERM`，5 秒后再 `SIGKILL`。
- **PK-14** 附加包崩溃（非 0 退出且无结果行）→ 主包显示错误屏，含 stderr 尾部 20 行。

### 4.1 语言无关性（PK-18）

主包对附加包的耦合**只有一条**：`fork` 子进程 → 向 stdin 写一行 JSON → 从 stdout 读最后一行 JSON。主包**不链接、不 `dlopen`、不加载**附加包的任何符号，也**不提供任何语言的 SDK 或库**。

因此：

- **实现语言完全自由。** C / C++ / Rust / Go / Zig / Python / Shell / Node / Lua / Ruby / 甚至一个 `sh` 包装脚本启动系统 `java`，全部合法。
- **二进制形态自由。** 静态链接、动态链接、解释型脚本、带 `#!` 的任意可执行文件都可以。静态与否对主包没有影响——主包不加载它，它的依赖由它自己负责。
- **不需要编译产物与主包 ABI 一致。** 主包是 aarch64，附加包若不是本机可执行的 ELF 就通过解释器/模拟层自己解决，主包不关心。

但以下 4 条是**实际约束**，写包的人必须处理，不是主包的限制而是 Termux 环境的限制：

| # | 约束 | 后果 |
|---|---|---|
| L-1 | `entry` 必须**相对包目录**、不含 `..`、且**有可执行位**（`0755`）| 缺可执行位 → 主包报 `permission denied`，按 PK-14 错误屏 |
| L-2 | 解释型语言必须有 `#!shebang`，且解释器在 `PATH` 中 | 解释器缺失 → 在 manifest 的 `requires` 里声明，主包灰显 `* 缺少 <cmd>` |
| L-3 | 启动开销计入 `timeout_sec` | Python 冷启动约 100–300ms、Node 约 200ms+，TUI 无感但**长任务要留余量**；`timeout_sec` 默认 30 已足够 |
| L-4 | 附加包若自己画全屏 TUI，需自行处理 terminal raw mode 与退出恢复 | 主包已用 `tea.ExecProcess` 把真实终端交给它，退出后主包自动重绘；附加包**不恢复终端状态会导致主包渲染错乱** |

**反例（会被打回）**：附加包依赖主包的 Go 包、或在 manifest 里声明「需要主包 v0.2 的某个函数」、或把 `.so` 放进包里期待主包加载。这些都违反「只认 JSON 协议」的边界。

### 4.1a 附加包不是独立工具（PK-22）

语言虽然自由，但**形态不自由**：

| 禁止 | 说明 |
|---|---|
| 在 `$PREFIX/bin/` 装命令 | 不允许出现能被用户在终端里直接敲的入口（如 `trux-hello`）|
| deb 内放 `share/trux-toolbox/packs/<name>/` 之外的文件 | 附加包 deb 只允许一个安装前缀 |
| 提供脱离主包的启动方式 | 不做 `--standalone`、不做自己解析命令行参数的「独立模式」|

理由：附加包的 stdin 由主包写入请求、stdout 由主包解析、TTY 由主包让出（`tea.ExecProcess`）。脱离主包运行时这些都不存在，包既拿不到 `context`，也没人读它的结果行——它是一个**只能被主包唤醒的组件**，不是命令行程序。

这条同时回答了「包名要不要表达边界」：**因为入口全在主包 TUI 内、且必须经主包发现，名字的语义膨胀风险有限**；但仍然要求表达功能域（见 SPEC `P-01` 精神），避免日后出现「什么都往里塞」的实际后果。

### 4.2 启用/停用状态（PK-20）

**状态存放在主包配置里，不写进包目录。**

```json
// $HOME/.config/trux-toolbox/packs.json
{
  "disabled": ["filemanager-ext", "net-storage"]
}
```

| 规则 | 说明 |
|---|---|
| 位置 | `$HOME/.config/trux-toolbox/packs.json`（PK-09：不写 `$PREFIX`）|
| 语义 | `disabled` 数组元素是包的 `name`（不是目录名）|
| 读写时机 | 只在「附加包管理」界面切换时写；`Scan()` 时只读 |
| 文件不存在 | 视为空数组，全部启用，**不报错** |
| 文件损坏（JSON 解析失败）| 记一行日志，按「全部启用」继续启动，**不阻断** |
| 包升级/重装 | 状态保持（文件在 `$HOME`，包在 `$PREFIX`）|
| 包被删除 | 从 `disabled` 中移除该 `name`（清理悬挂项，避免同名新包意外被停用）|
| 停用语义 | `Scan()` 后该包不进主菜单、不进「扩展…」菜单、不匹配 `accepts`；**但仍出现在「附加包管理」列表**（否则无法重新启用）|

**为什么不用重命名目录 / 改 manifest 字段：**

| 方案 | 失败点 |
|---|---|
| 目录加 `.disabled` 后缀 | deb 安装的包重命名目录会让 dpkg 的 File 清单与实际不符；包升级时目录名回滚，状态丢失 |
| manifest 加 `enabled:false` | 主包改别人的包内容；deb 升级后 manifest 被覆盖，状态丢失 |
| **主包配置记 `disabled`** ✓ | 包目录零改动，升级重装都保持 |

### 4.3 删除附加包（PK-21）

删除必须**先判来源**，否则会让 dpkg 状态不一致：

```
① 判定归属
   遍历 $PREFIX/var/lib/dpkg/status，找是否有包声明了该路径
   （等价命令：dpkg -S "$PREFIX/share/trux-toolbox/packs/<name>"）
② 有归属（deb 安装）
   → 提示包名（按约定为 trux-toolbox-plugin-<name>）
   → 用户确认后执行 pkg uninstall <包名>
   → 失败 → 不删任何文件，显示 pkg 的错误输出，提示手动执行
③ 无归属（绿色安装，直接解压到 packs/）
   → os.RemoveAll(packs/<name>)
   → 从 packs.json 的 disabled 移除该 name
```

**确认文案必须包含实际将执行的命令**（用户有权知道）。**禁止静默删除。**

**边界：**

| 情况 | 处理 |
|---|---|
| `packs/` 目录不存在 | 列表显示「尚未安装任何附加包」，不报错 |
| manifest 解析失败 | 列表显示该目录名 + `* 清单损坏`，仍允许删除 |
| 目录非空且含只读文件 | `RemoveAll` 失败 → 显示失败路径，不吞错 |
| 两个目录声明同一 `name` | 按 `order` 取首个生效，另一个标 `* 重复`，删除按目录名各自独立 |
| `dpkg` 命令不存在 | 按「无归属」处理，直接删目录 |

---

### 4.4 能力声明与融合接入（PK-23）

> 2026-12-05 用户定：**部分附加包不应出现独立菜单**，而是直接叠加进主包已有模块：
> 「装了看不见它，但功能确实被扩展了」。这类包在**附加包管理**里可见可管，在主菜单 / 文件管理器「扩展…」里**不出现**。

**manifest 新增字段 `capabilities`**（可选，省略 = 不融合，保持旧行为）：

```json
"capabilities": [
  {
    "kind": "archive",
    "ops": ["unpack", "pack"],
    "formats": [".tar.bz2", ".tbz2", ".tar.xz", ".txz", ".tar.zst", ".tzst",
                ".gz", ".bz2", ".xz", ".zst", ".lz4",
                ".cab", ".iso", ".arj", ".lzh", ".lha", ".cpio", ".xar", ".wim", ".rpm", ".deb"]
  },
  {
    "kind": "hash",
    "algos": ["MD5", "SHA-1", "SHA-512"]
  },
  {
    "kind": "storage"
  }
]
```

| kind | 作用 | 主包侧效果 |
|---|---|---|
| `archive` | 提供额外归档格式 | 格式列表合并这些项，**包未装/未启用时不出现** |
| `hash` | 提供额外校验算法 | 算法列表合并这些项 |
| `storage` | 提供本地存储（SAF）能力 | 「文件」菜单下才出现「本地存储」，否则整项不出现 |

**同一 kind 可声明多条 capability**，每条独立按自己的 `ops` 过滤（主包 `packs.ArchiveFormatProviders(op)`）。

> **硬规则**：**可压缩与仅可解压的格式必须拆成两条 capability**。否则主包压缩格式屏会列出 `.cab` `.iso` 这种只能解压的项，用户选了才报「不支持压缩」。（FIX-03）

正确写法：

```json
"capabilities": [
  { "kind": "archive", "ops": ["unpack"], "formats": [".tar.zst", ".cab", ".iso", ".wim"] },
  { "kind": "archive", "ops": ["pack"],   "formats": [".tar", ".tar.bz2", ".tar.xz", ".tar.zst", ".gz", ".bz2", ".xz", ".zst"] },
  { "kind": "hash", "algos": ["MD5", "SHA-1", "SHA-512"] },
  { "kind": "storage" }
]
```

**配置路径规范（FIX-05）**：附加包私有数据只能写 `~/.config/trux-toolbox/plugins/<包名>/` 下，
不得写 `~/.config/trux-toolbox/` 根（主包 `config.json` / `packs.json` 的地盘），也不得写 `$PREFIX`。

**字段约束**：

| 字段 | 约束 |
|---|---|
| `formats` | 小写带点，按**最长后缀优先**匹配；不得包含主包 AR-01 已内置的 4 种 |
| `algos` | 不得包含 `SHA-256`（主包内置） |
| `ops` | 只允许 `unpack` / `pack` |
| `kind: storage` | 不带其他字段 |

**融合调用协议**（仍走 4 节的 JSON over stdio，参数走 `argv`）：

```json
{
  "schema": 1, "op": "invoke",
  "argv": ["--op", "unpack", "--src", "/sdcard/a.tar.zst", "--dest", "/sdcard/a"],
  "env": {"TERM": "xterm-256color"},
  "cwd": "/data/data/com.termux/files/home",
  "context": {"source": "xd", "action": "unpack", "selected": ["/sdcard/a.tar.zst"]}
}
```

| argv | 含义 |
|---|---|
| `--op unpack --src <abs> --dest <abs>` | 解压，不得弹任何交互 |
| `--op pack --src <abs> --dest <abs/file.tar.zst>` | 压缩 |
| `--op hash --algo MD5 --src <abs>` | 校验，结果通过 `data` 返回 |
| `--op storage` | 本地存储：**本次调用允许拿 TTY 画界面** |

- 结果行：`{"schema":1,"ok":true,"exit":0}`；失败 `ok:false` + `error`（中文一句）
- `hash` 额外带 `data:{"algo":"MD5","value":"..."}`
- **不得向 stdout 写任何非 JSON 行**（融合模式下主包不透传 ANSI，避免污染主包渲染）

**未装提示**（用户 2026-12-05 定）：

- 未安装提供此类能力的包时，对应格式/算法/入口 **不在列表中出现**（不灰显）
- 但必须在该屏**底部灰字一行说明**：`*部分文件格式需安装附加包`
- 用户选中这类文件（如 `.tar.zst`）且未装包 → AR-09 提示，并可跳转附加包管理

---

### 4.5 `kind: storage` 的调用矩阵（PK-24）

> 与 **SPEC 第 17 章 V-06** 一致。声明了 `{"kind":"storage"}` 的包必须实现以下 argv，
> 否则主包的 `saf:/` 虚拟路径会报错。

| argv | 输出在 `data` | 备注 |
|---|---|---|
| `--op saf-roots` | `{"roots":[{"label":"Download","uri":"content://..."}]}` | `label` = 目录显示名 |
| `--op saf-list --path saf:/Download` | `{"entries":[{"name":"a.txt","dir":false,"size":123,"mtime":1700000000}]}` | `mtime` 秒级时间戳，取不到填 0 |
| `--op saf-read --src saf:/D/a.txt --dest /abs/path` | `{}` | 从 SAF 拷出到本地 |
| `--op saf-write --src /abs/path --dest saf:/D/a.txt` | `{}` | 从本地写入 SAF |
| `--op saf-mkdir --path saf:/D/new` | `{}` | |
| `--op saf-rm --path saf:/D/a.txt` | `{}` | 目录需递归，包自己做 |
| `--op storage` | — | 管理界面（添加/删除已授权目录），**允许占用 TTY** |

**硬约束**：

1. `saf-*` 类命令 **不得弹任何交互**，stdout 只有结果行
2. 路径参数用 `saf:/` 形式，**URI 不得泄漏到 argv 以外的位置**（日志可脱敏）
3. 任何失败必须 `ok:false` + `error`（中文一句），不得崩溃
4. 未授权/已失效的 URI → `error` 必须包含「需重新授权」，方便用户定位

---

## 5. 构建流程

### 本地（不推荐）

```sh
cd trux-toolbox-core
./scripts/build-deb.sh 0.1.0
```

脚本必须做到：
1. `rm -rf build && mkdir -p build/pkgroot/DEBIAN`
2. 复制 `pkgroot` 内容（见第 2 节）
3. 生成 `control`（`Installed-Size: $(du -sk build/pkgroot | cut -f1)`）
4. `chmod 0755 build/pkgroot/DEBIAN/{postinst,prerm}`
5. 打包：

```sh
dpkg-deb --root-owner-group -Zxz --build build/pkgroot \
  build/trux-toolbox-core_0.1.0-1_aarch64.deb
```

### GitHub Actions（默认路径）

触发：推送 `v*` tag 或手动 `workflow_dispatch`。

```yaml
name: build-deb
on:
  push:
    tags: ['v*']
  workflow_dispatch:
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.22' }
      - name: Build
        run: |
          CGO_ENABLED=0 GOOS=android GOARCH=arm64 \
            go build -trimpath -ldflags="-s -w -X main.version=${GITHUB_REF_NAME#v}" \
            -o build/bin/TruxToolbox ./cmd/trux
      - name: Test
        run: go test ./...
      - name: Package
        run: ./scripts/build-deb.sh "${GITHUB_REF_NAME#v}"
      - uses: actions/upload-artifact@v4
        with: { name: deb, path: build/*.deb }
      - uses: softprops/action-gh-release@v2
        if: startsWith(github.ref, 'refs/tags/')
        with: { files: build/*.deb }
```

- **PK-15** `-Zxz` 与 `--root-owner-group` 缺一不可（ENV E-06）。
- **PK-16** `-X main.version=...` 是版本注入的唯一渠道；代码里必须 `var version = "dev"`。
- **PK-17** CI 必须跑 `go test ./...`，测试失败不产物。

---

## 6. 安装与验收

```sh
apt install ./trux-toolbox-core_0.1.0-1_aarch64.deb
TruxToolbox            # 或 trux
```

**安装验收清单（每次发版必须全过）：**

| # | 检查 | 命令 / 动作 |
|---|---|---|
| 1 | 二进制存在且可执行 | `ls -l $PREFIX/bin/TruxToolbox` |
| 2 | 软链生效 | `trux --version` |
| 3 | TUI 起得来、顶底栏各 1 行 | 启动后目视 |
| 4 | **DNS 能解析**（E-04 的验证） | 换源测速不报「无法解析」 |
| 5 | 未授权存储分支正确 | 位置屏显示 `* 未授权存储` |
| 6 | 卸载干净 | `apt remove trux-toolbox-core` 后 `$PREFIX/bin/TruxToolbox` 消失，`~/.config/trux-toolbox` 保留 |
| 7 | 升级不覆盖用户配置 | 装 0.1.0 → 改设置 → 装 0.1.1 → 设置仍在 |

---

## 7. 发布检查表

- [ ] `docs/STATUS.md` 与代码一致
- [ ] `go test ./...` 全绿
- [ ] `go vet ./...` 无警告
- [ ] `gofmt -l .` 输出为空
- [ ] `docs/SPEC.md` 的 NG 清单无违反
- [ ] 版本号在三处一致：`git tag`、`control`、`-X main.version`
- [ ] `licenses/` 下 UnRAR.txt 存在（发行 rar 支持就必须有）
- [ ] deb 安装到干净环境（或 Termux 新用户）能跑
- [ ] **已发布的 tag 绝不移动、绝不删除重建**。修了 bug 要发新 tag（日期递增），不能 `git tag -f` 把旧 tag 指到新提交——否则已下载的人与现在的 tag 不是同一代码，且会出现「日期大的反而代码旧」（FIX-03）
- [ ] Release 资产下载后能完整解包（`dpkg-deb -c` 不报 lzma 错）