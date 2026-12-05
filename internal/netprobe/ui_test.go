// ui_test.go 校验两个模块的 View 尺寸约束、自定义输入框展开与 Esc 契约。
package netprobe

import (
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// ansiPattern 用于从渲染结果里去掉 lipgloss 样式序列再测显示宽度。
var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

// stripANSI 去掉 ANSI 样式序列。
func stripANSI(text string) string {
	return ansiPattern.ReplaceAllString(text, "")
}

// assertViewFits 断言 View 行数不超过 height、每行显示宽度不超过 width。
func assertViewFits(t *testing.T, view string, width, height int) {
	t.Helper()
	lines := strings.Split(view, "\n")
	if len(lines) > height {
		t.Errorf("View 行数 = %d, 超过 height=%d", len(lines), height)
	}
	for index, line := range lines {
		if got := ui.Width(stripANSI(line)); got > width {
			t.Errorf("第 %d 行宽度 = %d, 超过 width=%d: %q", index+1, got, width, stripANSI(line))
		}
	}
}

// TestPingViewModelFits 验证窄屏与常规尺寸都不溢出。
func TestPingViewModelFits(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {80, 24}, {20, 6}} {
		model := NewPing(Options{})
		updated, _ := model.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertViewFits(t, updated.View(), size[0], size[1])
	}
}

// TestDNSViewModelFits 验证窄屏与常规尺寸都不溢出。
func TestDNSViewModelFits(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {80, 24}, {20, 6}} {
		model := NewDNS(Options{})
		updated, _ := model.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertViewFits(t, updated.View(), size[0], size[1])
	}
}

// TestPingCustomPortExpands 验证端口选「自定义」时展开第二输入框（对齐 K-ND-02 的同构做法）。
func TestPingCustomPortExpands(t *testing.T) {
	model := NewPing(Options{})
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model = updated.(*PingModel)
	if strings.Contains(model.View(), labelPortCustom) {
		t.Fatal("默认端口下不应出现自定义端口输入框")
	}
	model.portIdx = len(pingPorts) - 1
	if !strings.Contains(model.View(), labelPortCustom) {
		t.Error("端口选自定义后应展开自定义端口输入框")
	}
}

// TestDNSCustomServerExpands 验证服务器选「自定义」时展开第二输入框（K-ND-02）。
func TestDNSCustomServerExpands(t *testing.T) {
	model := NewDNS(Options{})
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model = updated.(*DNSModel)
	if strings.Contains(model.View(), labelCustomServer) {
		t.Fatal("默认服务器下不应出现自定义服务器输入框")
	}
	model.serverIdx = len(dnsServerKinds) - 1
	if !strings.Contains(model.View(), labelCustomServer) {
		t.Error("服务器选自定义后应展开自定义服务器输入框")
	}
}

// TestModulesEscBackToMenu 验证 Esc 返回 ui.BackToMenuMsg（模块契约）。
func TestModulesEscBackToMenu(t *testing.T) {
	ping := NewPing(Options{})
	// 焦点默认在输入框：先 blur，再按 Esc 才返回主菜单（K-G）。
	ping.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, cmd := ping.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("Ping 按 Esc 未返回命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Error("Ping Esc 未返回 ui.BackToMenuMsg")
	}

	dns := NewDNS(Options{})
	dns.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, cmd = dns.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("DNS 按 Esc 未返回命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Error("DNS Esc 未返回 ui.BackToMenuMsg")
	}
}

// TestNetworkEscBlursInput 验证输入框焦点下 Esc 先退出输入态，不直接回主菜单（K-G）。
func TestNetworkEscBlursInput(t *testing.T) {
	ping := NewPing(Options{})
	updated, cmd := ping.Update(tea.KeyMsg{Type: tea.KeyEsc})
	ping = updated.(*PingModel)
	if cmd != nil {
		t.Fatal("Ping 输入态 Esc 不应返回主菜单命令")
	}
	if !ping.focusOnOption() {
		t.Fatalf("Ping 输入态 Esc 后焦点应移到选项区，实际 focus=%d", ping.focus)
	}
	_, cmd = ping.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("Ping 选项区 Esc 应返回主菜单命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Error("Ping 选项区 Esc 未返回 ui.BackToMenuMsg")
	}

	dns := NewDNS(Options{})
	_, cmd = dns.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil {
		t.Fatal("DNS 输入态 Esc 不应返回主菜单命令")
	}
	if !dns.focusOnOption() {
		t.Fatalf("DNS 输入态 Esc 后焦点应移到选项区，实际 focus=%d", dns.focus)
	}
	_, cmd = dns.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("DNS 选项区 Esc 应返回主菜单命令")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Error("DNS 选项区 Esc 未返回 ui.BackToMenuMsg")
	}
}

// TestPingEnterWithoutHost 验证空主机不启动探测、给出提示。
func TestPingEnterWithoutHost(t *testing.T) {
	model := NewPing(Options{})
	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(*PingModel)
	if cmd != nil {
		t.Error("空主机按 Enter 不应启动后台任务")
	}
	if model.notice != msgPingNeedHost {
		t.Errorf("notice = %q, 期望 %q", model.notice, msgPingNeedHost)
	}
	if !strings.Contains(model.View(), msgPingNeedHost) {
		t.Error("提示应显示在结果区")
	}
}

// TestDNSTypeCycle 验证记录类型随 Enter 循环切换。
func TestDNSTypeCycle(t *testing.T) {
	model := NewDNS(Options{})
	model.focus = dnsFocusType
	for i := 1; i <= len(dnsRecordTypes); i++ {
		updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
		model = updated.(*DNSModel)
		want := i % len(dnsRecordTypes)
		if model.typeIdx != want {
			t.Fatalf("第 %d 次 Enter 后 typeIdx = %d, 期望 %d", i, model.typeIdx, want)
		}
	}
}
