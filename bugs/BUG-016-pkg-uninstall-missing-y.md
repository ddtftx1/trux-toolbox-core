# BUG-016：deb 附加包在界面里删不掉——`pkg uninstall` 缺 `-y`，无 TTY 时必然 Abort

| 字段 | 值 |
|---|---|
| 编号 | BUG-016 |
| 级别 | **P1**（功能不可用）|
| 发现 | 2026-12-05 复审 CHG-005 交付（HEAD `795b8dc`）|
| 影响 | 「其他 → 附加包管理 → d 删除」对**所有 deb 安装的附加包**无效 |
| 状态 | ✅ 已修 / 2026-12-05（FIX-02，commit `878a63b`）|

## 现象

附加包管理里对 deb 包按 `d` 确认删除，屏幕上出现的是 apt 的原始输出：

```
The following packages will be REMOVED:
  trux-toolbox-plugin-test
Do you want to continue? [Y/n] Abort.
```

包**没有被删除**，dpkg 记录还在。

## 根因

`internal/app/packmanager.go:313`：

```go
output, err := m.opts.RunCommand(ctx, "pkg", "uninstall", debName)
```

`pkg uninstall` 最终执行 apt，apt 在删除前会读 stdin 询问 `[Y/n]`。主包通过 `exec.CommandContext` 启动子进程且**不接管 stdin**，stdin 立即 EOF → apt 取默认值 `N` → `Abort.` → 退出码非 0。

这不是环境偶发问题：只要不显式确认，100% 复现。

## 实测证据（真机，2026-12-05 18:20）

```
$ pkg uninstall trux-toolbox-plugin-test < /dev/null
...
Do you want to continue? [Y/n] Abort.
$ ls $PREFIX/share/trux-toolbox/packs/
test            # 仍在

$ pkg uninstall -y trux-toolbox-plugin-test < /dev/null
...
Removing trux-toolbox-plugin-test (0.1.0) ...
$ dpkg -l | grep -c plugin-test
0               # 已删
```

（`trux-toolbox-plugin-test.deb` 是本次复审现造的空壳包，只装 `packs/test/` 下的 manifest 与脚本，已卸载清理。）

## 修复

```go
output, err := m.opts.RunCommand(ctx, "pkg", "uninstall", "-y", debName)
```

要点：

1. `-y` 必须在包名**之前**（apt 的参数位置）
2. 确认框文案同步改成 `将执行 pkg uninstall -y <包名>`，与实际执行的命令一致（PK-21 要求「必须写明实际将执行的命令」）
3. **不要**改成 `apt-get remove --purge`——`pkg` 是 Termux 的封装，走它能保证镜像与依赖处理跟用户手动操作一致
4. 加回归测试：注入的 `RunCommand` 断言收到的参数切片**包含** `-y`

## 验收（真机）

1. 造一个 `trux-toolbox-plugin-test.deb`（只装 `packs/test/`）并 `dpkg -i`
2. 附加包管理里选中它 → `d` → 确认
3. 期望：包目录消失、`dpkg -l | grep plugin-test` 为空、屏内提示成功
4. 期望：不再出现 `Abort.`
