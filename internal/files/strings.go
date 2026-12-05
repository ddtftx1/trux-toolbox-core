// strings.go 集中 internal/files 面向用户的全部文案与底栏提示（AGENTS C-04）。
//
// 逻辑代码不得内联中文字符串；新增文案一律先加到这里。
package files

import (
	"fmt"
	"strings"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 列表伪条目与占位符（FM-06, U-07）。
const (
	parentEntryName = "../"
	eofText         = "EOF"
	dashText        = "—"
	interruptedText = "—（已中断）"
	// cursorMarker 是列表光标标记（占 2 列）。
	cursorMarker = "› "
	// emptyMarker 是光标/状态列的空白占位（占 2 列）。
	emptyMarker = "  "
	// copyMarker / cutMarker 是剪贴板行内标记（K-FM-05）。
	copyMarker = "+ "
	cutMarker  = "» "
	// selectedMarker 是多选勾选标记（K-FM-05）。
	selectedMarker = "✓ "
	// choiceOnMarker 是「全部应用」开关的选中标记。
	choiceOnMarker = "[x] "
	// choiceOffMarker 是「全部应用」开关的未选中标记。
	choiceOffMarker = "[ ] "
)

// 大小单位（FM-02）。
const (
	unitByte = "B"
	unitKB   = "KB"
	unitMB   = "MB"
	unitGB   = "GB"
)

// 图标（FM-01；单字符，不用 emoji，U-09）。
const (
	iconDir       = "d"
	iconFile      = "-"
	iconSymlink   = "l"
	iconArchive   = "a"
	iconImage     = "p"
	iconAudio     = "m"
	iconVideo     = "v"
	iconDoc       = "b"
	iconDiskImage = "i"
	iconFont      = "f"
	iconExec      = "*"
)

// 类型列文案。
const (
	typeDir        = "目录"
	typeFile       = "文件"
	typeSymlink    = "链接"
	typeArchive    = "归档"
	typeText       = "文本"
	typeWeb        = "网页"
	typeImage      = "图片"
	typeAudio      = "音频"
	typeVideo      = "视频"
	typeDoc        = "文档"
	typeDiskImage  = "磁盘镜像"
	typeFont       = "字体"
	typeExecutable = "可执行"
)

// 详情页「格式」列文案（FD-01）。
const (
	formatDir        = "目录"
	formatSymlink    = "符号链接"
	formatArchive    = "归档"
	formatWeb        = "网页"
	formatExecutable = "可执行文件"
	formatPlain      = "普通文件"
	formatText       = "文本"
)

// 顶栏上下文（U-01）。
const (
	contextRoot      = "文件管理"
	contextDetail    = "文件管理 / 详情"
	contextSort      = "文件管理 / 排序"
	contextLocation  = "文件管理 / 位置"
	contextOperation = "文件管理 / 处理中"
	contextPreview   = "文件管理 / 预览"
	contextEditor    = "文件管理 / 编辑器"
	// contextSelectPrefix 是 FM-15 选择模式的顶栏前缀（后接当前路径）。
	contextSelectPrefix = "选择文件 "
	// unavailableMarkWidth 是 U-04 红色 "* " 前缀的显示宽度（2 列）。
	unavailableMarkWidth = 2
)

// 按钮标签（K-FM-02, K-FD-03, K-SORT）。
const (
	btnOpen      = "打开"
	btnExtension = "扩展…"
	btnCopy      = "复制"
	btnCut       = "剪切"
	btnPaste     = "粘贴"
	btnDelete    = "删除"
	btnNew       = "新建"
	btnMulti     = "多选"
	btnDetail    = "详情"
	btnLocation  = "位置"
	btnSort      = "排序"
	btnRename    = "重命名"
	btnVerify    = "校验"
	btnClose     = "关闭"
	btnApply     = "应用"
	btnCancel    = "取消"
	btnFile      = "文件"
	btnDir       = "目录"
	btnExtract   = "解压"
	btnEdit      = "编辑"
	btnPreview   = "启动本地服务器"
	btnShutDown  = "关闭"
	btnContinue  = "继续"
	btnConfirm   = "确定"
)

// 排序屏文案（K-SORT, FM-10）。
const (
	sortFieldLabel = "排序字段"
	sortDirLabel   = "排序方向"
	sortNameLabel  = "名称"
	sortDateLabel  = "日期"
	sortSizeLabel  = "大小"
	sortKindLabel  = "类型"
	sortAscLabel   = "升序"
	sortDescLabel  = "降序"
)

// 位置屏文案（FM-11, K-LOC）。
const (
	locHomeLabel      = "主目录"
	locSharedLabel    = "~/storage/shared"
	locDownloadsLabel = "~/storage/downloads"
	locDCIMLabel      = "~/storage/dcim"
	locInputLabel     = "输入路径…"
	// locUnauthorizedReason / locHomeUnavailableReason 是「裸原因」，用于不可用项
	// 的同一条目行（U-04 的 "* " 前缀由渲染层统一加一次，避免双前缀）。
	locUnauthorizedReason    = "未授权存储（先运行 termux-setup-storage）"
	locHomeUnavailableReason = "主目录不可用"
)

// 详情页字段标签（FD-01）。
const (
	fieldName   = "名称"
	fieldFormat = "格式"
	fieldSize   = "大小"
	fieldOwner  = "所有者"
	fieldMode   = "权限"
	// fieldCreated 的宽度与 labelWidth（10 列）一致；Linux/Android 没有可靠的
	// birth time，这里展示的是 ctime 近似值，必须让用户知道（A-11）。
	fieldCreated = "创建时间（近似）"
	fieldModTime = "修改时间"
)

// 输入框标签与占位。
const (
	inputNameLabel   = "名称："
	inputPathLabel   = "路径："
	inputSHA256Label = "SHA-256："
)

// 操作进度标题。
const (
	opCountTitle   = "正在扫描待删除项"
	opDeleteTitle  = "正在删除"
	opPasteTitle   = "正在粘贴"
	opVerifyTitle  = "正在计算 SHA-256"
	opExtractTitle = "正在解压"
)

// 详情页校验结果文案（FD-04）。
const (
	verifyMatchText     = "匹配"
	verifyMismatchText  = "不匹配"
	verifyInvalidText   = "不是有效的 SHA-256"
	verifyCanceledText  = "校验已中断"
	verifyActualPrefix  = "实际 SHA-256："
	verifyTargetPrefix  = "目标 SHA-256："
	verifyUnsupported   = "目录不支持 SHA-256 校验"
	scanCountPrefix     = "已扫描 "
	scanCountSuffix     = " 项"
	scanBytesPrefix     = " / 累计 "
	scanSkippedTemplate = "已跳过 %d 项（权限不足）"
)

// SAF 虚拟路径 / FM-18 降级文案（M9）。
const (
	// locLocalLabel 是位置屏「本地存储」项（V-05）。
	locLocalLabel = "本地存储"
	// safUnavailableBaseReason 是没有 storage 能力包时的裸原因（V-02）。
	safUnavailableBaseReason = "本地存储不可用"
	// safEmptyRootHint 是 SAF 根没有任何已添加目录时的提示（V-06）。
	safEmptyRootHint = "尚未添加目录；请到「其他 → 附加包管理」打开本地存储管理"
	// safReasonPreview 是 SAF 下预览不可用的原因（FM-18）。
	safReasonPreview = "本地存储不支持预览"
	// safReasonRename 是 SAF 下重命名不可用的原因（FM-18）。
	safReasonRename = "本地存储不支持重命名"
	// safReasonOwner 是 SAF 下所有者不可用的原因（FM-18）。
	safReasonOwner = "本地存储不支持所有者"
	// safReasonMode 是 SAF 下修改权限不可用的原因（FM-18）。
	safReasonMode = "本地存储不支持修改权限"
	// safReasonTime 是 SAF 下修改时间不可用的原因（FM-18）。
	safReasonTime = "本地存储不支持修改时间"
	// safFieldDash 是详情页 SAF 不可用字段的占位值。
	safFieldDash = "—"
	// errSAFTempFailed 是 SAF 解压/校验的 $TMPDIR 中转失败前缀（V-10）。
	errSAFTempFailed = "本地存储临时文件失败: %s"
	// skippedSymlinkLogFormat 是解压回写 SAF 时跳过符号链接的日志（FM-18）。
	skippedSymlinkLogFormat = "已跳过符号链接：%s"
)

// 扩展包入口文案（CHG-005 / FM-07 / PK-09 / K-EXT）。
const (
	// extensionContextFormat 是扩展包选择屏的顶栏标题模板。
	extensionContextFormat = "扩展 %s"
	// extensionMissingFormat 是不可用包的裸原因模板（U-04 前缀由渲染层加）。
	extensionMissingFormat = "缺少 %s"
	// extensionMissingUnknown 是 requires 缺失列表异常的兜底原因。
	extensionMissingUnknown = "缺少依赖"
	// extensionUnavailableFormat 是按 Enter 调用不可用包时的提示模板。
	extensionUnavailableFormat = "缺少 %s，扩展包不可用"
	// extensionUnavailableUnknown 是缺失列表异常时的兜底提示。
	extensionUnavailableUnknown = "缺少依赖，扩展包不可用"
)

// 磁盘镜像弹窗文案（FM-04 第 6 类）。
const (
	diskImageTitle     = "磁盘镜像"
	diskImagePrompt    = "磁盘镜像需手动挂载，不会调用 termux-open。"
	diskImageHint      = "可用 losetup/mount 手动挂载（需 root 或 Termux 支持挂载的环境）。"
	diskImageCloseHint = "Enter/Esc 关闭"
)

// 操作菜单文案（FM-07, K-FM-02）。
const (
	// menuTitleParent 是 ../ 上操作菜单的标题。
	menuTitleParent = "../"
	// menuCellSelectedPrefix 是菜单当前格的标记（占 2 列）。
	menuCellSelectedPrefix = "> "
)

// 通用提示。
const (
	noticeEmptyClipboard   = "粘贴板为空：先用 Ctrl+C 复制或 Ctrl+X 剪切"
	noticeSelectFirst      = "请先把光标移到要操作的项目上"
	noticeOpenFormat       = "已交给系统程序打开"
	noticeMultiOn          = "多选模式已开启"
	noticeMultiOff         = "多选模式已关闭，已清除选择"
	noticeRenameNoop       = "名称未变化"
	noticeReadSkippedFmt   = "有 %d 项无法读取（权限不足）"
	noticePasteSkippedFmt  = "已粘贴 %d 项，跳过 %d 项"
	noticePasteDoneFmt     = "已粘贴 %d 项"
	noticePasteCanceled    = "粘贴已中断，未完成的副本已清理"
	noticeDeleteDoneFmt    = "已删除 %d 项"
	noticeDeleteCanceled   = "删除已中断"
	noticeCountCanceled    = "统计已中断"
	noticeCreatedFmt       = "已创建：%s"
	noticeRenamedFmt       = "已重命名为：%s"
	noticePathNotExist     = "路径不存在"
	noticePathNotDir       = "不是目录"
	noticePathDeniedFmt    = "路径不可读：%s"
	noticeMissingToolFmt   = "* 缺少 %s，请执行 pkg install %s"
	noticeOpenFailedPrefix = "termux-open 失败："
	noticePasteFailedFmt   = "粘贴未完成：已完成 %d 项（可能已产生部分副本），跳过 %d 项：%s"
	noticeCutFailedFmt     = "剪切未完成：已完成 %d 项；%s"
	noticeDeleteFailedFmt  = "删除未完成：已删除 %d 项（可能仍有残留）：%s"
	noticeSortSaveFailed   = "排序设置保存失败：%s"
	noticeReloadFailedFmt  = "无法读取目录：%s"
	noticeNoHome           = "无法定位用户主目录，已从 / 开始"
	noticeOpFailedPrefix   = "操作失败："
	// restoreTargetFailedFormat 是覆盖粘贴还原旧目标失败时的错误模板（保留底层错误）。
	restoreTargetFailedFormat = "%w（恢复旧目标失败：%v）"
	scanFailedPrefix          = "目录扫描失败："
	verifyFailedPrefix        = "校验失败："
	noticeCopiedFmt           = "已标记复制 %d 项，按 Ctrl+V 粘贴"
	noticeCutFmt              = "已标记剪切 %d 项，按 Ctrl+V 粘贴"
	noticePathEmpty           = "请输入路径"
	// sourceRemoveFailedMsg 是剪切「已复制但源删除失败」的错误文案。
	sourceRemoveFailedMsg = "源删除失败，目标副本已保留"
	// opInternalPanicFmt 是后台任务 panic 被兜住后的错误文案。
	opInternalPanicFmt = "操作内部错误：%v"
)

// measureProgressText 渲染粘贴「统计源大小」阶段的进度文案（U-05）。
func measureProgressText(items, bytes int64) string {
	return fmt.Sprintf("正在统计源大小：已扫描 %d 项 / %s", items, FormatSize(bytes))
}

// 弹窗文案。
const (
	modalDeleteTitle       = "删除确认"
	modalNewTitle          = "新建"
	modalConflictTitle     = "目标已存在"
	modalConflictAllLabel  = "全部应用"
	modalConflictOverwrite = "覆盖"
	modalConflictSkip      = "跳过"
	modalConflictRename    = "重命名"
	modalConfirmHint       = "y/Enter 确认    n/Esc 取消"
	modalInputHint         = "Enter 提交    Esc 取消"
	modalChoiceHint        = "←→ 选择    Enter 执行    Esc 取消"
	modalDeleteSingleFmt   = "删除 %s？"
	modalDeleteDirFmt      = "删除目录 %s（共 %d 项）？"
	modalDeleteMultiFmt    = "删除已选的 %d 项（共 %d 个条目）？"
	modalRenameTitle       = "重命名"
	modalVerifyTitle       = "校验 SHA-256"
	modalNewFileTitle      = "新建文件"
	modalNewDirTitle       = "新建目录"
	modalPathTitle         = "输入路径"
	nameEmptyMsg           = "名称不能为空"
	nameNULMsg             = "名称不能包含 NUL 字符"
	nameSlashMsg           = "名称不能包含斜杠"
	nameDotMsg             = "名称不能是单点或双点特殊名"
	nameTooLongMsg         = "名称过长，最多 255 字节"
	shaInvalidMsg          = "不是有效的 SHA-256"
	errNameConflictMsg     = "同名已存在，不会覆盖"
	errUnsupportedMsg      = "不支持的条目类型"
	errPasteIntoSelfMsg    = "不能粘贴到自身或其子目录"
)

// formatLabelsBySuffix 是详情页「格式」字段的扩展名映射（FD-01）。
var formatLabelsBySuffix = map[string]string{
	".go": "Go source", ".md": "Markdown", ".txt": "纯文本", ".json": "JSON",
	".yaml": "YAML", ".yml": "YAML", ".toml": "TOML", ".ini": "INI",
	".conf": "配置", ".cfg": "配置", ".log": "日志", ".sh": "Shell 脚本",
	".bash": "Shell 脚本", ".py": "Python 源码", ".js": "JavaScript",
	".ts": "TypeScript", ".css": "CSS", ".xml": "XML",
	".html": "HTML", ".htm": "HTML", ".xhtml": "XHTML", ".mht": "MHT",
	".zip": "ZIP 归档", ".7z": "7z 归档", ".rar": "RAR 归档",
	".tar": "tar 归档", ".tar.gz": "tar.gz 归档", ".tgz": "tar.gz 归档",
	".apk": "Android 安装包",
}

// 解压 UI 文案（AR-06）。
const (
	extractPromptFormat     = "解压 %s 到当前目录？"
	extractConflictHeader   = "目标目录已有 %d 个同名文件："
	extractConflictMore     = "  … 其余 %d 个"
	extractOverwritePrompt  = "覆盖已有文件后继续解压？"
	extractProgressFormat   = "已解压 %d/%d"
	extractProgressUnknown  = "正在解压（条目总数未知）"
	extractStartedLogFormat = "开始解压 %s"
	noticeExtractDoneFormat = "已解压 %d 个文件到 %s"
	noticeExtractCanceled   = "已中断，部分文件已解压"
	noticeExtractCanceledBy = "已取消解压"
	noticeZipBombStopped    = "压缩包解压后总大小超过 4GB（安全阈值），已中止解压"
)

// 预览服务器文案（PV-01..PV-05）。
const (
	previewHost            = "127.0.0.1"
	previewPromptText      = "关闭服务器？"
	previewServingLogFmt   = "serving %s"
	previewListeningLogFmt = "listening on %s"
	previewRequestLogFmt   = "%s %s %d"
	previewServerErrLogFmt = "服务器错误：%s"
	previewBrowserOpened   = "浏览器已打开"
	previewLogTimeFormat   = "15:04:05"
	previewStartFailedFmt  = "预览服务器启动失败：%s"
	previewOpenFailedFmt   = "打开浏览器失败：%s"
	previewMissingToolLog  = "未找到 termux-open，无法自动打开浏览器"
)

// 编辑器文案（ED-01..ED-03）。
const (
	defaultEditorName     = "nano"
	editorMissingFirstFmt = "* 未找到编辑器 %s"
	editorMissingInstall  = "请执行：pkg install %s"
	editorMissingHint     = "或设置环境变量 EDITOR=你的编辑器"
	noticeEditorDone      = "编辑器已退出"
	noticeEditorFailedFmt = "编辑器退出异常：%s"
)

// webOpenTitleFormat 渲染网页弹窗标题。
func webOpenTitle(name string) string {
	return "打开 " + name
}

// extractPromptText 渲染解压弹窗标题。
func extractPromptText(name string) string {
	return fmt.Sprintf(extractPromptFormat, name)
}

// extractProgressText 渲染解压进度文案（total=0 表示条目总数未知）。
func extractProgressText(done, total int) string {
	if total <= 0 {
		if done > 0 {
			return fmt.Sprintf("%s（已解压 %d 个条目）", extractProgressUnknown, done)
		}
		return extractProgressUnknown
	}
	return fmt.Sprintf(extractProgressFormat, done, total)
}

// extractStartedLine 渲染解压开始日志。
func extractStartedLine(name string) string {
	return fmt.Sprintf(extractStartedLogFormat, name)
}

// previewStartFailedNotice 渲染预览服务器启动失败提示。
func previewStartFailedNotice(err error) string {
	return fmt.Sprintf(previewStartFailedFmt, err.Error())
}

// previewOpenFailedNotice 渲染打开浏览器失败提示。
func previewOpenFailedNotice(err error) string {
	return fmt.Sprintf(previewOpenFailedFmt, err.Error())
}

// editorMissingLines 渲染编辑器缺失屏的三行说明。
func editorMissingLines(editor, pkg string) []string {
	return []string{
		fmt.Sprintf(editorMissingFirstFmt, editor),
		fmt.Sprintf(editorMissingInstall, pkg),
		editorMissingHint,
	}
}

// editorFailedNotice 渲染编辑器异动提示。
func editorFailedNotice(err error) string {
	return fmt.Sprintf(noticeEditorFailedFmt, err.Error())
}

// previewHints 返回预览屏底栏提示（PV-02）。
func previewHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "esc", Desc: "关闭服务器"},
		{Keys: "←→", Desc: "切换"},
		{Keys: "⏎", Desc: "执行"},
	}
}

