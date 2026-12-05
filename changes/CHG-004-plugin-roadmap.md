# CHG-004：附加包路线图（主包功能收尾后）

> **⚠️ 本提案已部分作废（2026-12-05）。**
> 用户否决了 `plugin-termux` 这个命名与方向（名字覆盖整个终端，边界无限膨胀）。
> 新的架构方案见 **[CHG-005](CHG-005-filemanager-ext-architecture.md)**。
> 本文保留作为演进痕迹，其中「协议能力评估」与「两个真限制」两节仍然有效。

| 字段 | 值 |
|---|---|
| 状态 | 待拍板 |
| 涉及 docs | PACKAGING.md（协议扩展）、SPEC MM-01（附加包位置已知）|
| 涉及代码 | `internal/packs`、`internal/app/modulefactory.go` |

## 一、先把协议的真实能力说清楚（我逐行读码 + 实测确认）

### 能做（比我预期的强很多）

`internal/app/modulefactory.go:143` 用的是 **`tea.ExecProcess`**：

```go
return m, tea.ExecProcess(cmd, func(runErr error) tea.Msg { ... })
```

这意味著主包会 **挂起自己的 TUI，把真实终端交给附加包**。所以附加包：

| 能力 | 结论 |
|---|---|
| 写完整全屏 TUI（自己的 bubbletea 程序）| ✅ 可以 |
| 读键盘、多步交互、分页、确认框 | ✅ 可以 |
| 画进度条 / 实时刷新 | ✅ 可以 |
| 调系统命令（pkg install / 7zz / ffmpeg …）| ✅ 可以 |
| 有自己的配置目录 | ✅ 可以（~/.config/trux-plugin-<name>/）|
| 结束时返回结构化结果的什么 | 只能 `{ok, exit, error}` | ⚠️ 见下 |

### 不能做（两个真限制）

**限制 1：拿不到主包的文件管理器上下文**

`internal/packs/protocol.go:32`：

```go
type Request struct {
	Schema int               `json:"schema"`
	Op     string            `json:"op"`
	Argv   []string          `json:"argv"`
	Env    map[string]string `json:"env"`
	Cwd    string            `json:"cwd"`
}
```

只有这五个字段。`Cwd` 来自 `os.Getwd()`（**主包进程启动时的目录**），不是文件管理器当前浏览的目录。

**后果**：用户在文件管理器里导航到 `/sdcard/Download/某目录`、选中了 3 个文件，然后去主菜单点「压缩」附加包，**附加包完全不知道这两件事**。它只能从 `$HOME` 开始自己重新浏览。

这会让「压缩」「批量重命名」「APK 信息」这类包每个都要重新实现一遍文件浏览器，体验和工作量都是浪费。

**限制 2：结果行只有 ok/error**

```go
type Response struct {
	Schema int    `json:"schema"`
	OK     bool   `json:"ok"`
	Exit   int    `json:"exit"`
	Error  string `json:"error"`
}
```

主包拿到结果后只能做两件事：`ok=true` 静默返回，`ok=false` 弹错误屏。没法回传「我压缩好了 3 个文件，共 42 MB，输出到 xxx.zip」这种信息给主包展示。

**不过这条影响较小**：附加包自己画 TUI，结果直接画在自己屏幕上就行，用户能看到。只在想「回到主包后还显示结果」时才需要。

---

## 二、开工前必须先补的协议扩展（建议）

### 扩展 A：传入主包上下文

```diff
 type Request struct {
 	Schema int               `json:"schema"`
 	Op     string            `json:"op"`
 	Argv   []string          `json:"argv"`
 	Env    map[string]string `json:"env"`
 	Cwd    string            `json:"cwd"`
+	// Context 是主包当前界面状态，附加包可参考也可忽略（schema 1 向后兼容）。
+	Context *InvokeContext   `json:"context,omitempty"`
 }
+
+// InvokeContext 是主包传给附加包的界面上下文。
+type InvokeContext struct {
+	// Source 是调用来源："menu"（主菜单）或 "files"（文件管理器内）。
+	Source string `json:"source"`
+	// Dir 是源界面当前目录（仅 files 有）。
+	Dir string `json:"dir,omitempty"`
+	// Selected 是源界面选中的条目绝对路径（仅 files 有）。
+	Selected []string `json:"selected,omitempty"`
+	// Multi 表示当时是否处于多选模式。
+	Multi bool `json:"multi,omitempty"`
 }
```

**向后兼容**：`omitempty` + 指针，老附加包读到 `nil` 不受影响。`schema` 仍是 1。

### 扩展 B（可选）：结果行带上人可读的消息

