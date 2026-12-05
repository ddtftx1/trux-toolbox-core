// extended.go 实现 SPEC AR-09：选中主包不支持的扩展归档格式时，提示需要
// 「文件扩展」附加包，提供「去附加包管理 / 换文件 / 返回」，不探测、不代解。
package xd

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
)

// extendedArchiveSuffixes 是「文件扩展」附加包覆盖的归档扩展名（SPEC AR-09）。
// 最长后缀在前（.tar.bz2 先于 .bz2），匹配不区分大小写。
var extendedArchiveSuffixes = []string{
	".tar.bz2", ".tbz2", ".tbz",
	".tar.xz", ".txz",
	".tar.zst", ".tzst",
	".gz", ".bz2", ".xz", ".zst", ".lz4",
	".cab", ".iso", ".arj", ".lzh", ".lha", ".cpio", ".xar", ".wim",
	".rpm", ".deb",
}

// OpenPackManagerMsg 请求根模型/附加包管理入口打开「附加包管理」（由 app 接线）。
type OpenPackManagerMsg struct{}

// openPackManager 返回发送 OpenPackManagerMsg 的 tea.Cmd。
func openPackManager() tea.Cmd {
	return func() tea.Msg { return OpenPackManagerMsg{} }
}

// extendedArchiveSuffix 判断 path 是否属于扩展包覆盖的归档后缀；返回匹配的后缀。
//
// 主包已支持的 4 种格式（.7z/.zip/.rar/.tar.gz/.tgz）一律返回 false——调用方只在
// DetectFormat 为 Unknown 时才会进入 AR-09 提示，这里再防御一次避免误判。
func extendedArchiveSuffix(path string) (string, bool) {
	if archive.DetectFormat(path) != archive.Unknown {
		return "", false
	}
	lower := strings.ToLower(path)
	for _, suffix := range extendedArchiveSuffixes {
		if strings.HasSuffix(lower, suffix) {
			return suffix, true
		}
	}
	return "", false
}

// enterArchiveUnknownScreen 在主包识别不了归档格式时选择提示屏：
// 扩展包后缀 → AR-09「需要文件扩展附加包」；其它未知 → XD-03 非归档提示。
func (m *Model) enterArchiveUnknownScreen(path string) {
	m.archivePath = path
	if suffix, ok := extendedArchiveSuffix(path); ok {
		m.extendedSuffix = suffix
		m.extendedFocus = 0
		m.screen = screenExtendedFormat
		return
	}
	m.unsupportedFocus = 0
	m.screen = screenUnsupported
}

// handleExtendedFormatKey 处理 AR-09 提示屏：←→ 切按钮，Enter 执行，Esc 返回。
func (m *Model) handleExtendedFormatKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left":
		m.extendedFocus = (m.extendedFocus + 2) % 3
	case "right":
		m.extendedFocus = (m.extendedFocus + 1) % 3
	case "enter":
		switch m.extendedFocus {
		case 0:
			return openPackManager()
		case 1:
			return m.startPicker(pickerForArchive, screenMethod)
		default:
			m.screen = screenMethod
		}
	case "esc":
		m.screen = screenMethod
	}
	return nil
}
