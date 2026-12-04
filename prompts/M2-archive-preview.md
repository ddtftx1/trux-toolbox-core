# M2 — 归档解压 + 预览服务器 + 编辑

> 前置：M1 已通过。
> 本轮把 M1 里的三个「M2 占位」换成真实实现。

---

## 你的任务

实现 `internal/archive`（7z / zip / rar / tar.gz 解压），预览服务器（`internal/files/preview.go`），以及 `$EDITOR` 跳转。

## 上下文（必须遵守）

- 需求：`docs/SPEC.md` 第 **5 节 AR-01..AR-06**、第 **6 节 PV-01..PV-05**、第 **7 节 ED-01..ED-03**。
- 环境：`docs/ENV.md` **E-02**（unzip 6.00 不保证 `-O`；包名是 `7zip` 不是 `p7zip`；`unrar` 7.3.2 可装；`tar` 1.35）。
- 铁律：`AGENTS.md` A-06（禁止静态链接 unRAR/7-Zip）、A-09（不自研编辑器）、A-11（不静默降级）。

## 可改文件白名单

```
internal/archive/**     (新建)
internal/files/**       (把 M2 占位替换为真实调用)
internal/ui/**          (可扩充)
internal/app/**         (接线)
docs/STATUS.md
```

---

## 具体要求

### 1. 格式识别（AR-01）

`internal/archive/detect.go`：

- 按**扩展名**识别（不嗅探 magic，手机端读大文件头没必要）：
  - `.7z` → 7z
  - `.zip` → zip
  - `.rar` → rar
  - `.tar.gz` / `.tgz` → targz
- 其他 → `Unknown`，`Enter` 时不进解压弹窗，走 FM-04 第 5 类。

### 2. zip：必须用 Go 原生（AR-02 / AR-03）

```go
// internal/archive/zip.go
// ExtractZip 用标准库解压，并处理中文名编码。
func ExtractZip(ctx context.Context, src, dst string, progress func(done, total int)) error
```

**编码处理（AR-03，这条最容易漏）**：

```go
// 伪代码，必须严格按此逻辑
isUTF8Flag := f.Flags&0x800 != 0     // 通用标志位第 11 位
name := f.Name
if !isUTF8Flag && !utf8.ValidString(name) {
    // 按 GBK 解码（用 golang.org/x/text/encoding/simplifiedchinese）
    if decoded, err := gbkDecoder.Bytes([]byte(name)); err == nil {
        name = string(decoded)
    }
}
```

- 用 `golang.org/x/text/encoding/simplifiedchinese`（**在 NG-09 白名单内**）。
- 必须防 zip slip：目标路径 `filepath.Clean` 后必须仍在 `dst` 下，否则跳过并记警告。
- 必须防 zip bomb：解压前检查 `UncompressedSize64` 总和 > 4GB 时提示确认。
- 权限：`f.Mode()` 为 0 时用 `0644`（目录 `0755`）。

### 3. 7z / rar / tar.gz：子进程（AR-04 / AR-05）

| 格式 | 命令 | 依赖包 |
|---|---|---|
| 7z | `7zz x -y -o<dst> <src>` | `7zip` |
| rar | `unrar x -y -o+ <src> <dst>/` | `unrar` |
| tar.gz | `tar -xzf <src> -C <dst>` | `tar`, `gzip` |

- **一律 `exec.CommandContext`**，继承 `ctx`（A-06 + C-03）。
- 启动前 `exec.LookPath` 检查；不存在 → 返回结构化错误 `ErrToolMissing{Tool, Pkg}`。
- UI 层收到 `ErrToolMissing` 显示 `* 缺少 7zz，请执行 pkg install 7zip`（AR-05）。
- stdout/stderr 逐行读取，喂给日志区（用户能看到进度）。

### 4. 解压 UI（AR-06）

`Enter` 归档文件 → 弹窗：

```
┌────────────────────────────────────┐
│ 解压 demo.zip 到当前目录？          │
│                                    │
│   [ 解压 ]      [ 取消 ]           │
└────────────────────────────────────┘
```

- `[解压]` → 先扫描目标同名冲突，有冲突弹覆盖确认
- 解压过程：进度条 + `已解压 k/N`，`Ctrl+C` 中断
- 中断后**保留已解压文件**（不自动回滚），但在完成提示里说明「已中断，部分文件已解压」
- 完成 → 刷新列表 + 提示 `已解压 N 个文件到 <dir>`

### 5. 预览服务器（PV-01..PV-05）

新建 `internal/files/preview.go`。

`Enter` 网页类文件 → 弹窗：

```
┌──────────────────────────────────────────┐
│ 打开 demo.html                           │
│                                          │
│  [ 启动本地服务器 ]  [ 编辑 ]  [ 取消 ]   │
└──────────────────────────────────────────┘
```