```diff
 type Response struct {
 	Schema int    `json:"schema"`
 	OK     bool   `json:"ok"`
 	Exit   int    `json:"exit"`
 	Error  string `json:"error"`
+	Message string `json:"message,omitempty"`
 }
```

主包在 `ok=true` 且 `message` 非空时，把它作为 notice 显示一行（而不是静默返回）。

**这一条不急**，可以做第一批附加包时看实际需要再补。

---

## 三、首批附加包候选（按缺口大小排序）

我用「主包现在缺什么」而不是「能做什么」来排序。

| 优先级 | 包名 | 理由（主包为什么不该做 / 缺得多狠）| 难度 |
|---|---|---|---|
| **P0** | `trux-toolbox-plugin-search` 文件搜索 | **主包完全没有搜索功能**。目录一大就只能瞎翻。搜索是文件管理器的基础能力，但按 P-01 属「增强」|
| **P0** | `trux-toolbox-plugin-compress` 压缩 | SPEC AR-01 明写「rar 仅解不压」，且主包**连 zip 都不压**——只能解。压缩是归档功能的一半，缺得很明显 | 中 |
| **P1** | `trux-toolbox-plugin-rename` 批量重命名 | 主包只能单个重命名（在详情页里）。批量改名是高频需求 | 中 |
| **P1** | `trux-toolbox-plugin-apk` APK 信息 | 你搞逆向。看包名/版本/权限/签名/so 架构是常事，但主包按 NG-03 明确不做 APK 解析 | 中 |
| **P2** | `trux-toolbox-plugin-termux` Termux 环境 | P-01 明确划给附加包：存储授权引导、Termux:API 自检、包管理、编辑 termux.properties | 低 |
| **P2** | `trux-toolbox-plugin-diff` 文本比较 | 主包没有。改配置、比版本有用 | 中 |
| **P3** | `trux-toolbox-plugin-music` 音乐播放 | 主包 NG-03 明确不做。包一层 mpv 即可 | 低 |
| **P3** | `trux-toolbox-plugin-hash` 多算法校验 | 主包只做 SHA-256。但说实话价值不高，网上资源大多给 SHA-256 了 | 低 |

### 我的建议：先做 `search` + `compress`

理由：这两个是「主包明确没有 / 明确不做」且「用户天天会用」的组合。而且它们正好能验证协议扩展 A（都需要知道当前目录和选中文件）。

`termux` 包最简单，可以当第一个「练手包」验证整条链路（打包 → 安装 → 主菜单出现 → 调用 → 结果行）。

---

## 四、两种分包策略，需要你选

### 策略 A：一包一事（推荐）

```
plugin-search   → 只做搜索
plugin-compress → 只做压缩
plugin-rename   → 只做批量重命名
```

| 优点 | 缺点 |
|---|---|
| 装哪个用哪个，不装不占空间 | 包数量多，每个都要单独发版 |
| 单个包代码量小，好审 | 用户要装好几个 |
| 失败隔离：一个包崩了不影响别的 | |

### 策略 B：按域合并

```
plugin-files  → 搜索 + 压缩 + 批量重命名 + 属性编辑
plugin-music  → 播放 + 标签
plugin-ai     → AI 相关
```

| 优点 | 缺点 |
|---|---|
| 包数量少，安装简单 | 单个包很大，一个功能崩全崩 |
| 共享文件浏览器等公共代码 | 用户为了搜索要装一整个「文件套件」|

**我倾向 A**，但有个折中：

### 策略 C：A + 一个公共库包

把「附加包用的文件浏览器 / TUI 组件 / 上下文解析」抽成一个 **Go 模块**（不是 deb 包），各附加包 `go get` 引用。这样既保持一包一事，又不重复写文件浏览器。

```
trux-toolbox-plugin-lib   （Go module，不发行 deb）
  ├── browser/   文件选择器（复用主包 FM-15 的交互逻辑）
  ├── ui/        框线、进度条、按键提示
  └── ctx/       解析 Request.Context
```

**这是我最推荐的。** 但代价是要多维护一个仓库。

---

## 五、推荐执行顺序（2026-12-05 定）

### 我的推荐：先做 `plugin-termux`，**暂时不动协议扩展**

两条路线对比：

| 路线 | 步骤 | 代价 |
|---|---|---|
| 路线 A（先改主包）| 补协议扩展 → 重新验收主包 → 发版 → 做 search | 主包要重走一遍验收、重新打 deb、用户重装 |
| **路线 B（先做包）** | 做 `plugin-termux` → 打通链路 → 再补协议 → 做 search | 主包这一轮零改动，零回归风险 |

**推荐路线 B。三条理由：**

