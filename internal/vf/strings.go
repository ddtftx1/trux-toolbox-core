// strings.go 集中校验文件模块面向用户的全部文案与提示（AGENTS C-04）。
package vf

import (
	"fmt"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 屏幕标题与字段标签（VF-02/VF-04，M8 融合扩展算法）。
const (
	choiceTitle    = "校验文件"
	choiceSubtitle = "选择方式"
	choiceInput    = "输入路径…"
	choicePicker   = "用文件管理器选择"
	choiceCancel   = "取消"
	inputTitle     = "输入文件路径（支持 ~ 展开）"
	inputPathLbl   = "路径："
	algorithmTitle = "选择校验算法"
	// expectedTitleFmt 是期望值输入屏标题（%s 为算法名，SHA-256 时与旧文案一致）。
	expectedTitleFmt = "输入期望的 %s"
	// expectedInputLabelFmt 是期望值输入框标签（%s 为算法名）。
	expectedInputLabelFmt = "%s："
	// progressTitleFmt 是进度屏标题（%s 为算法名）。
	progressTitleFmt = "正在计算 %s 并比对"
	progressHint     = "Ctrl+C 中断"
	resultTitle      = "校验结果"
	fieldAlgorithm   = "算法："
	fieldFile        = "文件："
	fieldSize        = "大小："
	fieldRead        = "已读："
	fieldExpected    = "期望值："
	fieldActual      = "实际值："
	fieldElapsed     = "耗时："
	fieldRunning     = "已运行："
	fieldConclusion  = "结论："
)

// 结果状态与按钮（VF-04/VF-05）。
const (
	statusMatch       = "匹配"
	statusMismatch    = "不匹配"
	statusInterrupted = "已中断"
	statusFailedFmt   = "校验失败：%s"
	dashText          = "—"
	interruptedActual = "—（已中断）"
	btnCopyHash       = "复制哈希"
	btnReinput        = "重新输入"
	btnReturn         = "返回"
)

// 顶栏上下文（U-01）。
const (
	contextChoice    = "校验文件"
	contextInput     = "校验文件 / 输入路径"
	contextAlgorithm = "校验文件 / 选择算法"
	contextExpected  = "校验文件 / 输入期望值"
	contextProgress  = "校验文件 / 校验中"
	contextResult    = "校验文件 / 结果"
	contextPicker    = "选择文件 %s"
)

// 提示文案（A-11：缺工具/失败/非法输入不静默）。
const (
	noticeInputEmpty          = "请输入文件路径"
	noticePathNotExist        = "路径不存在"
	noticePathIsDir           = "这是目录，请选择文件"
	noticePathUnreadableFmt   = "无法访问路径：%s"
	noticeFileUnreadableFmt   = "文件不可读：%s"
	noticeExpectedEmptyFmt    = "请输入期望的 %s"
	noticeExpectedInvalidFmt  = "不是有效的 %s（应为 %d 位十六进制）"
	noticeExpectedNoLenFmt    = "不是有效的 %s（应为十六进制）"
	noticeAutoSwitchedFmt     = "已按 %s 计算"
	noticeCancelRequested     = "正在中断…"
	noticeHashIncomplete      = "哈希未计算完成，无法复制"
	noticeClipboardMissing    = "缺少 termux-clipboard-set，完整哈希已显示，可安装 termux-api"
	noticeCopied              = "已复制到剪贴板"
	noticeCopyFailedFmt       = "复制失败：%s"
	noticeProviderEmptyError  = "附加包返回失败但未给出原因"
	noticeProviderNoValue     = "附加包未返回哈希值（data.value）"
	progressIndeterminateText = "正在计算（不确定进度）"
	// algoHintNoPack 是未安装 hash 能力附加包时算法列表底部的灰字提示（VF-03）。
	algoHintNoPack = "*部分算法需安装附加包"
)

// 外部命令名（termux-api 提供）。
const clipboardToolName = "termux-clipboard-set"

// choiceLabels 返回选择方式屏的条目文案（VF-02）。
func choiceLabels() []string {
	return []string{choiceInput, choicePicker, choiceCancel}
}

// 列表光标标记（各占 2 列）。
const (
	cursorMarker = "› "
	emptyMarker  = "  "
)

// choiceScreenHints 返回选择方式屏底栏提示（K-VF-01）。
func choiceScreenHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "↑↓", Desc: "选择"},
		{Keys: "⏎", Desc: "确认"},
		{Keys: "esc", Desc: "返回主菜单"},
	}
}

