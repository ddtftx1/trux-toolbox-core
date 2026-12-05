// about_donate_test.go 覆盖 AB-04 捐赠入口：字段条件插入/值列、子菜单、
// url/text/image/qr 动作与缺失 termux-api 降级。
package app

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// writeDonateConfig 在 dir 下写 donate.json。
func writeDonateConfig(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "donate.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// newDonateAbout 构造带捐赠配置的关于页。
func newDonateAbout(t *testing.T, homeDir, shareDir, config string) *aboutModel {
	t.Helper()
	if config != "" {
		writeDonateConfig(t, shareDir, config)
	}
	m := newAboutModel("0.1.0", nil, homeDir, shareDir)
	m.width, m.height = 80, 24
	return m
}

// donateFieldIndex 返回「捐赠」字段下标（不存在返回 -1）。
func donateFieldIndex(m *aboutModel) int {
	for i, label := range m.fieldLabels() {
		if label == aboutFieldDonate {
			return i
		}
	}
	return -1
}

// openDonationSubmenu 选中「捐赠」并 Enter 进入子菜单。
func openDonationSubmenu(t *testing.T, m *aboutModel) *aboutModel {
	t.Helper()
	index := donateFieldIndex(m)
	if index < 0 {
		t.Fatal("关于页没有「捐赠」字段")
	}
	m.cursor = index
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*aboutModel)
	if !next.donateSub {
		t.Fatal("Enter 捐赠字段应进入子菜单")
	}
	return next
}

// TestAboutDonateFieldValues 锁定 AB-04 字段位置与 0/1/2 渠道值列。
func TestAboutDonateFieldValues(t *testing.T) {
	t.Parallel()
	base := []string{
		aboutFieldProject, aboutFieldVersion, aboutFieldAuthor, aboutFieldHomepage,
		aboutFieldEmail, aboutFieldLicense, aboutFieldComponents,
	}

	// 0 渠道：不插入捐赠行。
	empty := newDonateAbout(t, t.TempDir(), t.TempDir(), "")
	labels := empty.fieldLabels()
	if len(labels) != len(base)+1 || labels[len(labels)-1] != aboutFieldThanks {
		t.Fatalf("无配置时字段 = %v", labels)
	}
	if donateFieldIndex(empty) >= 0 {
		t.Fatal("无配置时不应出现捐赠行")
	}

	// 1 渠道：值=渠道名，位置在第三方组件之后、致谢之前。
	one := newDonateAbout(t, t.TempDir(), t.TempDir(), `{"channels":[{"name":"微信赞赏码","type":"text","value":"hi"}]}`)
	labels = one.fieldLabels()
	if len(labels) != len(base)+2 {
		t.Fatalf("1 渠道字段数 = %d: %v", len(labels), labels)
	}
	if labels[len(base)] != aboutFieldDonate || labels[len(base)+1] != aboutFieldThanks {
		t.Fatalf("捐赠行位置错误: %v", labels)
	}
	if got := one.fields()[len(base)].value(); got != "微信赞赏码" {
		t.Fatalf("单渠道值 = %q, 期望 微信赞赏码", got)
	}

	// 2 渠道：值=`2 个渠道 >`。
	two := newDonateAbout(t, t.TempDir(), t.TempDir(), `{"channels":[
		{"name":"A","type":"text","value":"a"},
		{"name":"B","type":"url","value":"https://example.com"}]}`)
	if got := two.fields()[len(base)].value(); got != "2 个渠道 >" {
		t.Fatalf("多渠道值 = %q, 期望 2 个渠道 >", got)
	}
}

// TestAboutDonateHomeOverridesShare 锁定用户配置覆盖内置配置（AB-04）。
func TestAboutDonateHomeOverridesShare(t *testing.T) {
	t.Parallel()
	homeDir := t.TempDir()
	shareDir := t.TempDir()
	writeDonateConfig(t, shareDir, `{"channels":[{"name":"内置","type":"text","value":"s"}]}`)
	writeDonateConfig(t, filepath.Join(homeDir, ".config", "trux-toolbox"),
		`{"channels":[{"name":"用户","type":"text","value":"h"}]}`)
	m := newAboutModel("0.1.0", nil, homeDir, shareDir)
	index := donateFieldIndex(m)
	if index < 0 || m.fields()[index].value() != "用户" {
		t.Fatalf("用户配置未覆盖内置: %#v", m.donateChannels)
	}
}

// TestAboutDonateBadJSONHidden 锁定坏配置不显示捐赠行且不报错。
func TestAboutDonateBadJSONHidden(t *testing.T) {
	t.Parallel()
	m := newDonateAbout(t, t.TempDir(), t.TempDir(), `{not json`)
	if donateFieldIndex(m) >= 0 {
		t.Fatal("坏配置不应显示捐赠行")
	}
	if m.alert != "" {
		t.Fatalf("坏配置不应弹 alert: %q", m.alert)
	}
}

