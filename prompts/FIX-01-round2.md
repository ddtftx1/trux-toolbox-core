# FIX-01 — 修 15 条缺陷 + 实现 3 份需求变更

> 前置：M0–M5 已完成，`go test ./...` 当前全绿。
> 本轮**不改需求事实源**的地方一律不对；`docs/` 已于 2026-12-05 更新完毕，**不得再改**。

## −0 先读这几份（按顺序，不要跳）

1. `AGENTS.md` — 13 条禁令 + 7 条完成定义
2. `docs/SPEC.md` — 重点读 P-01、U-04、U-04a、MM-01、FM-04a～d、FM-07、FM-15、VF、XD
3. `docs/KEYMAP.md` — 重点读 K-FM（已重写）、K-VF/K-XD（新增）
4. `docs/CHANGELOG-SPEC.md` — 本轮 SPEC 改了哪 11 处
5. `bugs/BUG-010` ～ `BUG-015` — 6 条待修缺陷
6. `changes/CHG-001` ～ `CHG-003` — 3 份已拍板变更

## 一、P0：先修这个，不修其他都是白做

### BUG-010 静态二进制读不到 CA 证书

**现象**：真机上下载任意 `https://` 全部失败（`x509: certificate signed by unknown authority`），但同一 URL 用 `curl` 能通。

**根因**：Termux 的 `/etc` 指向 `/system/etc`，其中无 `ssl/certs`；真实 CA 在 `$PREFIX/etc/tls/cert.pem`。CGO disabled 的静态二进制不经过动态链接器，拿不到路径重定向。

**做法**：

1. 新建 `internal/netcert/netcert.go`，实现 `Pool() *x509.CertPool` 与 `TLSConfig() *tls.Config`。候选路径依次为：`$SSL_CERT_FILE` → `$PREFIX/etc/tls/cert.pem` → `$PREFIX/etc/ssl/certs/ca-certificates.crt` → `/etc/ssl/certs/ca-certificates.crt`。
2. 三处 `&http.Transport{}` 全部加 `TLSClientConfig: netcert.TLSConfig()`：
   - `internal/download/client.go`
   - `internal/mirror/synctime.go`
   - `internal/netprobe/dns.go`（DoH）
3. **必须加测试**：用 `httptest.NewTLSServer` + 自签 CA 注入 `RootCAs`，断言能连通。现有测试全是明文 HTTP，因此永远测不到这条。

**验收**（必须在真机验，proot 里测不出来）：

```sh
# 1. TUI 里下载这个 URL，能看到 200 且文件落盘
https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main/dists/stable/Release
# 2. 换源页 ≥80 列能看到「同步时间」列有值
# 3. DNS → 传输切 DoH → 能解析 example.com
```

## 二、P1：文件管理器重构（CHG-002 + BUG-012 + BUG-013）

### 1. 删掉底部按钮栏，改成 2 列网格操作菜单

按 `docs/SPEC.md` FM-07 与 `docs/KEYMAP.md` K-FM-02 实现。

要点：

- 文件项上 10 项 2 列 × 5 行：`打开` `详情` / `复制` `剪切` / `粘贴` `删除` / `重命名` `多选` / `位置` `排序`
- `../` 上 5 项 2 列 × 3 行：`粘贴` `新建` / `多选` `位置` / `排序`
- 菜单内 `←→` 切列、`↑↓` 移行，越界不移动不绕回
- 窄屏 < 40 列退化为单列纵向列表
- 双击空格仍走 250ms 计时器（`tea.Tick`），超时无动作
- 多选模式 `q` 退出

**必须删干净**：`Model.buttons`、`Model.button`、`focusButtons`、`triggerButton`、`renderButtons`、`handleListKey` 里的按钮栏分支。删完执行：

```sh
grep -rn 'focusButtons\|renderButtons\|m\.buttons' internal/files/   # 必须无输出
```

### 2. BUG-013：修文件类型判定

按 SPEC FM-04a～d 实现，三层都要改：

1. **FUSE 假 +x**：`/storage`、`/sdcard` 路径下忽略 `mode&0111`；其他路径用内容判据（ELF magic `\x7fELF` 或 `#!`）。
2. **后缀白名单**：文本表扩充到 FM-04c 全表（含 `.csv` `.tsv` `.sql` 等）；新增图片/音频/视频/文档/镜像/字体六张表（FM-04d）。
3. **图标**：新增 `p` `m` `v` `b` `i` `f` 六个单列宽 ASCII 字符。

**注意**：嗅探文件头会多一次 `open`，只在「白名单都没命中」时才做，不要对每个文件都嗅。

**验证**（真机）：

```sh
# 共享存储里这两个文件应该是普通图标而不是 *
ls -l /sdcard/Download/*.csv /sdcard/Download/*.img
# $PREFIX/bin 里的真实二进制仍应是 *
ls -l $PREFIX/bin/go
```

## 三、P1：主菜单两级重构（CHG-001 + CHG-003）

