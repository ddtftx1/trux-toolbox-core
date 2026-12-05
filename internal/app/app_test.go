// app_test.go 覆盖根模型：两级菜单导航/结构、布局不溢出、顶/底栏视觉、
// 模块路由、退出确认、首次提示与缩放。
package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// ansi 用于从渲染结果里去掉颜色控制序列，便于断言显示宽度。
var ansi = regexp.MustCompile("\x1b\\[[0-9;]*[a-zA-Z]")

// plain 去掉 ANSI 控制序列。
func plain(s string) string {
	return ansi.ReplaceAllString(s, "")
}

// newTestModel 在临时配置目录下构造根模型。
func newTestModel(t *testing.T) Model {
	t.Helper()
	m := newWithConfigDir("0.1.0", t.TempDir(), nil)
	m.width, m.height = 80, 24
	return m
}

// key 构造按键消息。
func key(k tea.KeyType, runes ...rune) tea.KeyMsg {
	return tea.KeyMsg{Type: k, Runes: runes}
}

// update 处理一条消息并转回 Model。
func update(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(msg)
	next, ok := updated.(Model)
	if !ok {
		t.Fatalf("Update 返回了非 Model 类型 %T", updated)
	}
	return next, cmd
}

// viewLines 返回去掉 ANSI 后的渲染行。
func viewLines(m Model) []string {
	return strings.Split(plain(m.View()), "\n")
}

// enterCategory 把一级光标移到指定栏目并 Enter 进二级。
func enterCategory(t *testing.T, m Model, label string) Model {
	t.Helper()
	m.menu.level = menuLevelCategory
	for i, entry := range m.menu.entries {
		if entry.pack == nil && entry.label == label {
			m.menu.catCursor = i
			next, _ := update(t, m, key(tea.KeyEnter))
			if next.menu.level != menuLevelItem {
				t.Fatalf("栏目 %q 未进入二级菜单", label)
			}
			return next
		}
	}
	t.Fatalf("一级菜单里没有栏目 %q", label)
	return m
}

// openModule 通过「一级栏目 → 二级功能」导航到指定模块并执行。
func openModule(t *testing.T, m Model, module string) Model {
	t.Helper()
	for _, category := range m.menu.base {
		for itemIndex, item := range category.items {
			if item.module != module {
				continue
			}
			categoryIndex := -1
			for i, entry := range m.menu.entries {
				if entry.pack == nil && entry.label == category.label {
					categoryIndex = i
					break
				}
			}
			if categoryIndex < 0 {
				t.Fatalf("一级菜单里没有栏目 %q", category.label)
			}
			m.menu.level = menuLevelCategory
			m.menu.catCursor = categoryIndex
			next, _ := update(t, m, key(tea.KeyEnter))
			if next.menu.level != menuLevelItem {
				t.Fatalf("进入栏目 %q 失败", category.label)
			}
			next.menu.itemCursor = itemIndex
			next, _ = update(t, next, key(tea.KeyEnter))
			return next
		}
	}
	t.Fatalf("主菜单里没有模块 %q", module)
	return m
}

func TestViewLayoutNeverOverflows(t *testing.T) {
	t.Parallel()
	sizes := []struct{ width, height int }{
		{80, 24}, {60, 20}, {45, 16}, {40, 12}, {20, 8}, {10, 4}, {100, 3},
	}
	for _, size := range sizes {
		for _, level := range []int{menuLevelCategory, menuLevelItem} {
			m := newTestModel(t)
			m.imeHint = false
			m.width, m.height = size.width, size.height
			if level == menuLevelItem {
				m = enterCategory(t, m, menuCategoryFiles)
				m.width, m.height = size.width, size.height
			}
			lines := viewLines(m)
			if len(lines) != size.height {
				t.Fatalf("%dx%d level=%d: 行数 = %d, 期望 %d",
					size.width, size.height, level, len(lines), size.height)
			}
			for i, line := range lines {
				if w := ui.Width(line); w > size.width {
					t.Fatalf("%dx%d level=%d: 第 %d 行宽度 %d 超过 %d: %q",
						size.width, size.height, level, i, w, size.width, line)
				}
			}
			if lines[0] == "" || lines[len(lines)-1] == "" {
				t.Fatalf("%dx%d level=%d: 顶栏/底栏不得为空", size.width, size.height, level)
			}
		}
	}
}

