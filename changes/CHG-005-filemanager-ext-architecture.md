# CHG-005：文件管理器扩展（附加包架构改造）

| 字段 | 值 |
|---|---|
| 状态 | **已拍板（2026-12-05）** |
| 取代 | CHG-004（其中「先做 plugin-termux」的建议作废）|
| 涉及 docs | PACKAGING.md（manifest + 协议）、SPEC FM-07（扩展入口）|
| 涉及代码 | `internal/packs`、`internal/app/modulefactory.go`、`internal/files/model.go` |

## 一、用户否决的命名

> 这个我严格来讲，我不会给它取这个名字，因为这东西他要是取这个名字的话，
> 就意味着它可以加很多东西，因为名字里直接涵盖整个命令行终端

**否决：`termux`**。理由：名字覆盖整个终端，边界会无限膨胀，任何命令行工具都能往里塞。

**结论写入规范**：附加包命名必须表达**功能域**，不得表达**宿主环境**。

| 不允许 | 允许 |
|---|---|
| `termux` `androidsys` `system` `tools` `utils` `misc` | `apk-tool` `dex-tool` `net-storage` `filemanager-ext` `sign-tool` |

判定方法：把名字放到另一个项目里，它还有意义吗？`termux` 换到 Nano 里就没意义；`apk-tool` 放哪都明确。

---

## 二、用户提出的功能清单（20 项）及分级

用户原话：

> 插件管理、远程管理、安装包提取、Smali 指令查询、十六进制编辑、播放音乐、APK 信息、
> XML 功能、Dex 功能、Arsc 功能、Apks 功能、Linux 脚本、导入签名、Dex 编辑器++、
> Arsc 编辑器++、AXml 编辑/搜索、Smali 转 Java、APK 签名、文本对比、翻译模式，
> 以及添加 FTP/SMB/WebDav 网络存储

### 分级（按实现难度，非重要性）

| 级别 | 功能 | 判断依据 |
|---|---|---|
| **暂缓** | Dex 编辑器++、Arsc 编辑器++ | 需写入 dex/arsc；TUI 编辑体验差；写错直接损坏 APK。**用户已拍板推迟** |
| 重活 | Dex 功能、Arsc 功能、Smali 转 Java、APK 签名、导入签名 | 需完整解析/写入二进制格式，或依赖 apksigner（java）|
| 重活 | FTP/SMB/WebDav | 需引入第三方 Go 库，体积和依赖会涨 |
| 中等 | APK 信息、XML 功能、Apks 功能、十六进制编辑、AXml 编辑/搜索、文本对比 | 要写解析器/编辑器，但格式可控 |
| 轻量 | 插件管理、安装包提取、Smali 指令查询、Linux 脚本、播放音乐、翻译模式 | 一两天一个 |

### 分包结果

| 包名 | display | 包含功能 |
|---|---|---|
| `filemanager-ext` | 文件扩展 | 十六进制编辑、文本对比、Linux 脚本、翻译模式、播放音乐 |
| `apk-tool` | APK 工具 | APK 信息、Apks 功能、安装包提取、Smali 指令查询 |
| `dex-tool` | Dex 工具 | Dex 功能、Smali 转 Java；**Dex 编辑器++（暂缓）** |
| `axml-tool` | 资源工具 | XML 功能、AXml 编辑/搜索、Arsc 功能；**Arsc 编辑器++（暂缓）** |
| `net-storage` | 网络存储 | FTP / SMB / WebDav |
| `sign-tool` | 签名工具 | 导入签名、APK 签名 |
| `plugin-mgr` | 插件管理 | 查看/启用/禁用已装附加包 |

分开的理由：装 `apk-tool` 不该被迫装 SMB 客户端库。

---

## 三、推迟决定（2026-12-05）

> 那就把这两个暂时给推迟一段时间，然后这段时间我顺便研究一下
> 该怎么以最好的方式在命令行界面最好的显示出来

**Dex 编辑器++ / Arsc 编辑器++ 暂缓**。不是做不了，是**显示方案未定**：

