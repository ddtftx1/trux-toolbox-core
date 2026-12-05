# BUG-011：换源二次确认弹窗里「备份」提示重复两遍

| 字段 | 值 |
|---|---|
| 级别 | P3 |
| 状态 | 待修 |
| 类型 | 文案 / UI |
| 责任人 | 实现方 |

## 现象

真机 TUI 实测「换源 → 自动（最低延迟）」测速完成后的二次确认框：

```
 ┌────────────────────────────────────────────────────────┐
 │确认自动切换 3 个包管理器？                             │
 │                                                        │
 │将切换：apt (pkg)、pip、cargo                           │
 │将修改 4 个配置文件，执行前会自动备份                   │
 │执行前会自动备份原配置                                  │   ← 重复
 │                                                        │
 │y 确认    n 取消                                        │
 └────────────────────────────────────────────────────────┘
```

「执行前会自动备份」说了两次。

## 代码定位

`internal/mirror/model.go:1341-1342`（`confirmAuto` 分支）：

```go
content = append(content, fmt.Sprintf(confirmAutoFilesLabel, files))
content = append(content, confirmBackupLabel)   // ← 重复
```

`internal/mirror/strings.go:97-99`：

```go
confirmBackupLabel    = "执行前会自动备份原配置"
confirmAutoFilesLabel = "将修改 %d 个配置文件，执行前会自动备份"
```

`confirmAutoFilesLabel` 自己已经带了「执行前会自动备份」，再追加 `confirmBackupLabel` 就重复了。

## 对照：`confirmSwitch` 分支是对的

```go
case confirmSwitch:
	...
	content = append(content, confirmBackupLabel)   // 单目标时只出现一次，没问题
case confirmAuto:
	...
	content = append(content, fmt.Sprintf(confirmAutoFilesLabel, files))
	content = append(content, confirmBackupLabel)   // ← 多余
```

## 修复建议（二选一）

### 方案 A：删掉 auto 分支那一行（推荐）

```diff
 case confirmAuto:
     content = append(content, fmt.Sprintf(confirmAutoTitleFormat, len(confirm.plan)), "")
     ...
     content = append(content, fmt.Sprintf(confirmAutoTargetsLabel, strings.Join(displays, listSeparator)))
     content = append(content, fmt.Sprintf(confirmAutoFilesLabel, files))
-    content = append(content, confirmBackupLabel)
```

保持 `confirmAutoFilesLabel` 不变，因为它一句话同时给出「要改几个文件」和「会自动备份」两个信息，是有价值的。

### 方案 B：拆开两个语义

如果想把「文件数」和「备份承诺」分行更清楚：

```go
confirmAutoFilesLabel  = "将修改 %d 个配置文件"      // 去掉尾巴
confirmBackupLabel     = "执行前会自动备份原配置"     // 保持
```

这样 auto 和 switch 两个分支的输出风格也统一了。

## 验收判据

- 自动切换确认框里「自动备份」只出现一次。
- 单目标切换确认框（`confirmSwitch`）输出不变。
- `go test ./internal/mirror/` 绿（现有测试只断言关键短语存在，不会因为删一行失败，但请顺手看一眼 `model_test.go` 的确认框断言是否需要更新）。
