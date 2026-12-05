// editor.go 实现文本类文件的外部编辑器调用（ED-01..ED-03）：
// 解析 $EDITOR（缺省 nano）、用 executil.LookPath 校验、tea.ExecProcess 挂起 TUI，
// 编辑器缺失时显示安装提示屏而不是空屏。
package files

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

// editorMissingState 是编辑器缺失提示屏的状态。
type editorMissingState struct {
	editor string
	pkg    string
}

// editorLookupError 表示编辑器可执行文件不存在（内部错误，不直接展示）。
type editorLookupError struct {
	editor string
	pkg    string
}

// Error 实现 error。
func (e *editorLookupError) Error() string {
	return e.editor
}

// editorParseError 表示 $EDITOR 字符串无法解析（引号未闭合等）。
type editorParseError struct {
	reason string
}

// Error 实现 error。
func (e *editorParseError) Error() string {
	return e.reason
}

// editorFinishedMsg 是编辑器退出后的回调消息（ED-01）。
type editorFinishedMsg struct {
	err error
}

// lookPath 返回注入的命令查找函数，缺省为 executil.LookPath（避免 Android SIGSYS）。
func (m *Model) lookPath() func(string) (string, error) {
	if m.opts.LookPath != nil {
		return m.opts.LookPath
	}
	return executil.LookPath
}

// parseEditorCommand 把 $EDITOR 拆成可执行文件名与额外参数（POSIX shlex 的最小子集）。
//
// 支持：空白分隔、单引号（内容原样）、双引号（内部支持 \\ 与 \" 转义）、
// 引号外的反斜杠转义。这样 `vim -u "NONE"` 与带空格的编辑器路径都能工作（ED-01）。
// 引号未闭合返回 *editorParseError，由界面给出明确提示而不是静默降级。
func parseEditorCommand(editorValue string) (string, []string, error) {
	var (
		tokens   []string
		current  strings.Builder
		hasToken bool
		quote    rune // 0 表示不在引号内
	)
	flush := func() {
		if !hasToken {
			return
		}
		tokens = append(tokens, current.String())
		current.Reset()
		hasToken = false
	}
	write := func(r rune) {
		current.WriteRune(r)
		hasToken = true
	}
	runes := []rune(strings.TrimSpace(editorValue))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch quote {
		case '\'':
			if r == '\'' {
				quote = 0
				continue
			}
			write(r)
		case '"':
			switch r {
			case '"':
				quote = 0
			case '\\':
				// 双引号内只把 \" 与 \\ 当转义，其余反斜杠按字面保留。
				if i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
					i++
					write(runes[i])
					continue
				}
				write(r)
			default:
				write(r)
			}
		default:
			switch r {
			case '\'', '"':
				quote = r
				hasToken = true
			case '\\':
				if i+1 < len(runes) {
					i++
					write(runes[i])
					continue
				}
				// 末尾孤立反斜杠按字面保留，避免吞字符。
				write(r)
			case ' ', '\t', '\n', '\r':
				flush()
			default:
				write(r)
			}
		}
	}
	if quote != 0 {
		return "", nil, &editorParseError{reason: editorUnclosedQuoteMsg}
	}
	flush()
	if len(tokens) == 0 || tokens[0] == "" {
		return defaultEditorName, nil, nil
	}
	return tokens[0], tokens[1:], nil
}

// splitEditorCommand 把 $EDITOR 拆成可执行文件名与额外参数；解析失败回落默认编辑器。
func splitEditorCommand(editorValue string) (string, []string) {
	name, extra, err := parseEditorCommand(editorValue)
	if err != nil {
		return defaultEditorName, nil
	}
	return name, extra
}

// editorPackage 由编辑器命令推断提示安装的 Termux 包名（路径取 basename）。
func editorPackage(editor string) string {
	base := filepath.Base(editor)
	switch base {
	case "", ".", "/":
		return defaultEditorName
	default:
		return base
	}
}

// buildEditorCommand 解析编辑器并构造 exec.Cmd（不执行）；tests 可注入 lookPath。
//
// 任何外部命令都使用 LookPath 解析出的绝对路径（Android seccomp 约束）。
func buildEditorCommand(lookPath func(string) (string, error), editorValue, path string) (*exec.Cmd, error) {
	name, extra, err := parseEditorCommand(editorValue)
	if err != nil {
		return nil, err
	}
	if lookPath == nil {
		lookPath = executil.LookPath
	}
	binary, err := lookPath(name)
	if err != nil {
		return nil, &editorLookupError{editor: name, pkg: editorPackage(name)}
	}
	args := append(append([]string(nil), extra...), path)
	// 交互式编辑器由用户决定退出时机，因此使用不可取消的 background ctx，
	// 但仍走 CommandContext 以满足 C-03（不得裸 exec.Command）。
	return exec.CommandContext(context.Background(), binary, args...), nil
}

// openEditor 打开编辑器：缺失时进入提示屏，存在时用 tea.ExecProcess 挂起（ED-01/02）。
func (m *Model) openEditor(path string) tea.Cmd {
	// FM-18：SAF 文件不支持预览/编辑，外部编辑器也无法打开 saf:/ 路径。
	if m.currentDirIsSAF() || vfs.IsSAF(path) {
		m.setNotice(safReasonPreview)
		return nil
	}
	command, err := buildEditorCommand(m.lookPath(), os.Getenv("EDITOR"), path)
	if err != nil {
		var lookupErr *editorLookupError
		var parseErr *editorParseError
		switch {
		case errors.As(err, &lookupErr):
			m.editorMissing = &editorMissingState{editor: lookupErr.editor, pkg: lookupErr.pkg}
			m.screen = screenEditorMissing
			m.clearNotice()
			return nil
		case errors.As(err, &parseErr):
			m.setNotice(editorParseFailedNotice(err))
			return nil
		default:
			m.setNotice(editorFailedNotice(err))
			return nil
		}
	}
	return tea.ExecProcess(command, func(err error) tea.Msg {
		return editorFinishedMsg{err: err}
	})
}

// handleEditorMissingKey 处理编辑器缺失提示屏按键：Enter/Esc 回列表。
func (m *Model) handleEditorMissingKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter", "esc":
		m.editorMissing = nil
		m.screen = screenList
		m.loadDir()
	}
	return nil
}

// handleEditorFinished 编辑器退出后刷新列表（ED-01）。
func (m *Model) handleEditorFinished(msg editorFinishedMsg) {
	m.loadDir()
	if msg.err != nil {
		m.setNotice(editorFailedNotice(msg.err))
		return
	}
	m.setInfo(noticeEditorDone)
}

// editorMissingRows 渲染编辑器缺失提示屏（ED-02，不出现空屏）。
func (m *Model) editorMissingRows(width, height int) []viewRow {
	if height <= 0 {
		return nil
	}
	rows := blankRows(height)
	state := m.editorMissing
	lines := []string{}
	if state != nil {
		lines = editorMissingLines(state.editor, state.pkg)
	}
	for index, line := range lines {
		if index >= height-1 {
			break
		}
		kind := rowNormal
		if index == 0 {
			kind = rowError
		}
		rows[index] = viewRow{text: padDisplay(line, width), kind: kind}
	}
	rows[height-1] = viewRow{text: renderChoiceRow([]string{btnConfirm}, 0, true, width)}
	return rows
}
