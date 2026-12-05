// errors.go 定义归档包的结构化错误，供 UI 分支处理（SPEC AR-05 等）。
package archive

import (
	"errors"
	"fmt"
)

// ErrZipBomb 表示 zip 解压后总大小超过 4GB 安全阈值（M2 第 2 节防 zip bomb）。
//
// 常规路径在解压前判定，此时尚未创建任何目标文件；伪造头部大小时运行期预算
// 可能中途判定（已解压文件保留）。调用方（UI）可提示用户确认后，以
// Options.AllowOverLimit = true 重试解压。
var ErrZipBomb = errors.New(zipBombMessage)

// ErrUnsupportedFormat 表示 src 不是本包支持的归档格式（DetectFormat 返回 Unknown）。
var ErrUnsupportedFormat = errors.New(unsupportedFormatMessage)

// ErrToolMissing 表示解压/压缩所需的外部工具不存在（AR-05）。
//
// UI 收到后显示「* 缺少 <Tool>，请执行 pkg install <Pkg>」，不要崩溃。
// 工具存在但无法执行（权限等）不会返回该错误，而是普通错误。
type ErrToolMissing struct {
	// Tool 是可执行文件名，例如 7zz、unrar、tar、rar。
	Tool string
	// Pkg 是 Termux 软件包名，例如 7zip、unrar、tar、rar（ENV E-02）。
	Pkg string
	// Detail 是可选的补充说明（例如「unrar 只能解压，创建 rar 需要 rar 命令」）。
	Detail string
}

// Error 实现 error。
func (e ErrToolMissing) Error() string {
	message := fmt.Sprintf(toolMissingFormat, e.Tool, e.Pkg)
	if e.Detail != "" {
		message += "；" + e.Detail
	}
	return message
}

// ErrOutputTooLarge 表示外部工具输出的行数/字节数超过安全上限。
//
// 典型场景是超大归档（百万级条目）或工具错误刷屏；此时返回结构化错误而不是
// 让 Listing 结果无限占用内存。
type ErrOutputTooLarge struct {
	// Tool 是产生超限输出的工具名，例如 7zz、unrar、tar。
	Tool string
}

// Error 实现 error。
func (e ErrOutputTooLarge) Error() string {
	return fmt.Sprintf(outputTooLargeFormat, e.Tool)
}
