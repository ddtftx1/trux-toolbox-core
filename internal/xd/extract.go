// extract.go 负责解压/压缩的异步执行：ctx 取消、进度/日志事件、zip 超限确认、
// 缺工具/错误分类，以及结果页所需的大小与耗时（SPEC XD-05/XD-06，沿用 AR 语义）。
package xd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
)

const (
	// eventBuffer 是进度/日志事件通道容量；done 事件必达，其余满了就丢弃（不阻塞任务）。
	eventBuffer = 256
	// logCapacity 是界面保留的日志行数（环形）。
	logCapacity = 100
	// progressInterval 是进度事件的最小间隔，避免逐条目刷爆主循环。
	progressInterval = 100 * time.Millisecond
)

// progressMsg 是一次任务进度（total<=0 表示条目总数未知）。
type progressMsg struct {
	runID       int
	done, total int
}

// logMsg 是任务输出的一行日志。
type logMsg struct {
	runID int
	line  string
}

// doneMsg 是解压结束事件；done/total 是最后一次进度回调的计数。
type doneMsg struct {
	runID       int
	err         error
	done, total int
}

// compressDoneMsg 是压缩结束事件：额外携带输出路径、大小与耗时。
type compressDoneMsg struct {
	runID   int
	err     error
	dst     string
	size    int64
	elapsed time.Duration
}

// extractArchive / compressArchive 是解压/压缩入口，测试可注入以覆盖取消/缺工具等分支。
var (
	extractArchive  = archive.ExtractWithOptions
	compressArchive = archive.Compress
)

// progressGate 以 progressInterval 节流进度事件。
type progressGate struct {
	last time.Time
}

// allow 判断本次进度是否应发送。
func (g *progressGate) allow() bool {
	now := time.Now()
	if now.Sub(g.last) < progressInterval {
		return false
	}
	g.last = now
	return true
}

// waitEvent 返回读取下一条后台事件的 tea.Cmd；通道关闭后返回 nil（被 bubbletea 忽略）。
func waitEvent(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

// newProgressReporter 返回节流的进度回调：它把事件写入 events，并记录最后一次计数。
func newProgressReporter(runID int, events chan<- tea.Msg) (func(done, total int), func() (int, int)) {
	var lastDone, lastTotal atomic.Int64
	gate := &progressGate{}
	report := func(done, total int) {
		lastDone.Store(int64(done))
		lastTotal.Store(int64(total))
		if !gate.allow() {
			return
		}
		select {
		case events <- progressMsg{runID: runID, done: done, total: total}:
		default:
		}
	}
	last := func() (int, int) { return int(lastDone.Load()), int(lastTotal.Load()) }
	return report, last
}

// newLogReporter 返回日志回调：非阻塞投递，避免刷屏拖慢任务。
func newLogReporter(runID int, events chan<- tea.Msg) func(string) {
	return func(line string) {
		if line == "" {
			return
		}
		select {
		case events <- logMsg{runID: runID, line: line}:
		default:
		}
	}
}

// startExtract 启动一次解压：重置进度/日志并进入执行屏。
//
// allowOverLimit 对应 archive.Options.AllowOverLimit（用户确认 zip 超限后重试）。
func (m *Model) startExtract(target string, allowOverLimit bool) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.runID++
	runID := m.runID
	m.cancel = cancel
	m.events = make(chan tea.Msg, eventBuffer)
	m.targetPath = target
	m.runningMode = modeExtract
	m.resultMode = modeExtract
	m.runningProvider = false
	m.lastAllowOverLimit = allowOverLimit
	m.runningDone = 0
	m.runningTotal = 0
	m.runningElapsed = 0
	m.runStarted = time.Time{}
	m.logs = nil
	m.phase = 0
	m.screen = screenRunning

	archivePath := m.archivePath
	events := m.events
	extract := extractArchive

	go func() {
		defer close(events)
		report, last := newProgressReporter(runID, events)
		logLine := newLogReporter(runID, events)
		err := extract(ctx, archivePath, target, archive.Options{
			AllowOverLimit: allowOverLimit,
			Progress:       report,
			Log:            logLine,
		})
		done, total := last()
		// 结束事件必须无条件投递（不能与 ctx.Done 竞争），界面只能靠它离开执行屏。
		events <- doneMsg{runID: runID, err: err, done: done, total: total}
	}()
	return waitEvent(events)
}

