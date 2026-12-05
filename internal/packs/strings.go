// strings.go 集中 internal/packs 面向用户的文案（AGENTS C-04）。
package packs

const (
	// 扫描阶段产生的 ScanError.Reason，会原样展示给用户（PK-05）。
	scanReasonMissingManifest         = "缺少 manifest.json"
	scanReasonReadManifest            = "读取 manifest.json 失败：%v"
	scanReasonParseManifest           = "manifest.json 不是合法 JSON：%v"
	scanReasonManifestTooLarge        = "manifest.json 超过 %d 字节上限"
	scanReasonBadSchema               = "schema 必须为 1，实际为 %d"
	scanReasonBadName                 = `name 不合法，必须匹配 ^[a-z][a-z0-9-]{1,31}$`
	scanReasonMissingDisplay          = "display 不能为空"
	scanReasonMissingVersion          = "version 不能为空"
	scanReasonBadTimeout              = "timeout_sec 必须在 %d..%d 秒之间，实际为 %d"
	scanReasonBadAccept               = "accepts 扩展名不合法（必须小写、以 . 开头、点后有内容）：%q"
	scanReasonBadAcceptsKind          = `accepts_kind 只能是 "file" 或 "dir"，实际为 %q`
	scanReasonDuplicateName           = "包名 %q 重复：按 order 取目录 %q 为生效项"
	scanReasonCapabilityKind          = "capabilities 含未知 kind：%q"
	scanReasonCapabilityOp            = "capabilities.archive.ops 只能包含 unpack/pack，实际为 %q"
	scanReasonCapabilityFormat        = "capabilities.archive.formats 不合法（必须小写、以 . 开头、点后有内容）：%q"
	scanReasonCapabilityBuiltinFormat = "capabilities.archive.formats 不得包含主包内置格式：%q"
	scanReasonCapabilityBuiltinAlgo   = "capabilities.hash.algos 不得包含主包内置算法 %s：%q"
	scanReasonCapabilityStorageExtra  = "capabilities.storage 不能带 ops/formats/algos"
	scanReasonMissingEntry            = "entry 不能为空"
	scanReasonAbsoluteEntry           = "entry 必须是相对包目录的路径"
	scanReasonEscapingEntry           = "entry 不得包含 .. 或越出包目录"
	scanReasonMissingEntryFile        = "entry 指向的文件不存在：%s"
	scanReasonEntryNotRegular         = "entry 不是普通文件：%s"
	scanReasonEntryNotExecutable      = "entry 不可执行：%s"
	scanReasonEntryStat               = "entry 状态读取失败：%v"
	scanReasonReadPacksDir            = "读取附加包目录失败：%v"
	scanReasonResolvePacksDir         = "解析附加包目录路径失败：%v"
	scanReasonResolvePackDir          = "解析附加包目录的真实路径失败：%v"

	// ScanError.Error 的展示格式：有包名时带目录名，目录级错误只带路径。
	scanErrorFormat    = "附加包 %s（%s）：%s"
	scanDirErrorFormat = "附加包目录 %s：%s"

	// 缺依赖命令列表的分隔符。
	missingCommandsSeparator = "、"

	// 调用协议相关文案。
	requestEncodeFailure  = "请求 JSON 编码失败：%v"
	badResultLine         = "结果行不是合法 JSON：%v"
	badResultSchemaFormat = "结果行 schema 必须为 1，实际为 %d"
	noResultText          = "附加包未按协议输出结果行"
	timeoutText           = "附加包执行超时"
	canceledText          = "附加包调用已取消"
	unavailableFormat     = "附加包不可用，缺少依赖命令：%s"
	missingEntryText      = "附加包缺少 entry"
	crashErrorFormat      = "附加包异常退出：%v"
	crashErrorTailFormat  = "附加包异常退出：%v\nstderr 尾部（最多 %d 行）：\n%s"
	stderrTailFormat      = "stderr 尾部（最多 %d 行）：\n%s"

	// 输出超限提示（PK-05：附加包刷屏不得拖垮主包）。
	outputTruncatedText = "（输出已截断）"
)
