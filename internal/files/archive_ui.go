// archive_ui.go 实现解压 UI（AR-06）：解压弹窗、目标同名冲突扫描、覆盖确认、
// 4GB 超限二次确认、带日志与进度的解压任务以及完成/中断提示。
package files

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// errUserCanceled 表示用户在确认弹窗里主动取消：不是错误，也不写任何文件。
var errUserCanceled = errors.New("user canceled extraction")

const (
	// extractConflictPreviewLimit 是覆盖确认弹窗里最多列出的冲突文件数。
	extractConflictPreviewLimit = 5
	// extractLogBatchLimit 是日志批量发送条数，避免逐行消息淹没 UI。
	extractLogBatchLimit = 6
)

// listArchiveEntries / extractArchive 是归档枚举与解压的可注入入口。
//
// 生产环境直连 internal/archive；测试用它们注入「4GB 超限」「取消」等场景，
// 避免在仓库里构造 >4GB 的测试样本。
var (
	listArchiveEntries = archive.ListEntries
	extractArchive     = archive.ExtractWithOptions
)

// openArchiveModal 打开「解压 <名> 到当前目录？」弹窗（AR-06）。
func (m *Model) openArchiveModal(entry DirEntry) {
	m.modal = &modalState{
		kind:       modalArchive,
		title:      extractPromptText(ui.Sanitize(entry.Name)),
		targetPath: entry.Path,
	}
}

// extractTargetPath 把 archive.ListEntries 的规范化条目名落成 dst 下的目标路径。
//
// ListEntries 已剔除越界/空名/NUL 条目；这里再做一次防御性校验，保证任何
// 条目都不会拼出 dst 之外的路径（AR-06 路径安全）。
func extractTargetPath(dst, name string) (string, bool) {
	if name == "" || strings.ContainsRune(name, 0) {
		return "", false
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == "." || clean == ".." || filepath.IsAbs(clean) {
		return "", false
	}
	if strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	target := filepath.Join(dst, clean)
	rel, err := filepath.Rel(dst, target)
	if err != nil || filepath.IsAbs(rel) || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return target, true
}

// scanExtractConflicts 扫描归档条目在当前目录已存在的同名文件。
//
// entries 来自 archive.ListEntries（已规范化并带 IsDir）：目录条目直接跳过，
// 不再靠名字尾部 "/" 猜测（7z 的 -slt 目录条目没有尾斜杠，AR-06）。
// ctx 取消时立即返回，保证解压前的扫描也能被 Ctrl+C 打断（U-05）。
// 返回冲突的相对路径（按规范化名去重）与将写入的文件条目数。
func scanExtractConflicts(ctx context.Context, dst string, entries []archive.Entry) (conflicts []string, fileCount int, err error) {
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, 0, ctxErr
		}
		if entry.IsDir {
			continue
		}
		target, ok := extractTargetPath(dst, entry.Name)
		if !ok {
			continue
		}
		rel, relErr := filepath.Rel(dst, target)
		if relErr != nil {
			continue
		}
		if _, dup := seen[rel]; dup {
			continue
		}
		seen[rel] = struct{}{}
		// 完成计数 = 文件条目数，与目标目录当前状态无关。
		fileCount++
		info, statErr := os.Lstat(target)
		if statErr == nil && info.IsDir() {
			// 同名目标已是目录：不按「覆盖文件」确认（解压会失败并给出错误）。
			continue
		}
		if statErr == nil {
			conflicts = append(conflicts, rel)
		}
	}
	return conflicts, fileCount, nil
}

// logBatcher 把外部工具输出按批发送给界面，避免逐行阻塞；入库前统一净化。
type logBatcher struct {
	emit  func(tea.Msg) error
	lines []string
}

// add 追加一行日志（先 ui.Sanitize，控制字符/换行不进 TUI），攒够一批即发送。
func (b *logBatcher) add(line string) {
	line = ui.Sanitize(line)
	if line == "" {
		return
	}
	b.lines = append(b.lines, line)
	if len(b.lines) >= extractLogBatchLimit {
		b.flush()
	}
}

// flush 立即发送剩余日志。
func (b *logBatcher) flush() {
	if len(b.lines) == 0 {
		return
	}
	lines := b.lines
	b.lines = nil
	_ = b.emit(opLogMsg{lines: lines})
}

// waitExtractConfirm 等待确认弹窗的回答；ctx 在等待期间取消时返回 canceled=true。
func waitExtractConfirm(ctx context.Context, reply <-chan bool) (confirmed bool, canceled bool) {
	select {
	case answer := <-reply:
		return answer, false
	case <-ctx.Done():
		return false, true
	}
}