// startCompress 启动一次压缩：sources 由界面固定为单源（目录可含多文件）。
func (m *Model) startCompress(dst string) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.runID++
	runID := m.runID
	m.cancel = cancel
	m.events = make(chan tea.Msg, eventBuffer)
	m.targetPath = dst
	m.runningMode = modeCompress
	m.resultMode = modeCompress
	m.runningProvider = false
	m.runningDone = 0
	m.runningTotal = 0
	m.runningElapsed = 0
	m.runStarted = time.Time{}
	m.logs = nil
	m.phase = 0
	m.screen = screenRunning

	source := m.compressSource
	events := m.events
	compress := compressArchive

	go func() {
		defer close(events)
		report, _ := newProgressReporter(runID, events)
		logLine := newLogReporter(runID, events)
		start := time.Now()
		err := compress(ctx, []string{source}, dst, archive.Options{
			Progress: report,
			Log:      logLine,
		})
		elapsed := time.Since(start)
		var size int64
		if err == nil {
			if info, statErr := os.Stat(dst); statErr == nil {
				size = info.Size()
			}
		}
		events <- compressDoneMsg{runID: runID, err: err, dst: dst, size: size, elapsed: elapsed}
	}()
	return waitEvent(events)
}

// handleDone 把解压结果映射为结果页/zip 超限确认页。
func (m *Model) handleDone(msg doneMsg) {
	m.cancel = nil
	m.events = nil
	m.runningDone = msg.done
	if msg.total > 0 {
		m.runningTotal = msg.total
	}
	m.resultMode = modeExtract

	switch {
	case msg.err == nil:
		entries := msg.total
		if entries <= 0 {
			entries = msg.done
		}
		m.result = resultState{
			status:  resultSuccess,
			target:  m.targetPath,
			entries: entries,
			total:   msg.total,
		}
		m.screen = screenResult
	case errors.Is(msg.err, context.Canceled):
		errText := resultInterruptedText
		if m.runningProvider {
			errText = providerInterruptedText
		}
		m.result = resultState{
			status:  resultInterrupted,
			target:  m.targetPath,
			entries: msg.done,
			errText: errText,
		}
		m.screen = screenResult
	case errors.Is(msg.err, archive.ErrZipBomb) && !m.lastAllowOverLimit:
		// 首次超限：进入二次确认，确认后用 AllowOverLimit 重试（AR 语义）。
		m.result = resultState{
			status:  resultCanceled,
			target:  m.targetPath,
			entries: msg.done,
			errText: resultCanceledText,
		}
		m.confirmFocus = 1 // 默认停在「取消」，避免误按 Enter 解压超大包
		m.screen = screenConfirmZipBomb
	default:
		m.result = resultState{
			status:  resultError,
			target:  m.targetPath,
			entries: msg.done,
			errText: errorText(msg.err),
		}
		m.screen = screenResult
	}
}

// handleCompressDone 把压缩结果映射为结果页。
func (m *Model) handleCompressDone(msg compressDoneMsg) {
	m.cancel = nil
	m.events = nil
	m.resultMode = modeCompress
	m.resultFocus = 0

	switch {
	case msg.err == nil:
		m.result = resultState{
			status:  resultSuccess,
			target:  msg.dst,
			size:    msg.size,
			elapsed: msg.elapsed,
		}
	case errors.Is(msg.err, context.Canceled):
		errText := compressInterruptedText
		if m.runningProvider {
			errText = providerInterruptedText
		}
		m.result = resultState{
			status:  resultInterrupted,
			target:  msg.dst,
			errText: errText,
		}
	default:
		m.result = resultState{
			status:  resultError,
			target:  msg.dst,
			errText: failText(msg.err),
		}
	}
	m.screen = screenResult
}

// errorText 把解压错误映射为用户可读文案；缺工具按 AR-05 提示安装命令。
func errorText(err error) string {
	if err == nil {
		return ""
	}
	var missing archive.ErrToolMissing
	if errors.As(err, &missing) {
		return toolMissingText(missing.Tool, missing.Pkg)
	}
	return err.Error()
}

// formatBytes 把字节数格式化为 B/KB/MB/GB（保留 1 位小数，<1KB 取整）。
func formatBytes(size int64) string {
	if size < 0 {
		return "0 " + unitByte
	}
	if size < 1024 {
		return fmt.Sprintf("%d %s", size, unitByte)
	}
	value := float64(size)
	units := []string{unitKB, unitMB, unitGB}
	for _, unit := range units {
		value /= 1024
		if value < 1024 {
			return fmt.Sprintf(unitFormat, value, unit)
		}
	}
	return fmt.Sprintf(unitFormat, value, unitGB)
}

// formatElapsed 把耗时格式化为 ms/s 文本。
func formatElapsed(elapsed time.Duration) string {
	if elapsed < time.Second {
		return fmt.Sprintf("%d ms", elapsed.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", elapsed.Seconds())
}
