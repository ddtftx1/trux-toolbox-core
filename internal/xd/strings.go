// strings.go 集中 internal/xd 面向用户的全部文案（AGENTS C-04）。
//
// 逻辑文件不得直接写中文文案；新增文案先放这里，便于将来翻译。
package xd

import "fmt"

const (
	// 顶栏上下文（SPEC U-01）。
	contextModule = "解压缩文件"
	contextPicker = "解压缩文件 / 选择压缩包"

	// 「选择方式」屏（SPEC XD-02 / K-VF-01）。
	methodTitle    = "选择压缩包"
	methodByInput  = "输入路径…"
	methodByPicker = "用文件管理器选择"
	methodCancel   = "取消"

	// 输入路径屏（K-VF-02）。
	inputTitle = "输入压缩包路径"
	inputLabel = "路径: "
	inputHint  = "支持 ~ 与相对路径"

	// 路径校验错误。
	errPathEmpty       = "路径不能为空"
	errPathInvalidChar = "路径包含非法字符"
	errPathNotExist    = "路径不存在"
	errPathNotFile     = "该路径不是文件"
	errPathStat        = "无法读取路径信息"

	// 非归档提示（SPEC XD-03）。
	unsupportedTitle = "无法解压"
	unsupportedText  = "该文件不是主包支持的压缩格式（.7z/.zip/.rar/.tar.gz）"

	// 通用按钮。
	btnReselect = "重新选择"
	btnBack     = "返回"
	btnMerge    = "合并"
	btnCancel   = "取消"
	btnContinue = "继续"
	btnAgain    = "再解压一个"

	// 目标屏（SPEC XD-04）。
	targetTitle     = "选择解压目标"
	targetArchive   = "压缩包: "
	targetLabel     = "目标目录: "
	errTargetEmpty  = "目标目录不能为空"
	errTargetNotDir = "目标路径已存在且不是目录"

	// 默认目标目录的退化名（归档名去掉扩展名后为空时使用）。
	fallbackTargetName = "解压结果"

	// 合并确认（SPEC XD-04）。
	mergeTitle  = "确认"
	mergePrompt = "目录已存在，将合并"

	// 解压中（SPEC U-05 / XD-06）。
	runningTitle         = "正在解压"
	runningTarget        = "目标: "
	runningCountFmt      = "已处理 %d 项"
	runningCountTotalFmt = "已处理 %d/%d"
	runningLogTitle      = "日志："

	// zip 超限二次确认（复用 AR 语义）。
	zipBombTitle  = "确认"
	zipBombPrompt = "解压后超过 4GB 安全阈值，仍要继续？"

	// 结果页（SPEC XD-06）。
	resultSuccessTitle     = "解压完成"
	resultInterruptedTitle = "已中断"
	resultCanceledTitle    = "已取消"
	resultErrorTitle       = "解压失败"
	resultTargetLabel      = "目标: "
	resultCountFmt         = "条目数: %d"
	resultCountTotalFmt    = "条目数: %d/%d"
	resultInterruptedText  = "已中断，已解压文件保留"
	resultCanceledText     = "已取消，已解压文件保留"
	toolMissingFmt         = "* 缺少 %s，请执行 pkg install %s"

	// 底栏提示（K-VF / K-XD）。
	hintKeysArrows = "↑↓"
	hintKeysEnter  = "⏎"
	hintKeysEsc    = "esc"
	hintKeysLR     = "←→"
	hintKeysCtrlC  = "ctrl+c"
	hintKeysYes    = "y/⏎"
	hintKeysNo     = "n/esc"

	descChoose    = "选择"
	descConfirm   = "确认"
	descBack      = "返回"
	descSubmit    = "提交"
	descCancel    = "取消"
	descSwitch    = "切换"
	descInterrupt = "中断"
	descExecute   = "执行"
	descContinue  = "继续"
	descMethod    = "方式屏"
	descMerge     = "合并"
)

// toolMissingText 生成缺工具提示（AR-05 语义：缺什么、装什么）。
func toolMissingText(tool, pkg string) string {
	return fmt.Sprintf(toolMissingFmt, tool, pkg)
}