// editorMissingHints 返回编辑器缺失屏底栏提示。
func editorMissingHints() []ui.Hint {
	return []ui.Hint{{Keys: "⏎/esc", Desc: "返回列表"}}
}

// extensionContextText 返回 K-EXT 扩展包选择屏的顶栏标题：扩展 <文件名>。
func extensionContextText(name string) string {
	return fmt.Sprintf(extensionContextFormat, name)
}

// extensionMissingReason 返回不可用扩展包的裸原因（requires 缺失）。
func extensionMissingReason(missing []string) string {
	if len(missing) == 0 {
		return extensionMissingUnknown
	}
	return fmt.Sprintf(extensionMissingFormat, strings.Join(missing, ", "))
}

// extensionUnavailableNotice 返回调用不可用扩展包时的红字提示。
func extensionUnavailableNotice(missing []string) string {
	if len(missing) == 0 {
		return extensionUnavailableUnknown
	}
	return fmt.Sprintf(extensionUnavailableFormat, strings.Join(missing, ", "))
}

// selectContextText 返回 FM-15 选择模式的顶栏上下文：选择文件 <路径>。
func selectContextText(dir string) string {
	return contextSelectPrefix + dir
}

// listHints 返回文件管理列表的底栏提示（U-02）。
func listHints(inMulti bool, selected int) []ui.Hint {
	if inMulti {
		return []ui.Hint{
			{Keys: "已选", Desc: fmt.Sprintf("%d 项｜q 退出多选", selected)},
			{Keys: "空格", Desc: "勾选"},
			{Keys: "esc", Desc: "退出多选"},
		}
	}
	// 2026-12-05 用户要求：底栏不写 ↑↓「移动」（常识，白占空间）；
	// q 退出必须出现在前 3 条，否则窄屏会被 U-02 从尾部丢弃。
	return []ui.Hint{
		{Keys: "⏎", Desc: "打开"},
		{Keys: "空格×2", Desc: "操作菜单"},
		{Keys: "q", Desc: "退出"},
		{Keys: "esc", Desc: "上级"},
		{Keys: "ctrl+c", Desc: "复制"},
		{Keys: "ctrl+x", Desc: "剪切"},
		{Keys: "ctrl+v", Desc: "粘贴"},
		{Keys: "s", Desc: "排序"},
	}
}

