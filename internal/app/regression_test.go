// regression_test.go 覆盖审查修复的回归项：ANSI 不截断、外部字符串净化、
// 附加包结果行、关于页窄屏/滚动、反馈时序、高度边界、模块 Init/Resume 生命周期。
package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/xd"
)

// ansiModule 返回一条「高亮 + 外部输入」风格的模块 View，用来锁定
// 根模型不得对模块输出做含 ANSI 的宽度截断。
type ansiModule struct {
	width int
}

func (m *ansiModule) Init() tea.Cmd                       { return nil }
func (m *ansiModule) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m *ansiModule) Context() string                     { return "ANSI" }
func (m *ansiModule) Hints() []ui.Hint                    { return nil }
func (m *ansiModule) View() string {
	styled := "\x1b[48;5;12;38;5;15m" + strings.Repeat("x", m.width) + "\x1b[0m"
	return styled + "\n" + strings.Repeat("y", m.width)
}

func TestViewKeepsStyledModuleLinesIntact(t *testing.T) {
	t.Setenv("CLICOLOR_FORCE", "1")
	m := newTestModel(t)
	m.imeHint = false
	m.width, m.height = 40, 6
	m.module = &ansiModule{width: 40}

	lines := strings.Split(m.View(), "\n")
	if len(lines) != 6 {
		t.Fatalf("行数 = %d, 期望 6", len(lines))
	}
	styledLine := lines[1]
	if got := strings.Count(styledLine, "x"); got != 40 {
		t.Fatalf("高亮行可见字符被截断：x=%d, 期望 40（line=%q）", got, styledLine)
	}
	if !strings.HasSuffix(styledLine, "\x1b[0m") {
		t.Fatalf("高亮行的 reset 序列被截掉: %q", styledLine)
	}
	if got := ui.Width(plain(styledLine)); got != 40 {
		t.Fatalf("高亮行可见宽度 = %d, 期望 40", got)
	}
}

// hostileModule 的 Context 含 ESC 与换行，验证顶栏净化。
type hostileModule struct{}

func (m *hostileModule) Init() tea.Cmd                       { return nil }
func (m *hostileModule) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m *hostileModule) View() string                        { return "ok" }
func (m *hostileModule) Hints() []ui.Hint                    { return nil }
func (m *hostileModule) Context() string                     { return "\x1b[2J主\n菜单" }

func TestTopBarSanitizesContext(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m.width, m.height = 40, 6
	m.module = &hostileModule{}

	lines := strings.Split(m.View(), "\n")
	if len(lines) != 6 {
		t.Fatalf("换行注入破坏了布局：行数 = %d, 期望 6", len(lines))
	}
	// 顶栏标题在强制颜色环境下本身含 ANSI；先剥色再断言净化结果，
	// 并单独查注入序列（样式序列不会以 \x1b[2J 开头）。
	if strings.Contains(m.View(), "\x1b[2J") {
		t.Fatalf("顶栏上下文注入了 ESC 序列: %q", lines[0])
	}
	first := plain(lines[0])
	if strings.Contains(first, "\x1b") {
		t.Fatalf("顶栏剥色后仍含 ESC 控制字符: %q", first)
	}
	if !strings.Contains(first, "主") {
		t.Fatalf("顶栏上下文丢失: %q", first)
	}
}

func TestAlertSanitizesAndWraps(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m.width, m.height = 60, 16
	alert := strings.Repeat("A", 200) + "\x1b[2J\n" + strings.Repeat("B", 100)
	m.alert = alert

	boxText := strings.Join(alertBox(alert, 60, 72), "\n")
	if strings.Contains(boxText, "\x1b") {
		t.Fatalf("alertBox 未净化 ESC: %q", boxText)
	}
	view := m.View()
	if got := strings.Count(view, "A"); got != 200 {
		t.Fatalf("alert 折行后丢失字符：A=%d, 期望 200", got)
	}
	if got := strings.Count(view, "B"); got != 100 {
		t.Fatalf("alert 折行后丢失字符：B=%d, 期望 100", got)
	}
	if got := len(strings.Split(view, "\n")); got != 16 {
		t.Fatalf("alert 渲染行数 = %d, 期望 16", got)
	}
}

func TestPackDisplaySanitized(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	// JSON 里用 \u001b 转义，扫描后 manifest.Display 会含真实 ESC。
	writePackRaw(t, dir, "evil",
		`{"schema":1,"name":"evil","display":"bad\u001b[2Jname","version":"0.1.0","entry":"bin/evil","extra_menu":true}`,
		"bin/evil", "#!/bin/sh\nexit 0\n")
	m.packsDir = dir
	m.refreshPacks()

	if got := plain(m.View()); strings.Contains(got, "\x1b") {
		t.Fatalf("附加包 display 注入了 ESC: %q", got)
	}
	if strings.Contains(m.View(), "\x1b[2J") {
		t.Fatalf("附加包 display 的 ESC 序列未被净化")
	}
	for _, entry := range m.menu.packs {
		if strings.Contains(entry.label, "\x1b") {
			t.Fatalf("菜单 label 未净化: %q", entry.label)
		}
		for _, item := range entry.items {
			if strings.Contains(item.label, "\x1b") {
				t.Fatalf("二级 label 未净化: %q", item.label)
			}
		}
	}
}

