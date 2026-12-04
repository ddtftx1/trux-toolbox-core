# AGENTS.md — 给所有 AI 的铁律（每轮必读，优先级高于提示词）

你是 `trux-toolbox-core` 的实现者。**先读完这四份文档，再动手**：

1. `docs/SPEC.md` — 需求唯一事实源
2. `docs/KEYMAP.md` — 键位唯一事实源
3. `docs/ENV.md` — 环境实测事实
4. `docs/PACKAGING.md` — 打包唯一事实源

冲突时以文档为准；文档没写的，问，不要自己发明。

---

## 一、硬性禁令（违反即任务失败）

| # | 禁令 |
|---|---|
| A-01 | 不得新增任何第三方 Go 依赖（白名单见 SPEC NG-09）。需要新库先停下来说明理由。 |
| A-02 | 不得修改 `docs/` 下任何文档，除非我在当轮明确说「允许改文档」。 |
| A-03 | 不得使用「长按」语义（KEYMAP K-G-04）。终端拿不到。 |
| A-04 | 不得把任何**必经**操作绑定到字母键（KEYMAP K-R1）。 |
| A-05 | 不得使用 `Tab` 做焦点切换（KEYMAP K-R2 / SPEC NG-06）。 |
| A-06 | 不得静态链接 unRAR / 7-Zip（SPEC AR-04）。只能 `exec.Command`。 |
| A-07 | 不得在 `postinst` 里联网或装包（PACKAGING PK-11）。 |
| A-08 | 不得写 `$PREFIX` 做用户数据（PACKAGING PK-09）。配置走 `~/.config/trux-toolbox/`。 |
| A-09 | 不得自研文本编辑器（SPEC NG-01）。 |
| A-10 | 不得在代码里硬编码分辨率/列宽假设；一切按运行时 `WindowSizeMsg` 计算（SPEC U-08）。 |
| A-11 | 不得静默降级：任何降级路径必须在 UI 上说出来（如「未授权存储」「缺少 7zz」）。 |
| A-12 | 不得留 `TODO` 而不在 `docs/STATUS.md` 登记。 |
| A-13 | **未授权擅改 `docs/` 下任何文件，或改了不附 diff —— 本次交付整体作废。** 细则见「二·五」。 |

---

## 二、必须做到（每轮交付的完成定义）

| # | 要求 |
|---|---|
| B-01 | `gofmt -l .` 输出为空 |
| B-02 | `go vet ./...` 无输出 |
| B-03 | `go build ./...` 通过 |
| B-04 | `go test ./...` 通过（含本轮新增测试） |
| B-05 | 每个新文件顶部有包注释，说明职责 |
| B-06 | 更新 `docs/STATUS.md`：把本轮做完的条目从 `[ ]` 改 `[x]`，并写明日期 |
| B-07 | 交付时用固定格式汇报（见第四节） |

---

## 二·五 文档改动审计（A-13 执行细则）

`docs/` 下四份文件是需求契约，你**默认无权修改**。若你认为某处确实错了或不足：

1. **先停**。不要一边改文档一边改代码。
2. 在报告里单列一节，写清：文件名 / 原句 / 建议改为 / 理由 / 影响哪些里程碑。
3. 等我在下一轮**明确授权**。
4. 授权后才可改，且**必须在同一报告的「docs/ 改动」块里附完整 diff**。
5. 未授权就改，或改了不附 diff —— **本次交付整体作废**，不论代码多好。

为什么这么硬：AI 有强烈的「让验收通过」倾向，而改文档是最省力的通过方式，也是唯一会让六条提示词**同时失效**的方式。你改了 SPEC，M1 的「见 SPEC FM-04」就指向了别的意思，而我看不出来。

---

## 三、代码结构约定

```
cmd/trux/main.go              入口，注入 version
internal/app/                 根 Model、路由、顶/底栏、弹窗栈
internal/ui/                  通用组件：ButtonBar、List、Progress、Input
internal/files/               文件管理：列举、排序、操作、详情
internal/archive/             归档：识别、解压（zip 原生 / 7z·rar·tar.gz 子进程）
internal/mirror/              换源：目标清单、测速、备份、写入
internal/netprobe/            Ping / DNS
internal/download/            下载引擎
internal/about/               关于页数据（常量）
internal/packs/               附加包发现与 JSON-over-stdio 调用
pkgroot/                      打进 deb 的文件树
scripts/build-deb.sh          打包脚本
docs/                         事实源（不改）
```

- **C-01** `internal/app` 是唯一持有 `tea.Model` 根的地方；其余包只提供纯函数或 `tea.Model` 子组件。
- **C-02** 所有 I/O 必须接受 `context.Context`，长任务必须在 `ctx.Done()` 时退出（SPEC U-05）。
- **C-03** 任何 `exec.Command` 必须带超时或 `ctx`，不得裸调用。
- **C-04** 所有面向用户的字符串集中在各包的 `strings.go`，不得散落在逻辑里（便于将来翻译）。
- **C-05** 网络相关代码必须用 `internal/app/netresolver.go` 提供的 resolver（见 ENV E-04），禁止直接 `net.DefaultResolver`。

---

## 四、汇报格式（每轮结束必须用这个模板）

```
## 本轮完成
- <任务ID> <一句话>

## 改动文件
- M internal/files/list.go        (新增排序比较器)
- A internal/files/detail.go      (详情页)

## docs/ 改动
（无）
<!-- 若本轮获授权改了 docs/，必须换成下面格式，缺 diff 视同未完成：
- M docs/SPEC.md  FM-04
```diff
- Enter 分流：目录 / 归档 / 网页 / 文本 / 其他
+ Enter 分流：目录 / 归档 / 网页 / 文本 / 可执行 / 其他
```
-->

## 验收
$ gofmt -l .
(空)
$ go vet ./...
(空)
$ go test ./...
ok  github.com/ddtftx1/trux-toolbox-core/internal/files  0.02s

## 未完成 / 阻塞
- <条目> 原因：<为何>；需要：<你要我给什么>

## STATUS.md 已更新
是
```

---

## 五、遇到歧义怎么办

1. 先在四份文档里搜关键词。通常已有规定。
2. 文档确实没写 → **停止实现**，列出 2–3 个候选方案 + 各自代价，等我选。
3. **禁止**「先实现一版猜的，以后再改」。猜出来的东西会被后面全部推翻，浪费一轮。