| 待解决问题 | 说明 |
|---|---|
| 树形结构怎么在 40–80 列里展示 | dex 是类→方法→指令三层，arsc 是资源类型→名称→值三层，都需折叠/展开 |
| 十六进制对照怎么放 | arsc/dex 编辑通常需「偏移量 + 十六进制 + 解析值」三栏，窄屏放不下 |
| 光标定位与编辑 | 改一个字段要挪很多屏，没有可视参考容易改错 |
| 撤销 | TUI 里做多级 undo 成本高，但不做就危险 |

**在用户给出显示方案前，不开始这两个。**

---

## 四、主包必须改的两处（绕不过）

### 4.1 协议加 Context

现状 `internal/packs/protocol.go`：

```go
type Request struct {
	Schema int
	Op     string
	Argv   []string
	Env    map[string]string
	Cwd    string   // os.Getwd()，主包启动目录
}
```

**实测证据**（2026-12-05 跑 examples/pack-hello 得到）：

```
收到请求：{"schema":1,"op":"invoke","argv":[],"env":{"TERM":"xterm-256color"},
         "cwd":"/data/data/com.termux/files/home"}
```

在文件管理器里导航到任何目录，`cwd` 都不变。

改为：

```go
type Request struct {
	// ...原有字段...
	Context *InvokeContext `json:"context,omitempty"`
}

type InvokeContext struct {
	Source   string   `json:"source"`             // "menu" / "files"
	Dir      string   `json:"dir,omitempty"`      // 文件管理器当前目录
	Selected []string `json:"selected,omitempty"` // 选中项绝对路径
	Multi    bool     `json:"multi,omitempty"`
}
```

`schema` 保持 1，指针 + `omitempty` 向后兼容。

### 4.2 文件管理器菜单加「扩展…」入口

光有字段不够。若只能在主菜单点扩展包，用户得手打路径。

**SPEC FM-07 改为 2 列 × 6 行：**

```
│  打开         详情       │
│  复制         剪切       │
│  粘贴         删除       │
│  重命名       多选       │
│  扩展…        位置       │
│  排序                    │
```

点「扩展…」→ 列出 `extra_menu: true` 的包（按 `accepts` 过滤当前文件后缀）：

```
┌──────────────────────────┐
│ 用扩展打开 a.apk         │
│ ──────────────────────── │
│  APK 信息                │
│  十六进制编辑            │
│  Smali 指令查询          │
│  文本对比                │
└──────────────────────────┘
```

### 4.3 manifest 加三个字段

```diff
 {
   "schema": 1,
   "name": "apk-tool",
   "display": "APK 工具",
   "version": "0.1.0",
   "entry": "bin/apk-tool",
+  "accepts": [".apk", ".apks"],
+  "accepts_kind": ["file", "dir"],
+  "extra_menu": true,
   "args": [],
   "timeout_sec": 30,
   "order": 100,
   "requires": []
 }
```

| 新字段 | 类型 | 默认 | 说明 |
|---|---|---|---|
| `accepts` | []string | `[]` = 全部 | 接受的扩展名（小写，含点）|
| `accepts_kind` | []string | `["file"]` | `file` / `dir` / `both` |
| `extra_menu` | bool | `false` | 是否出现在文件管理器「扩展…」菜单 |

向后兼容：三字段都有默认值，旧 manifest 不需改。

---

## 五、主包改造的验收清单

1. 旧的 `examples/pack-hello` 仍能跑（无 `context` 时不报错）
2. 从文件管理器选中 `a.apk` → 双击空格 → 扩展… → 显示声明了 `.apk` 的包
3. 选中「APK 工具」→ 该包收到 `context.dir` / `context.selected` 正确
4. 多选 3 个文件 → 扩展… → `context.multi=true` 且 `selected` 有 3 项
5. 在主菜单点同一个包 → `context.source="menu"`，`selected` 为空
6. 40 列下 2×6 菜单不越界
7. `go test ./...` 全绿

---

## 六、附加包管理必须在主包（2026-12-05 用户拍板）