// TestMenuStructureLevelOne 锁定一级栏目顺序与数量（SPEC MM-01）。
func TestMenuStructureLevelOne(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	want := []string{menuCategoryFiles, menuCategoryNetwork, menuCategoryTermux, menuCategoryOther}
	if m.menu.count() != len(want) {
		t.Fatalf("一级条目数 = %d, 期望 %d", m.menu.count(), len(want))
	}
	for i, label := range want {
		if got := m.menu.entries[i].label; got != label {
			t.Fatalf("一级第 %d 项 = %q, 期望 %q", i, got, label)
		}
	}
}

// TestMenuLevelItemContentsAndOrder 锁定二级功能与顺序（SPEC MM-01/MM-04）。
func TestMenuLevelItemContentsAndOrder(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	want := map[string][]string{
		menuCategoryFiles:   {menuFileManager, menuVerifyFile, menuUncompressFile},
		menuCategoryNetwork: {menuPing, menuDNS},
		menuCategoryTermux:  {menuMirror},
		menuCategoryOther:   {menuDownload, menuSettings, menuPackManager, menuAbout, menuQuit},
	}
	for category, labels := range want {
		got := m.menu.base[indexOfCategory(t, m.menu.base, category)].items
		if len(got) != len(labels) {
			t.Fatalf("%q 二级条目数 = %d, 期望 %d", category, len(got), len(labels))
		}
		for i, label := range labels {
			if got[i].label != label {
				t.Fatalf("%q 二级第 %d 项 = %q, 期望 %q", category, i, got[i].label, label)
			}
		}
	}
	// MM-04：中英文之间不加空格。
	if menuPing != "网络Ping" || menuDNS != "网络DNS解析" {
		t.Fatalf("MM-04 文案错误: %q / %q", menuPing, menuDNS)
	}
	// P-02：附加包管理恒存在（其他栏目内）。
	other := m.menu.base[indexOfCategory(t, m.menu.base, menuCategoryOther)].items
	foundManager := false
	for _, item := range other {
		if item.module == modulePackManager && item.label == menuPackManager {
			foundManager = true
		}
	}
	if !foundManager {
		t.Fatalf("其他栏目缺少「%s」入口", menuPackManager)
	}
	view := plain(m.View())
	if strings.Contains(view, "网络 Ping") || strings.Contains(view, "网络 DNS") {
		t.Fatalf("仍存在旧的带空格文案: %q", view)
	}
	network := enterCategory(t, m, menuCategoryNetwork)
	networkView := plain(network.View())
	if !strings.Contains(networkView, "网络Ping") || !strings.Contains(networkView, "网络DNS解析") {
		t.Fatalf("网络类二级菜单缺少 MM-04 文案: %q", networkView)
	}
	if strings.Contains(networkView, "网络 Ping") || strings.Contains(networkView, "网络 DNS") {
		t.Fatalf("网络类二级菜单仍含旧文案: %q", networkView)
	}
}

// TestMenuRenderWidths 覆盖 40/60/80 列下两级菜单不折行、不越界、底栏保留。
func TestMenuRenderWidths(t *testing.T) {
	t.Parallel()
	for _, width := range []int{40, 60, 80} {
		m := newTestModel(t)
		m.imeHint = false
		m.width, m.height = width, 16

		for _, level := range []int{menuLevelCategory, menuLevelItem} {
			view := m
			if level == menuLevelItem {
				view = enterCategory(t, m, menuCategoryFiles)
				view.width, view.height = width, 16
			}
			lines := viewLines(view)
			if len(lines) != 16 {
				t.Fatalf("width=%d level=%d 行数 = %d, 期望 16", width, level, len(lines))
			}
			for i, line := range lines {
				if got := ui.Width(line); got > width {
					t.Fatalf("width=%d level=%d 第 %d 行宽 %d: %q", width, level, i, got, line)
				}
			}
			bottom := lines[len(lines)-1]
			if !strings.Contains(bottom, "选择") {
				t.Fatalf("width=%d level=%d 底栏缺少提示: %q", width, level, bottom)
			}
		}
	}
}

// indexOfCategory 返回固定栏目在 base 中的下标。
func indexOfCategory(t *testing.T, base []menuEntry, label string) int {
	t.Helper()
	for i, entry := range base {
		if entry.label == label {
			return i
		}
	}
	t.Fatalf("找不到栏目 %q", label)
	return 0
}

