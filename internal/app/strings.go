// strings.go 集中 internal/app 面向用户的文案（AGENTS C-04）。
package app

import "github.com/ddtftx1/trux-toolbox-core/internal/ui"

const (
	// appTitlePrefix 是顶栏左侧标题前缀（SPEC U-01）。
	appTitlePrefix = "TruxToolbox v"

	// 主菜单一级栏目（SPEC MM-01）。
	menuCategoryFiles   = "文件"
	menuCategoryNetwork = "网络类"
	menuCategoryTermux  = "Termux 配置"
	menuCategoryOther   = "其他"

	// 主菜单二级条目（SPEC MM-01 / MM-04：中英文之间不加空格）。
	menuFileManager    = "文件管理器"
	menuVerifyFile     = "校验文件"
	menuUncompressFile = "解压缩文件"
	menuPing           = "网络Ping"
	menuDNS            = "网络DNS解析"
	menuMirror         = "换源"
	menuDownload       = "下载"
	menuSettings       = "设置"
	menuPackManager    = "附加包管理"
	menuAbout          = "关于"
	menuQuit           = "退出"

	// unavailablePrefix 是不可用项前缀（SPEC U-04）。
	unavailablePrefix = "* "

	contextMain    = "主菜单"
	contextConfirm = "确认"
	contextAlert   = "提示"

	// imeHintText/imeHintAction 是首次启动输入法提示（SPEC U-06 / BUG-006）。
	imeHintText   = "建议切换到英文输入法，否则字母快捷键会失效"
	imeHintAction = "（按 Enter 关闭）"

	quitModalTitle   = "退出 TruxToolbox?"
	quitModalButtons = "y 确认    n 取消"

	eofRow = "EOF"

	noticeNoConfigDir               = "无法定位配置目录，设置不会保存"
	noticeConfigSaveFailedPrefix    = "配置保存失败: "
	noticeConfigReadFailedPrefix    = "无法读取配置，已使用默认设置: "
	noticeConfigCorrupt             = "配置文件损坏，已使用默认设置（再次保存时会备份原文件）"
	noticeModuleMissing             = "该模块尚未接入"
	noticePackDisabledPrefix        = "不可用: "
	noticeHomeDirFailed             = "无法定位用户主目录，部分模块可能使用默认目录"
	noticeGetwdFailed               = "无法获取当前目录，附加包工作目录可能不可用"
	noticePackStateReadFailedPrefix = "无法读取附加包状态，已按全部启用处理: "
	noticePackStateCorrupt          = "附加包状态文件损坏，已按全部启用处理"

	// —— 设置屏（SPEC K-SET）——
	settingsToggleLabel = "启动时提示切换英文输入法"
	settingsOn          = "开"
	settingsOff         = "关"
	settingsSaved       = "已保存"

	// —— 关于屏（SPEC AB-01）——
	aboutFieldProject    = "项目名"
	aboutFieldVersion    = "版本"
	aboutFieldAuthor     = "作者"
	aboutFieldHomepage   = "个人主页"
	aboutFieldEmail      = "反馈邮箱"
	aboutFieldLicense    = "许可证"
	aboutFieldComponents = "第三方组件"
	// aboutFieldDonate 是 AB-04 条件字段（第三方组件之后、致谢之前）。
	aboutFieldDonate = "捐赠"
	aboutFieldThanks = "致谢"
	aboutThanksEmpty = "—"
	aboutActionOpen  = "⏎ 打开"
	aboutActionCopy  = "⏎ 复制"
	aboutActionEnter = "⏎ 进入"
	aboutCopied      = "已复制到剪贴板"
	aboutFeedbackKey = "✓"
	aboutSkipPrefix  = "* 已跳过 "
	aboutSkipSuffix  = " 个附加包:"
	// aboutComponentsHeader 是组件子菜单标题（UnRAR 限制说明必须可见）。
	aboutComponentsHeader = "第三方组件（UnRAR 仅解压，不可用于压缩）"
	// aboutComponentsContextSuffix 是组件子菜单的顶栏上下文后缀。
	aboutComponentsContextSuffix = " / 第三方组件"
	aboutMissingOpen             = "* 未找到 termux-open"
	aboutMissingCopy             = "* 未找到 termux-clipboard-set"
	aboutInstallAPI              = "请安装 Termux:API 应用并执行：pkg install termux-api"
	aboutCurrentHomepage         = "当前主页："
	aboutCurrentEmail            = "当前邮箱："
	aboutCopyFailed              = "复制失败："
	aboutOpenFailed              = "打开浏览器失败："
	// —— AB-04 捐赠 ——
	aboutDonateContext      = "捐赠"
	aboutDonateMultiFormat  = "%d 个渠道 >"
	aboutDonateTooNarrow    = "终端太窄，无法显示二维码（需 ≥%d 列）"
	aboutDonateFallback     = "二维码内容："
	aboutDonateScanHint     = "* 用另一台设备扫码"
	aboutDonateCopied       = "* 已复制到剪贴板"
	aboutMissingOpenURL     = "* 未找到 termux-open-url"
	aboutCurrentDonateValue = "当前内容："

	// aboutKind* 是外部命令结果消息的类型标记。
	aboutKindCopy       = "copy"
	aboutKindOpen       = "open"
	aboutKindURL        = "donate-url"
	aboutKindImage      = "donate-image"
	aboutKindDonateText = "donate-text"

	// —— 附加包提示 ——
	packMissingPrefix         = "缺少 "
	packInvokeError           = "附加包执行失败"
	noticePackRunFailedPrefix = "无法启动附加包: "
	// noticePackManagerUnavailable 是打开附加包管理失败时的提示（AR-09）。
	noticePackManagerUnavailable = "无法打开附加包管理"
	// packOutputTruncated 提示输出只保留了尾部（PK-05 限长捕获）。
	packOutputTruncated = "（附加包输出已截断，仅保留尾部）"
	// packExtensionReturned 是文件管理器「扩展…」成功返回后的提示。
	packExtensionReturned = "扩展已返回"

	// —— 附加包管理（PN-01..PN-08）——
	packManagerEmpty                    = "尚未安装任何附加包"
	packManagerEnabledTag               = "[启用]"
	packManagerDisabledTag              = "[停用]"
	packManagerSourceDeb                = "deb"
	packManagerSourceGreen              = "绿色"
	packManagerReasonCorrupt            = "清单损坏"
	packManagerReasonDuplicate          = "重复"
	packManagerBusy                     = "执行中…"
	packManagerToggleInvalidNotice      = "该附加包清单无效，不能切换启用状态"
	packManagerToggleDuplicateNotice    = "该附加包与其它目录重名，不能切换"
	packManagerToggleSaveFailedPrefix   = "保存附加包状态失败: "
	packManagerEnabledNotice            = "已启用: "
	packManagerDisabledNotice           = "已停用: "
	packManagerDeleteTitle              = "删除附加包？"
	packManagerDeleteCancelButton       = "取消"
	packManagerDeleteConfirmButton      = "确认"
	packManagerDeleteDebCommandFormat   = "pkg uninstall -y %s"
	packManagerDeleteGreenCommandFormat = "删除目录 %s"
	packManagerDeleteDebFailedPrefix    = "pkg uninstall 失败: "
	packManagerDeleteGreenFailedPrefix  = "删除目录失败: "
	packManagerDeletedNotice            = "已删除: "
	packManagerCleanStateFailedPrefix   = "已删除，但清理启停状态失败: "
)

