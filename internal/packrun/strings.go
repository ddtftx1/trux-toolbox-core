// strings.go 集中 internal/packrun 的错误文案与协议常量（AGENTS C-04）。
package packrun

const (
	// opInvoke 是融合模式唯一的请求操作。
	opInvoke = "invoke"
	// missingSeparator 是 requires 缺失命令的分隔符。
	missingSeparator = ", "
	// errTimeoutMessage 是 300s 超时文案。
	errTimeoutMessage = "附加包调用超时（300s）"
	// errUnavailableFormat 是附加包不可用（requires 缺失）文案。
	errUnavailableFormat = "附加包不可用（缺少命令: %s）"
	// errMissingEntryMessage 是入口为空的文案。
	errMissingEntryMessage = "附加包入口为空"
	// errEncodeRequestFormat 是请求编码失败文案。
	errEncodeRequestFormat = "编码附加包请求失败: %w"
	// errInvokeFailedFormat 是进程失败且无有效结果行的文案。
	errInvokeFailedFormat = "附加包执行失败: %v（stderr: %s）"
	// errResultMissingFormat 是 stdout 无可解析结果行的文案。
	errResultMissingFormat = "附加包未输出有效结果行: %v（stderr: %s）"
)
