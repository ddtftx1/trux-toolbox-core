// modal.go 实现文件管理器自有弹窗：删除确认、新建类型选择、文本输入与
// 同名冲突选择（K-MODAL, K-FM-06, K-FD-04/FD-05, FM-09）。
//
// 弹窗打开时只处理弹窗内按键，其余按键全部忽略（K-G-03）。
package files

import (
	"context"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

// modalKind 标识弹窗类型。
type modalKind int

const (
	// modalConfirmDelete 是删除确认弹窗（K-FM-06）。
	modalConfirmDelete modalKind = iota
	// modalInput 是单行文本输入弹窗。
	modalInput
	// modalConflict 是粘贴同名冲突弹窗。
	modalConflict
	// modalNewChoice 是新建类型（文件/目录）选择弹窗。
	modalNewChoice
	// modalArchive 是解压确认弹窗（AR-06）。
	modalArchive
	// modalWeb 是网页类文件的操作选择弹窗（PV-01）。
	modalWeb
	// modalExtractOverwrite 是解压前同名文件覆盖确认（AR-06）。
	modalExtractOverwrite
	// modalDiskImage 是磁盘镜像「需手动挂载」提示（FM-04 第 6 类）。
	modalDiskImage
)

// inputPurpose 标识输入弹窗的用途。
type inputPurpose int

const (
	// inputRename 是重命名输入。
	inputRename inputPurpose = iota
	// inputNewFile 是新建文件输入。
	inputNewFile
	// inputNewDir 是新建目录输入。
	inputNewDir
	// inputPath 是位置屏的路径输入。
	inputPath
	// inputSHA 是详情页的 SHA-256 校验输入。
	inputSHA
)

// modalState 是当前弹窗状态。
type modalState struct {
	kind        modalKind
	title       string
	titleSuffix string
	body        []string

	// 输入弹窗字段。
	purpose  inputPurpose
	input    ui.Input
	inputErr string

	// 新建类型选择焦点：0=文件，1=目录。
	choiceFocus int

	// 冲突弹窗字段。
	conflictName  string
	conflictFocus int
	conflictAll   bool
	reply         chan conflictAnswer

	// 目标路径：解压/网页弹窗记住触发文件。
	targetPath string
	// replyOK 是覆盖确认弹窗的应答 channel（true=覆盖继续）。
	replyOK chan bool
}

// openDeleteConfirm 打开删除确认弹窗（FM-09）。
func (m *Model) openDeleteConfirm(total int64) {
	body := ""
	switch {
	case len(m.pendingDelete) > 1:
		body = deleteMultiConfirm(int64(len(m.pendingDelete)), total)
	default:
		name := ""
		isDir := false
		if len(m.pendingDelete) == 1 {
			name = baseFSPath(m.pendingDelete[0])
			if entry, ok := m.entryForPath(m.pendingDelete[0]); ok && entry.IsDir {
				isDir = true
			}
		}
		if isDir {
			body = deleteDirConfirm(name, total)
		} else {
			body = deleteSingleConfirm(name)
		}
	}
	m.modal = &modalState{
		kind:  modalConfirmDelete,
		title: modalDeleteTitle,
		body:  []string{body},
	}
}

// openWebModal 打开网页类文件操作弹窗（PV-01）。
func (m *Model) openWebModal(entry DirEntry) {
	m.modal = &modalState{
		kind:       modalWeb,
		title:      webOpenTitle(entry.Name),
		targetPath: entry.Path,
	}
}

// openDiskImageModal 打开磁盘镜像提示弹窗（FM-04 第 6 类，不调 termux-open）。
func (m *Model) openDiskImageModal(entry DirEntry) {
	m.modal = &modalState{
		kind:        modalDiskImage,
		title:       diskImageTitle,
		titleSuffix: ui.TruncateEllipsis(ui.Sanitize(entry.Name), 40),
		body:        []string{diskImagePrompt, diskImageHint},
	}
}

// openRenameModal 打开重命名输入框（列表操作菜单与详情页共用，FD-05）。
func (m *Model) openRenameModal(entry DirEntry) {
	m.pendingRenamePath = entry.Path
	m.openInputModal(inputRename, modalRenameTitle, entry.Name)
}

// openNewChoice 打开新建类型选择弹窗（FM-09）。
func (m *Model) openNewChoice() {
	m.modal = &modalState{
		kind:  modalNewChoice,
		title: modalNewTitle,
	}
}

// openInputModal 打开文本输入弹窗。
func (m *Model) openInputModal(purpose inputPurpose, title, initial string) {
	input := ui.NewInput()
	if initial != "" {
		input.SetValue(initial)
	}
	m.modal = &modalState{
		kind:    modalInput,
		title:   title,
		purpose: purpose,
		input:   input,
	}
}

// modalInputLabel 返回输入弹窗的行内标签。
func modalInputLabel(purpose inputPurpose) string {
	switch purpose {
	case inputRename, inputNewFile, inputNewDir:
		return inputNameLabel
	case inputPath:
		return inputPathLabel
	case inputSHA:
		return inputSHA256Label
	default:
		return inputNameLabel
	}
}

// handleModalKey 分发弹窗按键。
func (m *Model) handleModalKey(msg tea.KeyMsg) tea.Cmd {
	switch m.modal.kind {
	case modalConfirmDelete:
		return m.handleConfirmModalKey(msg)
	case modalNewChoice:
		return m.handleNewChoiceKey(msg)
	case modalInput:
		return m.handleInputModalKey(msg)
	case modalConflict:
		return m.handleConflictModalKey(msg)
	case modalArchive:
		return m.handleArchiveModalKey(msg)
	case modalWeb:
		return m.handleWebModalKey(msg)
	case modalExtractOverwrite:
		return m.handleExtractOverwriteKey(msg)
	case modalDiskImage:
		return m.handleDiskImageKey(msg)
	}
	return nil
}

// handleDiskImageKey 关闭磁盘镜像提示弹窗（Enter/Esc/y/n 均可）。
func (m *Model) handleDiskImageKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter", "esc", "y", "n":
		m.modal = nil
	}
	return nil
}