func TestApplyPackResultPrefersResultLine(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false

	m.applyPackResult(packDoneMsg{
		err:    errors.New("exit status 1"),
		stdout: `{"schema":1,"ok":true,"exit":0}`,
	})
	if m.alert != "" {
		t.Fatalf("有成功结果行时不应报错屏: %q", m.alert)
	}

	m.applyPackResult(packDoneMsg{
		err:    errors.New("exit status 1"),
		stdout: `{"schema":1,"ok":false,"exit":1,"error":"invalid uuid"}`,
	})
	if !strings.Contains(m.alert, "invalid uuid") {
		t.Fatalf("结果行里的错误原因应展示: %q", m.alert)
	}

	m.alert = ""
	m.applyPackResult(packDoneMsg{err: errors.New("exit status 1"), stdout: ""})
	if !strings.Contains(m.alert, "exit status 1") {
		t.Fatalf("无结果行时应展示退出错误: %q", m.alert)
	}

	m.alert = ""
	m.applyPackResult(packDoneMsg{
		err:       errors.New("exit status 1"),
		stdout:    "",
		truncated: true,
	})
	if !strings.Contains(m.alert, packOutputTruncated) {
		t.Fatalf("输出被截断时错误屏应提示: %q", m.alert)
	}
}

// lifecycleModule 记录 Init/Resume 调用次数，验证缓存模块的首次 Init 语义。
type lifecycleModule struct {
	initCalls   int
	resumeCalls int
}

func (m *lifecycleModule) Init() tea.Cmd { m.initCalls++; return nil }
func (m *lifecycleModule) Update(tea.Msg) (tea.Model, tea.Cmd) {
	return m, nil
}
func (m *lifecycleModule) View() string     { return "life" }
func (m *lifecycleModule) Context() string  { return "life" }
func (m *lifecycleModule) Hints() []ui.Hint { return nil }
func (m *lifecycleModule) Resume() tea.Cmd  { m.resumeCalls++; return nil }
func (m *lifecycleModule) Close()           {}

func TestModuleInitOnceAndResumeOnReenter(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false

	first := &lifecycleModule{}
	m.enterModule("life", first)
	if first.initCalls != 1 {
		t.Fatalf("首次进入 Init 次数 = %d, 期望 1", first.initCalls)
	}
	m.closeCurrentModule()
	m.module = nil

	second := &lifecycleModule{}
	m.enterModule("life", second)
	if second.initCalls != 0 {
		t.Fatalf("再次进入不应重复 Init，实际 %d 次", second.initCalls)
	}
	if second.resumeCalls != 1 {
		t.Fatalf("缓存模块再次进入应调用 Resume，实际 %d 次", second.resumeCalls)
	}
}

func TestViewHeightBoundaries(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false

	m.width, m.height = 0, 0
	if got := len(strings.Split(m.View(), "\n")); got != defaultHeight {
		t.Fatalf("height<=0 应回退 %d 行，实际 %d", defaultHeight, got)
	}

	m.width, m.height = 40, 1
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 1 || strings.TrimSpace(lines[0]) == "" {
		t.Fatalf("height=1 时应至少保留底栏: %#v", lines)
	}

	m.width, m.height = 40, 2
	if got := len(strings.Split(m.View(), "\n")); got != 2 {
		t.Fatalf("height=2 行数 = %d, 期望 2", got)
	}
}

func TestMenuDisabledNarrowKeepsReasonForEnter(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	m.width, m.height = 40, 10
	m.menu.setPacks([]menuEntry{{
		label:    "缺工具包",
		disabled: packMissingPrefix + "trux-nonexistent-cmd",
		items:    []menuItem{{label: "缺工具包"}},
	}})

	view := plain(m.View())
	if !strings.Contains(view, "* 缺工具包") {
		t.Fatalf("不可用项缺少 * 前缀: %q", view)
	}
	if strings.Contains(view, "trux-nonexistent-cmd") {
		t.Fatalf("窄屏不应同行展示原因（应进 Enter 提示）: %q", view)
	}
	m.menu.catCursor = len(m.menu.entries) - 1
	next, _ := update(t, m, key(tea.KeyEnter))
	if !strings.Contains(next.notice, "trux-nonexistent-cmd") {
		t.Fatalf("Enter 不可用项时应提示原因: %q", next.notice)
	}
}

