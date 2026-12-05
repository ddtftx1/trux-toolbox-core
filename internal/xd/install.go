// install.go 实现 AR-05 的压缩格式代装流程：确认、pkgmgr 流式安装、
// 成功后刷新格式屏、失败显示输出末 5 行 + 完整命令、Esc 中断回格式屏。
package xd

import (
	"bytes"
	"context"
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/pkgmgr"
)

const (
	// installLogCapacity 是界面保留的安装输出行数上限。
	installLogCapacity = 200
	// installOutputTail 是失败时展示的输出行数（SPEC AR-05：stderr 末 5 行）。
	installOutputTail = 5
	// installLineMaxBytes 是无换行输出的单行缓冲上限（apt 进度条常用 \r 刷新）。
	installLineMaxBytes = 64 * 1024
)

// installLogMsg 是安装输出的一行。
type installLogMsg struct {
	runID int
	line  string
}

// installDoneMsg 是安装结束事件。
type installDoneMsg struct {
	runID int
	err   error
}

// installLineWriter 把 pkgmgr.Install 的流式输出按行转成 tea 消息（非阻塞）。
type installLineWriter struct {
	runID  int
	events chan<- tea.Msg
	buf    []byte
}

// Write 实现 io.Writer：累积并按行发送，返回 len(p)（不让 UI 拖慢安装）。
func (w *installLineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		index := bytes.IndexByte(w.buf, '\n')
		if index < 0 {
			break
		}
		w.emit(string(w.buf[:index]))
		w.buf = w.buf[index+1:]
	}
	// 无换行的大量输出（如 apt 进度刷新）不能无限堆积：超上限按一行发出。
	if len(w.buf) > installLineMaxBytes {
		w.emit(string(w.buf))
		w.buf = nil
	}
	return len(p), nil
}

// Flush 发送最后一段没有换行结尾的内容。
func (w *installLineWriter) Flush() {
	if len(w.buf) == 0 {
		return
	}
	w.emit(string(w.buf))
	w.buf = nil
}

// emit 去掉行尾 \r 后非阻塞投递。
func (w *installLineWriter) emit(line string) {
	line = strings.TrimSuffix(line, "\r")
	if line == "" {
		return
	}
	select {
	case w.events <- installLogMsg{runID: w.runID, line: line}:
	default:
	}
}

// promptInstall 在格式屏对不可用项按 Enter 时进入安装确认屏（AR-05）。
//
// pkg 缺失（非 Termux 环境）或工具无法映射到包名时只在格式屏给提示，不弹确认。
func (m *Model) promptInstall(format compressFormat) {
	pkg, ok := pkgmgr.PackageFor(format.tool)
	if !ok {
		m.compressNotice = sprintf(errInstallUnknownTool, format.tool)
		return
	}
	if !pkgmgr.Available(m.opts.PkgOptions) {
		m.compressNotice = pkgmgr.ErrPkgUnavailable.Error()
		return
	}
	m.installPkg = pkg
	m.installCommand = pkgmgr.Command(pkg)
	m.installConfirmFocus = 0
	m.compressNotice = ""
	m.screen = screenConfirmInstall
}

// handleConfirmInstallKey 处理安装确认屏：y/Enter(继续) 安装，n/Esc 取消回格式屏。
func (m *Model) handleConfirmInstallKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left", "right":
		m.installConfirmFocus = 1 - m.installConfirmFocus
	case "y":
		return m.startInstall()
	case "n", "esc":
		m.screen = screenCompressFormat
		m.installConfirmFocus = 0
		m.compressNotice = ""
	case "enter":
		if m.installConfirmFocus == 0 {
			return m.startInstall()
		}
		m.screen = screenCompressFormat
		m.installConfirmFocus = 0
		m.compressNotice = ""
	}
	return nil
}

// startInstall 启动异步安装并进入安装屏（流式输出）。
func (m *Model) startInstall() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.installRunID++
	runID := m.installRunID
	m.installCancel = cancel
	m.installEvents = make(chan tea.Msg, eventBuffer)
	m.installOutput = nil
	m.compressNotice = ""
	pkg := m.installPkg
	events := m.installEvents
	opts := m.opts.PkgOptions
	m.screen = screenInstalling

	go func() {
		defer close(events)
		writer := &installLineWriter{runID: runID, events: events}
		err := pkgmgr.Install(ctx, opts, pkg, writer)
		writer.Flush()
		events <- installDoneMsg{runID: runID, err: err}
	}()
	return waitEvent(events)
}

// handleInstallingKey 处理安装屏按键：Esc/Ctrl+C 中断安装，回到格式屏。
func (m *Model) handleInstallingKey(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	if key != "esc" && key != "ctrl+c" {
		return nil
	}
	if m.installCancel != nil {
		m.installCancel()
		m.installCancel = nil
	}
	// 让迟到的安装事件失效，避免中断后又被结果覆盖。
	m.installRunID++
	m.installEvents = nil
	m.installConfirmFocus = 0
	m.compressNotice = installInterrupted
	m.screen = screenCompressFormat
	return nil
}

// appendInstallLog 追加一行安装输出，只保留最近若干行。
func (m *Model) appendInstallLog(line string) {
	if line == "" {
		return
	}
	m.installOutput = append(m.installOutput, line)
	if len(m.installOutput) > installLogCapacity {
		m.installOutput = append([]string(nil), m.installOutput[len(m.installOutput)-installLogCapacity:]...)
	}
}

// handleInstallDone 处理安装结束：成功刷新格式屏；失败展示末 5 行 + 完整命令。
func (m *Model) handleInstallDone(msg installDoneMsg) {
	m.installCancel = nil
	m.installEvents = nil
	// 无论成功失败都重新探测一遍，界面展示最新可用性。
	m.compressFormats = m.buildCompressFormats()
	if m.compressFormatIdx < 0 || m.compressFormatIdx >= len(m.compressFormats) {
		m.compressFormatIdx = 0
	}
	switch {
	case msg.err == nil:
		m.compressNotice = sprintf(installSuccessFmt, m.installPkg)
	case errors.Is(msg.err, context.Canceled):
		m.compressNotice = installInterrupted
	default:
		parts := append([]string(nil), tailStrings(m.installOutput, installOutputTail)...)
		parts = append(parts, sprintf(installCommandLabel, m.installCommand))
		if text := msg.err.Error(); text != "" {
			parts = append(parts, text)
		}
		m.compressNotice = strings.Join(parts, "\n")
	}
	m.installConfirmFocus = 0
	m.screen = screenCompressFormat
}
