// archive_ui.go 实现解压 UI（AR-06）：解压弹窗、目标同名冲突扫描、覆盖确认、
// 4GB 超限二次确认、带日志与进度的解压任务以及完成/中断提示。
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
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
	return scanExtractConflictsFS(ctx, osFSDefault(), dst, entries)
}

// scanExtractConflictsFS 与 scanExtractConflicts 相同，但用目标文件系统判断同名。
func scanExtractConflictsFS(ctx context.Context, dstFS vfs.FS, dst string, entries []archive.Entry) (conflicts []string, fileCount int, err error) {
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
		exists, statErr := statExistsFS(ctx, dstFS, target)
		if statErr != nil {
			continue
		}
		if exists {
			// 同名目标已是目录：不按「覆盖文件」确认（解压会失败并给出错误）。
			if entry, entryErr := dstFS.Stat(ctx, target); entryErr == nil && entry.Dir {
				continue
			}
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

// archiveTempPattern 生成保留归档扩展名的临时文件模式（archive 按扩展名识别格式）。
func archiveTempPattern(src string) string {
	lower := strings.ToLower(baseFSPath(src))
	for _, suffix := range archiveSuffixes {
		if strings.HasSuffix(lower, suffix) {
			return "trux-fm-archive-*" + suffix
		}
	}
	if ext := filepath.Ext(lower); ext != "" {
		return "trux-fm-archive-*" + ext
	}
	return "trux-fm-archive-*"
}

// materializeArchiveFS 把可能位于 SAF 的归档复制到本地临时文件（V-10）。
//
// 本地路径原样返回；SAF 路径先 saf-read 到 $TMPDIR，解压/枚举完由 cleanup 删除。
func materializeArchiveFS(ctx context.Context, fsys vfs.FS, src string) (string, func(), error) {
	noop := func() {}
	if fsys == nil {
		return "", noop, errSAFUnavailable
	}
	if fsys.Scheme() == vfs.SchemeOS {
		return src, noop, nil
	}
	tempFile, err := os.CreateTemp("", archiveTempPattern(src))
	if err != nil {
		return "", noop, fmt.Errorf(errSAFTempFailed, err)
	}
	tempPath := tempFile.Name()
	cleanup := func() { _ = os.Remove(tempPath) }
	reader, err := fsys.OpenRead(ctx, src)
	if err != nil {
		_ = tempFile.Close()
		cleanup()
		return "", noop, err
	}
	defer reader.Close()
	buf := make([]byte, copyChunkSize)
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			_ = tempFile.Close()
			cleanup()
			return "", noop, ctxErr
		}
		n, readErr := reader.Read(buf)
		if n > 0 {
			if _, writeErr := tempFile.Write(buf[:n]); writeErr != nil {
				_ = tempFile.Close()
				cleanup()
				return "", noop, writeErr
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			_ = tempFile.Close()
			cleanup()
			return "", noop, readErr
		}
	}
	if err := tempFile.Close(); err != nil {
		cleanup()
		return "", noop, err
	}
	return tempPath, cleanup, nil
}

// mirrorTreeToFS 把本地临时解压结果复制进目标文件系统（SAF 解压的最后一跳）。
func mirrorTreeToFS(ctx context.Context, dstFS vfs.FS, srcDir, dstDir string, logLine func(string)) (int, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return 0, err
	}
	written := 0
	for _, entry := range entries {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return written, ctxErr
		}
		srcPath := filepath.Join(srcDir, entry.Name())
		dstPath := joinFSPath(dstDir, entry.Name())
		info, infoErr := os.Lstat(srcPath)
		if infoErr != nil {
			return written, infoErr
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			// SAF 无软链概念（FM-18）：跳过并记录，不静默。
			if logLine != nil {
				logLine(fmt.Sprintf(skippedSymlinkLogFormat, entry.Name()))
			}
		case info.IsDir():
			if err := dstFS.Mkdir(ctx, dstPath); err != nil {
				return written, err
			}
			sub, subErr := mirrorTreeToFS(ctx, dstFS, srcPath, dstPath, logLine)
			written += sub
			if subErr != nil {
				return written, subErr
			}
		default:
			reader, openErr := os.Open(srcPath)
			if openErr != nil {
				return written, openErr
			}
			writer, createErr := dstFS.Create(ctx, dstPath)
			if createErr != nil {
				_ = reader.Close()
				return written, createErr
			}
			buf := make([]byte, copyChunkSize)
			copyErr := error(nil)
			for {
				if ctxErr := ctx.Err(); ctxErr != nil {
					copyErr = ctxErr
					break
				}
				n, readErr := reader.Read(buf)
				if n > 0 {
					if _, writeErr := writer.Write(buf[:n]); writeErr != nil {
						copyErr = writeErr
						break
					}
				}
				if errors.Is(readErr, io.EOF) {
					break
				}
				if readErr != nil {
					copyErr = readErr
					break
				}
			}
			_ = reader.Close()
			closeErr := writer.Close()
			if copyErr != nil {
				return written, copyErr
			}
			if closeErr != nil {
				return written, closeErr
			}
			written++
			if logLine != nil {
				logLine(entry.Name())
			}
		}
	}
	return written, nil
}

