// strings.go 集中 internal/vfs 的错误文案（AGENTS C-04）。
package vfs

const (
	// errUnavailableText 是没有 SAF 提供者时的明确错误（任务要求原文）。
	errUnavailableText = "本地存储不可用"
	// errNotSAFText 是路径不是 SAF 虚拟路径时的错误。
	errNotSAFText = "不是本地存储路径"
	// errPluginFailedText 是附加包返回 ok:false 但没给 error 时的兜底文案。
	errPluginFailedText = "本地存储操作失败"
	// errPluginFailedFormat 是附加包失败文案前缀（V-08：一行 error 文案）。
	errPluginFailedFormat = "本地存储操作失败: %s"
	// errDataFormat 是附加包 data 结构不符合 PK-24 时的错误。
	errDataFormat = "本地存储返回数据格式错误: %w"
	// errNotFoundFormat 是 Stat 找不到条目时的错误。
	errNotFoundFormat = "本地存储中找不到: %s"
	// errTempCreateFormat 是创建中转临时文件失败。
	errTempCreateFormat = "创建本地存储临时文件失败: %w"
	// errTempWriteFormat 是写中转临时文件失败。
	errTempWriteFormat = "写本地存储临时文件失败: %w"
	// errTempReadFormat 是读取中转临时文件失败。
	errTempReadFormat = "读取本地存储临时文件失败: %w"
	// errWriteClosed 是向已 Close 的 Create 写入端写入。
	errWriteClosed = "写入已关闭的本地存储文件"
)