// handleArchiveModalKey 处理解压确认弹窗：Enter 解压、Esc 取消（AR-06）。
func (m *Model) handleArchiveModalKey(msg tea.KeyMsg) tea.Cmd {
	modal := m.modal
	switch msg.String() {
	case "left", "right":
		modal.choiceFocus = 1 - modal.choiceFocus
	case "enter":
		target := modal.targetPath
		execute := wrapIndex(modal.choiceFocus, 2) == 0
		m.modal = nil
		if execute {
			return m.startExtract(target)
		}
	case "esc", "ctrl+c":
		m.modal = nil
	}
	return nil
}

// handleWebModalKey 处理网页类文件弹窗：启动服务器 / 编辑 / 取消（PV-01）。
func (m *Model) handleWebModalKey(msg tea.KeyMsg) tea.Cmd {
	modal := m.modal
	switch msg.String() {
	case "left":
		modal.choiceFocus = wrapIndex(modal.choiceFocus-1, 3)
	case "right":
		modal.choiceFocus = wrapIndex(modal.choiceFocus+1, 3)
	case "enter":
		choice := wrapIndex(modal.choiceFocus, 3)
		target := modal.targetPath
		m.modal = nil
		entry, ok := m.entryForPath(target)
		if !ok {
			m.setNotice(noticeSelectFirst)
			return nil
		}
		switch choice {
		case 0:
			return m.startPreview(entry)
		case 1:
			return m.openEditor(target)
		}
	case "esc", "ctrl+c":
		m.modal = nil
	}
	return nil
}

// handleExtractOverwriteKey 处理覆盖确认：y/Enter 覆盖继续，n/Esc 取消（AR-06）。
func (m *Model) handleExtractOverwriteKey(msg tea.KeyMsg) tea.Cmd {
	modal := m.modal
	switch msg.String() {
	case "y", "enter":
		return m.sendExtractOverwriteAnswer(modal, true)
	case "n", "esc", "ctrl+c":
		return m.sendExtractOverwriteAnswer(modal, false)
	}
	return nil
}

