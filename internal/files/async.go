// async.go 实现长任务的异步执行、进度消息、冲突询问与外部命令调用（C-02, C-03, U-05）。
//
// 所有长任务都在后台 goroutine 中执行，通过带缓冲 channel 把进度送回 Update；
// context 取消（Ctrl+C）后任务尽快退出，并把 opDoneMsg 交回界面恢复原屏幕。
package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	// openTimeout 是 termux-open 的超时时间（M1 任务书要求 15s）。
	openTimeout = 15 * time.Second
	// termuxOpenTool 是打开外部文件的命令。
	termuxOpenTool = "termux-open"
	// termuxAPIPackage 提供 termux-open 的 Termux 包名。
	termuxAPIPackage = "termux-api"
	// doneDeliverTimeout 是结束消息等待界面接收的上限：界面已离开时放弃投递，
	// 避免后台 goroutine 永久阻塞。
	doneDeliverTimeout = time.Second
	// opLogDisplayLimit 是进度屏保留的日志行上限。
	opLogDisplayLimit = 200
)

// opKind 标识长任务类型。
type opKind int

const (
	// opCount 是删除前扫描目录条目数。
	opCount opKind = iota
	// opDelete 是递归删除。
	opDelete
	// opPaste 是粘贴（复制/剪切）。
	opPaste
	// opVerify 是 SHA-256 校验。
	opVerify
	// opExtract 是归档解压（AR-06）。
	opExtract
)

// opState 是一次长任务的界面状态。
type opState struct {
	seq          int
	kind         opKind
	title        string
	returnScreen screen
	cancel       context.CancelFunc
	ch           chan tea.Msg

	doneBytes  int64
	totalBytes int64
	doneItems  int64
	totalItems int64
	phase      int
	item       string
	logs       []string
	// measuring 表示当前处于「统计源大小」阶段（总量未知，U-05）。
	measuring bool
}

// opProgressMsg 是长任务进度消息。
type opProgressMsg struct {
	seq        int
	doneBytes  int64
	totalBytes int64
	doneItems  int64
	totalItems int64
	item       string
	measuring  bool
}

// opDoneMsg 是长任务结束消息。
type opDoneMsg struct {
	seq      int
	canceled bool
	err      error

	count        int64
	deleteCounts []int64
	copied       int
	skipped      int
	matches      bool
	actual       string
	// wroteFiles 表示任务结束前是否已开始写目标文件（解压取消文案区分，AR-06）。
	wroteFiles bool
}

// opConflictMsg 请求界面弹出同名冲突弹窗，reply 由界面回填选择。
type opConflictMsg struct {
	seq   int
	name  string
	reply chan conflictAnswer
}

// conflictAnswer 是用户对冲突弹窗的回答。
type conflictAnswer struct {
	choice ConflictChoice
	all    bool
}

// opLogMsg 是长任务日志消息（解压时展示外部工具输出）。
type opLogMsg struct {
	seq   int
	lines []string
}

// opAskMsg 请求界面弹出一次确认（解压前同名覆盖确认 / 4GB 超限确认，AR-06）。
type opAskMsg struct {
	seq int
	// title 是弹窗标题；空表示沿用默认的「目标已存在」。
	title  string
	prompt []string
	reply  chan bool
}

// spaceTimerMsg 是双击空格的 250ms 计时器消息（K-FM-07）。
type spaceTimerMsg struct {
	seq  int
	path string
}

// openResultMsg 是 termux-open 执行结果。
type openResultMsg struct {
	err        error
	stderr     string
	missing    string
	missingPkg string
}

// progressGate 以 scanReportInterval 为最小间隔节流进度回调。
type progressGate struct {
	last time.Time
}

// allow 判断本次是否应发送进度。
func (g *progressGate) allow() bool {
	now := time.Now()
	if now.Sub(g.last) < scanReportInterval {
		return false
	}
	g.last = now
	return true
}

// nextSeq 生成单调递增的消息序号，用于丢弃过期消息。
func (m *Model) nextSeq() int {
	m.seq++
	return m.seq
}

// deliverDone 把结束消息送回界面；界面已离开、无人接收时最多等待
// doneDeliverTimeout 后放弃，避免 goroutine 泄漏。
func deliverDone(ch chan<- tea.Msg, msg tea.Msg) {
	select {
	case ch <- msg:
	case <-time.After(doneDeliverTimeout):
	}
}

// waitOp 返回一个读取长任务 channel 的 tea.Cmd。
func waitOp(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg { return <-ch }
}

