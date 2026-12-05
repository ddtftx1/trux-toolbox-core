// model.go 是文件管理器的核心：实现 ui.Module，持有列表状态、屏幕路由、
// 按键分发、顶栏上下文与底栏提示（C-01, U-01, U-02, K-FM）。
package files

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

// SortStore 是排序设置的持久化接口（FM-10）。
//
// 由调用方注入；为 nil 时排序设置只在本次运行内有效（不持久化）。
type SortStore interface {
	// LoadSort 返回已保存的排序字段与方向；字段非法时按名称升序处理。
	LoadSort() (field string, desc bool)
	// SaveSort 保存排序设置。
	SaveSort(field string, desc bool) error
}

// Options 是文件管理器的构造参数，全部可注入以便测试。
type Options struct {
	// StartDir 是初始目录；为空时使用用户主目录。
	StartDir string
	// SortStore 是排序设置存储；可为 nil。
	SortStore SortStore
	// LookPath 是外部命令查找函数（termux-open / 编辑器）；可为 nil（默认 executil.LookPath）。
	LookPath func(string) (string, error)
	// Listen 是预览服务器的监听函数；可为 nil（默认 net.Listen，测试可注入）。
	Listen func(network, addr string) (net.Listener, error)
	// SelectMode 为 true 时进入 FM-15 选择模式：Enter 选中文件并返回路径，
	// Esc 取消（供校验文件/解压缩文件模块调用）。
	SelectMode bool
	// Extensions 是可用于「扩展…」的已启用附加包。
	// app 已按 disabled/accepts 预过滤；files 只做 MatchesEntry 匹配。
	Extensions []packs.Package
	// RunExtension 在用户选中扩展包时调用，返回 tea.Cmd。
	// selected 为多选集合（绝对路径，已排序）或单文件；multi 表示是否多选模式。
	RunExtension func(pkg packs.Package, dir string, selected []string, multi bool) tea.Cmd
	// StoragePacks 是声明 storage 能力的已启用附加包（M9/V-02）。
	// 非空时位置屏出现「本地存储」，并可用第一个包提供 SAF 虚拟文件系统。
	StoragePacks []packs.Package
}

// SelectedMsg 是 FM-15 选择模式在文件上按 Enter 后返回的消息。
type SelectedMsg struct {
	// Path 是选中文件的绝对路径。
	Path string
}

// SelectCanceledMsg 是 FM-15 选择模式按 Esc 取消时返回的消息。
type SelectCanceledMsg struct{}

// CurrentDir 返回文件管理器当前目录（供选择模式的调用方记录路径）。
func (m *Model) CurrentDir() string {
	return m.dir
}

// screen 标识文件管理器内部的当前屏幕。
type screen int

const (
	// screenList 是文件列表屏。
	screenList screen = iota
	// screenDetail 是详情屏（FD-01）。
	screenDetail
	// screenSort 是排序屏（FM-10）。
	screenSort
	// screenLocation 是位置屏（FM-11）。
	screenLocation
	// screenPreview 是网页预览服务器屏（PV-02）。
	screenPreview
	// screenEditorMissing 是编辑器缺失提示屏（ED-02）。
	screenEditorMissing
	// screenExtensions 是扩展包选择屏（K-EXT，CHG-005）。
	screenExtensions
	// screenOp 是长任务进度屏（U-05）。
	screenOp
)

const (
	// spaceDoubleClickWindow 是双击空格的判定窗口（K-FM-07）。
	spaceDoubleClickWindow = 250 * time.Millisecond
	// defaultWidth / defaultHeight 是在收到 WindowSizeMsg 之前使用的兜底尺寸。
	defaultWidth  = 80
	defaultHeight = 24
)

// clipboard 是复制/剪切的剪贴板（K-FM-05）。
type clipboard struct {
	paths []string
	cut   bool
}