// sendExtractOverwriteAnswer 回填覆盖确认并继续等待解压任务消息。
func (m *Model) sendExtractOverwriteAnswer(modal *modalState, confirmed bool) tea.Cmd {
	m.modal = nil
	if modal != nil && modal.replyOK != nil {
		select {
		case modal.replyOK <- confirmed:
		default:
		}
	}
	if m.op != nil {
		return waitOp(m.op.ch)
	}
	return nil
}

// handleConfirmModalKey 处理删除确认：y/Enter 确认，n/Esc 取消（K-MODAL）。
func (m *Model) handleConfirmModalKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "y", "enter":
		m.modal = nil
		return m.startDelete()
	case "n", "esc":
		m.modal = nil
		m.pendingDelete = nil
		m.pendingDeleteCounts = nil
		m.pendingDeleteTotal = 0
	}
	return nil
}

// handleNewChoiceKey 处理新建类型选择。
func (m *Model) handleNewChoiceKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left", "right":
		m.modal.choiceFocus = 1 - m.modal.choiceFocus
	case "enter":
		if m.modal.choiceFocus == 0 {
			m.openInputModal(inputNewFile, modalNewFileTitle, "")
		} else {
			m.openInputModal(inputNewDir, modalNewDirTitle, "")
		}
	case "esc":
		m.modal = nil
	}
	return nil
}

// handleInputModalKey 处理文本输入（K-FM-08：屏蔽其余加速器）。
func (m *Model) handleInputModalKey(msg tea.KeyMsg) tea.Cmd {
	m.modal.inputErr = ""
	msg = sanitizeInputKey(msg)
	action := m.modal.input.Update(msg)
	switch action {
	case ui.InputCanceled:
		m.modal = nil
		return nil
	case ui.InputSubmitted:
		return m.submitModalInput()
	}
	return nil
}

// sanitizeInputKey 把粘贴内容中的换行去掉，避免单行输入被污染（FD-04）。
func sanitizeInputKey(msg tea.KeyMsg) tea.KeyMsg {
	if !msg.Paste {
		return msg
	}
	cleaned := make([]rune, 0, len(msg.Runes))
	for _, r := range msg.Runes {
		if r == '\n' || r == '\r' {
			continue
		}
		cleaned = append(cleaned, r)
	}
	// 粘贴内容可能携带 ESC/C0 控制字符；文件名要落盘，不能让它们进入输入值。
	cleaned = []rune(ui.Sanitize(string(cleaned)))
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: cleaned, Paste: true}
}

// submitModalInput 按用途提交输入内容。
func (m *Model) submitModalInput() tea.Cmd {
	purpose := m.modal.purpose
	value := strings.TrimSpace(m.modal.input.Value())
	switch purpose {
	case inputRename:
		return m.submitRename(value)
	case inputNewFile:
		return m.submitNewEntry(value, false)
	case inputNewDir:
		return m.submitNewEntry(value, true)
	case inputPath:
		return m.submitPath(value)
	case inputSHA:
		return m.submitSHA(value)
	}
	return nil
}

// submitRename 提交重命名（FD-05）：列表操作菜单与详情页共用。
func (m *Model) submitRename(value string) tea.Cmd {
	targetPath := m.pendingRenamePath
	if targetPath == "" && m.detail != nil {
		targetPath = m.detail.path
	}
	if targetPath == "" {
		m.modal = nil
		return nil
	}
	targetFS, fsErr := m.fsForPath(targetPath)
	if fsErr != nil {
		m.modal.inputErr = fsErr.Error()
		return nil
	}
	newPath, err := RenameEntryFS(context.Background(), targetFS, targetPath, value)
	if err != nil {
		m.modal.inputErr = err.Error()
		return nil
	}
	if newPath == targetPath {
		m.pendingRenamePath = ""
		m.modal = nil
		m.setInfo(noticeRenameNoop)
		return nil
	}
	entry, statErr := statDirEntryFS(context.Background(), targetFS, newPath)
	if statErr != nil {
		m.modal.inputErr = statErr.Error()
		return nil
	}
	fillOSMetadata(&entry, targetFS)
	m.pendingRenamePath = ""
	if m.detail != nil && m.detail.path == targetPath {
		m.detail.path = newPath
		m.detail.entry = entry
		m.detail.verify = nil
	}
	m.loadDir()
	m.modal = nil
	m.setInfo(renamedNotice(entry.Name))
	return nil
}