// TestMenuNavigationBothLevels 覆盖两级 ↑↓ 不越界与 ←→ 不做事。
func TestMenuNavigationBothLevels(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false

	for i := 0; i < 20; i++ {
		m, _ = update(t, m, key(tea.KeyDown))
	}
	if m.menu.catCursor != m.menu.count()-1 {
		t.Fatalf("一级下移越过末项: catCursor = %d", m.menu.catCursor)
	}
	for i := 0; i < 20; i++ {
		m, _ = update(t, m, key(tea.KeyUp))
	}
	if m.menu.catCursor != 0 {
		t.Fatalf("一级上移越过首项: catCursor = %d", m.menu.catCursor)
	}

	// 一级 ←→ 不做事。
	m, _ = update(t, m, key(tea.KeyRight))
	m, _ = update(t, m, key(tea.KeyLeft))
	if m.menu.level != menuLevelCategory || m.menu.catCursor != 0 {
		t.Fatalf("一级 ←→ 不应改变选择: level=%d cursor=%d", m.menu.level, m.menu.catCursor)
	}

	m = enterCategory(t, m, menuCategoryOther)
	items := m.menu.currentItems()
	for i := 0; i < 20; i++ {
		m, _ = update(t, m, key(tea.KeyDown))
	}
	if m.menu.itemCursor != len(items)-1 {
		t.Fatalf("二级下移越过末项: itemCursor = %d", m.menu.itemCursor)
	}
	for i := 0; i < 20; i++ {
		m, _ = update(t, m, key(tea.KeyUp))
	}
	if m.menu.itemCursor != 0 {
		t.Fatalf("二级上移越过首项: itemCursor = %d", m.menu.itemCursor)
	}
	// 二级 ←→ 不做事。
	before := m.menu.itemCursor
	m, _ = update(t, m, key(tea.KeyRight))
	m, _ = update(t, m, key(tea.KeyLeft))
	if m.menu.itemCursor != before {
		t.Fatalf("二级 ←→ 不应改变选择")
	}
}

// TestMenuEscHierarchy 锁定 Esc 分级：二级→一级→退出确认（K-G / MM-02）。
func TestMenuEscHierarchy(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false

	m, _ = update(t, m, key(tea.KeyEsc))
	if m.modal != modalQuit {
		t.Fatal("一级 Esc 应弹退出确认")
	}
	m, _ = update(t, m, key(tea.KeyRunes, 'n'))
	if m.modal != modalNone {
		t.Fatal("n 应取消退出确认")
	}

	m = enterCategory(t, m, menuCategoryFiles)
	m, _ = update(t, m, key(tea.KeyEsc))
	if m.menu.level != menuLevelCategory || m.modal != modalNone {
		t.Fatalf("二级 Esc 应返回一级且不弹窗: level=%d modal=%d", m.menu.level, m.modal)
	}
	m, _ = update(t, m, key(tea.KeyEsc))
	if m.modal != modalQuit {
		t.Fatal("回到一级后 Esc 应弹退出确认")
	}
}

// TestEmptyCategoryOmitted 锁定 MM-05：空栏目不得出现。
func TestEmptyCategoryOmitted(t *testing.T) {
	t.Parallel()
	mm := &menuModel{
		level: menuLevelCategory,
		base: []menuEntry{
			{label: "空栏目"},
			{label: "非空栏目", items: []menuItem{{label: "功能", module: "x"}}},
		},
	}
	mm.rebuild()
	if len(mm.entries) != 1 || mm.entries[0].label != "非空栏目" {
		t.Fatalf("空栏目未被省略: %#v", mm.entries)
	}
	// 全部为空：不 panic，一级 Enter 不进入二级。
	empty := &menuModel{level: menuLevelCategory, base: []menuEntry{{label: "空"}}}
	empty.rebuild()
	if len(empty.entries) != 0 {
		t.Fatalf("全空栏目应被省略: %#v", empty.entries)
	}
	if empty.enterLevelItem() {
		t.Fatal("空栏目不应进入二级")
	}
}