// Model 是文件管理器模块，实现 ui.Module。
type Model struct {
	opts   Options
	home   string
	width  int
	height int

	// M9：当前浏览路径对应的文件系统；osFS 始终可用，safFS 取决于 StoragePacks。
	fs    vfs.FS
	osFS  vfs.FS
	safFS vfs.FS
	// safOK 表示 SAF 提供者可用（requires 齐全）；不可用时位置屏灰显。
	safOK bool

	dir           string
	entries       []DirEntry
	parentModTime time.Time
	sortField     SortField
	sortDesc      bool

	cursor int

	multi     bool
	selected  map[string]bool
	clipboard *clipboard

	// menu 是双击空格打开的操作菜单；nil 表示未打开（FM-07）。
	menu *actionGrid

	notice     string
	noticeKind rowKind

	screen        screen
	modal         *modalState
	op            *opState
	detail        *detailState
	sortState     *sortState
	location      *locationState
	preview       *previewState
	editorMissing *editorMissingState
	extension     *extensionState

	spaceSeq         int
	pendingSpace     bool
	pendingSpacePath string

	// 删除流程的中间状态。
	pendingDelete       []string
	pendingDeleteCounts []int64
	pendingDeleteTotal  int64
	// 校验流程的中间状态。
	pendingSHA string
	// 重命名流程的目标路径（列表操作菜单与详情页共用）。
	pendingRenamePath string

	seq int
}

// Model 实现 ui.Module（编译期断言，C-01）。
var _ ui.Module = (*Model)(nil)

// New 构造文件管理器模块。
func New(opts Options) *Model {
	m := &Model{
		opts:     opts,
		width:    defaultWidth,
		height:   defaultHeight,
		screen:   screenList,
		selected: make(map[string]bool),
	}
	m.sortField = DefaultSortField
	if opts.SortStore != nil {
		field, desc := opts.SortStore.LoadSort()
		m.sortField = ParseSortField(field)
		m.sortDesc = desc
	}
	if home, err := os.UserHomeDir(); err == nil {
		m.home = home
	}
	m.osFS = vfs.NewOSFS()
	if pkg, ok := m.storagePack(); ok {
		m.safFS = vfs.NewSAFFS(pkg)
		m.safOK = !pkg.Unavailable
	}
	m.dir = m.resolveStartDir(opts.StartDir)
	if fsys, err := m.fsForPath(m.dir); err == nil {
		m.fs = fsys
	} else {
		m.setNotice(safUnavailableBaseReason)
		m.dir = m.defaultLocalDir()
		m.fs = m.osFS
	}
	m.loadDir()
	return m
}

// defaultLocalDir 返回 SAF 不可用时的本地回退目录（主目录或 /）。
func (m *Model) defaultLocalDir() string {
	if m.home != "" {
		return m.home
	}
	return "/"
}

// resolveStartDir 归一化初始目录；不可用时回落到 "/" 并给出提示。
//
// SAF 虚拟路径不做 filepath.Abs（否则会被拼成本地绝对路径）；没有 storage 包时
// saf:/ 不可用，界面必须说明并回退到本地目录（V-02/A-11）。
func (m *Model) resolveStartDir(start string) string {
	dir := start
	if dir == "" {
		dir = m.home
	}
	if vfs.IsSAF(dir) {
		if !m.safAvailable() {
			m.setNotice(safUnavailableBaseReason)
			return m.defaultLocalDir()
		}
		return cleanSAFPath(dir)
	}
	if dir == "" {
		m.setNotice(noticeNoHome)
		return "/"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		m.setNotice(reloadFailedNotice(err))
		return "/"
	}
	return filepath.Clean(abs)
}

// loadDir 重新读取当前目录并按当前排序规则排序。
func (m *Model) loadDir() {
	ctx := context.Background()
	if m.fs == nil {
		m.fs = m.osFS
	}
	if m.currentDirIsSAF() && !m.safAvailable() {
		m.setNotice(safUnavailableBaseReason)
		m.entries = nil
		return
	}
	listing, err := readDirFS(ctx, m.fs, m.dir)
	if err != nil {
		m.entries = nil
		m.parentModTime = time.Time{}
		m.setNotice(reloadFailedNotice(err))
		m.cursor = 0
		return
	}
	m.entries = sortEntries(listing.Entries, m.sortField, m.sortDesc)
	m.parentModTime = m.loadParentModTime()
	if listing.Skipped > 0 {
		m.setNotice(readSkippedNotice(listing.Skipped))
	}
	if m.currentDirIsSAF() && isSAFRootPath(m.dir) && len(m.entries) == 0 {
		m.setInfo(safEmptyRootHint)
	}
	m.cursor = clampIndex(m.cursor, len(m.entries))
	m.pruneSelections()
}

