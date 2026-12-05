// strings.go 集中 internal/mirror 全部面向用户的文案（AGENTS C-04）。
package mirror

import "github.com/ddtftx1/trux-toolbox-core/internal/ui"

const (
	// 顶栏上下文（SPEC U-01）。
	contextTargets      = "换源"
	contextMirrorFormat = "换源 / %s"
	contextBackups      = "备份与回滚"

	// 主屏首项与列表末行（SPEC MR-01 / U-07）。
	autoItemLabel = "自动（最低延迟）"
	eofLabel      = "EOF"

	// 镜像展示名（SPEC MR-02：3–6 个真实国内镜像；来源见 targets.go 注释）。
	mirrorNameTUNA      = "清华 TUNA"
	mirrorNameUSTC      = "中科大 USTC"
	mirrorNameBFSU      = "北外 BFSU"
	mirrorNameNJU       = "南京大学 NJU"
	mirrorNameAliyun    = "阿里云"
	mirrorNameTencent   = "腾讯云"
	mirrorNameHuawei    = "华为云"
	mirrorNameNpmmirror = "淘宝 npmmirror"
	mirrorNameRsproxy   = "字节 rsproxy"
	mirrorNameSJTUG     = "上海交大 SJTUG"
	mirrorNameQiniu     = "七牛 goproxy.cn"
	mirrorNameGoproxyIO = "goproxy.io"

	// 主屏按钮栏（KEYMAP K-MR-03）。
	buttonProbe   = "重新测速"
	buttonBackups = "备份与回滚"
	buttonRefresh = "刷新列表"
	buttonBack    = "返回"

	// 可用性原因，两种原因文案必须不同（SPEC MR-03 / U-04 / A-11）。
	reasonNotInstalled = "未安装"
	reasonNoConfig     = "无配置文件"
	reasonNoPrefix     = "未设置 $PREFIX"

	// 延迟与占位符（SPEC MR-04 / MR-08）。
	statusDash        = "—"
	statusTimeout     = "超时"
	statusLoading     = "加载中"
	syncLoadingText   = "正在获取最后同步时间…"
	backupLoadingText = "正在读取备份…"
	writingText       = "正在写入…"
	latencyFormat     = "%.0fms"
	syncDateLayout    = "2006-01-02"
	backupTimeLayout  = "2006-01-02 15:04:05"

	// 测速进度与提示（SPEC U-05 / KEYMAP K-MR-04）。
	progressLabelFormat              = "已测 %d/%d"
	noticeProbing                    = "正在测速，请稍候"
	noticeProbeBusy                  = "测速进行中，请稍候"
	noticeProbeInterrupted           = "已中断测速，保留已完成结果"
	noticeNoAvailableTargets         = "没有可用的包管理器"
	noticeNoReachableMirror          = "测速完成，但没有任何镜像连通"
	noticeRefreshDone                = "列表已刷新"
	noticeNoBackups                  = "暂无备份"
	noticeWritingBusy                = "正在写入，请稍候"
	noticeWriteCanceling             = "正在取消写入…"
	noticeWriteCanceled              = "已取消写入（原配置已备份）"
	noticeWriteCanceledPartialFormat = "已取消写入，已修改 %d 个文件（原配置已备份）"
	noticeBackupReadFailed           = "读取备份失败："
	noticeNoMirrors                  = "该包管理器没有可用的镜像"
	noticeCanceled                   = "已取消"
	noticeUnavailableFormat          = "%s 不可用：%s"
	noticeMissingHome                = "无法定位用户主目录，备份与写入不可用"
	noticeOperationFailed            = "操作失败："

	// 写入与回滚结果（SPEC MR-10 / A-11）。
	writeSuccessSingleFormat   = "已切换为 %s，需执行 pkg update 生效"
	writeSuccessMultiFormat    = "已切换 %d 个包管理器，需执行 pkg update 生效"
	writePartialFormat         = "已切换 %d 个，失败 %d 个：%s"
	writeWarningsFormat        = "%s（警告：%s）"
	noticeRollbackDone         = "已回滚配置，需执行 pkg update 生效"
	listSeparator              = "、"
	colonSeparator             = "："
	failureFormat              = "%s：%v"
	warningSourcesFormat       = "暂不支持 .sources 格式，已跳过 %s"
	warningNoAptEntryFormat    = "未找到可改写的 Termux 源：%s"
	warningNoConfigFileFormat  = "配置文件不存在，将新建：%s"
	warningSkippedAptFormat    = "已跳过未识别的源行（未修改）：%s（%d 行）"
	warningRotateFormat        = "清理旧备份失败：%v"
	warningAlreadyMirrorFormat = "已是目标镜像，无需修改：%s"

	// 二次确认（KEYMAP K-MODAL / K-MR-01）。
	confirmHint                = "y 确认    n 取消"
	confirmSwitchTitle         = "确认切换镜像？"
	confirmAutoTitleFormat     = "确认自动切换 %d 个包管理器？"
	confirmRollbackTitle       = "确认回滚？"
	confirmTargetLabel         = "目标：%s"
	confirmMirrorLabel         = "镜像：%s"
	confirmModifyLabel         = "将修改：%s"
	confirmAptDirLabel         = "将修改：%s（*.list）"
	confirmBackupLabel         = "执行前会自动备份原配置"
	confirmAutoTargetsLabel    = "将切换：%s"
	confirmAutoFilesLabel      = "将修改 %d 个配置文件，执行前会自动备份"
	confirmRollbackBodyFormat  = "回滚到 %s 的 %s 备份？"
	confirmRollbackBackupLabel = "回滚前会再备份一次当前配置"

	// 底栏行为说明（SPEC U-02）。
	hintSelect    = "选择"
	hintEnter     = "进入/确认"
	hintBack      = "返回"
	hintSwitch    = "切换"
	hintRollback  = "回滚"
	hintInterrupt = "中断"
	hintConfirm   = "确认"
	hintCancel    = "取消"

	// 错误信息（最终会进入 UI 提示，同样集中管理）。
	errMsgBackupDirFormat     = "创建备份目录失败：%v"
	errMsgBackupCopyFormat    = "备份 %s 失败：%v"
	errMsgBackupMetaFormat    = "写入备份元数据失败：%v"
	errMsgRollbackBackup      = "回滚前备份失败：%v"
	errMsgRestoreFormat       = "恢复 %s 失败：%v"
	errMsgReadFormat          = "读取 %s 失败：%v"
	errMsgWriteFormat         = "写入 %s 失败：%v"
	errMsgGoLookupFormat      = "找不到 go 命令：%v"
	errMsgGoEnvReadFormat     = "读取 GOPROXY 失败：%v"
	errMsgGoEnvWriteFormat    = "写入 GOPROXY 失败：%v（输出：%s）"
	errMsgNoGoProxyBackup     = "备份中没有 GOPROXY 记录"
	errMsgNoConfigPath        = "目标没有配置文件"
	errMsgNoHomeDir           = "无法定位用户主目录，已禁用备份与写入"
	errMsgPrefixUnset         = "未设置 $PREFIX，无法展开配置路径：%s"
	errMsgHomeUnset           = "无法定位用户主目录，无法展开配置路径：%s"
	errMsgNoAptRewritten      = "没有可改写的 Termux apt 源"
	errMsgUnknownTargetFormat = "未知的换源目标：%s"
	errMsgSyncNoDate          = "release 中没有 Date 行"
	errMsgSyncBadDateFormat   = "无法解析同步时间：%s"
	errMsgSyncStatusFormat    = "HTTP 状态码 %d"
	errMsgSyncNoLastModified  = "响应中没有 Last-Modified"
	errMsgNoResolvedFormat    = "没有可用的解析地址：%s"
	errMsgProbeNeedsIP        = "测速地址必须是已解析的 IP:port（C-05）：%s"
)

// 底栏提示（SPEC U-02，按优先级排列）。
var (
	targetsHints = []ui.Hint{
		{Keys: "↑↓", Desc: hintSelect},
		{Keys: "⏎", Desc: hintEnter},
		{Keys: "esc", Desc: hintBack},
	}
	probeRunningHints = []ui.Hint{
		{Keys: "↑↓", Desc: hintSelect},
		{Keys: "Ctrl+C", Desc: hintInterrupt},
		{Keys: "esc", Desc: hintBack},
	}
	mirrorHints = []ui.Hint{
		{Keys: "↑↓", Desc: hintSelect},
		{Keys: "⏎", Desc: hintSwitch},
		{Keys: "esc", Desc: hintBack},
	}
	backupHints = []ui.Hint{
		{Keys: "↑↓", Desc: hintSelect},
		{Keys: "⏎", Desc: hintRollback},
		{Keys: "esc", Desc: hintBack},
	}
	confirmHints = []ui.Hint{
		{Keys: "y/⏎", Desc: hintConfirm},
		{Keys: "n/esc", Desc: hintCancel},
	}
	writingHints = []ui.Hint{
		{Keys: "Ctrl+C", Desc: hintCancel},
		{Keys: "esc", Desc: hintCancel},
	}
)