选「启动本地服务器」→ 进入预览屏（PV-02）：

```
┌──────────────────────────────────────────────┐
│ TruxToolbox v0.1.0             预览           │
├──────────────────────────────────────────────┤
│ 服务器日志（滚动，最近 100 行）               │
│ [19:01:02] serving /home/.../demo.html       │
│ [19:01:02] listening on 127.0.0.1:38471      │
│ [19:01:05] GET / 200                         │
│ ...                                          │
├──────────────────────────────────────────────┤
│ 关闭服务器？   [ 关闭 ]   [ 继续 ]            │
└──────────────────────────────────────────────┘
```

- 端口：`8000..65535` 随机，`net.Listen` 失败重试最多 10 次（PV-03）
- 只监听 `127.0.0.1`（不要 `0.0.0.0`，手机在公共 WiFi 上会暴露）
- 启动后 `exec.CommandContext(ctx, "termux-open", url)`，**TUI 必须先挂起**（`tea.ExecProcess` 或等价机制），否则用户看不到浏览器
- **PV-04 必须做到**：`Esc` / 选「关闭」/ 程序退出 / `SIGINT` 都要 `http.Server.Shutdown(ctx)` + `cancel()`
- 用 `t.Cleanup` 风格的守卫：`defer func(){ if srv != nil { srv.Shutdown(...) } }()`

### 6. 编辑（ED-01..ED-03）

文本类 `Enter` → **不再显示占位**，直接：

```go
editor := os.Getenv("EDITOR")
if editor == "" { editor = "nano" }
```

- 先 `exec.LookPath(editor)`；不存在 → 
  ```
  * 未找到编辑器 nano
    请执行：pkg install nano
    或设置环境变量 EDITOR=你的编辑器
  [ 确定 ]
  ```
- 存在 → `tea.ExecProcess` 挂起 TUI 执行，返回后**重新读取文件并刷新列表**
- 网页类文件的 `[编辑]` 按钮走同一路径

---

## 必须新增的测试

| 测试 | 覆盖 |
|---|---|
| `TestDetectFormat` | 6 种扩展名 + 无扩展名 + 大写扩展名 |
| `TestZipGBKFilename` | 构造一个 GBK 编码名 + 未置 UTF-8 标志的 zip，解出后文件名正确 |
| `TestZipSlipRejected` | 构造 `../../evil` 条目，断言被跳过且目标目录外无文件 |
| `TestZipBombGuard` | 构造 `UncompressedSize64` 超阈值，断言返回需要确认的错误 |
| `TestMissingToolError` | `7zz` 不存在时返回 `ErrToolMissing` 且 `Pkg == "7zip"` |
| `TestPreviewPortRetry` | 占用前 3 个随机端口，断言最终拿到可用端口 |
| `TestPreviewShutdown` | 启动后 `Shutdown`，断言端口可立即重新监听（不残留） |

zip 测试用 `archive/zip` 在 `t.TempDir()` 里现造，不要放二进制测试样本进仓库。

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
| 1 | 解一个含中文名的 zip | 文件名不乱码 |
| 2 | 解一个 7z | 成功；若未装 7zip 显示 `* 缺少 7zz，请执行 pkg install 7zip` |
| 3 | 解一个 rar | 同上，提示 `pkg install unrar` |
| 4 | 解一个 tar.gz | 成功 |
| 5 | 解压中断（Ctrl+C） | 提示已中断 + 部分文件保留 |
| 6 | 打开 .html 选「启动本地服务器」 | 日志出现 listening + GET，浏览器自动打开 |
| 7 | 预览屏选「关闭」 | 服务器停，端口释放（再开能复用） |
| 8 | 预览屏按 Esc 退出程序 | 进程表里无残留（`ps | grep` 验证） |
| 9 | 回车打开 .txt | 进 nano（或 $EDITOR），退出后回列表且文件已更新 |
| 10 | 卸载 nano 后再回车打开 .txt | 显示 `pkg install nano` 提示，不崩 |

## 完成定义

1. 上述 10 条真机清单全过。
2. 七个单测全部存在且通过。
3. `ps` 验证无残留 `python`/`http` 进程（PV-04）。
4. 无 `TODO` 未登记。

## 不要做的事

- 不要用外部 `unzip` 命令（AR-02 明确要求 Go 原生，因为 unzip 6.00 的 `-O` 不可靠）。
- 不要把 7z/rar/tar 的代码复制进仓库（A-06，只能调命令行）。
- 不要监听 `0.0.0.0`。
- 不要自研编辑器（A-09）。
- 不要顺手做 M3/M4 的东西。