// loadParentModTime 读取父目录的修改时间；根目录返回零值。
func (m *Model) loadParentModTime() time.Time {
	parent := parentFSPath(m.dir)
	if parent == m.dir {
		return time.Time{}
	}
	if m.fs == nil {
		return time.Time{}
	}
	ctx := context.Background()
	item, err := m.fs.Stat(ctx, parent)
	if err != nil {
		return time.Time{}
	}
	return item.ModTime
}

// pruneSelections 移除已不存在的选中项。
func (m *Model) pruneSelections() {
	if len(m.selected) == 0 {
		return
	}
	valid := make(map[string]bool, len(m.entries))
	for _, entry := range m.entries {
		valid[entry.Path] = true
	}
	for path := range m.selected {
		if !valid[path] {
			delete(m.selected, path)
		}
	}
}

// clampIndex 把下标夹取到 [0, max]。
func clampIndex(index, max int) int {
	if index < 0 {
		return 0
	}
	if index > max {
		return max
	}
	return index
}

// setNotice 设置错误提示；下一条按键会清除它。
func (m *Model) setNotice(text string) {
	m.notice = text
	m.noticeKind = rowError
}

// setInfo 设置普通提示。
func (m *Model) setInfo(text string) {
	m.notice = text
	m.noticeKind = rowNormal
}

// clearNotice 清除瞬时提示。
func (m *Model) clearNotice() {
	m.notice = ""
	m.noticeKind = rowNormal
}

// Init 不启动后台命令：目录在 New 中已同步读取。
func (m *Model) Init() tea.Cmd {
	return nil
}

// Update 处理尺寸、异步消息与按键。
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case spaceTimerMsg:
		return m, m.handleSpaceTimer(msg)
	case opProgressMsg:
		return m, m.handleOpProgress(msg)
	case opDoneMsg:
		return m, m.handleOpDone(msg)
	case opConflictMsg:
		return m, m.handleOpConflict(msg)
	case opLogMsg:
		return m, m.handleOpLog(msg)
	case opAskMsg:
		return m, m.handleOpAsk(msg)
	case previewTickMsg:
		return m, m.handlePreviewTick(msg)
	case previewOpenFinishedMsg:
		m.handlePreviewOpenFinished(msg)
		return m, nil
	case editorFinishedMsg:
		m.handleEditorFinished(msg)
		return m, nil
	case scanProgressMsg:
		return m, m.handleScanProgress(msg)
	case scanDoneMsg:
		return m, m.handleScanDone(msg)
	case openResultMsg:
		m.handleOpenResult(msg)
		return m, nil
	case tea.KeyMsg:
		return m, m.handleKey(msg)
	default:
		return m, nil
	}
}

// handleKey 按「弹窗 → 长任务 → 当前屏幕」的顺序分发按键（K-G-03）。
func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	if m.modal != nil {
		return m.handleModalKey(msg)
	}
	// 操作菜单打开时屏蔽列表快捷键，只认菜单键（K-FM-02）。
	if m.menu != nil {
		return m.handleMenuKey(msg)
	}
	switch m.screen {
	case screenList:
		return m.handleListKey(msg)
	case screenDetail:
		return m.handleDetailKey(msg)
	case screenSort:
		return m.handleSortKey(msg)
	case screenLocation:
		return m.handleLocationKey(msg)
	case screenPreview:
		return m.handlePreviewKey(msg)
	case screenEditorMissing:
		return m.handleEditorMissingKey(msg)
	case screenExtensions:
		return m.handleExtensionsKey(msg)
	case screenOp:
		if msg.String() == "ctrl+c" {
			m.cancelOp()
		}
		return nil
	}
	return nil
}

