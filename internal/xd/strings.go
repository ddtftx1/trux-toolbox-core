// strings.go 集中 internal/xd 面向用户的全部文案（AGENTS C-04）。
//
// 逻辑文件不得直接写中文文案；新增文案先放这里，便于将来翻译。
package xd

import "fmt"

const (
	// 顶栏上下文（SPEC U-01）。
	contextModule = "解压缩文件"
	contextPicker = "解压缩文件 / 选择压缩包"

	// 首屏动作选择：解压文件 / 压缩文件 / 取消。
	actionTitle    = "请选择操作"
	actionExtract  = "解压文件"
	actionCompress = "压缩文件"

	// 「选择方式」屏（SPEC XD-02 / K-VF-01，解压流程）。
	methodTitle    = "选择压缩包"
	methodByInput  = "输入路径…"
	methodByPicker = "用文件管理器选择"
	methodCancel   = "取消"

	// 输入压缩包路径屏（K-VF-02）。
	inputTitle = "输入压缩包路径"
	inputLabel = "路径: "
	inputHint  = "支持 ~ 与相对路径"

	// 路径校验错误（解压）。
	errPathEmpty       = "路径不能为空"
	errPathInvalidChar = "路径包含非法字符"
	errPathNotExist    = "路径不存在"
	errPathNotFile     = "该路径不是文件"
	errPathStat        = "无法读取路径信息"

	// 非归档提示（SPEC XD-03，非扩展包格式）。
	unsupportedTitle = "无法解压"
	unsupportedText  = "该文件不是主包支持的压缩格式（.7z/.zip/.rar/.tar.gz）"

	// 扩展归档提示（SPEC AR-09 / M8）：主包不管，引导用户安装附加包。
	extendedTitle     = "需要文件扩展附加包"
	extendedText      = "该格式需要安装附加包"
	extendedSuffixFmt = "检测到扩展名: %s"
	btnOpenPackMgr    = "去附加包管理"
	btnChangeFile     = "换文件"

	// 通用按钮。
	btnReselect = "重新选择"
	btnBack     = "返回"
	btnMerge    = "合并"
	btnCancel   = "取消"
	btnContinue = "继续"
	btnAgain    = "再解压一个"

	// 目标屏（SPEC XD-04，解压）。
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

	// 执行屏（SPEC U-05 / XD-06）。
	runningTitle         = "正在解压"
	compressRunningTitle = "正在压缩"
	runningTarget        = "目标: "
	compressOutputLabel  = "输出: "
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

	// 压缩流程文案。
	compressSourceTitle  = "选择压缩源（文件或目录）"
	compressByInput      = "输入路径…（文件或目录）"
	compressByPicker     = "用文件管理器选择（文件）"
	compressInputTitle   = "输入压缩源路径"
	compressInputLabel   = "源路径: "
	errSourceNotExist    = "源路径不存在"
	errSourceNotReadable = "源路径不可读"
	errSourceSymlink     = "不支持符号链接作为压缩源"
	errSourceNotFile     = "源路径既不是文件也不是目录"

	// 压缩格式屏（XC-02）：主包压缩仅 zip / 7z / tar.gz；rar 只能解压，不列入。
	compressFormatTitle = "选择压缩格式"
	formatZipLabel      = "zip"
	format7zLabel       = "7z"
	formatTarGzLabel    = "tar.gz"
	formatZipExt        = ".zip"
	format7zExt         = ".7z"
	formatTarGzExt      = ".tar.gz"
	// 外部工具名（与 internal/archive 一致）。
	tool7zName  = "7zz"
	toolTarName = "tar"
	pkg7zName   = "7zip"
	pkgTarName  = "tar"
	// formatMissingFmt 是不可用格式项的后缀（AR-05：按 Enter 代装）。
	formatMissingFmt = "  缺少 %s，按 Enter 安装"
	// compressMissingFmt 是扩展名冲突且工具不可用时的提示。
	compressMissingFmt = "缺少 %s，请执行 pkg install %s"

	compressOutputTitle = "选择输出文件"
	compressSourceLabel = "源: "
	compressFormatLabel = "格式: "
	compressOutLabel    = "输出: "

	overwriteTitle     = "确认"
	overwritePromptFmt = "文件已存在，将覆盖：%s"
	btnOverwrite       = "覆盖"
	btnCompressAgain   = "再压缩一个"

	compressSuccessTitle      = "压缩完成"
	compressErrorTitle        = "压缩失败"
	compressOutputResultLabel = "输出: "
	resultSizeFmt             = "大小: %s"
	resultElapsedFmt          = "耗时: %s"
	compressInterruptedText   = "已中断，临时文件已清理"
	// providerInterruptedText 用于附加包执行中断：第三方包不保证清理半成品（A-11）。
	providerInterruptedText = "已中断（附加包可能留下不完整的输出）"
	unitByte                = "B"
	unitKB                  = "KB"
	unitMB                  = "MB"
	unitGB                  = "GB"
	unitFormat              = "%.1f %s"

	// AR-05 代装流程（压缩格式屏 Enter 灰项 → 确认 → pkgmgr.Install）。
	installConfirmTitle   = "确认安装"
	installConfirmFmt     = "将执行 %s，继续？"
	installRunningTitle   = "正在安装"
	installCommandFmt     = "命令: %s"
	installOutputLabel    = "安装输出："
	installCommandLabel   = "完整命令: %s"
	installSuccessFmt     = "已安装 %s，可继续压缩"
	installInterrupted    = "已取消安装"
	errInstallUnknownTool = "缺少 %s，但无法确定要安装的包"
)