// TestAboutDonateSubmenu 覆盖 intro/名称+note 渲染与 Esc 返回关于页。
func TestAboutDonateSubmenu(t *testing.T) {
	t.Parallel()
	m := newDonateAbout(t, t.TempDir(), t.TempDir(), `{
		"intro":"如果这个工具帮到了你，可以请我喝瓶可乐。",
		"channels":[
			{"name":"微信","type":"text","value":"a","note":"复制口令"},
			{"name":"支付宝","type":"url","value":"https://example.com","note":"打开链接"}
		]}`)
	m = openDonationSubmenu(t, m)

	if got := m.Context(); got != aboutDonateContext {
		t.Fatalf("捐赠子菜单上下文 = %q, 期望 %q", got, aboutDonateContext)
	}
	view := plain(m.View())
	for _, want := range []string{"如果这个工具帮到了你", "微信", "复制口令", "支付宝", "打开链接"} {
		if !strings.Contains(view, want) {
			t.Fatalf("捐赠子菜单缺少 %q: %q", want, view)
		}
	}
	hints := m.Hints()
	if len(hints) != 3 || hints[1].Desc != "执行" {
		t.Fatalf("捐赠子菜单底栏提示错误: %#v", hints)
	}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next := updated.(*aboutModel)
	if next.donateSub {
		t.Fatal("Esc 应退出捐赠子菜单")
	}
	if cmd != nil {
		t.Fatalf("Esc 退出子菜单不应返回主菜单命令: %v", cmd)
	}
	if got := next.Context(); got != menuAbout {
		t.Fatalf("返回关于页后上下文 = %q", got)
	}
}

// TestAboutDonateURLAction 锁定 url → termux-open-url <value>（fake runner 校验 argv）。
func TestAboutDonateURLAction(t *testing.T) {
	m := newDonateAbout(t, t.TempDir(), t.TempDir(),
		`{"channels":[{"name":"链接","type":"url","value":"https://example.com/donate"}]}`)
	m = openDonationSubmenu(t, m)
	m.lookPath = func(name string) (string, error) { return "/fake/" + name, nil }

	var gotPath string
	var gotArgs []string
	orig := aboutNewCommand
	t.Cleanup(func() { aboutNewCommand = orig })
	aboutNewCommand = func(_ context.Context, path string, args ...string) *exec.Cmd {
		gotPath, gotArgs = path, append([]string(nil), args...)
		return exec.Command("true")
	}
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = updated.(*aboutModel)
	if gotPath != "/fake/termux-open-url" {
		t.Fatalf("url 动作 binary = %q", gotPath)
	}
	if len(gotArgs) != 1 || gotArgs[0] != "https://example.com/donate" {
		t.Fatalf("url 动作 argv = %#v", gotArgs)
	}
}

// TestAboutDonateTextAction 锁定 text → termux-clipboard-set（stdin）与成功反馈。
func TestAboutDonateTextAction(t *testing.T) {
	m := newDonateAbout(t, t.TempDir(), t.TempDir(),
		`{"channels":[{"name":"口令","type":"text","value":"donate-text-value"}]}`)
	m = openDonationSubmenu(t, m)
	m.lookPath = func(name string) (string, error) { return "/fake/" + name, nil }

	var gotPath, gotStdin string
	orig := aboutRunCommand
	t.Cleanup(func() { aboutRunCommand = orig })
	aboutRunCommand = func(_ context.Context, path string, stdin io.Reader) error {
		gotPath = path
		if stdin != nil {
			data, _ := io.ReadAll(stdin)
			gotStdin = string(data)
		}
		return nil
	}
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(*aboutModel)
	if cmd == nil {
		t.Fatal("text 动作应返回执行命令")
	}
	msg, ok := cmd().(aboutDoneMsg)
	if !ok {
		t.Fatal("text 动作命令应返回 aboutDoneMsg")
	}
	if gotPath != "/fake/termux-clipboard-set" || gotStdin != "donate-text-value" {
		t.Fatalf("text 动作 = %q / %q", gotPath, gotStdin)
	}
	updated, _ = m.Update(msg)
	m = updated.(*aboutModel)
	if m.feedback != aboutDonateCopied {
		t.Fatalf("复制成功反馈 = %q, 期望 %q", m.feedback, aboutDonateCopied)
	}
	if hints := m.Hints(); len(hints) == 0 || !strings.Contains(hints[0].Desc, aboutDonateCopied) {
		t.Fatalf("底栏应显示复制反馈: %#v", m.Hints())
	}
}

