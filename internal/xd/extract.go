// extract.go 负责解压的异步执行：ctx 取消、进度/日志事件、zip 超限确认与错误分类
// （SPEC XD-05/XD-06，沿用 AR 章节的进度/日志/中断/缺工具语义）。
package xd

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
)

const (
	// eventBuffer 是进度/日志事件通道容量；done 事件必达，其余满了就丢弃（不阻塞解压）。
	eventBuffer = 256
	// logCapacity 是界面保留的日志行数（环形）。
	logCapacity = 100
	// progressInterval 是进度事件的最小间隔，避免逐条目刷爆主循环。
	progressInterval = 100 * time.Millisecond
)

// progressMsg 是一次解压进度（total<=0 表示条目总数未知）。
type progressMsg struct {
	runID       int
	done, total int
}

// logMsg 是解压器输出的一行日志。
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

// extractArchive 是解压入口，测试可注入以覆盖取消/zip 超限/缺工具等分支。
var extractArchive = archive.ExtractWithOptions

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
	m.lastAllowOverLimit = allowOverLimit
	m.runningDone = 0
	m.runningTotal = 0
	m.logs = nil
	m.phase = 0
	m.screen = screenRunning

	archivePath := m.archivePath
	events := m.events
	extract := extractArchive

	go func() {
		defer close(events)
		var lastDone, lastTotal atomic.Int64
		gate := &progressGate{}
		err := extract(ctx, archivePath, target, archive.Options{
			AllowOverLimit: allowOverLimit,
			Progress: func(done, total int) {
				lastDone.Store(int64(done))
				lastTotal.Store(int64(total))
				if !gate.allow() {
					return
				}
				select {
				case events <- progressMsg{runID: runID, done: done, total: total}:
				default:
				}
			},
			Log: func(line string) {
				if line == "" {
					return
				}
				select {
				case events <- logMsg{runID: runID, line: line}:
				default:
				}
			},
		})
		// 结束事件必须无条件投递：取消/失败时进度与日志可能已被丢弃，
		// 界面只能靠它离开执行屏（不能与 ctx.Done 竞争）。
		events <- doneMsg{
			runID: runID,
			err:   err,
			done:  int(lastDone.Load()),
			total: int(lastTotal.Load()),
		}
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
		m.result = resultState{
			status:  resultInterrupted,
			target:  m.targetPath,
			entries: msg.done,
			errText: resultInterruptedText,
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