// beginOp 启动一个长任务并返回等待其消息的 tea.Cmd。
func (m *Model) beginOp(kind opKind, title string, returnScreen screen, body func(ctx context.Context, emit func(tea.Msg) error) opDoneMsg) tea.Cmd {
	// 防御：同一时刻只允许一个长任务；若存在旧任务先取消，避免其 goroutine
	// 与消息通道被静默遗弃。
	if m.op != nil && m.op.cancel != nil {
		m.op.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	seq := m.nextSeq()
	ch := make(chan tea.Msg, 16)
	m.op = &opState{
		seq:          seq,
		kind:         kind,
		title:        title,
		returnScreen: returnScreen,
		cancel:       cancel,
		ch:           ch,
	}
	m.screen = screenOp
	emit := func(msg tea.Msg) error {
		switch typed := msg.(type) {
		case opProgressMsg:
			typed.seq = seq
			msg = typed
		case opConflictMsg:
			typed.seq = seq
			msg = typed
		case opLogMsg:
			typed.seq = seq
			msg = typed
		case opAskMsg:
			typed.seq = seq
			msg = typed
		}
		select {
		case ch <- msg:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	go func() {
		// 任务结束（含 panic）后释放 ctx，避免 cancel 函数/计时器泄漏。
		defer cancel()
		var done opDoneMsg
		// 后台 panic 若逃逸会直接杀掉整个 TUI 进程；这里兜住并转成一次
		// 普通失败，让界面能回到触发前的屏幕（U-05）。
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					done = opDoneMsg{err: fmt.Errorf(opInternalPanicFmt, recovered)}
				}
			}()
			done = body(ctx, emit)
		}()
		done.seq = seq
		if done.err == nil && ctx.Err() != nil {
			done.err = ctx.Err()
		}
		done.canceled = errors.Is(done.err, context.Canceled)
		deliverDone(ch, done)
	}()
	return waitOp(ch)
}

// cancelOp 请求中断当前长任务（U-05）。
func (m *Model) cancelOp() {
	if m.op != nil {
		m.op.cancel()
	}
}

// handleOpProgress 更新长任务进度并继续等待下一条消息。
func (m *Model) handleOpProgress(msg opProgressMsg) tea.Cmd {
	if m.op == nil || msg.seq != m.op.seq {
		return nil
	}
	m.op.doneBytes = msg.doneBytes
	m.op.totalBytes = msg.totalBytes
	m.op.doneItems = msg.doneItems
	m.op.totalItems = msg.totalItems
	m.op.phase++
	m.op.measuring = msg.measuring
	if msg.item != "" {
		m.op.item = msg.item
	}
	return waitOp(m.op.ch)
}

// handleOpConflict 打开同名冲突弹窗并暂停读取任务消息。
func (m *Model) handleOpConflict(msg opConflictMsg) tea.Cmd {
	if m.op == nil || msg.seq != m.op.seq {
		return nil
	}
	m.modal = &modalState{
		kind:         modalConflict,
		title:        modalConflictTitle,
		titleSuffix:  msg.name,
		conflictName: msg.name,
		// 默认停在「跳过」，避免误按 Enter 覆盖文件。
		conflictFocus: 1,
		reply:         msg.reply,
	}
	return nil
}

// handleOpLog 追加日志行并继续等待任务消息（只保留最近若干行）。
func (m *Model) handleOpLog(msg opLogMsg) tea.Cmd {
	if m.op == nil || msg.seq != m.op.seq {
		return nil
	}
	m.op.logs = append(m.op.logs, msg.lines...)
	if len(m.op.logs) > opLogDisplayLimit {
		m.op.logs = append([]string(nil), m.op.logs[len(m.op.logs)-opLogDisplayLimit:]...)
	}
	return waitOp(m.op.ch)
}

// handleOpAsk 打开一次确认弹窗并暂停读取任务消息（AR-06）。
func (m *Model) handleOpAsk(msg opAskMsg) tea.Cmd {
	if m.op == nil || msg.seq != m.op.seq {
		return nil
	}
	title := modalConflictTitle
	if msg.title != "" {
		title = msg.title
	}
	m.modal = &modalState{
		kind:    modalExtractOverwrite,
		title:   title,
		body:    msg.prompt,
		replyOK: msg.reply,
	}
	return nil
}

