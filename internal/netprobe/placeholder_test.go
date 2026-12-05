// placeholder_test.go 覆盖 SPEC U-04a：网络模块输入框占位文案必须 Faint、
// 保留光标、40 列窄屏不越界，且输入后占位文案消失。
package netprobe

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// faintSGR 是 ui.FaintText 在 256 色下输出的 SGR（2 = faint）。
const faintSGR = "\x1b[2m"

// forceANSI256ForPlaceholder 让 lipgloss 在测试进程里按真机 256 色渲染，
// 否则离屏环境为 Ascii，Faint 不会产生 ANSI，无法断言「占位文案 Faint」。
func forceANSI256ForPlaceholder(t *testing.T) {
	t.Helper()
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
}

// TestInputLinePlaceholderFaintCursor 验证占位行含 Faint、保留光标且 40 列不越界。
func TestInputLinePlaceholderFaintCursor(t *testing.T) {
	forceANSI256ForPlaceholder(t)
	const width = 40
	labelWidth := labelsWidth(labelPingHost)

	for _, focused := range []bool{true, false} {
		var input ui.Input
		line := inputLine(labelPingHost, input, focused, placeholderPingHost, labelWidth, width)
		visible := stripANSI(line)
		if ui.Width(visible) > width {
			t.Fatalf("focused=%v：占位行显示宽度 %d 超过 40：%q", focused, ui.Width(visible), visible)
		}
		if !strings.Contains(visible, placeholderPingHost) {
			t.Fatalf("focused=%v：40 列应完整显示占位文案，实际 %q", focused, visible)
		}
		if !strings.Contains(visible, "▏") {
			t.Fatalf("focused=%v：占位文案必须保留光标，实际 %q", focused, visible)
		}
		if !strings.Contains(line, faintSGR) {
			t.Fatalf("focused=%v：占位文案应使用 Faint 样式，实际 %q", focused, line)
		}
		if !strings.Contains(line, ui.FaintText(placeholderPingHost)) {
			t.Fatalf("focused=%v：占位文案应整体套 ui.FaintText，实际 %q", focused, line)
		}
	}
}

// TestInputLinePlaceholderTruncatedAt40 验证长占位文案在 40 列内先截断后着色、不越界。
func TestInputLinePlaceholderTruncatedAt40(t *testing.T) {
	forceANSI256ForPlaceholder(t)
	const width = 40
	labelWidth := labelsWidth(labelCustomServer, labelDNSHost, labelRecordType, labelServer, labelTransport)
	var input ui.Input
	line := inputLine(labelCustomServer, input, false, placeholderCustomServe, labelWidth, width)
	visible := stripANSI(line)
	if ui.Width(visible) > width {
		t.Fatalf("长占位行显示宽度 %d 超过 40：%q", ui.Width(visible), visible)
	}
	if !strings.Contains(visible, "…") {
		t.Fatalf("40 列放不下完整占位文案时应截断显示省略号：%q", visible)
	}
	if !strings.Contains(line, faintSGR) {
		t.Fatalf("截断后的占位文案仍应 Faint：%q", line)
	}
	if strings.Contains(visible, "\x1b") {
		t.Fatalf("截断不得破坏 ANSI 序列：%q", line)
	}
	// 更窄的宽度也必须不折行、不越界。
	for _, narrow := range []int{10, 12, 20, 28} {
		narrowLine := inputLine(labelCustomServer, input, false, placeholderCustomServe, labelWidth, narrow)
		if got := ui.Width(stripANSI(narrowLine)); got > narrow {
			t.Fatalf("width=%d：显示宽度 %d 越界：%q", narrow, got, stripANSI(narrowLine))
		}
		if strings.Contains(stripANSI(narrowLine), "\n") {
			t.Fatalf("width=%d：占位行不得折行：%q", narrow, narrowLine)
		}
	}
}