// selectHints 返回 FM-15 选择模式的底栏提示。
func selectHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "↑↓", Desc: "移动"},
		{Keys: "⏎", Desc: "选择"},
		{Keys: "esc", Desc: "取消"},
	}
}

// extensionHints 返回扩展包选择屏底栏提示（K-EXT-01）。
func extensionHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "↑↓", Desc: "选择"},
		{Keys: "⏎", Desc: "执行"},
		{Keys: "esc", Desc: "返回"},
	}
}

// menuHints 返回操作菜单的底栏提示（K-FM-02）。
func menuHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "↑↓←→", Desc: "选择"},
		{Keys: "⏎", Desc: "执行"},
		{Keys: "esc/q", Desc: "关闭"},
	}
}

// infoHints 返回信息弹窗的底栏提示。
func infoHints() []ui.Hint {
	return []ui.Hint{{Keys: "⏎/esc", Desc: "关闭"}}
}

// detailHints 返回详情页底栏提示（K-FD）。
func detailHints(scanning bool) []ui.Hint {
	if scanning {
		return []ui.Hint{
			{Keys: "esc", Desc: "中断扫描"},
			{Keys: "↑↓", Desc: "字段/按钮"},
		}
	}
	return []ui.Hint{
		{Keys: "↑↓", Desc: "字段/按钮"},
		{Keys: "←→", Desc: "切换按钮"},
		{Keys: "⏎", Desc: "执行"},
		{Keys: "esc", Desc: "关闭"},
	}
}

