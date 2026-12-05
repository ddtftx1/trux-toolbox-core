// about_test.go 覆盖关于页字段顺序、组件子菜单与缺失 termux-api 的降级提示（AB-01..AB-03）。
package app

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/about"
)

func newTestAbout(t *testing.T) *aboutModel {
	t.Helper()
	m := newAboutModel("0.1.0", nil, t.TempDir(), t.TempDir())
	m.width, m.height = 80, 24
	return m
}

func TestAboutFieldsOrder(t *testing.T) {
	t.Parallel()
	m := newTestAbout(t)
	want := []string{
		aboutFieldProject, aboutFieldVersion, aboutFieldAuthor, aboutFieldHomepage,
		aboutFieldEmail, aboutFieldLicense, aboutFieldComponents, aboutFieldThanks,
	}
	got := m.fieldLabels()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("字段顺序 = %v, 期望 %v", got, want)
	}
	view := plain(m.View())
	if !strings.Contains(view, about.AppName) || !strings.Contains(view, "v0.1.0") {
		t.Fatalf("关于页缺少项目名/版本: %q", view)
	}
	if !strings.Contains(view, about.Email) || !strings.Contains(view, about.License) {
		t.Fatalf("关于页缺少邮箱/许可证: %q", view)
	}
}

func TestAboutComponentsSubmenu(t *testing.T) {
	t.Parallel()
	m := newTestAbout(t)
	m.cursor = 6
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*aboutModel)
	if !next.sub {
		t.Fatal("Enter 第三方组件应进入子菜单")
	}
	view := plain(next.View())
	if !strings.Contains(view, "bubbletea") {
		t.Fatalf("组件子菜单缺少 bubbletea: %q", view)
	}
	if len(about.Components) != 12 {
		t.Fatalf("第三方组件数 = %d, 期望 12（AB-02）", len(about.Components))
	}
	for _, component := range about.Components {
		if component.Name == "UnRAR" && !strings.Contains(component.Note, "仅解压") {
			t.Fatalf("UnRAR 备注必须含「仅解压」: %#v", component)
		}
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next = updated.(*aboutModel)
	if next.sub {
		t.Fatal("Esc 应退出组件子菜单")
	}
}

func TestAboutMissingClipboardShowsEmail(t *testing.T) {
	t.Parallel()
	m := newTestAbout(t)
	m.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	m.cursor = 4
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*aboutModel)
	if !strings.Contains(next.alert, "termux-clipboard-set") {
		t.Fatalf("缺少剪贴板工具时应提示: %q", next.alert)
	}
	if !strings.Contains(next.alert, about.Email) {
		t.Fatalf("降级提示必须包含完整邮箱: %q", next.alert)
	}
	if !strings.Contains(plain(next.View()), about.Email) {
		t.Fatalf("降级提示应显示在界面上: %q", plain(next.View()))
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*aboutModel)
	if next.alert != "" {
		t.Fatal("Enter 应关闭提示")
	}
}

func TestAboutMissingTermuxOpen(t *testing.T) {
	t.Parallel()
	m := newTestAbout(t)
	m.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	m.cursor = 3
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*aboutModel)
	if !strings.Contains(next.alert, "termux-open") || !strings.Contains(next.alert, about.Homepage) {
		t.Fatalf("缺少 termux-open 时应显示降级提示: %q", next.alert)
	}
}

func TestAboutCopyFeedbackFades(t *testing.T) {
	t.Parallel()
	m := newTestAbout(t)
	updated, _ := m.Update(aboutDoneMsg{kind: "copy"})
	next := updated.(*aboutModel)
	if next.feedback != aboutCopied {
		t.Fatalf("复制成功应显示反馈: %q", next.feedback)
	}
	hints := next.Hints()
	if len(hints) == 0 || !strings.Contains(hints[0].Desc, aboutCopied) {
		t.Fatalf("底栏应显示反馈: %#v", hints)
	}
	updated, _ = next.Update(aboutTickMsg{seq: next.feedbackSeq})
	next = updated.(*aboutModel)
	if next.feedback != "" {
		t.Fatal("3 秒后反馈应清除")
	}
	if len(next.Hints()) != len(aboutHints) {
		t.Fatal("反馈清除后应恢复普通提示")
	}
}

func TestSettingsOnOff(t *testing.T) {
	t.Parallel()
	m := newSettingsModel(t.TempDir(), true)
	m.width, m.height = 40, 10
	if !strings.Contains(plain(m.View()), settingsOn) {
		t.Fatalf("设置屏应显示「开」: %q", plain(m.View()))
	}
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*settingsModel)
	if next.enabled {
		t.Fatal("Enter 应切换为关")
	}
	if !strings.Contains(plain(next.View()), settingsOff) {
		t.Fatalf("设置屏应显示「关」: %q", plain(next.View()))
	}
}