// startExtract 启动解压任务：先列条目扫描冲突，再带进度/日志解压（AR-06）。
//
// 关键时序：ListEntries 之后、弹覆盖确认之前、Extract 之前都会检查 ctx；
// 已取消时绝不弹确认框，直接回到触发前的屏幕（U-05）。zip 解压返回
// archive.ErrZipBomb 时弹「解压后超过 4GB」确认，确认后带 AllowOverLimit 重试。
func (m *Model) startExtract(path string) tea.Cmd {
	src := path
	dst := m.dir
	name := filepath.Base(src)
	return m.beginOp(opExtract, opExtractTitle, screenList, func(ctx context.Context, emit func(tea.Msg) error) opDoneMsg {
		batcher := &logBatcher{emit: emit}
		batcher.add(extractStartedLine(name))

		entries, err := listArchiveEntries(ctx, src)
		if err != nil {
			batcher.flush()
			return opDoneMsg{err: err}
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			batcher.flush()
			return opDoneMsg{err: ctxErr}
		}
		conflicts, fileCount, err := scanExtractConflicts(ctx, dst, entries)
		if err != nil {
			batcher.flush()
			return opDoneMsg{err: err}
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			batcher.flush()
			return opDoneMsg{err: ctxErr}
		}
		if len(conflicts) > 0 {
			reply := make(chan bool, 1)
			if emitErr := emit(opAskMsg{prompt: extractConflictLinesM2(conflicts), reply: reply}); emitErr != nil {
				return opDoneMsg{err: emitErr}
			}
			confirmed, canceled := waitExtractConfirm(ctx, reply)
			if canceled {
				batcher.flush()
				return opDoneMsg{err: ctx.Err()}
			}
			if !confirmed {
				return opDoneMsg{err: errUserCanceled}
			}
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			batcher.flush()
			return opDoneMsg{err: ctxErr}
		}

		gate := &progressGate{}
		opts := archive.Options{
			Progress: func(done, total int) {
				if !gate.allow() && done != total {
					return
				}
				_ = emit(opProgressMsg{doneItems: int64(done), totalItems: int64(total)})
			},
			Log: func(line string) { batcher.add(line) },
		}
		// 从这里开始解压器可能写文件：取消文案据此区分「未写入任何文件」。
		extractErr := extractArchive(ctx, src, dst, opts)
		wroteFiles := true
		if errors.Is(extractErr, archive.ErrZipBomb) {
			if ctxErr := ctx.Err(); ctxErr != nil {
				batcher.flush()
				return opDoneMsg{err: ctxErr}
			}
			reply := make(chan bool, 1)
			if emitErr := emit(opAskMsg{
				title:  extractZipBombTitle,
				prompt: extractZipBombPromptLines(),
				reply:  reply,
			}); emitErr != nil {
				return opDoneMsg{err: emitErr}
			}
			confirmed, canceled := waitExtractConfirm(ctx, reply)
			if canceled {
				batcher.flush()
				return opDoneMsg{err: ctx.Err()}
			}
			if !confirmed {
				batcher.flush()
				return opDoneMsg{err: errUserCanceled, count: int64(fileCount), wroteFiles: wroteFiles}
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				batcher.flush()
				return opDoneMsg{err: ctxErr}
			}
			// 用户已确认：跳过 4GB 预算重试（仍响应 ctx 取消）。
			opts.AllowOverLimit = true
			extractErr = extractArchive(ctx, src, dst, opts)
		}
		batcher.flush()
		return opDoneMsg{err: extractErr, count: int64(fileCount), wroteFiles: wroteFiles}
	})
}

// handleExtractDone 处理解压结束：恢复列表并按错误类型给出说明（AR-05/AR-06）。
func (m *Model) handleExtractDone(msg opDoneMsg) {
	m.loadDir()
	switch {
	case msg.canceled:
		if msg.wroteFiles {
			m.setNotice(noticeExtractCanceled)
		} else {
			m.setNotice(noticeExtractCanceledNoWrite)
		}
	case errors.Is(msg.err, errUserCanceled):
		m.setInfo(noticeExtractCanceledBy)
	case msg.err != nil:
		var missing archive.ErrToolMissing
		switch {
		case errors.As(msg.err, &missing):
			m.setNotice(missingToolNotice(missing.Tool, missing.Pkg))
		case errors.Is(msg.err, archive.ErrZipBomb):
			// 防御：正常流程已在 startExtract 内二次确认并允许重试。
			m.setNotice(noticeZipBombStopped)
		default:
			m.setNotice(opFailedNotice(msg.err))
		}
	default:
		m.setInfo(extractDoneNoticeM2(msg.count, m.dir))
	}
}