// sortHints 返回排序屏底栏提示（K-SORT）。
func sortHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "↑↓", Desc: "移动"},
		{Keys: "←→", Desc: "改值"},
		{Keys: "⏎", Desc: "应用"},
		{Keys: "esc", Desc: "不保存"},
	}
}

// locationHints 返回位置屏底栏提示（K-LOC）。
func locationHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "↑↓", Desc: "选择"},
		{Keys: "⏎", Desc: "进入"},
		{Keys: "esc", Desc: "返回"},
	}
}

// opHints 返回长任务屏底栏提示（U-05）。
func opHints() []ui.Hint {
	return []ui.Hint{{Keys: "ctrl+c", Desc: "中断并返回"}}
}

// confirmHints 返回确认弹窗底栏提示（K-MODAL）。
func confirmHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "y/⏎", Desc: "确认"},
		{Keys: "n/esc", Desc: "取消"},
	}
}

// inputHints 返回输入弹窗底栏提示（K-MODAL）。
func inputHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "⏎", Desc: "提交"},
		{Keys: "esc", Desc: "取消"},
	}
}

// conflictHints 返回冲突弹窗底栏提示。
func conflictHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "←→", Desc: "选择"},
		{Keys: "⏎", Desc: "执行"},
		{Keys: "esc", Desc: "跳过"},
	}
}