// handleOpDone 处理长任务结束，恢复触发前的屏幕（U-05）。
func (m *Model) handleOpDone(msg opDoneMsg) tea.Cmd {
	if m.op == nil || msg.seq != m.op.seq {
		return nil
	}
	op := m.op
	m.op = nil
	// 任务结束时清理它自己拥有的确认弹窗，避免取消/中断后残留（AR-06）。
	if m.modal != nil && (m.modal.kind == modalConflict || m.modal.kind == modalExtractOverwrite) {
		m.modal = nil
	}
	m.screen = op.returnScreen
	switch op.kind {
	case opCount:
		if msg.canceled {
			m.setNotice(noticeCountCanceled)
			return nil
		}
		if msg.err != nil {
			m.setNotice(opFailedNotice(msg.err))
			return nil
		}
		m.pendingDeleteCounts = msg.deleteCounts
		m.pendingDeleteTotal = msg.count
		m.openDeleteConfirm(msg.count)
		return nil
	case opDelete:
		m.loadDir()
		if msg.canceled {
			m.pendingDelete = nil
			m.pendingDeleteCounts = nil
			m.pendingDeleteTotal = 0
			m.setNotice(noticeDeleteCanceled)
			return nil
		}
		if msg.err != nil {
			m.pendingDelete = nil
			m.pendingDeleteCounts = nil
			m.pendingDeleteTotal = 0
			// 部分删除已发生，必须把已完成项数说出来（A-11）。
			m.setNotice(deleteFailedNotice(msg.count, msg.err))
			return nil
		}
		m.pruneClipboardAfterDelete()
		m.pendingDelete = nil
		m.pendingDeleteCounts = nil
		m.pendingDeleteTotal = 0
		m.setInfo(deleteDoneNotice(msg.count))
		return nil
	case opPaste:
		m.loadDir()
		if msg.canceled {
			m.setNotice(noticePasteCanceled)
			return nil
		}
		if msg.err != nil {
			if errors.Is(msg.err, errSourceRemoveFailed) {
				m.setNotice(cutFailedNotice(msg.copied, msg.err))
			} else {
				m.setNotice(pasteFailedNotice(msg.copied, msg.skipped, msg.err))
			}
			return nil
		}
		m.clipboard = nil
		if msg.skipped > 0 {
			m.setInfo(pasteSkippedNotice(msg.copied, msg.skipped))
		} else {
			m.setInfo(pasteDoneNotice(msg.copied))
		}
		return nil
	case opVerify:
		m.finishVerify(msg)
		return nil
	case opExtract:
		m.handleExtractDone(msg)
		return nil
	}
	return nil
}

// pruneClipboardAfterDelete 从剪贴板移除已被删除的路径，避免之后粘贴报错。
func (m *Model) pruneClipboardAfterDelete() {
	if m.clipboard == nil {
		return
	}
	ctx := context.Background()
	kept := m.clipboard.paths[:0]
	for _, path := range m.clipboard.paths {
		fsys, err := m.fsForPath(path)
		if err != nil {
			kept = append(kept, path)
			continue
		}
		exists, statErr := statExistsFS(ctx, fsys, path)
		if statErr == nil && exists {
			kept = append(kept, path)
		}
	}
	m.clipboard.paths = kept
	if len(kept) == 0 {
		m.clipboard = nil
	}
}

// startPaste 开始粘贴（FM-09）。
func (m *Model) startPaste() tea.Cmd {
	if m.clipboard == nil || len(m.clipboard.paths) == 0 {
		m.setNotice(noticeEmptyClipboard)
		return nil
	}
	sources := append([]string(nil), m.clipboard.paths...)
	cut := m.clipboard.cut
	destDir := m.dir
	destFS := m.fs
	return m.beginOp(opPaste, opPasteTitle, screenList, func(ctx context.Context, emit func(tea.Msg) error) opDoneMsg {
		gate := &progressGate{}
		result, err := PasteFS(ctx, sources, destDir, destFS, m.fsForPath, cut, func(progress PasteProgress) {
			if !gate.allow() {
				return
			}
			_ = emit(opProgressMsg{
				doneBytes:  progress.DoneBytes,
				totalBytes: progress.TotalBytes,
				doneItems:  progress.DoneItems,
				totalItems: progress.TotalItems,
				item:       progress.Item,
				measuring:  progress.Measuring,
			})
		}, func(name string) (ConflictChoice, bool, error) {
			reply := make(chan conflictAnswer, 1)
			if emitErr := emit(opConflictMsg{name: name, reply: reply}); emitErr != nil {
				return ConflictSkip, false, emitErr
			}
			select {
			case answer := <-reply:
				return answer.choice, answer.all, nil
			case <-ctx.Done():
				return ConflictSkip, false, ctx.Err()
			}
		})
		return opDoneMsg{err: err, copied: result.Copied, skipped: result.Skipped}
	})
}

