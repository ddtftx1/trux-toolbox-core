// Package archive 实现归档识别与解压。
//
// 契约：docs/SPEC.md 第 5 节 AR-01..AR-06；环境事实：docs/ENV.md E-02。
// zip 一律用标准库 archive/zip 原生解压（本机 unzip 6.00 不保证 -O 编码转换）；
// 7z / rar / tar.gz 只调用外部命令，不静态链接 unRAR / 7-Zip（AGENTS A-06）。
package archive

import (
	"context"
	"fmt"
)

// Options 是解压的可选回调与行为开关；零值表示不回调进度与日志。
type Options struct {
	// Progress 报告进度。total 为 0 表示条目总数未知（外部工具解压）。
	Progress func(done, total int)
	// Log 接收外部工具 stdout/stderr 的每一行，以及越界条目等警告。
	Log func(line string)
	// AllowOverLimit 允许 zip 解压超过 4GB 安全阈值（M2 第 2 节）。
	//
	// 默认 false：解压前汇总 UncompressedSize64 超过 4GB 时返回 ErrZipBomb，
	// 运行期实际写出字节数超限也会中止。置 true（UI 二次确认后）则跳过这两道
	// 预算，但仍然响应 ctx 取消；返回的错误语义与普通解压一致。
	AllowOverLimit bool
}

// Extract 按 DetectFormat 识别的格式把 src 解压到 dst。
//
// progress 可为 nil；ctx 取消时返回 ctx.Err()，已解压文件保留、不自动回滚。
// 需要逐行日志或更细的返回信息时用 ExtractWithOptions。
func Extract(ctx context.Context, src, dst string, progress func(done, total int)) error {
	return ExtractWithOptions(ctx, src, dst, Options{Progress: progress})
}

// ExtractWithOptions 与 Extract 相同，额外接收逐行日志与行为选项。
func ExtractWithOptions(ctx context.Context, src, dst string, opts Options) error {
	switch DetectFormat(src) {
	case Zip:
		return ExtractZipWithOptions(ctx, src, dst, opts)
	case SevenZ:
		return extractExternal(ctx, src, dst, spec7z, opts)
	case Rar:
		return extractExternal(ctx, src, dst, specRar, opts)
	case TarGz:
		return extractExternal(ctx, src, dst, specTarGz, opts)
	default:
		return ErrUnsupportedFormat
	}
}

// reportProgress 在回调非空时报告一次进度。
func reportProgress(fn func(done, total int), done, total int) {
	if fn != nil {
		fn(done, total)
	}
}

// logf 在日志回调非空时输出一行格式化文案。
func logf(fn func(line string), format string, args ...any) {
	if fn == nil {
		return
	}
	fn(fmt.Sprintf(format, args...))
}