> 我希望这个附加包它是可以被移除掉的，在其他里面会单独添加一个管理附加包的东西，
> 可以选择关停/打开或者删除附加包

### 6.1 为什么它不能做成附加包

我上一轮建议把「插件管理」做成 `plugin-mgr` 附加包。**这个建议错误，作废。**

理由是一个递归问题：

```
如果 plugin-mgr 是附加包，
那么删除 plugin-mgr 之后，谁来管理剩下的附加包？
如果 plugin-mgr 自己也是被管理对象，那它必须能管理自己（含禁用自己）。
```

更实际的问题：**被禁用的附加包不能出现在菜单里**，而「管理附加包」这个入口必须在任何附加包都被禁用时仍然可用。若它本身是附加包，一旦被禁用就再也打不开了。

结论：**附加包管理是机制的一部分，不是功能的一部分。**

### 6.2 新增铁律 P-02

P-01 说「主包只做最小集」。这条需要一个明确的例外：

> **P-02** 附加包的**发现、启用/停用、删除**三项能力**必须**在主包内实现，不得外包给任何附加包。
>
> 不属于 P-01 限制范围：它不是「增强功能」，是「机制本身」。

对应到菜单：在「其他」栏目里加一项 **`附加包管理`**。

### 6.3 「其他」栏目新顺序

```diff
  其他
    下载
    设置
+   附加包管理
    关于
    退出
```

### 6.4 三个操作

| 操作 | 行为 | 持久化位置 |
|---|---|---|
| 列表 | 显示已装附加包：display / name / version / 状态 / 来源（deb 或绿色）| 扫描 `packs/` 目录 |
| 关停 / 打开 | 切换单个包的启用状态 | **主包配置**（不碰包目录）|
| 删除 | 移除包 | 见 7.6 |

**列表必须显示的内容：**

```
附加包管理
› 示例附加包        hello        0.1.0   [启用]   绿色
  APK 工具          apk-tool     0.1.0   [停用]   deb
  文件扩展          filemanager-ext    0.2.1   [启用]   deb
EOF
↑↓ 移动  ⏎ 切换启用/停用  d 删除  esc 返回
```

### 6.5 关停/打开：为什么不碰包目录

三种可选方案：

| 方案 | 做法 | 问题 |
|---|---|---|
| A | 重命名目录 `pack` → `pack.disabled` | 包升级后目录名变回，状态丢失；且对 deb 管理的包重命名目录会让 dpkg 状态不一致 |
| B | 改 manifest 里的 `enabled` 字段 | manifest 属于包内容，主包改它等于改别人的包；升级就丢 |
| **C** | **主包配置记录禁用列表** | **推荐** |

选 C：

```json
// ~/.config/trux-toolbox/packs.json
{
  "disabled": ["apk-tool", "filemanager-ext"]
}
```

- 包目录、manifest 一个字节都不动
- 包升级、重装都不影响禁用状态
- 符合 PK-09（状态落用户可写目录，不写 `$PREFIX`）

`Scan()` 时先读这个文件，命中的包标记为 disabled：不进主菜单、不进「扩展…」菜单，但仍出现在「附加包管理」列表里（否则没法重新启用）。

### 6.6 删除：必须先判来源

这一条容易踩坑，必须处理：

**如果包是通过 deb 装的，直接 `rm -rf` 目录会导致 dpkg 状态不一致**——`pkg upgrade` 时它以为自己还装着，或者留下一个不存在的文件记录。

删除流程：

```
① 查 dpkg 归属
   读 $PREFIX/var/lib/dpkg/status，看有没有这个路径的 File 记录
   或者执行 dpkg -S "$PREFIX/share/trux-toolbox/packs/<name>"

② 有归属（deb 安装）
   → 提示「该附加包由 deb 包 trux-toolbox-plugin-xxx 管理」
   → 确认后执行 pkg uninstall trux-toolbox-plugin-xxx
   → 失败则回退为「仅移出列表」并提示手动处理

③ 无归属（绿色安装）
   → 直接 rm -rf "$PREFIX/share/trux-toolbox/packs/<name>"
   → 并从 packs.json 的 disabled 里移除该名字
```

