// strings.go 集中校验文件模块面向用户的全部文案与提示（AGENTS C-04）。
package vf

import (
	"fmt"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 屏幕标题与字段标签（VF-02/VF-04）。
const (
	choiceTitle     = "校验文件"
	choiceSubtitle  = "选择方式"
	choiceInput     = "输入路径…"
	choicePicker    = "用文件管理器选择"
	choiceCancel    = "取消"
	inputTitle      = "输入文件路径（支持 ~ 展开）"
	inputPathLbl    = "路径："
	expectedTitle   = "输入期望的 SHA-256"
	expectedLbl     = "SHA-256："
	progressTitle   = "正在计算 SHA-256 并比对"
	progressHint    = "Ctrl+C 中断"
	resultTitle     = "校验结果"
	fieldFile       = "文件："
	fieldSize       = "大小："
	fieldRead       = "已读："
	fieldExpected   = "期望 SHA-256："
	fieldActual     = "实际 SHA-256："
	fieldElapsed    = "耗时："
	fieldConclusion = "结论："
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
	contextChoice   = "校验文件"
	contextInput    = "校验文件 / 输入路径"
	contextExpected = "校验文件 / 输入期望值"
	contextProgress = "校验文件 / 校验中"
	contextResult   = "校验文件 / 结果"
	contextPicker   = "选择文件 %s"
)

// 提示文案（A-11：缺工具/失败/非法输入不静默）。
const (
	noticeInputEmpty        = "请输入文件路径"
	noticePathNotExist      = "路径不存在"
	noticePathIsDir         = "这是目录，请选择文件"
	noticePathUnreadableFmt = "无法访问路径：%s"
	noticeFileUnreadableFmt = "文件不可读：%s"
	noticeExpectedEmpty     = "请输入期望的 SHA-256"
	noticeExpectedInvalid   = "不是有效的 SHA-256"
	noticeCancelRequested   = "正在中断…"
	noticeHashIncomplete    = "哈希未计算完成，无法复制"
	noticeClipboardMissing  = "缺少 termux-clipboard-set，完整哈希已显示，可安装 termux-api"
	noticeCopied            = "已复制到剪贴板"
	noticeCopyFailedFmt     = "复制失败：%s"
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

// expectedScreenHints 返回期望 SHA-256 输入屏底栏提示。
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
