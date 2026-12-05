// strings.go 集中 internal/donate 的错误文案（AGENTS C-04）。
package donate

const (
	// errReadConfigFormat 是读取配置文件失败。
	errReadConfigFormat = "读取捐赠配置 %s 失败: %w"
	// errParseConfigFormat 是 donation JSON 语法错误。
	errParseConfigFormat = "解析捐赠配置 %s 失败: %w"
	// errEncodeQRFormat 是二维码内容无法编码。
	errEncodeQRFormat = "二维码内容无法编码: %v"
	// errTooLargeMessage 是二维码超过可渲染尺寸（version 10+，57 模块起）。
	errTooLargeMessage = "二维码内容过长，超出终端渲染上限"
)