**二次确认文案必须写清后果：**

```
删除附加包「APK 工具」？
这将执行 pkg uninstall trux-toolbox-plugin-apk-tool，
该包及其所有数据将被移除。
[ 删除 ]  [ 取消 ]
```

### 6.7 边界情况（必须处理，否则会坏）

| 情况 | 处理 |
|---|---|
| `packs/` 不存在 | 列表显示「尚未安装任何附加包」，不报错 |
| manifest 损坏（JSON 解析失败）| 列表显示该目录 + `* 清单损坏`，仍可从列表删除 |
| 包被删除时正在使用 | 不允许（TUI 单线程，删除时不在包内执行，天然安全）|
| `packs.json` 损坏 | 忽略并按「全部启用」处理，记日志，不阻断启动 |
| 删除后目录非空（有只读文件）| 报错并显示失败路径，不静默忽略 |
| 同名包重复（两个目录声明同一个 name）| 按 `order` 取第一个，另一个标 `* 重复` |

### 6.8 验收清单

1. 空 `packs/` 时进入「附加包管理」，显示「尚未安装任何附加包」，`Esc` 可退
2. 装了 `examples/pack-hello` 后，列表显示 `hello / 示例附加包 / 0.1.0 / [启用] / 绿色`
3. 按 `Enter` 停用 → 主菜单里「示例附加包」消失 → 再进管理列表仍能看到它（标记 `[停用]`）
4. 再按 `Enter` 启用 → 主菜单恢复
5. 停用后重启程序，状态保持（读的是 `~/.config/trux-toolbox/packs.json`）
6. 按 `d` 删除 → 二次确认 → 目录消失 → 列表少一项
7. 40 列下列表不越界
8. `go test ./...` 全绿

---

## 七、修订后的分包结果（2026-12-05 二次修正）

**修正原因（用户指出）：** 上一版我按「被处理文件类型」拆成 `apk-tool` / `dex-tool` / `axml-tool` / `sign-tool`，这是错的。这 20 项功能的**入口全部是「在文件管理器里选中文件后调用」**，功能域只有一个：**文件管理器扩展**。把处理对象当功能域，会造出一堆彼此孤立的包，而它们本该共用同一个文件选择与同一个入口。

因此：

| 包名 | display | 内容 |
|---|---|---|
| `filemanager-ext` | 文件扩展 | 十六进制、文本对比、Linux 脚本、翻译模式、播放音乐、APK 信息、Apks、安装包提取、Smali 指令查询、XML/AXml 编辑搜索、Dex 功能、Arsc 功能、Smali 转 Java、导入签名、APK 签名；**Dex 编辑器++ / Arsc 编辑器++（暂缓）** |
| `net-storage` | 网络存储 | FTP / SMB / WebDAV。**单独成包的唯一理由是依赖**：SMB/WebDAV 需要第三方库，不能让只想解压个 APK 的人连带装 SMB 客户端 |

**唯一例外 `net-storage` 的判定依据**：装 `filemanager-ext` 的人不需要它，装它的人（用网络存储）也基本都要 `filemanager-ext` 之外的独立界面。**不是功能域不同，是依赖不同。**

> ⚠️ 上一版的 `plugin-mgr` 也已不存在——它是主包的「其他 → 附加包管理」（P-02）。

## 八、可并行的工作（用户研究显示方案期间）

| 任务 | 依赖显示方案 | 是否动主包 |
|---|---|---|
| 协议加 `Context` 字段 | 否 | 是 |
| FM-07 菜单加「扩展…」 | 否 | 是 |
| manifest 加 `accepts` / `accepts_kind` / `extra_menu` | 否 | 是 |
| **附加包管理（列表/停用/删除）** | 否 | **是（P-02）** |
| `filemanager-ext` 的第一个功能（APK 信息）| 否 | 否 |
| Dex++ / Arsc++ | **是** | 否（暂缓）|

**结论**：这四项全在主包，已合成一份提示词 `prompts/MAIN-CHG-005.md`（写在**主包外**），只重新验收一次、只重打一次 deb。
