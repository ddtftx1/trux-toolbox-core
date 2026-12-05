// strings.go 集中 internal/archive 面向用户的文案（AGENTS C-04，便于将来翻译）。
package archive

const (
	// 格式展示名（Format.String）。
	formatNameUnknown = "未知"
	formatNameSevenZ  = "7z"
	formatNameZip     = "zip"
	formatNameRar     = "rar"
	formatNameTarGz   = "tar.gz"

	// toolMissingFormat 是 ErrToolMissing 的文案（AR-05）。
	toolMissingFormat = "缺少 %s，请执行 pkg install %s"
	// zipBombMessage 是 ErrZipBomb 的文案（M2 第 2 节防 zip bomb，确认后可重试）。
	zipBombMessage = "压缩包解压后总大小超过 4GB，需要确认后再解压"
	// unsupportedFormatMessage 是 ErrUnsupportedFormat 的文案。
	unsupportedFormatMessage = "不支持的归档格式"
	// outputTooLargeFormat 是 ErrOutputTooLarge 的文案。
	outputTooLargeFormat = "外部工具 %s 的输出超过安全上限，归档条目过多或工具输出异常"

	// 解压过程错误前缀；均以 %w 保留底层错误。
	resolvePathFailedFormat  = "解析目标路径失败: %w"
	openZipFailedFormat      = "打开压缩包失败: %w"
	createDirFailedFormat    = "创建目录 %s 失败: %w"
	createFileFailedFormat   = "创建文件 %s 失败: %w"
	extractEntryFailedFormat = "解压 %s 失败: %w"
	externalFailedFormat     = "外部工具 %s 解压失败: %w"
	toolLookupFailedFormat   = "查找外部工具 %s 失败: %w"
	checkPathFailedFormat    = "检查目标路径 %s 失败: %w"
	chmodDirFailedFormat     = "设置目录 %s 权限失败: %w"
	// 条目枚举（List/ListEntries）的错误前缀；均以 %w 保留底层错误。
	readZipEntriesFailedFormat = "读取压缩包条目失败: %w"
	externalListFailedFormat   = "外部工具 %s 读取条目失败: %w"

	// 解压过程中的警告（交给 Options.Log，A-11 不静默降级）。
	skippedUnsafeEntryFormat = "已跳过越界条目: %s"
	skippedSymlinkFormat     = "已跳过符号链接条目: %s"
	skippedSymlinkPathFormat = "已跳过经过符号链接的条目: %s"
	gbkFallbackFormat        = "文件名 GBK 解码失败，已保留原始字节: %q"
)
