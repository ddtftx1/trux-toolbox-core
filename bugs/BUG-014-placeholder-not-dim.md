# BUG-014：下载输入框的 placeholder 没有样式也没有光标，看起来像已输入

| 字段 | 值 |
|---|---|
| 级别 | P3 |
| 状态 | ✅ 已修（复核 2026-12-06：`Input.ViewWithPlaceholder` 用 Faint + 保留光标）|
| 类型 | 视觉区分度 |
| 责任人 | 实现方 |
| 发现方式 | 用户真机操作发现 |

## 现象

用户原话（含后续澄清）：

> 下载里面。如果点击新增之后，你会发现那个提示输入的那个框。实验网址变成了白色，就像已经写上去的那样，它应该淡一些
>
> 我知道（那不是真输入的），但因为它显示的也是白色，所以就会给用户一种错觉，这似乎已经被输入上去了，没法改。甚至连个光标都没有

**两个缺陷叠加：**

1. placeholder 是正常亮度（白），与真实输入无法区分
2. placeholder 显示时**完全不显示光标**，用户不知道能不能输入

## 代码定位

`internal/ui/input.go:170-176`：

```go
// ViewWithPlaceholder 在输入为空时显示占位文案（不显示光标）。
func (i Input) ViewWithPlaceholder(width int, placeholder string) string {
	if i.Empty() && placeholder != "" {
		return TruncateEllipsis(placeholder, width)   // ← 无样式、无光标
	}
	return i.View(width)                              // ← 有光标（i.View 里画）
}
```

注释里「不显示光标」是刻意的，但效果不好。

## 修复建议

### 改法：`Faint` + 保留光标

```go
// stylePlaceholder 是占位文案的样式（比正文暗一档，SPEC U-04 同级灰）。
var stylePlaceholder = lipgloss.NewStyle().Faint(true)

// ViewWithPlaceholder 在输入为空时显示占位文案。
//
// 占位文案用 Faint 降亮度以区别于真实输入；同时保留光标，
// 否则用户无法判断输入框是否聚焦、是否能输入。
func (i Input) ViewWithPlaceholder(width int, placeholder string) string {
	if !i.Empty() || placeholder == "" {
		return i.View(width)
	}
	// 先算可用宽度：光标占 1 列
	avail := width - 1
	if avail <= 0 {
		return i.View(width)
	}
	return stylePlaceholder.Render(TruncateEllipsis(placeholder, avail)) + i.cursorView()
}
```

其中 `cursorView()` 是 `Input.View()` 里画光标的那一小段，需要抽成独立方法。如果现有 `View` 把光标和文字耦合在一起，就在 `View` 里加一个 `placeholder` 参数分支，两种都行。

### 备选：不显示光标，但把 placeholder 包在方括号里

```
URL: [ https://example.com/file.bin ]
```

这样即使没光标，用户也知道「这里是空的、还没填」。某些终端 UI 习惯这么用。

**我推荐主方案（Faint + 光标）**，因为光标是最强的「可以输入」信号。

### 注意 1：不要在 Faint 之外加颜色

`docs/SPEC.md` U-09 限制只用 256 色。`Faint(true)` 是终端属性（SGR 2），不占颜色，和现有 `styleFaint`（EOF 行、底栏）保持一致。

### 注意 2：返回值含 ANSI 后不能再拿去量宽度

现在 `internal/download/view.go:238` 直接拼到行尾，不参与宽度计算，安全。但改完之后 `ViewWithPlaceholder` 的返回值带 `\x1b[2m`，**任何 `ui.Width()` 都会算多**。

现有代码里已经有一处裸文本分支：

```go
if labelWidth+4 > width {
    return ui.TruncateEllipsis(urlInputHint, width)   // 这条不走 placeholder，无影响
}
return urlInputLabel + m.input.ViewWithPlaceholder(width-labelWidth, urlInputHint)
```

改完后要确认 `labelWidth + 返回值宽度 <= width`。因为我们在 placeholder 里已经扣掉了光标 1 列，拼接后总宽 = `labelWidth + (width-labelWidth-1) + 1 = width`，刚好。

**但光标本身在 ANSI 序列里可能不占列**（取决于实现）。需要在 40 列终端里实测一次不折行。

### 注意 3：同类占位符

```sh
grep -rn 'ViewWithPlaceholder' internal/ | grep -v _test
```

全仓只有下载这一处调用。修完顺手看看文件管理器的「新建名前输入」「位置屏路径输入」有没有用裸提示，一并统一。

## 验收判据

1. 「下载 → 新增」后，`https://example.com/file.bin` 亮度明显低于正常文字。
2. **输入框有可见光标**（闪烁或下划块，跟 `Input.View` 一致）。
3. 输入任意字符后，占位符消失，文字恢复正常亮度，光标仍在末尾。
4. 40 列宽度下不越界、不折行。
5. `go test ./internal/ui/ ./internal/download/` 绿。