// buttonModalHints 返回解压/网页选择弹窗底栏提示。
func buttonModalHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "←→", Desc: "选择"},
		{Keys: "⏎", Desc: "执行"},
		{Keys: "esc", Desc: "取消"},
	}
}

// choiceHints 返回新建类型选择弹窗底栏提示。
func choiceHints() []ui.Hint {
	return []ui.Hint{
		{Keys: "←→", Desc: "选择"},
		{Keys: "⏎", Desc: "下一步"},
		{Keys: "esc", Desc: "取消"},
	}
}

// scanProgressText 渲染目录扫描进度文案（FD-02）。
func scanProgressText(count, bytes int64) string {
	return scanCountPrefix + fmt.Sprintf("%d", count) + scanCountSuffix + scanBytesPrefix + FormatSize(bytes)
}

// scanSkippedText 渲染扫描中跳过的条目数（A-11）。
func scanSkippedText(skipped int64) string {
	return fmt.Sprintf(scanSkippedTemplate, skipped)
}

// opProgressText 渲染长任务进度文案（U-05）。
func opProgressText(doneBytes, totalBytes, doneItems, totalItems int64) string {
	return fmt.Sprintf("%s / %s（%d/%d 项）", FormatSize(doneBytes), FormatSize(totalBytes), doneItems, totalItems)
}

