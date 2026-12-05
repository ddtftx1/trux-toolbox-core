# BUG-004：ui.Wrap 在 width=1 且宽字符时行宽溢出

| 字段 | 值 |
|---|---|
| 级别 | P2 |
| 状态 | 待修 |
| 类型 | 边界条件 / 违反自定契约 |
| 责任人 | 实现方 |

## 现象

`internal/ui/width.go` 第 132-160 行的 `Wrap` 承诺「按显示宽度折行，宽字符不会被拆成两半」，但没有处理 **`width` 小于单个字符宽度**的情况。

## 实测证据

我写了一个临时测试用例（已删除）：

```go
for _, w := range []int{1, 2, 3} {
	for i, ln := range Wrap("中文测试", w) {
		if Width(ln) > w { t.Errorf("溢出") }
	}
}
```

结果：

```
zz_probe_test.go:12: Wrap width=1 第0行宽 2 溢出: "中"
zz_probe_test.go:12: Wrap width=1 第1行宽 2 溢出: "文"
zz_probe_test.go:12: Wrap width=1 第2行宽 2 溢出: "测"
zz_probe_test.go:12 第3行宽 2 溢出: "试"
--- FAIL: TestWrapOverflowProbe (0.00s)
```

`width=2` 和 `width=3` 均正常。

## 代码定位

```go
rw := RuneWidth(r)
if used+rw > width && used > 0 {   // ← used > 0 是守卫
	flush()
}
b.WriteRune(r)
used += rw
```

当 `width=1`、`r='中'`（`rw=2`）时：`used=0`，条件 `0+2 > 1 && 0 > 0` 为 false，所以不 flush，直接把宽 2 的字符写到宽 1 的行里。`used` 变成 2，下一字符才 flush。

`used > 0` 这个守卫本来是为了「避免无限空行」，但没考虑「单个字符本身就超宽」。

## 影响范围（为什么是 P2 不是 P1）

- `Wrap` 唯一调用点是 `app.go` 的 `renderContent`：`ui.Wrap(imeHintText, width)`。
- 实际终端宽度不可能为 1，所以现在不会炸。
- 但 M1 文件管理器的详情页、M2 的日志预览、M4 的下载说明都会调 `Wrap`，而且都是在用户可任意缩小的窗口里。一旦用户在横向分屏下把窗口拖到极窄，某些终端会报 `width` 为 1 或 2。
- 更关键的是：**这个函数的契约写的是「不会被拆成两半」，而它现在会静默违约**。测试 `TestWrap` 没覆盖 `width < 2` 的用例。

## 修复建议

在 `Wrap` 开头加一个防御分支：宽度小于最小可显示字符宽度时，退化为「一行一个字符」，但仍然保证每行不超宽（超宽字符只能截断）。

```go
func Wrap(s string, width int) []string {
	if width <= 0 {
		return strings.Split(s, "\n")
	}
	var (
		lines []string
		b     strings.Builder
		used  int
	)
	flush := func() {
		lines = append(lines, b.String())
		b.Reset()
		used = 0
	}
	for _, r := range s {
		if r == '\n' {
			flush()
			continue
		}
		rw := RuneWidth(r)
		// 单字符本身就超宽：无法在不超宽的前提下显示，独占一行并标记
		if rw > width {
			if used > 0 {
				flush()
			}
			b.WriteRune(r)
			flush()
			continue
		}
		if used+rw > width && used > 0 {
			flush()
		}
		b.WriteRune(r)
		used += rw
	}
	if b.Len() > 0 || len(lines) == 0 {
		lines = append(lines, b.String())
	}
	return lines
}
```

### 如果你不想改代码，另一个选择：改契约

如果团队认为“终端永远不会小于 2 列，不必要处理”，那么在 `Wrap` 的注释里明确写清楚：

```go
// Wrap 按显示宽度折行，保留原有换行；宽字符不会被拆成两半。
// 前置条件：width >= 2。width < 2 时行为未定义。
```

**两种都接受，但不能既不说也不做。**

## 建议追加的测试

```go
func TestWrapNarrowerThanWideRune(t *testing.T) {
	t.Parallel()
	for _, w := range []int{1, 2, 3} {
		lines := Wrap("中文测试", w)
		for i, ln := range lines {
			if Width(ln) > w {
				t.Errorf("width=%d 第%d行宽 %d 溢出: %q", w, i, Width(ln), ln)
			}
		}
	}
}
```

## 验收判据

- `Wrap(任一字符串, 1)` 返回的每一行 `Width(...) <= 1`（选择方案 A）。
- 或 `Wrap` 注释明确写出前置条件（选择方案 B）。
- `go test ./internal/ui/` 仍全绿。