1. **主包刚验收完，不要动它。** 12 包 509 测试全绿、真机逐屏验过，这是一次难得的干净状态。改协议要重走验收，收益（几个字段）不抵成本。
2. **`plugin-termux` 不需要协议扩展。** 它只查环境（存储授权、Termux:API、常用工具），不碰文件，用现有的 `cwd` 就够。
3. **它验证的是「链路」，不是「功能」。** 做完这个包，你就打通了 `独立仓库 → GitHub Actions → deb → 安装 → 主菜单出现 → 运行 → 结果行` 整条路。后面每个包都是复制这个模板改业务逻辑，边际成本骤降。

### 完整顺序

```
第 1 步  plugin-termux        零依赖，打通打包链路，当天可出成果
第 2 步  协议扩展（改主包）   此时已有模板，改完只需各包适配
第 3 步  plugin-search        第一个需要上下文的功能包
第 4 步  plugin-compress      同上，且要 7zz/unrar（已装）
第 5 步  plugin-batch-rename  复用 search 的文件选择器
```

### `plugin-termux` 的具体范围（我建议的最小集）

| 功能 | 做法 | 为什么归附加包 |
|---|---|---|
| 存储授权检查 | 查 `~/storage` 是否存在；缺失时给出 `termux-setup-storage` 命令并可选复制到剪贴板 | P-01 划出 |
| Termux:API 自检 | 逐个探测 `termux-open` / `termux-clipboard-set` / `termux-toast` / `termux-battery-status` | P-01 划出 |
| 常用工具检查 | `7zz` `unrar` `nano` `git` `python` 存在性；缺失时显示 `pkg install <包>` | P-01 划出 |
| 一键补装 | 用户确认后执行 `pkg install`，实时显示输出 | P-01 划出 |

**不做**：编辑 `termux.properties`（需要读写用户配置，风险高，且 `nano` 已能做）、主题配置、字体配置。

### 为什么它是好的练手包

- **无状态**：不需要记用户选择，不需要配置文件（省掉 PK-09 那一整套）
- **无文件操作**：不需要协议扩展
- **有真实价值**：你换设备、重装 Termux 后第一时间就会想跑一次
- **有交互**：要画列表、要确认框，能干到 TUI 该有的东西

---

## 六、需要你拍板的 4 件事

| # | 问题 | 我的建议 |
|---|---|---|
| 1 | 先做哪个包？ | **`plugin-termux`**（见上）|
| 2 | 分包策略选 A / B / C？ | **C**（一包一事 + 公共 Go 模块，但公共模块等第 2 个包再做，第 1 个包直接内联）|
| 3 | 是否先补协议扩展（传上下文）？ | **不先做**。等 `plugin-termux` 打通链路后再做 |
| 4 | 附加包的语言必须是 Go 吗？ | 否。但全屏 TUI 用 Go + bubbletea 最省事，与主包一致 |

### 关于策略 C 的修正

第 1 个包**不要**先建公共模块仓库。理由：只有一个包时公共模块是空壳，等第 2 个包出现重复代码再抽取，那时候才知道该抽什么。

所以：`plugin-termux` 单仓库自包含，代码内联。

## 七、附加包仓库的骨架

```
trux-toolbox-plugin-hello/            ← 模板仓库，供复制
├── README.md
├── LICENSE
├── go.mod
├── cmd/hello/main.go                 ← 入口，读 stdin JSON，输出结果行
├── scripts/build-deb.sh              ← 复用主包的打包脚本
├── .github/workflows/build-deb.yml
└── pkgroot/                          ← 目录结构同主包
    └── data/data/com.termux/files/usr/share/trux-toolbox/packs/hello/
        ├── manifest.json
        └── bin/hello
```

**关键约束**（同主包）：

- deb 路径必须 `./data/data/com.termux/files/usr/...`
- `Architecture: aarch64`
- `dpkg-deb -Zxz --root-owner-group`
- 可执行文件 `0755`
- **不得写 `$PREFIX`**（配置落 `~/.config/trux-plugin-<name>/`）

## 八、一个必须先确认的细节

附加包的 `name` 字段正则：`^[a-z][a-z0-9-]{1,31}$`。

所以：

- `search` ✓
- `compress` ✓
- `apk-info` ✓（有连字符，24 字符内）
- `batch-rename` ✓

但**中文不行**。`display` 字段可以写中文（`"display": "文件搜索"`）。

---

## 九、下一步

你定完上面 4 件事，我做两件事：

1. 写 `docs/PACKAGING.md` 的协议扩展章节（A-13，需你授权）
2. 写 `prompts/PLUGIN-01-hello.md`——一个能直接投喂的「做第一个附加包模板」提示词

然后才是各个具体附加包的提示词。
