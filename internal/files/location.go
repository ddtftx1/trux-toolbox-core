// location.go 实现位置屏：常用目录、未授权存储分支与路径输入（FM-11, K-LOC）。
package files

import (
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

// locItem 是位置屏的一项。
type locItem struct {
	label     string
	path      string
	reason    string // 裸原因，用于不可用项同一行（U-04 前缀由渲染层加一次）
	notice    string // 底部提示用的裸原因（渲染层统一加 U-04 前缀）
	available bool
	input     bool
	// local 表示「本地存储」（SAF 虚拟根，V-05）。
	local bool
}

// locationState 是位置屏状态。
type locationState struct {
	cursor int
	items  []locItem
	notice string
}

// openLocation 打开位置屏并逐项检测可访问性（FM-11）。
func (m *Model) openLocation() {
	m.location = &locationState{items: m.buildLocationItems()}
	m.screen = screenLocation
	m.clearNotice()
	// 光标初始落在主目录；若不可用则立即说明原因（A-11）。
	m.syncLocationNotice()
}

// buildLocationItems 生成本机可用的位置列表。
//
// ~/storage/* 在未执行 termux-setup-storage 时不存在，必须显示未授权分支（ENV E-03）。
func (m *Model) buildLocationItems() []locItem {
	items := make([]locItem, 0, 6)
	home := locItem{label: locHomeLabel, path: m.home}
	if m.home == "" {
		home.reason = locHomeUnavailableReason
		home.notice = locHomeUnavailableReason
	} else if dirAccessible(m.home) {
		home.available = true
	} else {
		home.reason = locUnauthorizedReason
		home.notice = locUnauthorizedReason
	}
	items = append(items, home)
	storageItems := []struct {
		label string
		rel   string
	}{
		{locSharedLabel, "shared"},
		{locDownloadsLabel, "downloads"},
		{locDCIMLabel, "dcim"},
	}
	for _, item := range storageItems {
		path := ""
		if home.path != "" {
			path = filepath.Join(home.path, "storage", item.rel)
		}
		entry := locItem{label: item.label, path: path}
		if path != "" && dirAccessible(path) {
			entry.available = true
		} else {
			entry.reason = locUnauthorizedReason
			entry.notice = locUnauthorizedReason
		}
		items = append(items, entry)
	}
	// V-05：仅当存在 storage 能力包时出现「本地存储」；不可用时按 U-04 灰显。
	if _, ok := m.storagePack(); ok {
		local := locItem{label: locLocalLabel, path: vfs.SAFRoot, local: true}
		if m.safAvailable() {
			local.available = true
		} else {
			local.reason = safUnavailableBaseReason
			local.notice = safUnavailableBaseReason
		}
		items = append(items, local)
	}
	items = append(items, locItem{label: locInputLabel, input: true, available: true})
	return items
}

// dirAccessible 判断目录是否存在、是目录且可读。
//
// 必须用 os.Stat（跟随符号链接）：Termux 的 ~/storage/shared 等是
// termux-setup-storage 创建的符号链接（设备脚本自述 "symlinks to storage"），
// 用 os.Lstat 会把已授权存储误判为不可用（FM-11）。悬空符号链接 Stat 失败，
// 仍然判为不可用。
func dirAccessible(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	_, err = os.ReadDir(path)
	return err == nil
}

// expandHome 展开 ~ 前缀；相对路径按主目录解析（FM-11）。
func expandHome(value, home string) string {
	// SAF 虚拟路径不是本地路径，不能按 ~ / 相对路径展开（V-01）。
	if vfs.IsSAF(value) {
		return value
	}
	switch {
	case value == "~":
		if home == "" {
			return value
		}
		return home
	case strings.HasPrefix(value, "~/"):
		if home == "" {
			return value
		}
		return filepath.Join(home, value[2:])
	case filepath.IsAbs(value):
		return filepath.Clean(value)
	default:
		return filepath.Join(home, value)
	}
}

// handleLocationKey 处理位置屏按键（K-LOC）。
func (m *Model) handleLocationKey(msg tea.KeyMsg) tea.Cmd {
	loc := m.location
	if loc == nil || len(loc.items) == 0 {
		m.screen = screenList
		return nil
	}
	switch msg.String() {
	case "up":
		if loc.cursor > 0 {
			loc.cursor--
			m.syncLocationNotice()
		}
	case "down":
		if loc.cursor < len(loc.items)-1 {
			loc.cursor++
			m.syncLocationNotice()
		}
	case "enter":
		return m.chooseLocationItem()
	case "esc":
		m.location = nil
		m.screen = screenList
	}
	return nil
}

// chooseLocationItem 处理位置屏 Enter：不可用项只提示，不进入（K-LOC）。
func (m *Model) chooseLocationItem() tea.Cmd {
	loc := m.location
	if loc == nil {
		return nil
	}
	item := loc.items[wrapIndex(loc.cursor, len(loc.items))]
	if !item.available {
		loc.notice = locationNoticeText(item)
		return nil
	}
	loc.notice = ""
	if item.input {
		m.openInputModal(inputPath, modalPathTitle, "")
		return nil
	}
	m.location = nil
	if item.local {
		// V-05：本地存储 → saf:/ 根；Esc 在根返回位置屏（goParent 处理）。
		m.enterDir(vfs.SAFRoot)
		return nil
	}
	m.enterDir(item.path)
	return nil
}

// syncLocationNotice 在光标移到不可用项时主动显示原因（窄屏下保证原因可见，U-04/A-11）。
func (m *Model) syncLocationNotice() {
	loc := m.location
	if loc == nil || len(loc.items) == 0 {
		return
	}
	item := loc.items[wrapIndex(loc.cursor, len(loc.items))]
	if item.available {
		loc.notice = ""
		return
	}
	loc.notice = locationNoticeText(item)
}

// locationNoticeText 返回不可用项的底部提示（裸原因；U-04 前缀由渲染层加）。
func locationNoticeText(item locItem) string {
	if item.notice != "" {
		return item.notice
	}
	return item.reason
}

// locationRows 渲染位置屏，返回恰好 height 行。
//
// U-04：不可用项用 ui.UnavailableMark + ui.FaintText 在渲染层加一次前缀；
// 这里先按显示宽度截断裸文案，再交给 fitRows/renderRow 着色。
func (m *Model) locationRows(width, height int) []viewRow {
	loc := m.location
	if height <= 0 || loc == nil {
		return blankRows(height)
	}
	labelWidth := 20
	if width < 60 {
		labelWidth = 16
	}
	innerWidth := width - unavailableMarkWidth
	if innerWidth < 1 {
		innerWidth = 1
	}
	rows := make([]viewRow, 0, height)
	for index, item := range loc.items {
		marker := emptyMarker
		if index == loc.cursor {
			marker = cursorMarker
		}
		kind := rowNormal
		text := ""
		switch {
		case item.input:
			text = marker + item.label
		case item.available:
			text = marker + ui.PadRight(item.label, labelWidth) + item.path
			if index == loc.cursor {
				kind = rowCursor
			}
		default:
			// 窄屏只显示标签；宽屏在同一行附加裸原因（U-04）。
			base := marker + ui.PadRight(item.label, labelWidth)
			if width >= 60 {
				reasonWidth := innerWidth - ui.Width(base)
				if reasonWidth < 1 {
					reasonWidth = 1
				}
				base += ui.TruncateEllipsis(item.reason, reasonWidth)
			}
			text = ui.TruncateEllipsis(base, innerWidth)
			kind = rowUnavailable
			if index == loc.cursor {
				kind = rowUnavailableCursor
			}
		}
		rows = append(rows, viewRow{text: text, kind: kind})
	}
	// 宽屏原因已同行显示，底部不再重复；窄屏用 U-04 提示行补充原因（A-11）。
	if loc.notice != "" && width < 60 && len(rows) < height {
		rows = append(rows, viewRow{
			text: ui.TruncateEllipsis(loc.notice, innerWidth),
			kind: rowUnavailable,
		})
	}
	return rows
}