// countProgressText 渲染删除前统计进度文案。
func countProgressText(doneItems int64) string {
	return scanCountPrefix + fmt.Sprintf("%d", doneItems) + scanCountSuffix
}

// deleteProgressText 渲染删除进度文案。
func deleteProgressText(doneItems, totalItems int64) string {
	return fmt.Sprintf("已删除 %d/%d 项", doneItems, totalItems)
}

// pasteSkippedNotice 渲染粘贴完成但存在跳过项的提示。
func pasteSkippedNotice(copied, skipped int) string {
	return fmt.Sprintf(noticePasteSkippedFmt, copied, skipped)
}

// pasteDoneNotice 渲染粘贴完成提示。
func pasteDoneNotice(copied int) string {
	return fmt.Sprintf(noticePasteDoneFmt, copied)
}

// deleteDoneNotice 渲染删除完成提示。
func deleteDoneNotice(count int64) string {
	return fmt.Sprintf(noticeDeleteDoneFmt, count)
}

// createdNotice 渲染新建完成提示。
func createdNotice(name string) string {
	return fmt.Sprintf(noticeCreatedFmt, name)
}

// renamedNotice 渲染重命名完成提示。
func renamedNotice(name string) string {
	return fmt.Sprintf(noticeRenamedFmt, name)
}

