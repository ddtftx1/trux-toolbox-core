# 示例附加包 pack-hello

这是 TruxToolbox 附加包机制的 Hello 示例（SPEC PK-06），只演示协议，不实现真实功能。

## 安装

```sh
cp -r examples/pack-hello "$PREFIX/share/trux-toolbox/packs/"
```

安装后目录应为：

```
$PREFIX/share/trux-toolbox/packs/pack-hello/
├── manifest.json
├── bin/hello
└── README.md
```

注意：主包按 `manifest.json` 里的 `name` 识别包，目录名不参与校验；示例目录名是
`pack-hello`，`name` 是 `hello`。

也可以给本仓库里的目录建软链，改代码后立即生效（主包扫描允许指向目录的软链）：

```sh
ln -s "$(pwd)/examples/pack-hello" "$PREFIX/share/trux-toolbox/packs/pack-hello"
```

卸载：删除上面的目录（或软链）后重启 TruxToolbox。

## manifest.json

字段含义见 `docs/PACKAGING.md` 第 4 节。本示例只用了必填字段加默认值：

| 字段 | 值 | 说明 |
|---|---|---|
| `schema` | `1` | 固定值，不匹配主包会跳过并记录原因 |
| `name` | `hello` | `^[a-z][a-z0-9-]{1,31}$` |
| `display` | `示例附加包` | 主菜单显示名 |
| `version` | `0.1.0` | 语义化版本 |
| `entry` | `bin/hello` | 相对包目录、不得含 `..`、必须存在且可执行（权限 0755） |
| `args` | `[]` | 启动参数 |
| `timeout_sec` | `30` | 超时秒数，缺省 30 |
| `order` | `100` | 主菜单排序，升序，缺省 100 |
| `requires` | `[]` | 依赖的外部命令；缺失时该项灰显，不阻止其他包 |
| `accepts` | （省略） | 接受的扩展名（小写带点）；空 = 不进文件管理器「扩展…」菜单 |
| `accepts_kind` | （省略） | `file`（缺省）或 `dir`；目录包匹配目录名后缀 |
| `extra_menu` | `true` | 在主菜单一级追加独立入口（PK-08） |
| `summary` | `演示附加包的骨架示例` | 「附加包管理」列表第 2 行的一句话用途（PN-01） |

本示例只声明了 `extra_menu: true`，因此只从主菜单进入，不参与文件管理器的
「扩展…」菜单。

## 协议要求（JSON over stdio）

主包启动附加包时：

1. 子进程的 stdin 会收到**一行**请求 JSON，随后立即 EOF：

   ```json
   {"schema":1,"op":"invoke","argv":["--flag"],"env":{"TERM":"xterm-256color"},"cwd":"/data/data/com.termux/files/home"}
   ```

   从文件管理器「扩展…」进入时还会带界面上下文（从主菜单进入时 `context` 整体
   缺席，旧主包也不发该字段）：

   ```json
   {"schema":1,"op":"invoke","argv":[],"env":{},"cwd":"/data/data/com.termux/files/home","context":{"source":"fm","dir":"/sdcard/Download","selected":["/sdcard/Download/a.csv"],"multi":false}}
   ```

   `context` 是可选的：需要知道「用户选中了什么」的包**必须**读它，不能读 `cwd`
   （`cwd` 固定是主包启动目录，不随文件管理器导航变化）；读不到时按「从主菜单
   进入、无选中文件」降级处理。`schema` 仍是 `1`，不因新增可选字段而升版本。

2. 子进程的 stdout/stderr 会转发到终端，可以自由输出 ANSI 内容；但它们是**管道**
   （`isatty` 为假），需要交互的附加包应自行打开 `/dev/tty`。
3. 子进程**必须在退出前把响应 JSON 作为最后一行输出**：

   ```json
   {"schema":1,"ok":true,"exit":0}
   ```

   失败时：

   ```json
   {"schema":1,"ok":false,"exit":1,"error":"invalid uuid"}
   ```

4. 主包默认 30 秒超时，超时先发 `SIGTERM`，5 秒后发 `SIGKILL`。
5. 非 0 退出且没有结果行视为崩溃，主包会显示错误屏，并带 stderr 尾部 20 行。
6. stdout/stderr 只保留尾部（单路上限 4 MiB）；超出时错误屏会显示「输出已截断」。

`bin/hello` 就是一个最小实现：`read -r req` 读请求 → 打印演示文本 → 最后一行输出结果 JSON。

**注意它不是交互式程序**：stdin 只有一行请求，读完后立即 EOF，因此不能再用
`read` 等待用户按回车——第二次 `read` 会立刻返回 EOF（若脚本开了 `set -e` 还会直接
退出且不输出结果行）。示例去掉等待，直接输出结果行。
