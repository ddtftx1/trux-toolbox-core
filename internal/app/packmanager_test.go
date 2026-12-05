// packmanager_test.go 覆盖「附加包管理」模块：空态、两行渲染、启停持久化、
// deb/绿色删除、确认默认取消、busy、异常标记与 40 列布局（PN-01..PN-08）。
package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// newTestPackManager 构造附加包管理模块；外部命令全部注入以便测试。
func newTestPackManager(t *testing.T, packsDir, configDir string,
	inspect func(string) (string, string),
	run func(context.Context, string, ...string) (string, error)) *packManagerModel {
	t.Helper()
	if inspect == nil {
		inspect = func(string) (string, string) { return "", "" }
	}
	if run == nil {
		run = func(context.Context, string, ...string) (string, error) { return "", nil }
	}
	return newPackManager(packManagerOptions{
		PacksDir:      packsDir,
		ConfigDir:     configDir,
		LookPath:      func(name string) (string, error) { return name, nil },
		InspectSource: inspect,
		RunCommand:    run,
	})
}

// updatePackManager 处理一条消息并转回模型。
func updatePackManager(t *testing.T, m *packManagerModel, msg tea.Msg) (*packManagerModel, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(msg)
	next, ok := updated.(*packManagerModel)
	if !ok {
		t.Fatalf("Update 返回了非 packManagerModel 类型 %T", updated)
	}
	return next, cmd
}

func TestPackManagerEmptyState(t *testing.T) {
	t.Parallel()
	m := newTestPackManager(t, filepath.Join(t.TempDir(), "missing"), t.TempDir(), nil, nil)
	view := plain(m.View())
	if !strings.Contains(view, packManagerEmpty) {
		t.Fatalf("空列表缺少空态文案: %q", view)
	}
	if len(m.Hints()) != 1 || m.Hints()[0].Keys != "esc" {
		t.Fatalf("空列表底栏应只有 esc: %#v", m.Hints())
	}
	// 空列表：↑↓/Enter/d 不做事、不弹确认框。
	for _, msg := range []tea.Msg{key(tea.KeyDown), key(tea.KeyUp), key(tea.KeyEnter), key(tea.KeyRunes, 'd')} {
		m, _ = updatePackManager(t, m, msg)
	}
	if m.confirm != nil {
		t.Fatal("空列表按 d 不应弹确认框")
	}
}

func TestPackManagerTwoLineRendering(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	writePackFields(t, packsDir, "with-summary", map[string]any{
		"display": "有说明包",
		"summary": "一句话用途说明",
	})
	writePackFields(t, packsDir, "no-summary", map[string]any{
		"display": "无说明包",
	})
	m := newTestPackManager(t, packsDir, t.TempDir(), nil, nil)
	if len(m.installed) != 2 {
		t.Fatalf("installed = %d, 期望 2", len(m.installed))
	}

	var withSummary packs.Installed
	var withoutSummary packs.Installed
	for i := range m.installed {
		if m.installed[i].Package == nil {
			continue
		}
		if m.installed[i].Package.Name == "with-summary" {
			withSummary = m.installed[i]
		} else {
			withoutSummary = m.installed[i]
		}
	}
	rows := m.itemRows(withSummary, 60)
	if !strings.Contains(rows[0], "有说明包") || !strings.Contains(rows[0], packManagerEnabledTag) ||
		!strings.Contains(rows[0], packManagerSourceGreen) {
		t.Fatalf("第 1 行缺少 display/状态/来源: %q", rows[0])
	}
	if !strings.Contains(rows[1], "一句话用途说明") || !strings.HasPrefix(rows[1], "  ") {
		t.Fatalf("第 2 行 summary 渲染错误: %q", rows[1])
	}
	if rows := m.itemRows(withoutSummary, 60); rows[1] != "" {
		t.Fatalf("无 summary 时第 2 行不应渲染: %q", rows[1])
	}
}