// startExtract 启动解压任务：先列条目扫描冲突，再带进度/日志解压（AR-06）。
//
// SAF（FM-18/V-10）：源归档先复制到 $TMPDIR 再枚举/解压；目标为 SAF 时先解到
// $TMPDIR 目录，成功后再逐文件写回 SAF。每次操作 spawn 一次附加包，M9 最小路径。
func (m *Model) startExtract(path string) tea.Cmd {
	src := path
	dst := m.dir
	dstFS := m.fs
	srcFS, srcFSErr := m.fsForPath(src)
	name := baseFSPath(src)
	return m.beginOp(opExtract, opExtractTitle, screenList, func(ctx context.Context, emit func(tea.Msg) error) opDoneMsg {
		batcher := &logBatcher{emit: emit}
		batcher.add(extractStartedLine(name))
		if srcFSErr != nil {
			batcher.flush()
			return opDoneMsg{err: srcFSErr}
		}

		localSrc, cleanupSrc, err := materializeArchiveFS(ctx, srcFS, src)
		defer cleanupSrc()
		if err != nil {
			batcher.flush()
			return opDoneMsg{err: err}
		}

		entries, err := listArchiveEntries(ctx, localSrc)
		if err != nil {
			batcher.flush()
			return opDoneMsg{err: err}
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			batcher.flush()
			return opDoneMsg{err: ctxErr}
		}
		conflicts, fileCount, err := scanExtractConflictsFS(ctx, dstFS, dst, entries)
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

		// SAF 目标：先解到本地临时目录，成功后 mirror 回 SAF。
		workDst := dst
		cleanupDst := func() {}
		mirror := false
		if dstFS != nil && dstFS.Scheme() != vfs.SchemeOS {
			tempDir, tempErr := os.MkdirTemp("", "trux-fm-extract-*")
			if tempErr != nil {
				batcher.flush()
				return opDoneMsg{err: fmt.Errorf(errSAFTempFailed, tempErr)}
			}
			workDst = tempDir
			mirror = true
			cleanupDst = func() { _ = os.RemoveAll(tempDir) }
		}
		defer cleanupDst()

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
		runExtract := func(allowOverLimit bool) error {
			if mirror {
				// 重试前清空临时目录，避免上一轮半成品影响。
				_ = os.RemoveAll(workDst)
				if mkErr := os.MkdirAll(workDst, 0o755); mkErr != nil {
					return mkErr
				}
			}
			opts.AllowOverLimit = allowOverLimit
			extractErr := extractArchive(ctx, localSrc, workDst, opts)
			if extractErr != nil {
				return extractErr
			}
			if mirror {
				mirrored := 0
				writtenCount, mirrorErr := mirrorTreeToFS(ctx, dstFS, workDst, dst, func(line string) {
					batcher.add(line)
					_ = emit(opProgressMsg{doneItems: int64(mirrored), item: line})
				})
				mirrored = writtenCount
				if mirrorErr != nil {
					return mirrorErr
				}
			}
			return nil
		}
		// 从这里开始解压器可能写文件：取消文案据此区分「未写入任何文件」。
		extractErr := runExtract(false)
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
			extractErr = runExtract(true)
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