// startDeleteFlow 判断是否需要先扫描计数，再发起删除（FM-09）。
func (m *Model) startDeleteFlow() tea.Cmd {
	targets := m.actionTargets()
	if len(targets) == 0 {
		m.setNotice(noticeSelectFirst)
		return nil
	}
	m.pendingDelete = append([]string(nil), targets...)
	m.pendingDeleteCounts = nil
	m.pendingDeleteTotal = 0
	needCount := false
	for _, target := range targets {
		if entry, ok := m.entryForPath(target); ok && entry.IsDir {
			needCount = true
			break
		}
	}
	if !needCount {
		counts := make([]int64, len(targets))
		for i := range counts {
			counts[i] = 1
		}
		m.pendingDeleteCounts = counts
		m.pendingDeleteTotal = int64(len(targets))
		m.openDeleteConfirm(m.pendingDeleteTotal)
		return nil
	}
	return m.beginOp(opCount, opCountTitle, screenList, func(ctx context.Context, emit func(tea.Msg) error) opDoneMsg {
		targetsSnapshot := append([]string(nil), targets...)
		counts := make([]int64, len(targetsSnapshot))
		total := int64(0)
		for i, target := range targetsSnapshot {
			base := total
			targetFS, fsErr := m.fsForPath(target)
			if fsErr != nil {
				return opDoneMsg{err: fsErr}
			}
			count, err := countEntriesFS(ctx, targetFS, target, func(partial int64) {
				_ = emit(opProgressMsg{doneItems: base + partial, item: target})
			})
			if err != nil {
				return opDoneMsg{err: err}
			}
			counts[i] = count
			total += count
		}
		return opDoneMsg{count: total, deleteCounts: counts}
	})
}

// startDelete 执行递归删除（FM-09）。
func (m *Model) startDelete() tea.Cmd {
	targets := append([]string(nil), m.pendingDelete...)
	counts := append([]int64(nil), m.pendingDeleteCounts...)
	total := m.pendingDeleteTotal
	return m.beginOp(opDelete, opDeleteTitle, screenList, func(ctx context.Context, emit func(tea.Msg) error) opDoneMsg {
		removed := int64(0)
		for i, target := range targets {
			base := removed
			gate := &progressGate{}
			partial := int64(0)
			targetFS, fsErr := m.fsForPath(target)
			if fsErr != nil {
				return opDoneMsg{err: fsErr, count: removed + partial}
			}
			err := RemovePathFS(ctx, targetFS, target, func(done int64, item string) {
				if done > partial {
					partial = done
				}
				if !gate.allow() {
					return
				}
				_ = emit(opProgressMsg{doneItems: base + done, totalItems: total, item: item})
			})
			if err != nil {
				// partial 是当前目标里已删除的条目数（不含目录自身，口径同
				// CountEntries），失败提示也能说清已完成多少。
				return opDoneMsg{err: err, count: removed + partial}
			}
			removed += counts[i]
		}
		return opDoneMsg{count: removed}
	})
}

// startVerify 计算文件 SHA-256 并与目标值比对（FD-04）。
func (m *Model) startVerify(path, expected string) tea.Cmd {
	return m.beginOp(opVerify, opVerifyTitle, screenDetail, func(ctx context.Context, emit func(tea.Msg) error) opDoneMsg {
		gate := &progressGate{}
		verifyFS, fsErr := m.fsForPath(path)
		if fsErr != nil {
			return opDoneMsg{err: fsErr}
		}
		actual, err := hashFileSHA256FS(ctx, verifyFS, path, func(read, total int64) {
			if !gate.allow() {
				return
			}
			_ = emit(opProgressMsg{doneBytes: read, totalBytes: total})
		})
		if err != nil {
			return opDoneMsg{err: err}
		}
		return opDoneMsg{matches: SHA256Matches(expected, actual), actual: actual}
	})
}

// entryForPath 在列表快照中查找路径对应的条目；找不到时退化为 fs.Stat。
func (m *Model) entryForPath(path string) (DirEntry, bool) {
	for _, entry := range m.entries {
		if entry.Path == path {
			return entry, true
		}
	}
	fsys, err := m.fsForPath(path)
	if err != nil {
		return DirEntry{}, false
	}
	entry, statErr := statDirEntryFS(context.Background(), fsys, path)
	if statErr != nil {
		return DirEntry{}, false
	}
	return entry, true
}