// TestPackManagerTogglePersists 覆盖 Enter 切换、写 packs.json、再切回。
func TestPackManagerTogglePersists(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	configDir := t.TempDir()
	writePackFields(t, packsDir, "hello", map[string]any{"display": "示例包"})
	m := newTestPackManager(t, packsDir, configDir, nil, nil)

	_, _ = updatePackManager(t, m, key(tea.KeyEnter))
	state, warning := loadPackState(configDir)
	if warning != "" {
		t.Fatalf("读取状态警告: %q", warning)
	}
	if !state["hello"] {
		t.Fatalf("Enter 后应停用 hello: %#v", state)
	}
	if !strings.Contains(plain(m.View()), packManagerDisabledTag) {
		t.Fatalf("停用后列表应显示 [停用]: %q", plain(m.View()))
	}

	_, _ = updatePackManager(t, m, key(tea.KeyEnter))
	state, _ = loadPackState(configDir)
	if state["hello"] {
		t.Fatalf("再次 Enter 应重新启用: %#v", state)
	}
}

// TestPackManagerToggleInvalidItem 锁定无效/重复项不可切换。
func TestPackManagerToggleInvalidItem(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	broken := filepath.Join(packsDir, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "manifest.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newTestPackManager(t, packsDir, t.TempDir(), nil, nil)
	if len(m.installed) != 1 {
		t.Fatalf("installed = %d", len(m.installed))
	}
	m.cursor = 0
	m, _ = updatePackManager(t, m, key(tea.KeyEnter))
	if !strings.Contains(m.notice, "无效") {
		t.Fatalf("无效项切换应提示: %q", m.notice)
	}
	if !m.noticeErr {
		t.Fatal("无效项提示应为错误样式")
	}
}

// TestPackManagerDeleteDebCommandAndFailure 锁定 PN-06/PN-07：
// 确认框写明 pkg uninstall、默认焦点取消、失败显示原始输出且不删目录。
func TestPackManagerDeleteDebCommandAndFailure(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	configDir := t.TempDir()
	packDir := writePackFields(t, packsDir, "debpack", map[string]any{"display": "deb 包"})

	var gotName string
	var gotArgs []string
	run := func(_ context.Context, name string, args ...string) (string, error) {
		gotName, gotArgs = name, append([]string(nil), args...)
		return "E: boom", errors.New("exit status 1")
	}
	inspect := func(dir string) (string, string) {
		if dir == packDir {
			return packManagerSourceDeb, "trux-toolbox-plugin-debpack"
		}
		return "", ""
	}
	m := newTestPackManager(t, packsDir, configDir, inspect, run)

	m, _ = updatePackManager(t, m, key(tea.KeyRunes, 'd'))
	if m.confirm == nil {
		t.Fatal("d 应弹删除确认框")
	}
	if m.confirm.focus != 0 {
		t.Fatalf("确认框默认焦点应在取消，实际 %d", m.confirm.focus)
	}
	if view := plain(m.View()); !strings.Contains(view,
		"pkg uninstall -y trux-toolbox-plugin-debpack") {
		t.Fatalf("确认框未写明实际命令: %q", view)
	}
	if m.confirm.command != "pkg uninstall -y trux-toolbox-plugin-debpack" {
		t.Fatalf("确认框命令与实际不一致: %q", m.confirm.command)
	}
	// 默认焦点取消：Enter 不应执行命令。
	m, cmd := updatePackManager(t, m, key(tea.KeyEnter))
	if cmd != nil || m.confirm != nil || gotName != "" {
		t.Fatalf("默认取消失效: cmd=%v confirm=%v run=%q", cmd, m.confirm, gotName)
	}

	// 切到确认后执行，模拟异步结果失败。
	m, _ = updatePackManager(t, m, key(tea.KeyRunes, 'd'))
	m, _ = updatePackManager(t, m, key(tea.KeyRight))
	m, cmd = updatePackManager(t, m, key(tea.KeyEnter))
	if !m.busy || cmd == nil {
		t.Fatalf("确认后应进入 busy 并返回执行命令: busy=%v cmd=%v", m.busy, cmd)
	}
	if gotName != "" {
		t.Fatal("命令应在 tea.Cmd 内执行（此时不应已运行）")
	}
	msg, ok := cmd().(packManagerActionMsg)
	if !ok {
		t.Fatalf("删除命令应返回 packManagerActionMsg，实际 %T", msg)
	}
	m, _ = updatePackManager(t, m, msg)
	gotCommand := append([]string{gotName}, gotArgs...)
	wantCommand := []string{"pkg", "uninstall", "-y", "trux-toolbox-plugin-debpack"}
	if !reflect.DeepEqual(gotCommand, wantCommand) {
		t.Fatalf("实际执行命令 = %v, 期望 %v", gotCommand, wantCommand)
	}
	if !strings.Contains(m.notice, "E: boom") {
		t.Fatalf("失败必须显示 pkg 原始输出: %q", m.notice)
	}
	if _, err := os.Stat(packDir); err != nil {
		t.Fatalf("pkg 失败时不得删除目录: %v", err)
	}
}

// TestPackManagerDeleteGreenDirectory 覆盖绿色安装删除目录与清理状态。
func TestPackManagerDeleteGreenDirectory(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	configDir := t.TempDir()
	packDir := writePackFields(t, packsDir, "greenpack", map[string]any{"display": "绿色包"})
	if err := savePackState(configDir, map[string]bool{"greenpack": true}); err != nil {
		t.Fatal(err)
	}
	runCalled := false
	m := newTestPackManager(t, packsDir, configDir, nil,
		func(context.Context, string, ...string) (string, error) {
			runCalled = true
			return "", nil
		})
	if len(m.installed) != 1 {
		t.Fatalf("installed = %d", len(m.installed))
	}

	m, _ = updatePackManager(t, m, key(tea.KeyRunes, 'd'))
	if view := plain(m.View()); !strings.Contains(view, "删除目录") || !strings.Contains(view, "greenpack") {
		t.Fatalf("确认框未写明删除目录: %q", view)
	}
	m, _ = updatePackManager(t, m, key(tea.KeyRight))
	m, cmd := updatePackManager(t, m, key(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("确认后应返回删除命令")
	}
	msg := cmd()
	m, _ = updatePackManager(t, m, msg)
	if runCalled {
		t.Fatal("绿色安装不应执行 pkg uninstall")
	}
	if _, err := os.Stat(packDir); !os.IsNotExist(err) {
		t.Fatalf("绿色安装目录应被删除: %v", err)
	}
	state, _ := loadPackState(configDir)
	if state["greenpack"] {
		t.Fatalf("删除后应清理 disabled: %#v", state)
	}
	if !strings.Contains(plain(m.View()), packManagerEmpty) {
		t.Fatalf("删除后列表应为空: %q", plain(m.View()))
	}
}

// TestPackManagerBusyIgnoresKeys 锁定 K-PN-05：执行中忽略按键。
func TestPackManagerBusyIgnoresKeys(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	writePackFields(t, packsDir, "a", map[string]any{"display": "A"})
	writePackFields(t, packsDir, "b", map[string]any{"display": "B"})
	inspect := func(string) (string, string) { return packManagerSourceDeb, "trux-toolbox-plugin-x" }
	m := newTestPackManager(t, packsDir, t.TempDir(), inspect,
		func(context.Context, string, ...string) (string, error) { return "", nil })
	m.cursor = 0
	m, _ = updatePackManager(t, m, key(tea.KeyRunes, 'd'))
	m, _ = updatePackManager(t, m, key(tea.KeyRight))
	m, _ = updatePackManager(t, m, key(tea.KeyEnter))
	if !m.busy {
		t.Fatal("确认删除后应进入 busy")
	}
	if view := plain(m.View()); !strings.Contains(view, packManagerBusy) {
		t.Fatalf("busy 期间应显示「%s」: %q", packManagerBusy, view)
	}
	before := m.cursor
	m, cmd := updatePackManager(t, m, key(tea.KeyDown))
	if cmd != nil || m.cursor != before || !m.busy {
		t.Fatalf("busy 期间按键应被忽略: cursor=%d busy=%v cmd=%v", m.cursor, m.busy, cmd)
	}
	m, cmd = updatePackManager(t, m, key(tea.KeyEsc))
	if cmd != nil || !m.busy {
		t.Fatalf("busy 期间 Esc 应被忽略: busy=%v cmd=%v", m.busy, cmd)
	}
}

// TestPackManagerInvalidAndDuplicateMarkers 锁定 PN-02 异常标记。
func TestPackManagerInvalidAndDuplicateMarkers(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	broken := filepath.Join(packsDir, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "manifest.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	writePackFields(t, packsDir, "dup-a", map[string]any{"name": "dup", "display": "重复 A"})
	writePackFields(t, packsDir, "dup-b", map[string]any{"name": "dup", "display": "重复 B"})

	m := newTestPackManager(t, packsDir, t.TempDir(), nil, nil)
	view := plain(m.View())
	if !strings.Contains(view, "* ") || !strings.Contains(view, packManagerReasonCorrupt) {
		t.Fatalf("缺少清单损坏标记: %q", view)
	}
	if !strings.Contains(view, packManagerReasonDuplicate) {
		t.Fatalf("缺少重复标记: %q", view)
	}
	// 重复项不可切换。
	for i := range m.installed {
		if m.installed[i].Duplicate {
			m.cursor = i
			m, _ = updatePackManager(t, m, key(tea.KeyEnter))
			if !strings.Contains(m.notice, "重名") {
				t.Fatalf("重复项切换提示 = %q", m.notice)
			}
			break
		}
	}
}

// TestPackManagerWideAndNarrowLayout 锁定 40 列不越界与窄屏两行渲染。
func TestPackManagerWideAndNarrowLayout(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	writePackFields(t, packsDir, "long", map[string]any{
		"display": "一个名字非常非常非常长的附加包",
		"summary": "这是一段很长很长很长很长的用途说明文字，用来测试窄屏截断",
	})
	m := newTestPackManager(t, packsDir, t.TempDir(), nil, nil)
	for _, width := range []int{40, 60, 80} {
		m.width, m.height = width, 12
		lines := strings.Split(plain(m.View()), "\n")
		if len(lines) != 12 {
			t.Fatalf("width=%d 行数 = %d", width, len(lines))
		}
		for i, line := range lines {
			if ui.Width(line) > width {
				t.Fatalf("width=%d 第 %d 行超宽: %q", width, i, line)
			}
		}
	}
	// 40 列下 summary 最多 38 列。
	m.width, m.height = 40, 12
	rows := m.itemRows(m.installed[0], 40)
	if rows[1] != "" && ui.Width(strings.TrimPrefix(rows[1], "  ")) > 38 {
		t.Fatalf("40 列 summary 超过 38 列: %q", rows[1])
	}
}

// TestPackManagerHints 锁定底栏文案（PN-03/PN-04/确认框）。
func TestPackManagerHints(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	writePackFields(t, packsDir, "a", map[string]any{"display": "A"})
	m := newTestPackManager(t, packsDir, t.TempDir(), nil, nil)
	hints := m.Hints()
	if len(hints) != 4 || hints[2].Keys != "d" {
		t.Fatalf("正常底栏提示错误: %#v", hints)
	}
	m, _ = updatePackManager(t, m, key(tea.KeyRunes, 'd'))
	if len(m.Hints()) != 3 || m.Hints()[0].Keys != "←→" {
		t.Fatalf("确认框底栏提示错误: %#v", m.Hints())
	}
}

// TestDpkgInspectSource 覆盖 `dpkg -S <dir>` 解析与 dpkg 缺失降级。
func TestDpkgInspectSource(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		output   string
		err      error
		wantKind string
		wantDeb  string
	}{
		{name: "deb", output: "trux-toolbox-plugin-x: /path/to/pack\n", wantKind: packManagerSourceDeb, wantDeb: "trux-toolbox-plugin-x"},
		{name: "无输出", output: "", wantKind: ""},
		{name: "命令失败", output: "dpkg: not found", err: errors.New("exit 1"), wantKind: ""},
		{name: "输出格式异常", output: "not-a-dpkg-line", wantKind: ""},
	}
	for _, tc := range cases {
		inspect := dpkgInspectSource(func(context.Context, string, ...string) (string, error) {
			return tc.output, tc.err
		})
		kind, debName := inspect("/path")
		if kind != tc.wantKind || debName != tc.wantDeb {
			t.Fatalf("%s: got (%q,%q), want (%q,%q)", tc.name, kind, debName, tc.wantKind, tc.wantDeb)
		}
	}
}

// TestPackManagerUnavailableMarker 锁定 PN-02：缺少 requires 的包带 `* ` 与原因。
func TestPackManagerUnavailableMarker(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	writePackFields(t, packsDir, "needy", map[string]any{
		"display":  "缺工具包",
		"requires": []string{"trux-nonexistent-cmd"},
	})
	m := newTestPackManager(t, packsDir, t.TempDir(), nil, nil)
	view := plain(m.View())
	if !strings.Contains(view, "* ") || !strings.Contains(view, packMissingPrefix) {
		t.Fatalf("缺少 requires 的包应有 * 前缀与原因: %q", view)
	}
	if !strings.Contains(view, "trux-nonexistent-cmd") {
		t.Fatalf("缺少的命令名应可见: %q", view)
	}
}

// TestPackManagerDefaultInspectSourceUsesDpkg 验证默认来源判定走 `dpkg -S <dir>`。
func TestPackManagerDefaultInspectSourceUsesDpkg(t *testing.T) {
	t.Parallel()
	packsDir := t.TempDir()
	packDir := writePackFields(t, packsDir, "debpack", map[string]any{"display": "deb 包"})
	var gotName string
	var gotArgs []string
	run := func(_ context.Context, name string, args ...string) (string, error) {
		gotName, gotArgs = name, append([]string(nil), args...)
		return "trux-toolbox-plugin-debpack: " + packDir + "\n", nil
	}
	m := newPackManager(packManagerOptions{
		PacksDir:   packsDir,
		ConfigDir:  t.TempDir(),
		LookPath:   func(name string) (string, error) { return name, nil },
		RunCommand: run,
	})
	if gotName != "dpkg" || len(gotArgs) != 2 || gotArgs[0] != "-S" || gotArgs[1] != packDir {
		t.Fatalf("默认来源判定命令错误: %q %v", gotName, gotArgs)
	}
	if view := plain(m.View()); !strings.Contains(view, packManagerSourceDeb) {
		t.Fatalf("dpkg -S 命中时应显示 deb 来源: %q", view)
	}
}

// TestDefaultPackCommandResolvesAbsolutePath 锁定外部命令经 LookPath 解析绝对路径。
func TestDefaultPackCommandResolvesAbsolutePath(t *testing.T) {
	t.Parallel()
	run := defaultPackCommand(func(name string) (string, error) {
		if name != "sh" {
			return "", errors.New("unexpected name")
		}
		return "/bin/sh", nil
	})
	output, err := run(context.Background(), "sh", "-c", "printf hi")
	if err != nil || strings.TrimSpace(output) != "hi" {
		t.Fatalf("defaultPackCommand = %q / %v", output, err)
	}
	bad := defaultPackCommand(func(string) (string, error) { return "", errors.New("not found") })
	if _, err := bad(context.Background(), "dpkg", "-S", "/x"); err == nil {
		t.Fatal("LookPath 失败时应返回错误")
	}
}

// TestRootPackManagerToggleRefreshesMenu 锁定 PN-05：启停后返回主菜单入口立即变化。
func TestRootPackManagerToggleRefreshesMenu(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.imeHint = false
	dir := t.TempDir()
	writePackFields(t, dir, "hello", map[string]any{"display": "示例包", "extra_menu": true})
	m.packsDir = dir
	m.refreshPacks()
	if m.menu.count() != 5 {
		t.Fatalf("启用时一级条目数 = %d, 期望 5", m.menu.count())
	}

	m = openModule(t, m, modulePackManager)
	manager, ok := m.module.(*packManagerModel)
	if !ok {
		t.Fatalf("附加包管理模块类型 = %T", m.module)
	}
	updated, _ := manager.Update(key(tea.KeyEnter))
	m.module = updated.(*packManagerModel)
	if state, _ := loadPackState(m.configDir); !state["hello"] {
		t.Fatalf("附加包管理 Enter 未写入停用状态: %#v", state)
	}

	m, _ = update(t, m, ui.BackToMenuMsg{})
	if m.menu.count() != 4 {
		t.Fatalf("返回主菜单后停用包入口应消失，一级条目数 = %d", m.menu.count())
	}
}