// missingToolNotice 渲染缺少外部工具提示（A-11）。
func missingToolNotice(tool, pkg string) string {
	return fmt.Sprintf(noticeMissingToolFmt, tool, pkg)
}

// reloadFailedNotice 渲染目录读取失败提示。
func reloadFailedNotice(err error) string {
	return fmt.Sprintf(noticeReloadFailedFmt, err.Error())
}

// readSkippedNotice 渲染条目读取跳过提示。
func readSkippedNotice(skipped int) string {
	return fmt.Sprintf(noticeReadSkippedFmt, skipped)
}

// sortSaveFailedNotice 渲染排序保存失败提示（A-11）。
func sortSaveFailedNotice(err error) string {
	return fmt.Sprintf(noticeSortSaveFailed, err.Error())
}

// deleteDirConfirm 渲染目录删除确认正文。
func deleteDirConfirm(name string, count int64) string {
	return fmt.Sprintf(modalDeleteDirFmt, name, count)
}

// deleteSingleConfirm 渲染单文件删除确认正文。
func deleteSingleConfirm(name string) string {
	return fmt.Sprintf(modalDeleteSingleFmt, name)
}

// deleteMultiConfirm 渲染多选删除确认正文。
func deleteMultiConfirm(selected, count int64) string {
	return fmt.Sprintf(modalDeleteMultiFmt, selected, count)
}