// handleListKey 处理文件列表按键（K-FM）。
func (m *Model) handleListKey(msg tea.KeyMsg) tea.Cmd {
	if m.opts.SelectMode {
		return m.handleSelectKey(msg)
	}
	key := msg.String()
	m.clearNotice()
	if m.pendingSpace && key != " " {
		m.cancelSpaceTimer()
	}
	switch key {
	case "up":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down":
		if m.cursor < len(m.entries) {
			m.cursor++
		}
	case "enter":
		return m.openCurrent()
	case "esc":
		// 多选模式下 Esc 先退多选（K-FM 表格），否则返回上级。
		if m.multi {
			m.quitMulti()
			return nil
		}
		return m.goParent()
	case " ":
		return m.handleSpace()
	case "q":
		if m.multi {
			m.quitMulti()
			return nil
		}
		// FM-16（2026-12-05 用户要求）：非多选模式下 q 直接退出文件管理器回主菜单，
		// 不必一路 Esc 退回根目录。
		m.shutdownPreview()
		return ui.BackToMenu()
	case "ctrl+c":
		m.markClipboard(false)
	case "ctrl+x":
		m.markClipboard(true)
	case "ctrl+v":
		return m.startPaste()
	case "s":
		m.openSort()
	}
	return nil
}

// handleSelectKey 处理 FM-15 选择模式按键：只认 ↑↓ Enter Esc。
func (m *Model) handleSelectKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down":
		if m.cursor < len(m.entries) {
			m.cursor++
		}
	case "enter":
		return m.selectCurrentEntry()
	case "esc":
		return func() tea.Msg { return SelectCanceledMsg{} }
	}
	return nil
}

// selectCurrentEntry 在选择模式下处理 Enter：目录仍进入，文件返回选中消息。
func (m *Model) selectCurrentEntry() tea.Cmd {
	if m.cursor == 0 {
		// ../ 等价于目录导航；根目录不再向上。
		if isSAFRootPath(m.dir) {
			return nil
		}
		parent := parentFSPath(m.dir)
		if parent == m.dir {
			return nil
		}
		m.setDir(parent)
		m.cursor = 0
		m.loadDir()
		return nil
	}
	entry, ok := m.currentEntry()
	if !ok {
		return nil
	}
	if entry.IsDir {
		m.enterDir(entry.Path)
		return nil
	}
	path := entry.Path
	return func() tea.Msg { return SelectedMsg{Path: path} }
}

// wrapIndex 在 [0,size) 内循环移动下标。
func wrapIndex(index, size int) int {
	if size <= 0 {
		return 0
	}
	return ((index % size) + size) % size
}

// handleSpace 实现双击空格操作菜单（K-FM-07）：
// 普通模式 250ms 内第二次空格弹菜单、超时无动作；多选模式空格立即切换。
func (m *Model) handleSpace() tea.Cmd {
	if m.opts.SelectMode {
		// FM-15 选择模式不提供操作菜单。
		return nil
	}
	if m.multi {
		// 多选模式空格零延迟切换选中，不进入双击计时（K-FM-07）。
		m.toggleSelected()
		m.clearNotice()
		return nil
	}
	if m.pendingSpace && m.pendingSpacePath == m.currentRowKey() {
		m.cancelSpaceTimer()
		m.openActionMenu()
		return nil
	}
	m.pendingSpace = true
	m.pendingSpacePath = m.currentRowKey()
	m.spaceSeq++
	seq := m.spaceSeq
	rowKey := m.pendingSpacePath
	return tea.Tick(spaceDoubleClickWindow, func(time.Time) tea.Msg {
		return spaceTimerMsg{seq: seq, path: rowKey}
	})
}

// cancelSpaceTimer 取消进行中的空格计时器。
func (m *Model) cancelSpaceTimer() {
	m.pendingSpace = false
	m.pendingSpacePath = ""
	m.spaceSeq++
}

// handleSpaceTimer 处理双击窗口超时：v0.2 起视为单次空格，无动作（K-FM-07）。
func (m *Model) handleSpaceTimer(msg spaceTimerMsg) tea.Cmd {
	if !m.pendingSpace || msg.seq != m.spaceSeq || msg.path != m.pendingSpacePath {
		return nil
	}
	m.pendingSpace = false
	m.pendingSpacePath = ""
	return nil
}

// currentEntry 返回光标项；光标在 ../ 上时返回 false。
func (m *Model) currentEntry() (DirEntry, bool) {
	if m.cursor <= 0 || m.cursor > len(m.entries) {
		return DirEntry{}, false
	}
	return m.entries[m.cursor-1], true
}

// toggleSelected 切换当前项的勾选状态（多选模式）。
func (m *Model) toggleSelected() {
	entry, ok := m.currentEntry()
	if !ok {
		return
	}
	if m.selected[entry.Path] {
		delete(m.selected, entry.Path)
	} else {
		m.selected[entry.Path] = true
	}
}