按 SPEC MM-01～05 与 KEYMAP K-MM 实现。

```
一级：文件 / 网络类 / Termux 配置 / 其他
二级：
  文件        → 文件管理器 / 校验文件 / 解压缩文件
  网络类      → 网络Ping / 网络DNS解析        ← 不加空格
  Termux配置  → 换源
  其他        → 下载 / 设置 / 关于 / 退出
```

要点：

- 一级 `Esc` 弹退出确认；二级 `Esc` 返回一级
- 附加包追加到一级末尾，作为独立栏目
- **「Termux 配置」只放换源**，不得自行添加存储授权/API 检查/包管理（P-01）

## 四、新模块：校验文件（SPEC VF）+ 解压缩文件（SPEC XD）

### 共用：文件选择器（SPEC FM-15）

给 `files.Model` 加一个「选择模式」（建议用 opts 字段而不是新 screen，方便复用全部导航逻辑）：

- 顶栏右侧显示 `选择文件 <当前路径>`
- `Enter` 在**文件**上 = 选中并返回路径；在**目录**上 = 进入（不变）
- `Esc` = 取消并返回调用方

### VF（校验文件）

```
选择方式 → 输入路径 / 文件管理器选择 → 结果页
```

- 算法只有 SHA-256，复用 `internal/files` 现有实现
- 结果页：文件 / 大小 / SHA-256（按宽度折行，不截断）/ 耗时
- 按钮：`复制哈希` / `再校验一次` / `返回`
- 大文件 `Ctrl+C` 可中断

### XD（解压缩文件）

```
选择压缩包 → 选解压目标（默认同名子目录）→ 执行
```

- 非压缩包时提示「不是主包支持的压缩格式」+ `重新选择` / `返回`
- 复用 `internal/archive` 与现有解压弹窗，**不要重写解压引擎**

## 五、P3：三个视觉修复

| 编号 | 修法 |
|---|---|
| BUG-014 | `ui.Input.ViewWithPlaceholder` 改为 `Faint` 降亮度 **且保留光标** |
| BUG-015 | `* ` 前缀用 `lipgloss.Color("9")` 红，文字仍灰；**先截断再着色** |
| CHG-003 视觉 | 顶栏项目名亮蓝 12、右侧上下文青 14、底栏按键名黄 11、说明灰 |

**警告**：底栏拆成「彩色按键 + 灰色说明」后，`ui.FitHints` 的丢尾逻辑会因为 ANSI 序列算错宽度。**必须先截断后着色**。M0 复审时 about/buttonbar 就因为先着色后截断返工过一次。

## 六、顺手修

| 编号 | 修法 |
|---|---|
| BUG-011 | `internal/mirror/model.go:1342` 删掉 `content = append(content, confirmBackupLabel)` 那一行（auto 分支重复）|

## 七、不要做的事

- **不要改 `docs/` 下任何文件**（已更新完，A-13）
- 不要加 MD5 / SHA-1（SPEC VF-03）
- 不要给「Termux 配置」加新功能（P-01）
- 不要保留按钮栏代码做「兼容」
- 不要用 `Tab` 做焦点切换
- 不要用字母键作为必达路径（`q` 只用于退多选，是加速器）

## 八、验收清单

每项都要在**真机**确认过，不能只看测试绿：

```sh
gofmt -l .              # 空
go vet ./...            # 空
go test ./...           # 全绿
go test -race ./...     # 全绿
```

功能验证：

1. [ ] 主菜单 4 个栏目，二级项正确，`网络DNS解析` 无空格
2. [ ] 文件管理器无底部按钮栏
3. [ ] 文件项双击空格 → 2 列 10 项菜单
4. [ ] `../` 双击空格 → 2 列 5 项菜单
5. [ ] 菜单内四向导航正常，边界不绕回
6. [ ] 多选 → `空格` 切换 → `q` 退出
7. [ ] `.csv` `.img` 在共享存储里不再显示 `*`
8. [ ] `$PREFIX/bin` 里真实二进制仍显示 `*`
9. [ ] HTTPS 下载成功（BUG-010）
10. [ ] 换源页同步时间列有值
11. [ ] 下载新增输入框：暗色 + 有光标
12. [ ] 换源页不可用项：红色星号 + 灰色文字
13. [ ] 校验文件：选文件两种方式都能用，SHA-256 与 `sha256sum` 一致
14. [ ] 解压缩文件：选非压缩包时提示并可重选
15. [ ] 40 列下所有屏不折行、不越界

## 九、交付时提交这些东西

1. 改动文件清单
2. `gofmt` / `vet` / `test` / `test -race` 的**原始终端输出**
3. 「未完成 / 受阻」段：哪些没做、为什么、需要什么
4. **真机截图**：主菜单两级、文件管理器双击菜单（文件项与 `../` 各一张）、校验结果页
5. 确认 `docs/` 零改动（`git status docs/` 应为空）