// submitNewEntry 提交新建文件/目录（FM-09）。
func (m *Model) submitNewEntry(value string, isDir bool) tea.Cmd {
	if err := CreateEntryFS(context.Background(), m.fs, m.dir, value, isDir); err != nil {
		m.modal.inputErr = err.Error()
		return nil
	}
	createdPath := joinFSPath(m.dir, value)
	m.loadDir()
	for i, entry := range m.entries {
		if entry.Path == createdPath {
			m.cursor = i + 1
			break
		}
	}
	m.modal = nil
	m.setInfo(createdNotice(value))
	return nil
}

// submitPath 提交位置屏的路径输入（FM-11）。
func (m *Model) submitPath(value string) tea.Cmd {
	if value == "" {
		m.modal.inputErr = noticePathEmpty
		return nil
	}
	path := expandHome(value, m.home)
	if vfs.IsSAF(path) {
		clean := cleanSAFPath(path)
		fsys, fsErr := m.fsForPath(clean)
		if fsErr != nil {
			m.modal.inputErr = safUnavailableBaseReason
			return nil
		}
		entry, statErr := fsys.Stat(context.Background(), clean)
		if statErr != nil {
			m.modal.inputErr = noticePathNotExist
			return nil
		}
		if !entry.Dir {
			m.modal.inputErr = noticePathNotDir
			return nil
		}
		if _, listErr := fsys.List(context.Background(), clean); listErr != nil {
			m.modal.inputErr = pathDeniedNotice(listErr)
			return nil
		}
		m.modal = nil
		m.enterDir(clean)
		return nil
	}
	// 必须用 os.Stat（跟随符号链接）：Termux 的 /sdcard、~/storage/shared 是
	// termux-setup-storage 创建的符号链接，用 Lstat 会把已授权存储误判成不可进入
	// （FM-11）。这是 M9 允许的本地路径元数据例外。
	info, err := os.Stat(path)
	if err != nil {
		m.modal.inputErr = noticePathNotExist
		return nil
	}
	if !info.IsDir() {
		m.modal.inputErr = noticePathNotDir
		return nil
	}
	if _, err := os.ReadDir(path); err != nil {
		m.modal.inputErr = pathDeniedNotice(err)
		return nil
	}
	m.modal = nil
	m.enterDir(path)
	return nil
}

// submitSHA 提交校验用的 SHA-256（FD-04）。
func (m *Model) submitSHA(value string) tea.Cmd {
	if err := ValidateSHA256Input(value); err != nil {
		m.modal.inputErr = verifyInvalidText
		return nil
	}
	if m.detail == nil {
		m.modal = nil
		return nil
	}
	path := m.detail.path
	m.pendingSHA = value
	m.detail.verify = nil
	m.modal = nil
	return m.startVerify(path, value)
}

// handleConflictModalKey 处理同名冲突选择。
func (m *Model) handleConflictModalKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "left":
		m.modal.conflictFocus = wrapIndex(m.modal.conflictFocus-1, 4)
	case "right":
		m.modal.conflictFocus = wrapIndex(m.modal.conflictFocus+1, 4)
	case "enter":
		if m.modal.conflictFocus == 3 {
			m.modal.conflictAll = !m.modal.conflictAll
			return nil
		}
		return m.sendConflictAnswer(conflictAnswer{
			choice: ConflictChoice(m.modal.conflictFocus),
			all:    m.modal.conflictAll,
		})
	case "esc":
		return m.sendConflictAnswer(conflictAnswer{choice: ConflictSkip})
	case "ctrl+c":
		m.cancelOp()
		return m.sendConflictAnswer(conflictAnswer{choice: ConflictSkip})
	}
	return nil
}

// sendConflictAnswer 把选择回填给等待中的粘贴任务并继续等待其消息。
func (m *Model) sendConflictAnswer(answer conflictAnswer) tea.Cmd {
	modal := m.modal
	m.modal = nil
	if modal != nil && modal.reply != nil {
		select {
		case modal.reply <- answer:
		default:
		}
	}
	if m.op != nil {
		return waitOp(m.op.ch)
	}
	return nil
}