const (
	errOutputEmpty          = "输出路径不能为空"
	errOutputIsDir          = "输出路径是目录，请输入带文件名的完整路径"
	errOutputExtUnknown     = "输出文件扩展名不受支持（需内置压缩格式或已安装附加包提供的格式）"
	errOutputRarUnsupported = "rar 只能解压，不能压缩；请选择 .zip/.7z/.tar.gz 输出"
	compressByExtFormat     = "按扩展名压缩为 %s"

	// M8 融合格式与附加包执行。
	archivePacksHint      = "*部分文件格式需安装附加包"
	runningElapsedFmt     = "已运行 %s"
	packMissingFmt        = "附加包 %s 未加载，无法处理该格式"
	packFailedFmt         = "附加包返回失败（exit %d）"
	errOutputIsSource     = "输出路径不能与压缩源相同"
	errOutputInsideSource = "输出路径不能位于要压缩的目录内部"
	errParentNotExist     = "输出目录不存在"
	errParentNotDir       = "输出路径的父级不是目录"
	errParentNotWritable  = "输出目录不可写"
)

// 底栏提示（K-VF / K-XD）。
const (
	hintKeysArrows   = "↑↓"
	hintKeysEnter    = "⏎"
	hintKeysEsc      = "esc"
	hintKeysLR       = "←→"
	hintKeysCtrlC    = "ctrl+c"
	hintKeysCtrlCEsc = "ctrl+c/esc"
	hintKeysYes      = "y/⏎"
	hintKeysNo       = "n/esc"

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
	descCompress  = "压缩屏"
	descOverwrite = "覆盖"
	descInstall   = "安装"
)

// toolMissingText 生成缺工具提示（AR-05 语义：缺什么、装什么）。
func toolMissingText(tool, pkg string) string {
	return fmt.Sprintf(toolMissingFmt, tool, pkg)
}

// compressUnavailableText 生成「输出扩展名对应的格式工具不可用」提示。
func compressUnavailableText(tool, pkg string) string {
	return fmt.Sprintf(compressMissingFmt, tool, pkg)
}

// failText 是缺工具错误文案（archive.ErrToolMissing.Error 已含 Detail）。
func failText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