// TestAboutDonateImageAction 锁定 image → termux-open <解析后的绝对路径>。
func TestAboutDonateImageAction(t *testing.T) {
	homeDir := t.TempDir()
	shareDir := t.TempDir()
	imagePath := filepath.Join(shareDir, "qr.png")
	if err := os.WriteFile(imagePath, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newDonateAbout(t, homeDir, shareDir,
		`{"channels":[{"name":"图","type":"image","value":"builtin:qr.png"}]}`)
	m = openDonationSubmenu(t, m)
	m.lookPath = func(name string) (string, error) { return "/fake/" + name, nil }

	var gotPath string
	var gotArgs []string
	orig := aboutNewCommand
	t.Cleanup(func() { aboutNewCommand = orig })
	aboutNewCommand = func(_ context.Context, path string, args ...string) *exec.Cmd {
		gotPath, gotArgs = path, append([]string(nil), args...)
		return exec.Command("true")
	}
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = updated.(*aboutModel)
	if gotPath != "/fake/termux-open" {
		t.Fatalf("image 动作 binary = %q", gotPath)
	}
	if len(gotArgs) != 1 || gotArgs[0] != imagePath {
		t.Fatalf("image 动作 argv = %#v, 期望 %q", gotArgs, imagePath)
	}
}

// TestAboutDonateMissingTermuxAPI 锁定缺失 termux-api 复用全屏提示（A-11）。
func TestAboutDonateMissingTermuxAPI(t *testing.T) {
	t.Parallel()
	m := newDonateAbout(t, t.TempDir(), t.TempDir(),
		`{"channels":[{"name":"链接","type":"url","value":"https://example.com"}]}`)
	m = openDonationSubmenu(t, m)
	m.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*aboutModel)
	for _, want := range []string{aboutMissingOpenURL, aboutInstallAPI, "https://example.com"} {
		if !strings.Contains(next.alert, want) {
			t.Fatalf("缺 termux-api 提示缺少 %q: %q", want, next.alert)
		}
	}
}

// TestAboutDonateQRRender 锁定 qr 在终端内渲染（含扫码提示）。
func TestAboutDonateQRRender(t *testing.T) {
	t.Parallel()
	m := newDonateAbout(t, t.TempDir(), t.TempDir(),
		`{"channels":[{"name":"二维码","type":"qr","value":"wxp://f2f0K3vmer28NF-_9cz0wK5UGDLGjk_Lydimm_16d0SWPIE"}]}`)
	m = openDonationSubmenu(t, m)
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*aboutModel)
	if cmd != nil {
		t.Fatalf("qr 不应调用外部命令: %v", cmd)
	}
	if !next.donateQR {
		t.Fatalf("qr 渠道应进入渲染视图: notice=%q", next.donateNotice)
	}
	view := plain(next.View())
	if !strings.Contains(view, "█") && !strings.Contains(view, "▀") && !strings.Contains(view, "▄") {
		t.Fatalf("二维码视图缺少半块字符: %q", view)
	}
	if !strings.Contains(view, aboutDonateScanHint) {
		t.Fatalf("二维码视图缺少扫码提示: %q", view)
	}
	// Esc 从二维码回到捐赠子菜单。
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next = updated.(*aboutModel)
	if next.donateQR || !next.donateSub {
		t.Fatalf("Esc 应从二维码回到捐赠子菜单: qr=%v sub=%v", next.donateQR, next.donateSub)
	}
}

// TestAboutDonateQRNarrowAndTooLong 锁定终端过窄提示与超长回退原文。
func TestAboutDonateQRNarrowAndTooLong(t *testing.T) {
	t.Parallel()
	// 终端过窄：不渲染，提示终端太窄。
	narrow := newDonateAbout(t, t.TempDir(), t.TempDir(),
		`{"channels":[{"name":"二维码","type":"qr","value":"wxp://f2f0K3vmer28NF-_9cz0wK5UGDLGjk_Lydimm_16d0SWPIE"}]}`)
	narrow = openDonationSubmenu(t, narrow)
	narrow.width = 30
	updated, _ := narrow.Update(tea.KeyMsg{Type: tea.KeyEnter})
	narrow = updated.(*aboutModel)
	if narrow.donateQR {
		t.Fatal("终端过窄不应渲染二维码")
	}
	if !strings.Contains(narrow.donateNotice, "终端太窄") {
		t.Fatalf("过窄提示 = %q", narrow.donateNotice)
	}

	// 超长：RenderQR 返回 ErrQRTooLarge，回退显示 value 原文。
	tooLong := strings.Repeat("TOO-LONG-", 200)
	wide := newDonateAbout(t, t.TempDir(), t.TempDir(),
		`{"channels":[{"name":"二维码","type":"qr","value":"`+tooLong+`"}]}`)
	wide = openDonationSubmenu(t, wide)
	updated, _ = wide.Update(tea.KeyMsg{Type: tea.KeyEnter})
	wide = updated.(*aboutModel)
	if wide.donateQR {
		t.Fatal("超长内容不应渲染二维码")
	}
	if !strings.Contains(wide.donateNotice, aboutDonateFallback) || !strings.Contains(wide.donateNotice, "TOO-LONG-") {
		t.Fatalf("超长回退提示错误: %q", wide.donateNotice)
	}
	if view := plain(wide.View()); !strings.Contains(view, "TOO-LONG-") {
		t.Fatalf("超长回退应显示 value 原文: %q", view)
	}
}