// renderModal 把当前弹窗叠加到 rows 上。
func (m *Model) renderModal(rows []viewRow, width, height int) []viewRow {
	content := m.modalContent(width)
	box := boxLines(content, width)
	return overlayRows(rows, box, width, height)
}

// modalContent 生成弹窗内容行（不含边框）。
func (m *Model) modalContent(width int) []viewRow {
	innerWidth := width - 4
	if innerWidth < 8 {
		innerWidth = 8
	}
	modal := m.modal
	// 弹窗标题/正文/错误可能含文件名或路径，进入排版前统一净化（防 ANSI 注入）。
	lines := []viewRow{{text: ui.Sanitize(modal.title), kind: rowTitle}}
	if modal.titleSuffix != "" {
		lines = append(lines, viewRow{text: ui.Sanitize(modal.titleSuffix)})
	}
	switch modal.kind {
	case modalConfirmDelete:
		for _, body := range modal.body {
			lines = append(lines, viewRow{text: ui.Sanitize(body)})
		}
		lines = append(lines, viewRow{text: "", kind: rowFaint})
		lines = append(lines, viewRow{text: modalConfirmHint, kind: rowFaint})
	case modalNewChoice:
		labels := []string{btnFile, btnDir}
		lines = append(lines, viewRow{})
		lines = append(lines, viewRow{text: renderChoiceRow(labels, modal.choiceFocus, true, innerWidth)})
		lines = append(lines, viewRow{})
		lines = append(lines, viewRow{text: modalConfirmHint, kind: rowFaint})
	case modalInput:
		label := modalInputLabel(modal.purpose)
		lines = append(lines, viewRow{text: ui.InputLine(label, modal.input, innerWidth)})
		if modal.inputErr != "" {
			lines = append(lines, viewRow{text: ui.Sanitize(modal.inputErr), kind: rowError})
		}
		lines = append(lines, viewRow{text: "", kind: rowFaint})
		lines = append(lines, viewRow{text: modalInputHint, kind: rowFaint})
	case modalArchive:
		lines = append(lines, viewRow{})
		lines = append(lines, viewRow{text: renderChoiceRow([]string{btnExtract, btnCancel}, modal.choiceFocus, true, innerWidth)})
		lines = append(lines, viewRow{})
		lines = append(lines, viewRow{text: modalChoiceHint, kind: rowFaint})
	case modalWeb:
		lines = append(lines, viewRow{})
		lines = append(lines, viewRow{text: renderChoiceRow([]string{btnPreview, btnEdit, btnCancel}, modal.choiceFocus, true, innerWidth)})
		lines = append(lines, viewRow{})
		lines = append(lines, viewRow{text: modalChoiceHint, kind: rowFaint})
	case modalExtractOverwrite:
		for _, body := range modal.body {
			lines = append(lines, viewRow{text: ui.Sanitize(body)})
		}
		lines = append(lines, viewRow{text: "", kind: rowFaint})
		lines = append(lines, viewRow{text: modalConfirmHint, kind: rowFaint})
	case modalDiskImage:
		for _, body := range modal.body {
			lines = append(lines, viewRow{text: ui.Sanitize(body)})
		}
		lines = append(lines, viewRow{text: "", kind: rowFaint})
		lines = append(lines, viewRow{text: diskImageCloseHint, kind: rowFaint})
	case modalConflict:
		labels := []string{modalConflictOverwrite, modalConflictSkip, modalConflictRename}
		lines = append(lines, viewRow{})
		lines = append(lines, viewRow{text: renderChoiceRow(labels, modal.conflictFocus, modal.conflictFocus < 3, innerWidth)})
		marker := choiceOffMarker
		if modal.conflictAll {
			marker = choiceOnMarker
		}
		allText := marker + modalConflictAllLabel
		allKind := rowNormal
		if modal.conflictFocus == 3 {
			allText = "> " + allText
			allKind = rowTitle
		}
		lines = append(lines, viewRow{text: allText, kind: allKind})
		lines = append(lines, viewRow{})
		lines = append(lines, viewRow{text: modalConfirmHint, kind: rowFaint})
	}
	return lines
}
