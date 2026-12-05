# CHG-007：缺工具代装（仅主包）

| 字段 | 值 |
|---|---|
| 编号 | CHG-007 |
| 日期 | 2026-12-05 |
| 状态 | **已拍板** |
| 范围 | **仅主包**。扩展归档格式 / 扩展校验算法 / 本地存储均属附加包 `filemanager-ext` |
| 影响 | `internal/archive`（仅 AR-05 行为） |

## 一、拆分结果（用户 2026-12-05 19:38 最终确认）

| 内容 | 归属 |
|---|---|
| 解压/压缩：仅 zip / tar.gz / 7z / rar（rar 仅解） | 主包 |
| **缺工具 → 帮用户直接执行安装** | 主包 |
| VF 仅 SHA-256 | 主包 |
| 扩展归档格式（tar.bz2/xz/zst、单文件、cab/iso…） | 附加包 |
| 扩展校验算法（MD5/SHA-1/SHA-512） | 附加包 |
| 本地存储（termux-saf-*） | 附加包 |

## 二、本次唯一的主包改动：AR-05 代装

现状：缺工具只显示一行 `pkg install xxx` 提示，用户得自己去终端输。

改成：

1. 缺工具的格式项灰显 `* 缺少 7zz，按 Enter 安装`
2. `Enter` → `将执行 pkg install -y 7zip，继续？` `y/n`
3. `y` → **实际执行**，stdout+stderr 合流实时刷到结果区
4. 成功 → 重查 `LookPath` → **回原屏继续原操作**（不退出流程）
5. 失败 → 显示 stderr 末 5 行 + 可复制完整命令
6. 超时 300s，`Esc` 可中断（中断后回原屏）
7. `pkg` 不在 PATH → `非 Termux 环境，无法自动安装`

包名映射：`7zz`→`7zip`、`unrar`→`unrar`。

## 三、实现要点

1. 新增 `internal/pkgmgr`：`Install(ctx, pkg string, out io.Writer) error`
   - 命令固定 `pkg install -y <pkg>`
   - `stdout` 与 `stderr` 合流（Termux 的 pkg 把进度写 stderr）
2. 界面侧：灰显项在确认后调 `pkgmgr.Install`，结果区显示输出；完成后 `Refresh()` 重查依赖
3. **必须可测试**：注入 fake 命令，不得直接在测试里跑真实 pkg

## 四、验收

| # | 用例 | 期望 |
|---|---|---|
| 1 | 压缩格式屏 | 只有 zip / tar.gz / 7z（无 rar、无 tar.bz2） |
| 2 | 解压 .tar.bz2 | 提示「该格式需要「文件扩展」附加包」+ 退回 / 换文件 |
| 3 | `mv $PREFIX/bin/7zz /tmp/` 后选 7z | 显示 `* 缺少 7zz，按 Enter 安装` |
| 4 | Enter 后选 n | 不执行任何命令 |
| 5 | Enter 后选 y | 真实执行，看得到 pkg 输出 |
| 6 | 装完 | 不退出流程，能直接压/解 |
| 7 | 断网安装 | 失败 → 末 5 行 + 可复制命令 |
| 8 | VF | 仍是单算法 SHA-256，无算法选择屏 |