// openExternal 用 termux-open 打开文件（15s 超时，C-03）。
func (m *Model) openExternal(path string) tea.Cmd {
	lookPath := m.lookPath()
	binary, err := lookPath(termuxOpenTool)
	if err != nil {
		return func() tea.Msg {
			return openResultMsg{missing: termuxOpenTool, missingPkg: termuxAPIPackage}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), openTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, path)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		runErr := cmd.Run()
		return openResultMsg{err: runErr, stderr: stderr.String()}
	}
}

// handleOpenResult 把 termux-open 结果以底栏提示方式说明（A-11）。
func (m *Model) handleOpenResult(msg openResultMsg) {
	if msg.missing != "" {
		m.setNotice(missingToolNotice(msg.missing, msg.missingPkg))
		return
	}
	if msg.err != nil {
		tail := stderrTail(msg.stderr)
		if tail == "" {
			tail = msg.err.Error()
		}
		m.setNotice(noticeOpenFailedPrefix + tail)
		return
	}
	m.setInfo(noticeOpenFormat)
}

// stderrTail 取 stderr 的最后几行，用于失败提示（M1 要求显示 stderr 尾部）。
func stderrTail(stderr string) string {
	lines := splitLines(stderr)
	const keep = 3
	if len(lines) > keep {
		lines = lines[len(lines)-keep:]
	}
	result := ""
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if result != "" {
			result += " / "
		}
		result += line
	}
	return result
}

// opRows 渲染长任务进度屏（U-05）。
func (m *Model) opRows(width, height int) []viewRow {
	rows := blankRows(height)
	if m.op == nil || height <= 0 {
		return rows
	}
	ratio := -1.0
	if !m.op.measuring {
		switch {
		case m.op.totalBytes > 0:
			ratio = float64(m.op.doneBytes) / float64(m.op.totalBytes)
		case m.op.totalItems > 0:
			ratio = float64(m.op.doneItems) / float64(m.op.totalItems)
		}
	}
	label := opProgressText(m.op.doneBytes, m.op.totalBytes, m.op.doneItems, m.op.totalItems)
	if m.op.measuring {
		// 源大小未知阶段：进度条保持不确定动画，文案显示已统计量，避免
		// 大目录测量期间界面一直停在 0/0（U-05）。
		label = measureProgressText(m.op.doneItems, m.op.doneBytes)
	} else {
		switch m.op.kind {
		case opCount:
			label = countProgressText(m.op.doneItems)
		case opDelete:
			label = deleteProgressText(m.op.doneItems, m.op.totalItems)
		case opExtract:
			label = extractProgressText(int(m.op.doneItems), int(m.op.totalItems))
		}
	}
	if m.op.kind == opExtract {
		return m.extractRows(width, height, ratio, label)
	}
	items := []viewRow{
		{text: m.op.title, kind: rowTitle},
		{},
		{text: progressBar(ratio, m.op.phase, width, label)},
	}
	if m.op.item != "" {
		items = append(items, viewRow{text: m.op.item, kind: rowFaint})
	}
	for i, item := range items {
		if i >= height {
			break
		}
		item.text = padDisplay(item.text, width)
		rows[i] = item
	}
	return rows
}

// extractRows 渲染解压进度屏：标题 + 日志（最近若干行）+ 进度条（AR-06）。
func (m *Model) extractRows(width, height int, ratio float64, label string) []viewRow {
	rows := blankRows(height)
	if m.op == nil || height <= 0 {
		return rows
	}
	// 底部两行留给进度条与计数文案。
	header := viewRow{text: m.op.title, kind: rowTitle}
	commit := []viewRow{
		{text: progressBar(ratio, m.op.phase, width, label)},
	}
	logArea := height - 1 - len(commit)
	if logArea < 0 {
		logArea = 0
	}
	logs := m.op.logs
	if len(logs) > logArea {
		logs = logs[len(logs)-logArea:]
	}
	items := make([]viewRow, 0, height)
	items = append(items, header)
	for _, line := range logs {
		items = append(items, viewRow{text: line, kind: rowFaint})
	}
	for len(items) < height-len(commit) {
		items = append(items, viewRow{})
	}
	items = append(items, commit...)
	for i, item := range items {
		if i >= height {
			break
		}
		item.text = padDisplay(item.text, width)
		rows[i] = item
	}
	return rows
}