// TestMenuContextAndHints 锁定两级顶栏上下文与底栏文案。
func TestMenuContextAndHints(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	if got := m.contextLabel(); got != contextMain {
		t.Fatalf("一级上下文 = %q, 期望 %q", got, contextMain)
	}
	first := viewLines(m)[0]
	if !strings.Contains(first, contextMain) {
		t.Fatalf("一级顶栏缺少上下文: %q", first)
	}

	m = enterCategory(t, m, menuCategoryFiles)
	if got := m.contextLabel(); got != menuCategoryFiles {
		t.Fatalf("二级上下文 = %q, 期望 %q", got, menuCategoryFiles)
	}
	screen := plain(m.View())
	if !strings.Contains(screen, menuCategoryFiles) {
		t.Fatalf("二级顶栏缺少栏目名: %q", screen)
	}
	bottom := viewLines(m)[m.height-1]
	for _, want := range []string{"选择", "执行", "返回"} {
		if !strings.Contains(bottom, want) {
			t.Fatalf("二级底栏缺少 %q: %q", want, bottom)
		}
	}
}

// TestBottomBarStyledMatchesPlainFit 验证底栏先纯文本 FitHints 再着色，宽度不因 ANSI 变化。
func TestBottomBarStyledMatchesPlainFit(t *testing.T) {
	t.Parallel()
	for _, width := range []int{40, 60, 80} {
		m := newTestModel(t)
		m.imeHint = false
		m.width = width
		got := plain(m.bottomBar(width))
		want := ui.FitHints(width, mainMenuHints)
		if got != want {
			t.Fatalf("width=%d 一级底栏 = %q, 期望 %q", width, got, want)
		}
		if strings.Contains(got, "\n") {
			t.Fatalf("width=%d 底栏折行: %q", width, got)
		}
		if w := ui.Width(got); w > width {
			t.Fatalf("width=%d 底栏超宽 %d: %q", width, w, got)
		}
		for _, hint := range mainMenuHints {
			if !strings.Contains(got, hint.String()) && width >= 40 {
				t.Fatalf("width=%d 底栏丢失提示 %q: %q", width, hint.String(), got)
			}
		}

		m = enterCategory(t, m, menuCategoryFiles)
		got = plain(m.bottomBar(width))
		want = ui.FitHints(width, menuLevelItemHints)
		if got != want {
			t.Fatalf("width=%d 二级底栏 = %q, 期望 %q", width, got, want)
		}
	}
}

// TestTopBarTruncatesRight 验证顶栏纯文本宽度布局（左侧不截断、右侧先截断）。
func TestTopBarTruncatesRight(t *testing.T) {
	t.Parallel()
	const left = "TruxToolbox v0.1.0"
	right := "~/storage/shared/very/long/path/name"

	got := plain(renderTopBar(40, left, right))
	if ui.Width(got) > 40 {
		t.Fatalf("顶栏宽度 %d 超过 40: %q", ui.Width(got), got)
	}
	if !strings.HasPrefix(got, left) {
		t.Fatalf("左侧不得截断: %q", got)
	}
	if !strings.Contains(got, "…") {
		t.Fatalf("右侧应被截断并带省略号: %q", got)
	}
	if strings.Contains(got, "\n") {
		t.Fatalf("顶栏不得折行: %q", got)
	}

	narrow := plain(renderTopBar(20, left, "主菜单"))
	if ui.Width(narrow) > 20 {
		t.Fatalf("20 列顶栏超宽: %q", narrow)
	}
	if !strings.HasPrefix(narrow, left) {
		t.Fatalf("20 列时左侧仍必须完整: %q", narrow)
	}
}

// TestTopBarLongPathKeepsTail 锁定长路径从左侧截断并保留尾部。
func TestTopBarLongPathKeepsTail(t *testing.T) {
	t.Parallel()
	got := plain(renderTopBar(40, "TruxToolbox v0.1.0", "/data/data/com.termux/files/home"))
	if ui.Width(got) > 40 {
		t.Fatalf("顶栏超宽: %q", got)
	}
	if !strings.Contains(got, "…") || !strings.Contains(got, "home") {
		t.Fatalf("长路径应从左侧截断并保留尾部: %q", got)
	}
}

func TestTopBarNarrowerThanLeft(t *testing.T) {
	t.Parallel()
	for _, width := range []int{1, 5, 10, 17} {
		got := plain(renderTopBar(width, "TruxToolbox v0.1.0", "主菜单"))
		if ui.Width(got) > width {
			t.Fatalf("width=%d 顶栏超宽 %q", width, got)
		}
		if strings.Contains(got, "\n") {
			t.Fatalf("width=%d 顶栏不得折行: %q", width, got)
		}
	}
}

