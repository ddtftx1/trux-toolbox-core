// strings_m2.go 集中本轮新增的 files 面向用户文案与渲染辅助（AGENTS C-04）。
//
// files-core 已完成 strings.go 的整理；为避免与已完成改动冲突，本任务新增
// 的解压/预览/编辑器/校验文案统一放在本文件，逻辑代码不得内联中文字符串。
package files

import (
	"fmt"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 解压 UI 新增文案（AR-06，M2 第 4 节）。
const (
	// extractZipBombTitle 是「解压后超过 4GB」确认弹窗标题。
	extractZipBombTitle = "解压后超过 4GB"
	// extractZipBombHeader / extractZipBombQuestion 是超限确认正文。
	extractZipBombHeader   = "压缩包解压后总大小超过 4GB（安全阈值）。"
	extractZipBombQuestion = "继续解压可能占用大量空间，确认继续？"
	// noticeExtractCanceledNoWrite 是尚未开始写文件就取消时的提示：
	// 不能沿用「部分文件已解压」的夸大说法（A-11）。
	noticeExtractCanceledNoWrite = "已取消解压，未写入任何文件"
)

// 预览服务器新增文案（PV-02/PV-04，A-11）。
const (
	// previewShutdownFailedFmt 是关闭预览服务器失败时的提示/日志文案。
	previewShutdownFailedFmt = "关闭预览服务器失败：%s"
	// previewLogLineLimit 是单条日志的最大显示宽度（列），超出截断，防止一行刷屏。
	previewLogLineLimit = 4096
)

// 编辑器新增文案（ED-01）。
const (
	// editorUnclosedQuoteMsg 是 $EDITOR 引号未闭合时的原因文案。
	editorUnclosedQuoteMsg = "引号未闭合"
	// editorParseFailedFmt 是 $EDITOR 解析失败提示。
	editorParseFailedFmt = "EDITOR 解析失败：%s"
)

// extractZipBombPromptLines 渲染 4GB 超限确认弹窗正文。
func extractZipBombPromptLines() []string {
	return []string{extractZipBombHeader, extractZipBombQuestion}
}

// extractConflictLinesM2 渲染覆盖确认正文；冲突名来自归档条目，先净化再显示。
func extractConflictLinesM2(conflicts []string) []string {
	lines := []string{fmt.Sprintf(extractConflictHeader, len(conflicts))}
	limit := len(conflicts)
	if limit > extractConflictPreviewLimit {
		limit = extractConflictPreviewLimit
	}
	for _, conflict := range conflicts[:limit] {
		lines = append(lines, "  "+ui.Sanitize(conflict))
	}
	if len(conflicts) > limit {
		lines = append(lines, fmt.Sprintf(extractConflictMore, len(conflicts)-limit))
	}
	lines = append(lines, extractOverwritePrompt)
	return lines
}

// extractDoneNoticeM2 渲染解压完成提示；目标目录来自运行时路径，先净化再显示。
func extractDoneNoticeM2(count int64, dir string) string {
	return fmt.Sprintf(noticeExtractDoneFormat, count, ui.Sanitize(dir))
}

// previewShutdownFailedText 渲染关闭预览服务器失败的说明（日志与 notice 共用）。
func previewShutdownFailedText(err error) string {
	return fmt.Sprintf(previewShutdownFailedFmt, err)
}

// editorParseFailedNotice 渲染 $EDITOR 解析失败提示。
func editorParseFailedNotice(err error) string {
	return fmt.Sprintf(editorParseFailedFmt, err)
}