// 底栏提示（SPEC U-02）。
var (
	mainMenuHints       = []ui.Hint{{Keys: "↑↓", Desc: "选择"}, {Keys: "⏎", Desc: "进入"}, {Keys: "esc", Desc: "退出"}}
	menuLevelItemHints  = []ui.Hint{{Keys: "↑↓", Desc: "选择"}, {Keys: "⏎", Desc: "执行"}, {Keys: "esc", Desc: "返回"}}
	imeHintHints        = []ui.Hint{{Keys: "⏎/esc", Desc: "关闭提示"}}
	quitModalHints      = []ui.Hint{{Keys: "y/⏎", Desc: "确认"}, {Keys: "n/esc", Desc: "取消"}}
	settingsHints       = []ui.Hint{{Keys: "←→", Desc: "切换"}, {Keys: "esc", Desc: "返回"}}
	aboutHints          = []ui.Hint{{Keys: "↑↓", Desc: "选择"}, {Keys: "⏎", Desc: "操作"}, {Keys: "esc", Desc: "返回"}}
	aboutComponentHints = []ui.Hint{{Keys: "↑↓", Desc: "选择"}, {Keys: "esc", Desc: "返回"}}
	aboutDonateHints    = []ui.Hint{
		{Keys: "↑↓", Desc: "选择"},
		{Keys: "⏎", Desc: "执行"},
		{Keys: "esc", Desc: "返回"},
	}
	aboutDonateQRHints = []ui.Hint{{Keys: "esc", Desc: "返回"}}
	alertHints         = []ui.Hint{{Keys: "⏎/esc", Desc: "确定"}}
	packManagerHints   = []ui.Hint{
		{Keys: "↑↓", Desc: "移动"},
		{Keys: "⏎", Desc: "切换启用/停用"},
		{Keys: "d", Desc: "删除"},
		{Keys: "esc", Desc: "返回"},
	}
	packManagerEmptyHints   = []ui.Hint{{Keys: "esc", Desc: "返回"}}
	packManagerConfirmHints = []ui.Hint{
		{Keys: "←→", Desc: "切换"},
		{Keys: "⏎", Desc: "确认"},
		{Keys: "esc", Desc: "取消"},
	}
)