func TestModuleRoutingAndBackToMenu(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false

	m = openModule(t, m, moduleSettings)
	if m.module == nil {
		t.Fatal("进入设置后 module 为空")
	}
	if got := m.module.Context(); got != menuSettings {
		t.Fatalf("设置 Context = %q", got)
	}
	if !strings.Contains(plain(m.View()), settingsToggleLabel) {
		t.Fatalf("设置屏缺少选项文案: %q", plain(m.View()))
	}
	m, _ = update(t, m, ui.BackToMenuMsg{})
	if m.module != nil {
		t.Fatal("BackToMenuMsg 后模块未卸载")
	}
	// 从模块返回上一级 = 二级菜单，栏目上下文保留。
	if got := m.contextLabel(); got != menuCategoryOther {
		t.Fatalf("返回后上下文 = %q, 期望 %q", got, menuCategoryOther)
	}
	m, _ = update(t, m, key(tea.KeyEsc))
	if m.menu.level != menuLevelCategory {
		t.Fatal("二级 Esc 应回到一级")
	}
	if got := m.contextLabel(); got != contextMain {
		t.Fatalf("回到一级后上下文 = %q", got)
	}

	m = openModule(t, m, moduleAbout)
	if m.module == nil {
		t.Fatal("进入关于后 module 为空")
	}
	if !strings.Contains(plain(m.View()), "AdroitHare8579(ddtftx1)") {
		t.Fatalf("关于页缺少作者: %q", plain(m.View()))
	}
}

// TestVFXDModuleRouting 锁定两个新模块的接线。
func TestVFXDModuleRouting(t *testing.T) {
	t.Parallel()
	cases := []struct {
		module  string
		context string
	}{
		{moduleVF, menuVerifyFile},
		{moduleXD, menuUncompressFile},
	}
	for _, tc := range cases {
		m := newTestModel(t)
		m.imeHint = false
		m = openModule(t, m, tc.module)
		if m.module == nil {
			t.Fatalf("%q 模块未接线", tc.module)
		}
		if got := m.module.Context(); got != tc.context {
			t.Fatalf("%q Context = %q, 期望 %q", tc.module, got, tc.context)
		}
		if !strings.Contains(plain(m.View()), tc.context) {
			t.Fatalf("%q 模块内容缺失: %q", tc.module, plain(m.View()))
		}
	}
}

// fakeModule 用于验证根模型会调用模块 Close。
type fakeModule struct {
	closed bool
}

func (f *fakeModule) Init() tea.Cmd                       { return nil }
func (f *fakeModule) Update(tea.Msg) (tea.Model, tea.Cmd) { return f, nil }
func (f *fakeModule) View() string                        { return "fake" }
func (f *fakeModule) Context() string                     { return "假模块" }
func (f *fakeModule) Hints() []ui.Hint                    { return nil }
func (f *fakeModule) Close()                              { f.closed = true }

func TestOpenAboutFromModule(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	fake := &fakeModule{}
	m.module = fake
	m, _ = update(t, m, ui.OpenAboutMsg{})
	if !fake.closed {
		t.Fatal("跳转关于页前应释放当前模块")
	}
	if m.module == nil || m.module.Context() != menuAbout {
		t.Fatalf("应切换到关于页，当前=%v", m.module)
	}
}

func TestCloseModuleOnBackAndQuit(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	fake := &fakeModule{}
	m.module = fake
	m, _ = update(t, m, ui.BackToMenuMsg{})
	if !fake.closed || m.module != nil {
		t.Fatalf("返回主菜单应调用 Close：closed=%v module=%v", fake.closed, m.module)
	}

	second := &fakeModule{}
	m.module = second
	m.modal = modalQuit
	m, _ = update(t, m, key(tea.KeyRunes, 'y'))
	if !second.closed {
		t.Fatal("退出确认后应调用模块 Close")
	}
}

