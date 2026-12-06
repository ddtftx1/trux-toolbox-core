# BUG-017：zip 解压出的文件权限被 umask 削减（目录有 Chmod，文件没有）

| 字段 | 值 |
|---|---|
| 编号 | BUG-017 |
| 级别 | **P2**（数据正确但权限异常，会导致跨程序访问失败）|
| 发现 | 2026-12-05 复审 CHG-005 交付（HEAD `795b8dc`）|
| 影响 | `XD` 解压 `.zip` 到 `$HOME` 等非 FUSE 路径时，文件权限恒为 **0600** 而非 0644 |
| 状态 | ✅ 已修 / 2026-12-05（FIX-02，commit `878a63b`，`zip_mode_unix_test.go`）|

## 现象

在 umask=`0077` 的环境跑 `go test ./...`：

```
--- FAIL: TestExtractZipBasic (0.08s)
    zip_test.go:114: hello.txt 权限 = 600, want 644
FAIL	github.com/ddtftx1/trux-toolbox-core/internal/archive
```

其余 11 包全绿。

## 根因

`internal/archive/zip.go`：

- 目录：`os.MkdirAll(target, mode)` 之后又 `os.Chmod(dir.path, dir.mode)` **补正**（line 92）→ 最终 0755 正确
- 文件：`os.OpenFile(target, ..., mode)` 之后**没有 Chmod**（line 205）→ 被进程 umask 削减

```go
out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
// ← 缺 os.Chmod(target, mode)
```

`os.OpenFile` 的 perm 参数会被 `umask` 按位与非；`os.Chmod` 不受 umask 影响。**目录已经用了「补正」这一手，文件漏了。**

## 为什么一直没暴露

- Termux 的 umask 实测为 **0077**（`echo umask` 得到 `0077`）：`0644 &^ 077 = 0600`
- proot/CI 若 umask 也是 077 则必然失败；若为 022 则通过
- 说明交付方声称的「12 包全绿」**不是在本机 umask=077 下跑出来的**（要么改过 umask，要么换了环境）

## 实际危害

| 解压目标 | 影响 |
|---|---|
| `/sdcard`、`/storage/emulated/0` | 无（FUSE 一律报 0770，权限位无意义）|
| `$HOME`、`$PREFIX` 等 ext4 路径 | 文件 0600：仅本用户可读写。**其他 App 经 content provider / 分享读不到** |
| `termux-open` 分享给别的 App | 可能失败 |

## 修复

```go
// writeZipFile：写完关闭后补一层显式权限
if err := out.Close(); err != nil {
    return err
}
return os.Chmod(target, mode)
```

**同时补测试**（必须真的改 umask，不能只断言 0644）：

```go
func TestExtractZipRespectsModeUnderUmask(t *testing.T) {
    old := syscall.Umask(0o077)
    defer syscall.Umask(old)
    // ...解压后断言 0644
}
```

> 注意：`syscall.Umask` 是进程级的，这个测试**不能**用 `t.Parallel()`。

## 验收

1. `umask 077` 下 `go test ./internal/archive/ -run Zip` 全绿
2. 真机：`umask 077` 起 TruxToolbox，解压一个 `.zip` 到 `$HOME`，`ls -l` 期望 `-rw-r--r--`
3. `umask 022` 下同样通过（不能反向依赖 umask）

---

## P3 观察（不强制修，记录备查）

| # | 观察 |
|---|---|
| O-1 | 附加包管理进入时对每个包同步跑一次 `dpkg -S`（超时 5s）。包多（>5）时进入会明显停顿。建议异步/缓存（按目录 mtime 失效）。 |
| O-2 | 删除确认框里路径在 40~50 列会中间折行（`.../sha` + `re/trux...`），可读性差。建议路径单独一行、前面不加中文前缀。 |
| O-3 | 主菜单「示例附加包」栏目名与栏内唯一一项同名（栏目=项），视觉上像重复。可考虑栏内项显示为 `打开`。 |
| O-4 | `argv` 在无参时序列化为 `null` 而非 `[]`（实测请求体）。多数包能容忍，但严格 JSON 消费者会崩。建议初始化空切片。 |
