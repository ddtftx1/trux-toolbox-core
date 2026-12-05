// menu.go 实现两级主菜单：一级选栏目、二级选功能，附加包追加到一级末尾
// （SPEC MM-01..MM-05 / PK-03）。
package app

import (
	"strings"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 模块键。
const (
	moduleFiles       = "files"
	moduleVF          = "vf"
	moduleXD          = "xd"
	moduleMirror      = "mirror"
	modulePing        = "ping"
	moduleDNS         = "dns"
	moduleDownload    = "download"
	moduleSettings    = "settings"
	modulePackManager = "packmanager"
	moduleAbout       = "about"
	moduleQuit        = "quit"
)

// 菜单层级。
const (
	menuLevelCategory = 1
	menuLevelItem     = 2
)

// menuItem 是二级菜单的一行（也用于附加包条目：pack 非空）。
type menuItem struct {
	label    string
	module   string
	disabled string // 非空表示不可用原因（U-04）
	pack     *packs.Package
	// storage 为 true 表示「本地存储」融合入口（MM-01a），用自定义 argv 调用。
	storage bool
}

// menuEntry 是一级菜单的一行：栏目（items 非空）或附加包（pack 非空）。
type menuEntry struct {
	label    string
	items    []menuItem
	pack     *packs.Package
	disabled string
}

// menuModel 是两级主菜单状态。
type menuModel struct {
	base  []menuEntry // 固定栏目（SPEC MM-01）
	packs []menuEntry // 附加包独立栏目（追加到一级末尾，PK-08）
	// storage 是条件出现的「本地存储」二级项（MM-01a）；nil 表示整项不出现。
	storage *menuItem

	entries []menuEntry // base（去掉空栏目）+ packs

	level      int // menuLevelCategory / menuLevelItem
	catCursor  int
	itemCursor int
}

// newMenuModel 创建固定顺序的两级主菜单（SPEC MM-01）。
func newMenuModel() *menuModel {
	m := &menuModel{
		level: menuLevelCategory,
		base: []menuEntry{
			{label: menuCategoryFiles, items: []menuItem{
				{label: menuFileManager, module: moduleFiles},
				{label: menuVerifyFile, module: moduleVF},
				{label: menuUncompressFile, module: moduleXD},
			}},
			{label: menuCategoryNetwork, items: []menuItem{
				{label: menuPing, module: modulePing},
				{label: menuDNS, module: moduleDNS},
			}},
			{label: menuCategoryTermux, items: []menuItem{
				{label: menuMirror, module: moduleMirror},
			}},
			{label: menuCategoryOther, items: []menuItem{
				{label: menuDownload, module: moduleDownload},
				{label: menuSettings, module: moduleSettings},
				{label: menuPackManager, module: modulePackManager},
				{label: menuAbout, module: moduleAbout},
				{label: menuQuit, module: moduleQuit},
			}},
		},
	}
	m.rebuild()
	return m
}

// rebuild 重新拼装一级菜单：空栏目省略（MM-05），附加包追加在栏目之后。
func (m *menuModel) rebuild() {
	entries := make([]menuEntry, 0, len(m.base)+len(m.packs))
	for _, category := range m.base {
		items := category.items
		if m.storage != nil && category.label == menuCategoryFiles {
			copied := make([]menuItem, 0, len(items)+1)
			copied = append(copied, items...)
			copied = append(copied, *m.storage)
			items = copied
		}
		if len(items) == 0 {
			continue
		}
		entries = append(entries, menuEntry{
			label:    category.label,
			items:    items,
			disabled: category.disabled,
		})
	}
	entries = append(entries, m.packs...)
	m.entries = entries
	if m.catCursor >= len(m.entries) {
		m.catCursor = len(m.entries) - 1
	}
	if m.catCursor < 0 {
		m.catCursor = 0
	}
	if m.level == menuLevelItem {
		items := m.currentItems()
		if len(items) == 0 {
			m.level = menuLevelCategory
		} else if m.itemCursor >= len(items) {
			m.itemCursor = len(items) - 1
		}
	}
	if m.itemCursor < 0 {
		m.itemCursor = 0
	}
}

// setPacks 更新附加包独立栏目并重建菜单（PK-08：每包一个一级栏目）。
func (m *menuModel) setPacks(entries []menuEntry) {
	m.packs = entries
	m.rebuild()
}

// setStorage 设置「文件」栏目末尾的条件项「本地存储」（MM-01a）；nil 表示不出现。
func (m *menuModel) setStorage(item *menuItem) {
	m.storage = item
	m.rebuild()
}

// moveCategory 移动一级栏目光标，首尾不循环。
func (m *menuModel) moveCategory(delta int) {
	m.catCursor += delta
	if m.catCursor < 0 {
		m.catCursor = 0
	}
	if m.catCursor >= len(m.entries) {
		m.catCursor = len(m.entries) - 1
	}
	if m.catCursor < 0 {
		m.catCursor = 0
	}
}

// moveItem 移动二级功能光标，首尾不循环。
func (m *menuModel) moveItem(delta int) {
	items := m.currentItems()
	if len(items) == 0 {
		m.itemCursor = 0
		return
	}
	m.itemCursor += delta
	if m.itemCursor < 0 {
		m.itemCursor = 0
	}
	if m.itemCursor >= len(items) {
		m.itemCursor = len(items) - 1
	}
}

// currentEntry 返回当前一级栏目/附加包。
func (m *menuModel) currentEntry() menuEntry {
	if len(m.entries) == 0 {
		return menuEntry{}
	}
	return m.entries[m.catCursor]
}

// currentItems 返回当前栏目的二级项。
func (m *menuModel) currentItems() []menuItem {
	return m.currentEntry().items
}

// currentItem 返回当前二级项。
func (m *menuModel) currentItem() menuItem {
	items := m.currentItems()
	if len(items) == 0 {
		return menuItem{}
	}
	if m.itemCursor < 0 || m.itemCursor >= len(items) {
		return items[0]
	}
	return items[m.itemCursor]
}

// categoryLabel 返回当前栏目标题（顶栏上下文用）。
func (m *menuModel) categoryLabel() string {
	return m.currentEntry().label
}

// enterLevelItem 进入当前栏目的二级菜单；栏目为空或不可用时返回 false。
func (m *menuModel) enterLevelItem() bool {
	entry := m.currentEntry()
	if entry.pack != nil || len(entry.items) == 0 || entry.disabled != "" {
		return false
	}
	m.level = menuLevelItem
	m.itemCursor = 0
	return true
}

// backToCategories 从二级返回一级。
func (m *menuModel) backToCategories() {
	m.level = menuLevelCategory
}

// count 返回一级条目数（测试用）。
func (m *menuModel) count() int {
	return len(m.entries)
}

// view 渲染当前层级菜单，返回恰好 height 行。
func (m *menuModel) view(width, height int) []string {
	if height <= 0 {
		return nil
	}
	if m.level == menuLevelItem {
		return m.viewLevelItem(width, height)
	}
	return m.viewLevelCategory(width, height)
}

// viewLevelCategory 渲染一级栏目列表（以光标为中心滚动）。
func (m *menuModel) viewLevelCategory(width, height int) []string {
	lines := make([]string, height)
	if len(m.entries) == 0 {
		return lines
	}
	start, end := ui.VisibleWindow(len(m.entries), height, m.catCursor)
	visible := end - start
	top := (height - visible) / 2
	for i := start; i < end; i++ {
		entry := m.entries[i]
		marker := "  "
		selected := i == m.catCursor
		if selected {
			marker = "› "
		}
		lines[top+i-start] = renderMenuRow(width, marker, entry.label, entry.disabled,
			entry.disabled != "", selected, entry.pack == nil)
	}
	return lines
}

// viewLevelItem 渲染二级功能列表：标题 1 行 + 可滚动功能行。
func (m *menuModel) viewLevelItem(width, height int) []string {
	lines := make([]string, 0, height)
	lines = append(lines, styleTitle.Render(ui.TruncateEllipsis(ui.Sanitize(m.categoryLabel()), width)))
	items := m.currentItems()
	avail := height - 1
	if avail > 0 && len(items) > 0 {
		start, end := ui.VisibleWindow(len(items), avail, m.itemCursor)
		for i := start; i < end; i++ {
			item := items[i]
			marker := "  "
			selected := i == m.itemCursor
			if selected {
				marker = "› "
			}
			lines = append(lines, renderMenuRow(width, marker, item.label, item.disabled,
				item.disabled != "", selected, false))
		}
	}
	return fitHeight(lines, height)
}

// unavailableReasonMinWidth 是同行展示不可用原因的起始宽度（SPEC U-04）。
const unavailableReasonMinWidth = 60

// renderMenuRow 渲染一行菜单：不可用项用红色 `* ` + 灰显正文（U-04），
// 选中项统一用 styleSelected 反白；所有宽度计算都基于纯文本，最后才着色。
func renderMenuRow(width int, marker, label, reason string, disabled, selected, category bool) string {
	if width <= 0 {
		return ""
	}
	plain := marker
	if disabled {
		plain += unavailablePrefix + label
		if width >= unavailableReasonMinWidth && reason != "" {
			plain += "  " + reason
		}
		plain = ui.TruncateEllipsis(ui.Sanitize(plain), width)
		if selected {
			return styleSelected.Render(plain)
		}
		rest := strings.TrimPrefix(plain, marker)
		if strings.HasPrefix(rest, unavailablePrefix) {
			return marker + ui.UnavailableMark() + ui.FaintText(rest[len(unavailablePrefix):])
		}
		return ui.FaintText(plain)
	}
	plain = ui.TruncateEllipsis(ui.Sanitize(plain+label), width)
	if selected {
		return styleSelected.Render(plain)
	}
	if category {
		return styleTitle.Render(plain)
	}
	return plain
}

// packLabel 返回附加包的显示名（空则退回 name）。
func packLabel(pkg *packs.Package) string {
	if pkg == nil {
		return ""
	}
	if strings.TrimSpace(pkg.Display) != "" {
		return pkg.Display
	}
	return pkg.Name
}
