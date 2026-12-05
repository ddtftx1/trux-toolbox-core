// detail.go 实现详情页：字段渲染、目录自动扫描与中断、SHA-256 校验结果与
// 重命名入口（FD-01..FD-05, K-FD）。
package files

import (
	"context"
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

// 详情页按钮下标（K-FD-03）。
const (
	detailBtnRename = iota
	detailBtnVerify
	detailBtnClose
)

// 详情页焦点：0..6 是字段，7 是按钮栏。
const detailButtonFocus = 7

// verifyStatus 是校验结果的展示状态。
type verifyStatus int

const (
	// verifyOK 表示校验匹配。
	verifyOK verifyStatus = iota
	// verifyMismatch 表示校验不匹配。
	verifyMismatch
	// verifyCanceled 表示校验被中断。
	verifyCanceled
	// verifyError 表示校验出错。
	verifyError
)

// verifyResult 是详情页保留的校验结果。
type verifyResult struct {
	status  verifyStatus
	actual  string
	target  string
	errText string
}

// scanState 是一次目录扫描的界面状态。
type scanState struct {
	seq             int
	running         bool
	cancelRequested bool
	canceled        bool
	count           int64
	bytes           int64
	skipped         int64
	phase           int
	err             error
	cancel          context.CancelFunc
	ch              chan tea.Msg
}

// detailState 是详情页状态。
type detailState struct {
	path   string
	entry  DirEntry
	focus  int
	button int
	scan   *scanState
	verify *verifyResult
	notice string
}

// scanning 返回目录扫描是否仍在进行。
func (d *detailState) scanning() bool {
	return d != nil && d.scan != nil && d.scan.running
}

// scanProgressMsg 是目录扫描进度消息。
type scanProgressMsg struct {
	seq     int
	count   int64
	bytes   int64
	skipped int64
}

// scanDoneMsg 是目录扫描结束消息。
type scanDoneMsg struct {
	seq      int
	canceled bool
	err      error
	count    int64
	bytes    int64
	skipped  int64
}

// openDetail 打开当前项的详情页；目录进入即开始扫描（FD-01）。
func (m *Model) openDetail() tea.Cmd {
	entry, ok := m.currentEntry()
	if !ok {
		return nil
	}
	if fsys, fsErr := m.fsForPath(entry.Path); fsErr == nil {
		fillOSMetadata(&entry, fsys)
	}
	m.detail = &detailState{path: entry.Path, entry: entry}
	m.screen = screenDetail
	m.clearNotice()
	if entry.IsDir {
		return m.startScan()
	}
	return nil
}

// closeDetail 关闭详情页并取消仍在进行的扫描。
func (m *Model) closeDetail() {
	if m.detail != nil && m.detail.scan != nil && m.detail.scan.running && m.detail.scan.cancel != nil {
		m.detail.scan.cancel()
	}
	m.detail = nil
	m.screen = screenList
	m.loadDir()
}

// startScan 启动目录扫描；进度按 100ms 节流送回（FD-02）。
func (m *Model) startScan() tea.Cmd {
	detail := m.detail
	if detail == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	seq := m.nextSeq()
	ch := make(chan tea.Msg, 8)
	detail.scan = &scanState{seq: seq, running: true, cancel: cancel, ch: ch}
	root := detail.path
	scanFS, fsErr := m.fsForPath(root)
	if fsErr != nil {
		cancel()
		go func() {
			deliverDone(ch, scanDoneMsg{seq: seq, err: fsErr})
		}()
		return waitOp(ch)
	}
	go func() {
		gate := &progressGate{}
		progress, err := scanDirFS(ctx, scanFS, root, func(snapshot ScanProgress) {
			if !gate.allow() {
				return
			}
			select {
			case ch <- scanProgressMsg{seq: seq, count: snapshot.Count, bytes: snapshot.Bytes, skipped: snapshot.Skipped}:
			case <-ctx.Done():
			}
		})
		deliverDone(ch, scanDoneMsg{
			seq:      seq,
			canceled: errors.Is(err, context.Canceled),
			err:      err,
			count:    progress.Count,
			bytes:    progress.Bytes,
			skipped:  progress.Skipped,
		})
	}()
	return waitOp(ch)
}

// handleScanProgress 更新扫描进度并继续等待。
func (m *Model) handleScanProgress(msg scanProgressMsg) tea.Cmd {
	if m.detail == nil || m.detail.scan == nil || msg.seq != m.detail.scan.seq {
		return nil
	}
	scan := m.detail.scan
	scan.count = msg.count
	scan.bytes = msg.bytes
	scan.skipped = msg.skipped
	scan.phase++
	return waitOp(scan.ch)
}

// handleScanDone 结束扫描并记录最终结果。
func (m *Model) handleScanDone(msg scanDoneMsg) tea.Cmd {
	if m.detail == nil || m.detail.scan == nil || msg.seq != m.detail.scan.seq {
		return nil
	}
	scan := m.detail.scan
	scan.running = false
	scan.canceled = msg.canceled
	scan.count = msg.count
	scan.bytes = msg.bytes
	scan.skipped = msg.skipped
	scan.err = msg.err
	return nil
}

// handleDetailKey 处理详情页按键（K-FD）。
func (m *Model) handleDetailKey(msg tea.KeyMsg) tea.Cmd {
	if m.detail == nil {
		m.screen = screenList
		return nil
	}
	detail := m.detail
	switch msg.String() {
	case "esc":
		if detail.scan != nil && detail.scan.running {
			if !detail.scan.cancelRequested {
				detail.scan.cancelRequested = true
				if detail.scan.cancel != nil {
					detail.scan.cancel()
				}
				return nil
			}
		}
		m.closeDetail()
		return nil
	case "up":
		if detail.focus > 0 {
			detail.focus--
		}
	case "down":
		if detail.focus < detailButtonFocus {
			detail.focus++
		}
	case "left":
		if detail.focus == detailButtonFocus {
			detail.button = wrapIndex(detail.button-1, 3)
		}
	case "right":
		if detail.focus == detailButtonFocus {
			detail.button = wrapIndex(detail.button+1, 3)
		}
	case "enter":
		if detail.focus == detailButtonFocus {
			return m.triggerDetailButton()
		}
	}
	return nil
}

// triggerDetailButton 执行详情页按钮（K-FD-03）。
func (m *Model) triggerDetailButton() tea.Cmd {
	detail := m.detail
	if detail == nil {
		return nil
	}
	switch wrapIndex(detail.button, 3) {
	case detailBtnRename:
		if !m.detailCaps().Rename {
			detail.notice = safReasonRename
			return nil
		}
		// 重命名前先中断仍在进行的目录扫描，避免扫描读到半旧路径。
		if detail.scan != nil && detail.scan.running && detail.scan.cancel != nil {
			detail.scan.cancelRequested = true
			detail.scan.cancel()
		}
		m.openRenameModal(detail.entry)
	case detailBtnVerify:
		if detail.entry.IsDir {
			detail.notice = verifyUnsupported
			return nil
		}
		detail.notice = ""
		m.openInputModal(inputSHA, modalVerifyTitle, "")
	case detailBtnClose:
		m.closeDetail()
	}
	return nil
}

// finishVerify 把校验任务结果写回详情页（FD-04）。
func (m *Model) finishVerify(msg opDoneMsg) {
	if m.detail == nil {
		return
	}
	detail := m.detail
	detail.notice = ""
	switch {
	case msg.canceled:
		detail.verify = &verifyResult{status: verifyCanceled}
	case msg.err != nil:
		detail.verify = &verifyResult{status: verifyError, errText: msg.err.Error()}
	case msg.matches:
		detail.verify = &verifyResult{status: verifyOK, target: m.pendingSHA}
	default:
		detail.verify = &verifyResult{status: verifyMismatch, actual: msg.actual}
	}
}

// detailCaps 返回详情项所在文件系统的能力表。
func (m *Model) detailCaps() vfs.Capability {
	if m.detail == nil {
		return m.capabilities()
	}
	if fsys, err := m.fsForPath(m.detail.path); err == nil {
		return fsys.Capabilities()
	}
	return m.capabilities()
}

// detailRows 渲染详情页，返回恰好 height 行（U-03）。
func (m *Model) detailRows(width, height int) []viewRow {
	if height <= 0 {
		return nil
	}
	detail := m.detail
	if detail == nil {
		// 防御：屏幕状态与 detail 状态理论上同步；一旦不一致也不能在渲染层
		// 解引用 nil（否则整个 TUI panic）。
		rows := blankRows(height)
		rows[height-1] = viewRow{text: renderChoiceRow(
			[]string{btnRename, btnVerify, btnClose}, 0, false, width)}
		return rows
	}
	buttonLabels := []string{btnRename, btnVerify, btnClose}
	if !m.detailCaps().Rename {
		// FM-18/U-04：SAF 下重命名不可用，按钮前加 * 并显示原因。
		buttonLabels[0] = "* " + safReasonRename
	}
	buttonRow := viewRow{text: renderChoiceRow(
		buttonLabels, detail.button, detail.focus == detailButtonFocus, width)}
	const labelWidth = 10
	rows := make([]viewRow, 0, height)
	appendField := func(index int, label, value string) {
		kind := rowNormal
		if detail.focus == index {
			kind = rowCursor
		}
		// fieldLine 内部已做 ui.Sanitize，避免文件名/路径中的控制字符进入终端。
		rows = append(rows, viewRow{text: fieldLine(label, value, labelWidth, width), kind: kind})
	}
	caps := m.detailCaps()
	appendSAFUnavailableField := func(index int, label, reason string) {
		// U-04：SAF 下不可用字段显示 —，行首 * 与裸原因由渲染层加。
		textWidth := width - unavailableMarkWidth
		if textWidth < 1 {
			textWidth = 1
		}
		line := ui.PadRight(ui.Sanitize(label), labelWidth) + safFieldDash + "  " + reason
		kind := rowUnavailable
		if detail.focus == index {
			kind = rowUnavailableCursor
		}
		rows = append(rows, viewRow{text: ui.TruncateEllipsis(line, textWidth), kind: kind})
	}
	appendField(0, fieldName, detail.entry.Name)
	appendField(1, fieldFormat, FormatLabel(detail.entry))
	appendField(2, fieldSize, m.detailSizeText())
	if detail.entry.IsDir && detail.scan != nil {
		if detail.scan.running {
			rows = append(rows, viewRow{text: padDisplay(progressBar(-1, detail.scan.phase, width-labelWidth, ""), width), kind: rowFaint})
		}
		if detail.scan.skipped > 0 {
			rows = append(rows, viewRow{text: padDisplay(scanSkipped(detail.scan.skipped), width), kind: rowError})
		}
		if detail.scan.err != nil && !detail.scan.canceled {
			rows = append(rows, viewRow{text: padDisplay(scanFailedNotice(detail.scan.err), width), kind: rowError})
		}
	}
	if caps.Chmod {
		appendField(3, fieldOwner, FormatOwner(detail.entry.UID, detail.entry.GID))
		appendField(4, fieldMode, FormatMode(detail.entry.Mode))
	} else {
		appendSAFUnavailableField(3, fieldOwner, safReasonOwner)
		appendSAFUnavailableField(4, fieldMode, safReasonMode)
	}
	appendField(5, fieldCreated, FormatTimeSeconds(detail.entry.Created))
	if caps.Chmod {
		appendField(6, fieldModTime, FormatTimeSeconds(detail.entry.ModTime))
	} else {
		appendSAFUnavailableField(6, fieldModTime, safReasonTime)
	}
	if detail.verify != nil {
		rows = append(rows, m.verifyRows(detail.verify, width)...)
	}
	if detail.notice != "" {
		rows = append(rows, viewRow{text: padDisplay(ui.Sanitize(detail.notice), width), kind: rowError})
	}
	// 底部固定按钮栏；空间足够时在按钮栏上方画一条分隔线（K-FD 示意图）。
	reserved := 1
	if height >= 3 {
		reserved = 2
	}
	if len(rows) > height-reserved {
		rows = rows[:height-reserved]
	}
	if reserved == 2 {
		rows = append(rows, viewRow{text: strings.Repeat("─", width), kind: rowFaint})
	}
	rows = append(rows, buttonRow)
	return rows
}

// detailSizeText 返回详情页「大小」值；目录显示扫描进度或最终累计值（FD-02）。
func (m *Model) detailSizeText() string {
	detail := m.detail
	if detail == nil {
		return dashText
	}
	if !detail.entry.IsDir {
		return FormatEntrySize(detail.entry)
	}
	scan := detail.scan
	switch {
	case scan == nil:
		return dashText
	case scan.running:
		return scanProgressText(scan.count, scan.bytes)
	case scan.canceled:
		return interruptedText
	default:
		return FormatSize(scan.bytes)
	}
}

// verifyRows 渲染校验结果行（FD-04）。
func (m *Model) verifyRows(result *verifyResult, width int) []viewRow {
	switch result.status {
	case verifyOK:
		return []viewRow{
			{text: padDisplay(verifyMatchText, width), kind: rowSuccess},
			{text: padDisplay(verifyMatchDetail(result.target), width), kind: rowSuccess},
		}
	case verifyMismatch:
		return []viewRow{
			{text: padDisplay(verifyMismatchText, width), kind: rowError},
			{text: padDisplay(verifyMismatchDetail(result.actual), width), kind: rowError},
		}
	case verifyCanceled:
		return []viewRow{{text: padDisplay(verifyCanceledText, width), kind: rowFaint}}
	default:
		return []viewRow{{text: padDisplay(verifyFailedNotice(result.errText), width), kind: rowError}}
	}
}