// actionTargets 返回当前操作的目标路径列表。
func (m *Model) actionTargets() []string {
	if m.multi && len(m.selected) > 0 {
		paths := make([]string, 0, len(m.selected))
		for path := range m.selected {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		return paths
	}
	if entry, ok := m.currentEntry(); ok {
		return []string{entry.Path}
	}
	return nil
}

// goParent 返回上级目录；根目录时回主菜单（K-G-02）。
//
// SAF 根按 V-05 回位置屏（不回到本地父目录）。
func (m *Model) goParent() tea.Cmd {
	if isSAFRootPath(m.dir) {
		m.openLocation()
		return nil
	}
	parent := parentFSPath(m.dir)
	if parent == m.dir {
		// PV-04：返回主菜单前兜底关闭预览服务器。
		m.shutdownPreview()
		return ui.BackToMenu()
	}
	m.setDir(parent)
	m.cursor = 0
	m.multi = false
	m.selected = make(map[string]bool)
	m.cancelSpaceTimer()
	m.loadDir()
	return nil
}

// enterDir 进入子目录，光标定位到 ../（K-FM-04）。
func (m *Model) enterDir(path string) {
	m.setDir(cleanFSPath(path))
	m.screen = screenList
	m.location = nil
	m.cursor = 0
	m.multi = false
	m.selected = make(map[string]bool)
	m.cancelSpaceTimer()
	m.menu = nil
	m.loadDir()
}

// openCurrent 处理列表上的 Enter（FM-04 分流）。
func (m *Model) openCurrent() tea.Cmd {
	if m.multi {
		return nil
	}
	if m.opts.SelectMode {
		return m.selectCurrentEntry()
	}
	if m.cursor == 0 {
		return m.goParent()
	}
	entry, ok := m.currentEntry()
	if !ok {
		return nil
	}
	// FM-18：SAF 文件不支持预览/编辑/外部打开；只有目录进入与归档解压保留。
	if !entry.IsDir && m.currentDirIsSAF() && entry.Kind != KindArchive {
		m.setNotice(safReasonPreview)
		return nil
	}
	switch entry.Kind {
	case KindDir:
		m.enterDir(entry.Path)
		return nil
	case KindArchive:
		// AR-06：先弹「解压 <名> 到当前目录？」，确认后再扫描冲突并解压。
		m.openArchiveModal(entry)
		return nil
	case KindWeb:
		// PV-01：网页类弹「启动本地服务器 / 编辑 / 取消」。
		m.openWebModal(entry)
		return nil
	case KindText:
		return m.openEditor(entry.Path)
	case KindImage, KindAudio, KindVideo, KindDoc, KindFont:
		// FM-04 第 5 类：交给系统默认程序。
		return m.openExternal(entry.Path)
	case KindDiskImage:
		// FM-04 第 6 类：磁盘镜像只能手动挂载，不调 termux-open。
		m.openDiskImageModal(entry)
		return nil
	}
	// FM-04 第 4 类兜底：KindFile + 无后缀可打印文本仍进编辑器。
	if IsTextPath(entry) {
		return m.openEditor(entry.Path)
	}
	return m.openExternal(entry.Path)
}

// markClipboard 记录复制/剪切的来源，并在列表行上显示 + / » 标记（K-FM-05）。
func (m *Model) markClipboard(cut bool) {
	targets := m.actionTargets()
	if len(targets) == 0 {
		m.setNotice(noticeSelectFirst)
		return
	}
	m.clipboard = &clipboard{paths: targets, cut: cut}
	if cut {
		m.setInfo(cutNotice(len(targets)))
	} else {
		m.setInfo(copyNotice(len(targets)))
	}
}

// toggleMulti 切换多选模式；切换时取消空格计时器（K-FM-07）。
func (m *Model) toggleMulti() {
	m.cancelSpaceTimer()
	if m.multi {
		m.quitMulti()
		return
	}
	m.multi = true
	m.setInfo(noticeMultiOn)
}

// quitMulti 退出多选模式并清除已选（q / Esc）。
func (m *Model) quitMulti() {
	m.cancelSpaceTimer()
	m.multi = false
	m.selected = make(map[string]bool)
	m.setInfo(noticeMultiOff)
}

// clipboardMarker 返回某行应显示的剪贴板标记（+ / »），无标记返回空串。
func (m *Model) clipboardMarker(path string) string {
	if m.clipboard == nil {
		return ""
	}
	for _, item := range m.clipboard.paths {
		if item == path {
			if m.clipboard.cut {
				return cutMarker
			}
			return copyMarker
		}
	}
	return ""
}

// Context 返回顶栏右侧上下文（U-01）。
func (m *Model) Context() string {
	switch m.screen {
	case screenDetail:
		return contextDetail
	case screenSort:
		return contextSort
	case screenLocation:
		return contextLocation
	case screenPreview:
		return contextPreview
	case screenEditorMissing:
		return contextEditor
	case screenExtensions:
		if m.extension != nil {
			// K-EXT-01：顶栏「扩展 <文件名>」；净化后由 app 顶栏按宽度截断。
			return ui.Sanitize(extensionContextText(m.extension.entry.Name))
		}
		return ui.Sanitize(m.dir)
	case screenOp:
		if m.op != nil {
			return contextRoot + " / " + m.op.title
		}
		return contextOperation
	default:
		// 路径来自文件系统，可能含控制字符/ESC；顶栏由 app 直接渲染，需先净化。
		if m.opts.SelectMode {
			return ui.Sanitize(selectContextText(m.dir))
		}
		return ui.Sanitize(m.dir)
	}
}

// Hints 返回底栏提示（U-02）。
func (m *Model) Hints() []ui.Hint {
	if m.modal != nil {
		switch m.modal.kind {
		case modalConfirmDelete:
			return confirmHints()
		case modalInput:
			return inputHints()
		case modalConflict:
			return conflictHints()
		case modalNewChoice:
			return choiceHints()
		case modalArchive, modalWeb:
			return buttonModalHints()
		case modalExtractOverwrite:
			return confirmHints()
		case modalDiskImage:
			return infoHints()
		}
	}
	if m.screen == screenList && m.opts.SelectMode {
		return selectHints()
	}
	if m.screen == screenList && m.menu != nil {
		return menuHints()
	}
	switch m.screen {
	case screenDetail:
		scanning := m.detail != nil && m.detail.scanning()
		return detailHints(scanning)
	case screenSort:
		return sortHints()
	case screenLocation:
		return locationHints()
	case screenPreview:
		return previewHints()
	case screenEditorMissing:
		return editorMissingHints()
	case screenExtensions:
		return extensionHints()
	case screenOp:
		return opHints()
	default:
		return listHints(m.multi, len(m.selected))
	}
}

// View 渲染内容区，恰好 height 行、每行不超过 width（U-03）。
func (m *Model) View() string {
	width, height := m.contentSize()
	rows := m.viewRows(width, height)
	lines := make([]string, len(rows))
	for i, row := range rows {
		lines[i] = renderRow(row)
	}
	return strings.Join(lines, "\n")
}

// contentSize 返回内容区宽高，未收到 WindowSizeMsg 前用兜底尺寸。
func (m *Model) contentSize() (int, int) {
	width, height := m.width, m.height
	if width <= 0 {
		width = defaultWidth
	}
	if height <= 0 {
		height = defaultHeight
	}
	return width, height
}

// viewRows 生成当前屏幕的纯文本行；弹窗在最后叠加。
func (m *Model) viewRows(width, height int) []viewRow {
	var rows []viewRow
	switch m.screen {
	case screenDetail:
		rows = m.detailRows(width, height)
	case screenSort:
		rows = m.sortRows(width, height)
	case screenLocation:
		rows = m.locationRows(width, height)
	case screenPreview:
		rows = m.previewRows(width, height)
	case screenEditorMissing:
		rows = m.editorMissingRows(width, height)
	case screenExtensions:
		rows = m.extensionRows(width, height)
	case screenOp:
		rows = m.opRows(width, height)
	default:
		rows = m.listRows(width, height)
	}
	rows = fitRows(rows, width, height)
	if m.menu != nil {
		rows = overlayRows(rows, m.actionMenuRows(width, height), width, height)
	}
	if m.modal != nil {
		rows = m.renderModal(rows, width, height)
	}
	return rows
}