func TestAboutNarrowLayoutAndScroll(t *testing.T) {
	t.Parallel()
	a := newAboutModel("0.1.0", []string{"bad\x1b[2Jpack"}, t.TempDir(), t.TempDir())
	a.width, a.height = 45, 10
	a.cursor = 7

	// mainLines 的当前行会被着色（强制颜色测试环境下含真实 ANSI），
	// 因此先剥色再断言净化结果；同时单独查注入序列，避免剥色把证据一起删掉。
	raw := strings.Join(a.mainLines(45, 10), "\n")
	if strings.Contains(raw, "\x1b[2J") {
		t.Fatalf("scanErrors 未净化（注入了 ESC 序列）: %q", raw)
	}
	if stripped := plain(raw); strings.Contains(stripped, "\x1b") {
		t.Fatalf("scanErrors 剥色后仍含 ESC: %q", stripped)
	}
	if stripped := plain(raw); !strings.Contains(stripped, "bad[2Jpack") {
		t.Fatalf("scanErrors 内容丢失: %q", stripped)
	}
	view := plain(a.View())
	lines := strings.Split(view, "\n")
	if len(lines) != 10 {
		t.Fatalf("关于页行数 = %d, 期望 10", len(lines))
	}
	for _, line := range lines {
		if ui.Width(line) > 45 {
			t.Fatalf("45 列下关于页超宽: %q", line)
		}
		if strings.Contains(line, "\x1b") {
			t.Fatalf("scanErrors 未净化: %q", line)
		}
	}
	if !strings.Contains(view, aboutFieldThanks) {
		t.Fatalf("光标在最后字段时应滚动到可见: %q", view)
	}
	if !strings.Contains(view, aboutSkipPrefix) {
		t.Fatalf("scanErrors 行应参与滚动可见: %q", view)
	}

	a.sub = true
	a.compCursor = 6
	sub := plain(a.View())
	for _, line := range strings.Split(sub, "\n") {
		if ui.Width(line) > 45 {
			t.Fatalf("45 列下组件子菜单超宽: %q", line)
		}
	}
	if !strings.Contains(sub, "UnRAR") || !strings.Contains(sub, "仅解压") {
		t.Fatalf("窄屏组件项应可见名称与备注: %q", sub)
	}
}

func TestAboutFeedbackStartsTickAfterSuccess(t *testing.T) {
	t.Parallel()
	a := newAboutModel("0.1.0", nil, t.TempDir(), t.TempDir())
	a.width, a.height = 80, 24

	updated, cmd := a.Update(aboutDoneMsg{kind: aboutKindCopy})
	next := updated.(*aboutModel)
	if next.feedback != aboutCopied {
		t.Fatalf("复制成功应显示反馈: %q", next.feedback)
	}
	if cmd == nil {
		t.Fatal("应在命令成功后才安排 3 秒 tick")
	}

	next.alert = "boom"
	hints := next.Hints()
	if len(hints) == 0 || hints[0].Desc != "确定" {
		t.Fatalf("alert 打开时底栏应优先显示 alert 提示: %#v", hints)
	}
}

func TestSettingsHintsAndNoticeKind(t *testing.T) {
	t.Parallel()
	m := newSettingsModel(t.TempDir(), true)
	m.width, m.height = 40, 10
	if len(m.Hints()) != 2 {
		t.Fatalf("设置屏底栏应只有 2 条提示: %#v", m.Hints())
	}
	for _, hint := range m.Hints() {
		if hint.Keys == "↑↓" {
			t.Fatal("设置屏只有一项，不应出现「↑↓ 选择」")
		}
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*settingsModel)
	if next.noticeErr {
		t.Fatal("保存成功不应使用错误样式")
	}
	if !strings.Contains(plain(next.View()), settingsSaved) {
		t.Fatalf("设置屏缺少已保存提示: %q", plain(next.View()))
	}

	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	bad := newSettingsModel(blocker, true)
	updated, _ = bad.Update(tea.KeyMsg{Type: tea.KeyEnter})
	badNext := updated.(*settingsModel)
	if !badNext.noticeErr || !badNext.enabled {
		t.Fatalf("保存失败应提示错误且不改变开关: noticeErr=%v enabled=%v",
			badNext.noticeErr, badNext.enabled)
	}
}

// TestOpenPackManagerMsg 验证 AR-09「去附加包管理」从解压模块跳到附加包管理。
func TestOpenPackManagerMsg(t *testing.T) {
	m := newWithConfigDir("0.1.0", t.TempDir(), nil)
	next, _ := update(t, m, xd.OpenPackManagerMsg{})
	if _, ok := next.module.(*packManagerModel); !ok {
		t.Fatalf("OpenPackManagerMsg 后 module = %T，期望 *packManagerModel", next.module)
	}
}