// inputScreenHints 返回输入路径屏底栏提示（K-VF-02）。
func inputScreenHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "⏎", Desc: "提交"},
		{Keys: "esc", Desc: "返回"},
	}
}

// algorithmScreenHints 返回算法选择屏底栏提示。
func algorithmScreenHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "↑↓", Desc: "选择算法"},
		{Keys: "⏎", Desc: "确认"},
		{Keys: "esc", Desc: "返回"},
	}
}

// expectedScreenHints 返回期望值输入屏底栏提示。
func expectedScreenHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "⏎", Desc: "提交并校验"},
		{Keys: "esc", Desc: "返回"},
	}
}

// progressScreenHints 返回校验进度屏底栏提示（VF-05/U-05）。
func progressScreenHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "ctrl+c", Desc: "中断校验"},
		{Keys: "esc", Desc: "中断并返回结果"},
	}
}

// resultScreenHints 返回结果页底栏提示（K-VF-04）。
func resultScreenHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "←→", Desc: "切换按钮"},
		{Keys: "⏎", Desc: "执行"},
		{Keys: "esc", Desc: "返回"},
	}
}

// selectContext 返回选择模式下的顶栏上下文（FM-15：选择文件 <当前路径>）。
func selectContext(dir string) string {
	return fmt.Sprintf(contextPicker, ui.Sanitize(dir))
}

// expectedTitleText 返回期望值输入屏标题。
func expectedTitleText(algo string) string {
	return fmt.Sprintf(expectedTitleFmt, algo)
}

// expectedInputLabel 返回期望值输入框标签。
func expectedInputLabel(algo string) string {
	return fmt.Sprintf(expectedInputLabelFmt, algo)
}

// progressTitleText 返回进度屏标题。
func progressTitleText(algo string) string {
	return fmt.Sprintf(progressTitleFmt, algo)
}

// expectedEmptyNotice 返回空期望值提示。
func expectedEmptyNotice(algo string) string {
	return fmt.Sprintf(noticeExpectedEmptyFmt, algo)
}

// expectedInvalidNotice 返回期望值非法提示（已知长度时带位数）。
func expectedInvalidNotice(algo string, length int) string {
	if length > 0 {
		return fmt.Sprintf(noticeExpectedInvalidFmt, algo, length)
	}
	return fmt.Sprintf(noticeExpectedNoLenFmt, algo)
}

// autoSwitchedNotice 返回按长度自动切换算法的提示。
func autoSwitchedNotice(algo string) string {
	return fmt.Sprintf(noticeAutoSwitchedFmt, algo)
}

// noticePathUnreadable 渲染路径不可访问提示。
func noticePathUnreadable(err error) string {
	return fmt.Sprintf(noticePathUnreadableFmt, err)
}

// noticeFileUnreadable 渲染文件不可读提示。
func noticeFileUnreadable(err error) string {
	return fmt.Sprintf(noticeFileUnreadableFmt, err)
}

// noticeCopyFailed 渲染复制失败提示。
func noticeCopyFailed(err error) string {
	return fmt.Sprintf(noticeCopyFailedFmt, err)
}

// statusFailedText 渲染校验失败状态。
func statusFailedText(text string) string {
	return fmt.Sprintf(statusFailedFmt, text)
}

// formatElapsed 把耗时格式化为便于阅读的短文本。
func formatElapsed(elapsed time.Duration) string {
	if elapsed <= 0 {
		return "0ms"
	}
	if elapsed < time.Second {
		return fmt.Sprintf("%dms", elapsed.Milliseconds())
	}
	if elapsed < time.Minute {
		return fmt.Sprintf("%.1fs", elapsed.Seconds())
	}
	minutes := int(elapsed / time.Minute)
	seconds := int((elapsed % time.Minute) / time.Second)
	return fmt.Sprintf("%dm%02ds", minutes, seconds)
}
