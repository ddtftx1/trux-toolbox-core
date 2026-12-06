# 未修复 / 待确认缺陷（bugs-pending/）

> `bugs/` 只收录**已修复**的缺陷；本目录放尚未修的条目。
> 修好后：文件移到 `bugs/`、在 `bugs/README.md` 的已修复索引里加一行，**编号不变**。

## 索引

| 编号 | 级别 | 标题 | 阻塞原因 |
|---|---|---|---|
| [BUG-007](BUG-007-eof-row-ambiguity.md) | P3 | 主菜单无 EOF 行，U-07 口径需裁决 | 待 `docs/SPEC.md` 定口径 |
| [BUG-008](BUG-008-spec-physical-conflict.md) | P3 | U-01「左侧永不截断」与极窄屏物理冲突 | 需先改 docs 再动代码 |
| [BUG-009](BUG-009-setenv-parallel.md) | P3 | `t.Setenv` 与并行测试共存，存在 flake 隐患 | 部分包已修，其余待处理 |
| [BUG-011](BUG-011-confirm-duplicate-backup.md) | P3 | 换源二次确认弹窗里「备份」提示重复两遍 | 文案未改 |
| [BUG-015](BUG-015-star-mark-color.md) | P3 | 不可用项星号被整行灰显拖灰，应改红色 | 配色未改 |

## 规则

- 本目录的文件**不计入**已修复台账；不要把它们链进 `bugs/README.md` 的已修复索引。
- 新增未修缺陷先放这里；确认修好并跑过验收后，再移进 `bugs/`。
- 格式仍照 `bugs/_模板.md`（只是状态如实写「待修 / 待确认」）。