// TestInputLinePlaceholderDisappearsAfterInput 验证输入内容后占位文案消失且不再 Faint。
func TestInputLinePlaceholderDisappearsAfterInput(t *testing.T) {
	forceANSI256ForPlaceholder(t)
	var input ui.Input
	input.SetText("1.1.1.1")
	line := inputLine(labelPingHost, input, true, placeholderPingHost, labelsWidth(labelPingHost), 40)
	visible := stripANSI(line)
	if strings.Contains(visible, placeholderPingHost) {
		t.Fatalf("输入后占位文案应消失，实际 %q", visible)
	}
	if !strings.Contains(visible, "1.1.1.1") {
		t.Fatalf("输入内容应显示，实际 %q", visible)
	}
	if strings.Contains(line, faintSGR) {
		t.Fatalf("输入后不应再渲染 Faint 占位文案：%q", line)
	}
	if ui.Width(visible) > 40 {
		t.Fatalf("输入行宽度 %d 超过 40：%q", ui.Width(visible), visible)
	}
}

// TestPingDNSViewPlaceholderAt40 验证两个模块 40 列 View：占位 Faint+光标且不越界。
func TestPingDNSViewPlaceholderAt40(t *testing.T) {
	forceANSI256ForPlaceholder(t)
	const width, height = 40, 20

	ping := NewPing(Options{})
	updated, _ := ping.Update(tea.WindowSizeMsg{Width: width, Height: height})
	ping = updated.(*PingModel)
	pingView := ping.View()
	assertViewFits(t, pingView, width, height)
	pingVisible := stripANSI(pingView)
	if strings.Contains(pingVisible, "\x1b") {
		t.Fatalf("Ping View 残留 ESC：%q", pingVisible)
	}
	if !strings.Contains(pingVisible, "▏") {
		t.Fatalf("Ping 占位输入框应保留光标：\n%s", pingVisible)
	}
	if !strings.Contains(pingVisible, "example.com") {
		t.Fatalf("Ping 应显示主机占位文案：\n%s", pingVisible)
	}
	if !strings.Contains(pingView, faintSGR) {
		t.Fatalf("Ping 占位文案应为 Faint：\n%q", pingView)
	}
	// 输入后占位消失。
	ping.host.SetText("1.1.1.1")
	pingTyped := stripANSI(ping.View())
	if strings.Contains(pingTyped, placeholderPingHost) {
		t.Fatalf("Ping 输入后占位文案应消失：\n%s", pingTyped)
	}
	if !strings.Contains(pingTyped, "1.1.1.1") {
		t.Fatalf("Ping 输入内容应显示：\n%s", pingTyped)
	}

	dns := NewDNS(Options{})
	updated, _ = dns.Update(tea.WindowSizeMsg{Width: width, Height: height})
	dns = updated.(*DNSModel)
	dnsView := dns.View()
	assertViewFits(t, dnsView, width, height)
	dnsVisible := stripANSI(dnsView)
	if !strings.Contains(dnsVisible, "▏") || !strings.Contains(dnsVisible, placeholderDNSHost) {
		t.Fatalf("DNS 占位输入框应保留光标并显示占位文案：\n%s", dnsVisible)
	}
	if !strings.Contains(dnsView, faintSGR) {
		t.Fatalf("DNS 占位文案应为 Faint：\n%q", dnsView)
	}

	// 选中「自定义服务器」后，第二个输入框同样 Faint+光标且 40 列安全。
	dns.serverIdx = len(dnsServerKinds) - 1
	customView := dns.View()
	assertViewFits(t, customView, width, height)
	customVisible := stripANSI(customView)
	if !strings.Contains(customVisible, "223.5.5.5") {
		t.Fatalf("自定义服务器占位文案应显示：\n%s", customVisible)
	}
	if !strings.Contains(customView, faintSGR) {
		t.Fatalf("自定义服务器占位文案应为 Faint：\n%q", customView)
	}
}
