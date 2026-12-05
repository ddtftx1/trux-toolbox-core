// strings.go 集中 internal/download 的面向用户文案、状态标签与格式化（AGENTS C-04）。
package download

import (
	"fmt"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// Context 是顶栏右侧上下文（SPEC U-01）。
const Context = "下载"

// 按钮标签（SPEC DL-03 / KEYMAP K-DL-01）。
const (
	ButtonAdd       = "新增"
	ButtonToggle    = "开始/暂停"
	ButtonCancel    = "取消"
	ButtonClearDone = "清除已完成"
	ButtonLogFull   = "日志全屏"
	ButtonBack      = "返回"
)

// 状态标签。
const (
	statusPendingText  = "等待"
	statusRunningText  = "运行"
	statusPausedText   = "暂停"
	statusDoneText     = "完成"
	statusFailedText   = "失败"
	statusCanceledText = "取消"
	statusUnknownText  = "未知"
)

// 列表与布局文案。
const (
	eofLabel           = "EOF"
	emptyTaskText      = "（暂无下载任务，按「新增」添加链接）"
	unknownSizeText    = "—"
	unknownTotalText   = "?"
	percentPlaceholder = "—"
	urlInputLabel      = "URL: "
	urlInputHint       = "https://example.com/file.bin"
	logSectionTitle    = "日志"
)

// 日志文案。
const (
	logDirText             = "下载目录：%s"
	logStorageFallbackText = "* 未授权存储（先运行 termux-setup-storage），已回退到 %s"
	logAddedText           = "已添加任务：%s"
	logStartText           = "开始下载"
	logPausedText          = "已暂停（保留临时文件，可继续）"
	logCanceledText        = "已取消（已删除临时文件）"
	logFailedText          = "下载失败：%v"
	logClearedText         = "已清除 %d 个已完成任务"
	logInterruptedText     = "已中断当前传输（保留临时文件，可继续）"
	logResumeText          = "从断点续传：已完成 %s / %s"
	logSegmentStartText    = "段 %d/%d 开始（Range bytes=%d-%d）"
	logRetryText           = "第 %d 次重试（%s 后）：%v"
	logFinalizeText        = "已保存到 %s"
	logNoRangeSupportText  = "服务器未声明支持分段下载，将单段下载"
	logUnknownLengthText   = "远端未返回文件大小，将单段下载且无法续传"
	logRestartNoRangeText  = "服务器不支持断点续传，从头开始"
	logMetaStaleText       = "临时文件与远端不匹配，已丢弃并重新开始"
	logMetaCorruptText     = "下载元数据损坏，已丢弃并重新开始"
	logMetaMissingText     = "续传元数据缺失，已丢弃临时文件并重新开始"
	logPartTooLargeText    = "临时文件大于远端文件，已丢弃并重新开始"
	logFallbackStreamText  = "分段下载被服务器拒绝，改为单段下载"
	logConfirmRestartText  = "正在重新下载：%s"
	logMetaSaveFailedText  = "写入续传元数据失败：%v"
	logIdleTimeoutText     = "连接空闲超时，准备重试"
)

// 提示与确认文案。
const (
	noticeEmptyURLText       = "请输入下载链接"
	noticeNoTaskText         = "请先选择一个下载任务"
	noticeAlreadyDoneText    = "任务已完成"
	noticeCannotCancelText   = "当前任务不可取消"
	noticeNoDoneText         = "没有已完成的任务"
	confirmRestartTitleText  = "远端文件已变化，是否重新下载？"
	confirmRestartButtonText = "y 重下    n 取消"
)

// 错误文案。
const (
	errETagMismatchText      = "远端文件已变化，需要确认是否重新下载"
	errInvalidURLText        = "无效的下载链接"
	errUnsupportedSchemeText = "只支持 http/https 链接"
	errEmptyDestText         = "下载目标路径为空"
	errHomeDirText           = "无法定位主目录：%v"
	errNoDownloadDirText     = "无法确定下载目录"
	errProbeText             = "获取远端文件信息失败：%v"
	errHTTPStatusText        = "服务器返回 %s"
	errRetryExhaustedText    = "重试 %d 次后仍失败：%v"
	errUnknownFailureText    = "未知网络错误"
	errRangeUnsupportedText  = "服务器不支持分段下载"
	errBadContentRangeText   = "服务器返回了错误的 Content-Range"
	errWritePartText         = "写入临时文件失败：%v"
	errOpenPartText          = "无法打开临时文件：%v"
	errMkdirText             = "无法创建下载目录：%v"
	errRenameText            = "无法重命名临时文件：%v"
	errFinalizeText          = "保存文件失败：%v"
	errRequestCreateText     = "构造请求失败：%v"
	errResolveHostText       = "解析 %s 失败：%v"
	errNoDialAddressText     = "没有可用的远端地址"
	errMetaInvalidText       = "下载元数据无效"
	errMetaSaveText          = "写入续传元数据失败：%v"
	errIncompleteSizeText    = "下载大小与远端不一致（已下载 %d / 期望 %d）"
	errIdleTimeoutText       = "下载连接空闲超时"
	errEngineClosedText      = "下载引擎已关闭"
)

// 单位文案。
const (
	unitBytes   = "B"
	unitKB      = "KB"
	unitMB      = "MB"
	unitGB      = "GB"
	unitTB      = "TB"
	speedSuffix = "/s"
)

// 底栏提示（SPEC U-02）。
var (
	hintsList    = []ui.Hint{{Keys: "↑↓", Desc: "选择"}, {Keys: "⏎", Desc: "开始/暂停"}, {Keys: "esc", Desc: "返回"}}
	hintsButtons = []ui.Hint{{Keys: "←→", Desc: "选择"}, {Keys: "⏎", Desc: "触发/返回"}, {Keys: "↑", Desc: "回列表"}, {Keys: "esc", Desc: "返回"}}
	hintsAdding  = []ui.Hint{{Keys: "⏎", Desc: "提交"}, {Keys: "esc", Desc: "取消"}}
	hintsLogFull = []ui.Hint{{Keys: "esc", Desc: "返回列表"}}
	hintsConfirm = []ui.Hint{{Keys: "y/⏎", Desc: "重下"}, {Keys: "n/esc", Desc: "取消"}}
)

// formatBytes 把字节数格式化为 B/KB/MB/GB/TB（保留 1 位小数，<1KB 取整）。
func formatBytes(n int64) string {
	if n < 0 {
		return unknownSizeText
	}
	if n < 1024 {
		return fmt.Sprintf("%d%s", n, unitBytes)
	}
	units := []string{unitKB, unitMB, unitGB, unitTB}
	value := float64(n)
	for i, unit := range units {
		value /= 1024
		if value < 1024 || i == len(units)-1 {
			return fmt.Sprintf("%.1f%s", value, unit)
		}
	}
	return fmt.Sprintf("%d%s", n, unitBytes)
}

// formatSizePair 返回「已下/总量」文本。
func formatSizePair(done, total int64) string {
	if total <= 0 {
		return formatBytes(done) + "/" + unknownTotalText
	}
	return formatBytes(done) + "/" + formatBytes(total)
}

// formatSpeed 返回「速度/秒」文本；0 显示占位符。
func formatSpeed(bytesPerSecond int64) string {
	if bytesPerSecond <= 0 {
		return unknownSizeText
	}
	return formatBytes(bytesPerSecond) + speedSuffix
}

// formatPercent 返回百分比文本；总量未知时显示占位符。
func formatPercent(done, total int64) string {
	if total <= 0 || done < 0 {
		return percentPlaceholder
	}
	if done > total {
		done = total
	}
	return fmt.Sprintf("%d%%", done*100/total)
}

// logSegmentStartLine 组装单段开始的日志。
func logSegmentStartLine(index, total int, start, end int64) string {
	return fmt.Sprintf(logSegmentStartText, index, total, start, end)
}

// logRetryLine 组装重试日志。
func logRetryLine(attempt int, delay time.Duration, cause error) string {
	return fmt.Sprintf(logRetryText, attempt, delay, cause)
}