func TestQuitConfirmation(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false

	m, _ = update(t, m, key(tea.KeyEsc))
	if m.modal != modalQuit {
		t.Fatal("主菜单 Esc 应弹出退出确认")
	}
	if !strings.Contains(plain(m.View()), quitModalTitle) {
		t.Fatalf("弹窗标题缺失: %q", plain(m.View()))
	}
	m, _ = update(t, m, key(tea.KeyRunes, 'n'))
	if m.modal != modalNone {
		t.Fatal("n 应取消弹窗")
	}
	m, _ = update(t, m, key(tea.KeyEsc))
	m, cmd := update(t, m, key(tea.KeyRunes, 'y'))
	if cmd == nil {
		t.Fatal("y 应返回退出命令")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("y 的返回值应为 tea.QuitMsg")
	}
}

func TestQuitMenuItem(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m = enterCategory(t, m, menuCategoryOther)
	m.menu.itemCursor = len(m.menu.currentItems()) - 1
	m, _ = update(t, m, key(tea.KeyEnter))
	if m.modal != modalQuit {
		t.Fatal("选中「退出」后 Enter 应弹出退出确认")
	}
}

func TestModalIgnoresOtherKeys(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m, _ = update(t, m, key(tea.KeyEsc))
	before := m.menu.catCursor
	m, _ = update(t, m, key(tea.KeyDown))
	if m.menu.catCursor != before {
		t.Fatal("弹窗打开时其他按键必须被忽略")
	}
	if m.modal != modalQuit {
		t.Fatal("弹窗不应被无关按键关闭")
	}
}

func TestCtrlCDoesNotQuitOnMenu(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m, cmd := update(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd != nil {
		t.Fatal("主菜单没有长任务，Ctrl+C 不得退出程序")
	}
	if m.modal != modalNone {
		t.Fatal("Ctrl+C 不得弹出任何弹窗")
	}
}

func TestFirstRunIMEHint(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := newWithConfigDir("0.1.0", dir, nil)
	m.width, m.height = 80, 24
	if !m.imeHint {
		t.Fatal("首次启动应显示输入法提示")
	}
	if !strings.Contains(plain(m.View()), imeHintText) {
		t.Fatalf("首次提示文案缺失: %q", plain(m.View()))
	}
	// 提示条存在时其他按键应被忽略。
	m, _ = update(t, m, key(tea.KeyDown))
	if m.menu.catCursor != 0 || !m.imeHint {
		t.Fatal("提示条未关闭前不应处理菜单导航")
	}
	m, _ = update(t, m, key(tea.KeyEnter))
	if m.imeHint {
		t.Fatal("Enter 应关闭提示")
	}
	if strings.Contains(plain(m.View()), imeHintText) {
		t.Fatal("关闭后不应再显示提示")
	}
	cfg, _ := loadConfig(dir)
	if cfg.UI.IMEHintEnabled == nil || *cfg.UI.IMEHintEnabled {
		t.Fatal("关闭提示后配置应为 false")
	}
	reloaded := newWithConfigDir("0.1.0", dir, nil)
	if reloaded.imeHint {
		t.Fatal("重新启动时不应再显示提示")
	}
}

func TestWindowSizeMsgResizes(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 40, Height: 12})
	lines := viewLines(m)
	if len(lines) != 12 {
		t.Fatalf("缩放后行数 = %d, 期望 12", len(lines))
	}
	for _, line := range lines {
		if ui.Width(line) > 40 {
			t.Fatalf("缩放后行宽超过 40: %q", line)
		}
	}
}

func TestBottomBarKeepsHints(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m.width, m.height = 40, 12
	lines := viewLines(m)
	bottom := lines[len(lines)-1]
	for _, want := range []string{"选择", "进入", "退出"} {
		if !strings.Contains(bottom, want) {
			t.Fatalf("40 列底栏缺少 %q: %q", want, bottom)
		}
	}
	if ui.Width(bottom) > 40 {
		t.Fatalf("底栏超宽: %q", bottom)
	}
}

func TestSettingsTogglePersists(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m = openModule(t, m, moduleSettings)
	m, _ = update(t, m, key(tea.KeyRight))

	cfg, _ := loadConfig(m.configDir)
	if cfg.UI.IMEHintEnabled == nil || *cfg.UI.IMEHintEnabled {
		t.Fatalf("切换后配置应为 false: %#v", cfg.UI)
	}
	if _, err := os.Stat(filepath.Join(m.configDir, configFileName)); err != nil {
		t.Fatalf("配置文件未写入: %v", err)
	}
}