// verifyMismatchDetail 渲染校验不匹配的实际值。
func verifyMismatchDetail(actual string) string {
	return verifyActualPrefix + actual
}

// verifyMatchDetail 渲染校验匹配的目标值。
func verifyMatchDetail(target string) string {
	return verifyTargetPrefix + target
}

// pathDeniedNotice 渲染路径不可读提示。
func pathDeniedNotice(err error) string {
	return fmt.Sprintf(noticePathDeniedFmt, err.Error())
}

// copyNotice 渲染复制标记提示。
func copyNotice(count int) string {
	return fmt.Sprintf(noticeCopiedFmt, count)
}

// cutNotice 渲染剪切标记提示。
func cutNotice(count int) string {
	return fmt.Sprintf(noticeCutFmt, count)
}

// opFailedNotice 渲染操作失败提示。
func opFailedNotice(err error) string {
	return noticeOpFailedPrefix + err.Error()
}

// pasteFailedNotice 渲染粘贴/复制中途失败提示（含已完成项数）。
func pasteFailedNotice(copied, skipped int, err error) string {
	return fmt.Sprintf(noticePasteFailedFmt, copied, skipped, err.Error())
}

// cutFailedNotice 渲染剪切「已复制但源删除失败」提示（目标副本保留）。
func cutFailedNotice(copied int, err error) string {
	return fmt.Sprintf(noticeCutFailedFmt, copied, err.Error())
}

// deleteFailedNotice 渲染删除中途失败提示（含已删除项数）。
func deleteFailedNotice(deleted int64, err error) string {
	return fmt.Sprintf(noticeDeleteFailedFmt, deleted, err.Error())
}

// scanFailedNotice 渲染目录扫描失败提示。
func scanFailedNotice(err error) string {
	return scanFailedPrefix + err.Error()
}

// verifyFailedNotice 渲染校验失败提示。
func verifyFailedNotice(text string) string {
	return verifyFailedPrefix + text
}

// sortSaveFailed 渲染排序保存失败提示。
func sortSaveFailed(err error) string {
	return sortSaveFailedNotice(err)
}

// scanSkipped 渲染扫描跳过提示（供详情页使用）。
func scanSkipped(skipped int64) string {
	return scanSkippedText(skipped)
}
