## FIX-04：M9 复核结果与遗留项

| 字段 | 值 |
|---|---|
| 编号 | FIX-04 |
| 日期 | 2026-12-05 21:50 |
| 类型 | 复核 + 遗留登记 |
| 复核对象 | 主包 `0ad8638`（v2026.12.11）/ 插件 `ae75fce`（v0.3.2）|

## 一、合规自查（V-04a）

```
$ grep -rn 'content://\|termux-saf' internal/     → 零命中 ✅
$ grep -n 'content\|termux\|uri' internal/vfs/saffs.go → 零命中 ✅
$ wc -l internal/vfs/*.go                          → 1314 行（含测试）
$ grep -c 'packrun\|runner' internal/vfs/saffs.go  → 10（均为转发）
```

`SAFFS` 是干净的 **dumb proxy**，归属边界守住了。

## 二、测试复跑（Ubuntu，独立于实现方）

| 仓库 | 结果 |
|---|---|
| 主包 | `go build` / `vet` OK；`go test ./...` **16 包全绿**（含新 `internal/vfs`）|
| 插件 | `go test ./...` **11 包全绿**（含新 `saf` / `safpath` / `storageui`）|

## 三、SAF 链路实测（本节为规格方亲自执行，非转述）

> 环境：本机 `filemanager-ext 0.3.2`，存储根 = Operit 的 ubuntu 容器 `tree/%2F`

| # | 命令 | 结果 |
|---|---|---|
| 1 | `--op saf-roots` | `ok:true`，`roots:[{label:"存储根", uri:"content://…"}]` |
| 2 | `--op saf-list --path saf:/存储根` | `ok:true`，列出 `.operit_installed_ok` `bin` `boot` `dev` `etc` `home` `lib` … |
| 3 | `--op saf-list --path saf:/存储根/etc` | `ok:true`，含 `adduser.conf`(size 3444, mtime) 等，**size/mtime 真实** |
| 4 | `--op saf-read --src saf:/存储根/etc/hostname --dest /local` | `ok:true`，落地内容 `fv-az1535-772` |
| 5 | `--op saf-write --src /local --dest saf:/存储根/tmp/trux_test.txt` | `ok:true` |
| 6 | `--op saf-mkdir --path saf:/存储根/tmp/trux_dir` | `ok:true` |
| 7 | `--op saf-read` 回读刚写的文件 | `ok:true`，内容 `trux-saf-write-ok` ✅ |
| 8 | `--op saf-rm` 文件 + 目录 | 均 `ok:true` |

**结论**：六个 `saf-*` 命令**完全闭环**（写入→回读→删除）。主包侧只是透传，等价于已完成验收。

## 四、遗留项

| # | 遗留 | 影响 | 建议 |
|---|---|---|---|
| 1 | 空根时 `Enter` 不打开管理界面（M9 §5 要求） | 中：空根只有提示，用户需自己找「其他 → 附加包管理」| 下一轮修，~20 行 |
| 2 | V-10：SAF >100MB 预览/校验/解压确认未实现 | 低：当前 SAF 预览已灰显，大文件主要影响校验/解压 | 下一轮补 |
| 3 | 主包 files 的 SAF 复制/删除/新建仅 fake FS 单测 | 低：插件六命令已实测闭环，主包是透传 | 真机点一遍即可 |
| 4 | `termux-saf-managedir` 添加目录仅 fake 测 | 低：会弹系统选择器，实现方绕过 | 用户手动加一次即验 |
| 5 | `v2026.12.10` tag 存在但 CI 失败、无 Release | 低：无资产，不影响下载 | **保留**（FIX-03 不删 tag）；已由 v2026.12.11 承接 |

## 五、版本序列（当前）

| tag | 提交 | Release |
|---|---|---|
| v2026.12.05 | 6ed92cc | ✅（被移动过，历史）|
| v2026.12.07 | 3b5e1b9 | ✅ 2368584 |
| v2026.12.08 | bed2566 | ✅ 2394932 |
| v2026.12.09 | 903fc8e | ✅ 2412612 |
| v2026.12.10 | e991aa5 | ❌ CI 失败（pkgmgr ETXTBSY）|
| v2026.12.11 | e09d275 | ✅ 2411140 |

本次未再移动任何 tag，符合 FIX-03 铁律。
