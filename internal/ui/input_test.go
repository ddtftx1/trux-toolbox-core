// input_test.go 覆盖单行输入组件：输入、粘贴、编辑、提交与横向滚动。
package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func keyRunes(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestInputTypingAndPaste(t *testing.T) {
	t.Parallel()
	var in Input
	in.Update(keyRunes("abc"))
	if in.Value() != "abc" || in.Cursor() != 3 {
		t.Fatalf("输入后 = %q cursor=%d", in.Value(), in.Cursor())
	}
	in.Update(tea.KeyMsg{Type: tea.KeyLeft})
	in.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if in.Cursor() != 1 {
		t.Fatalf("左移两次 cursor=%d", in.Cursor())
	}
	in.Update(keyRunes("中"))
	if in.Value() != "a中bc" || in.Cursor() != 2 {
		t.Fatalf("光标处插入 = %q cursor=%d", in.Value(), in.Cursor())
	}
	// 粘贴一次性插入多字符。
	in.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("XY"), Paste: true})
	if in.Value() != "a中XYbc" {
		t.Fatalf("粘贴后 = %q", in.Value())
	}
	in.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	in.Update(tea.KeyMsg{Type: tea.KeyDelete})
	if in.Value() != "a中Xc" {
		t.Fatalf("退格/删除后 = %q", in.Value())
	}
}

func TestInputHomeEndAndActions(t *testing.T) {
	t.Parallel()
	var in Input
	in.SetValue("hello")
	in.Update(tea.KeyMsg{Type: tea.KeyHome})
	if in.Cursor() != 0 {
		t.Fatalf("Home 后 cursor=%d", in.Cursor())
	}
	in.Update(keyRunes(">"))
	if in.Value() != ">hello" {
		t.Fatalf("行首插入 = %q", in.Value())
	}
	in.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if in.Cursor() != len([]rune(in.Value())) {
		t.Fatalf("End 后 cursor=%d", in.Cursor())
	}
	if got := in.Update(tea.KeyMsg{Type: tea.KeyEnter}); got != InputSubmitted {
		t.Fatalf("Enter 语义 = %v", got)
	}
	if got := in.Update(tea.KeyMsg{Type: tea.KeyEsc}); got != InputCanceled {
		t.Fatalf("Esc 语义 = %v", got)
	}
	if got := in.Update(tea.KeyMsg{Type: tea.KeyTab}); got != InputNone {
		t.Fatalf("Tab 不应有提交语义: %v", got)
	}
}

func TestInputViewWidth(t *testing.T) {
	t.Parallel()
	var in Input
	in.SetValue("这是一段很长很长的中文输入内容abcdef")
	for _, width := range []int{1, 2, 5, 10, 20, 40} {
		got := in.View(width)
		if Width(got) > width {
			t.Fatalf("width=%d 渲染超宽 %d: %q", width, Width(got), got)
		}
	}

	var empty Input
	placeholder := empty.ViewWithPlaceholder(10, "请输入路径")
	if !strings.Contains(placeholder, cursorMark) {
		t.Fatalf("占位文案必须保留光标: %q", placeholder)
	}
	if got := Width(stripSGR(placeholder)); got > 10 {
		t.Fatalf("width=10 占位文案可见宽度 %d 超限: %q", got, placeholder)
	}
}

func TestInputLine(t *testing.T) {
	t.Parallel()
	var in Input
	in.SetValue("abc")
	got := InputLine("路径", in, 20)
	if Width(got) > 20 {
		t.Fatalf("InputLine 超宽: %q", got)
	}
	if got != "路径 abc▏" {
		t.Fatalf("InputLine = %q", got)
	}
}

// TestInputPasteFiltersControlChars 粘贴多行/带制表符/ANSI 的文本必须净化，
// 单行输入框不得渲染出换行（SPEC U-03）。
func TestInputPasteFiltersControlChars(t *testing.T) {
	t.Parallel()
	var in Input
	in.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("第一行\r\n第二行\tTab\x1b[31m"), Paste: true})
	if strings.ContainsAny(in.Value(), "\r\n\t\x1b") {
		t.Fatalf("粘贴后仍含控制字符: %q", in.Value())
	}
	if got := in.View(20); strings.Contains(got, "\n") {
		t.Fatalf("View 含换行，会破坏内容区行数: %q", got)
	}
	// 多行粘贴按 Sanitize 规则变为空格，ANSI 起始符被丢弃。
	if want := "第一行  第二行 Tab[31m"; in.Value() != want {
		t.Fatalf("粘贴净化 = %q, 期望 %q", in.Value(), want)
	}

	var set Input
	set.SetValue("a\nb")
	if set.Value() != "a b" {
		t.Fatalf("SetValue 未净化: %q", set.Value())
	}
}

// TestInputViewLongInput 锁定 O(n) 横向滚动：1000 字符输入渲染必须快且正确。
func TestInputViewLongInput(t *testing.T) {
	t.Parallel()
	var in Input
	in.SetValue(strings.Repeat("a", 1000))
	const width = 40
	// 光标在末尾：窗口应为末 39 个字符 + 光标，可见宽度恰好 40。
	got := in.View(width)
	if w := Width(got); w != width {
		t.Fatalf("宽 %d, 期望 %d: %q", w, width, got)
	}
	if !strings.HasSuffix(got, cursorMark) {
		t.Fatalf("光标应可见: %q", got)
	}
	if len([]rune(got)) != width {
		t.Fatalf("可见 rune 数 = %d, 期望 %d", len([]rune(got)), width)
	}
	// 光标在中间：仍应恰好占满 width 且含光标。
	in.Update(tea.KeyMsg{Type: tea.KeyHome})
	for i := 0; i < 500; i++ {
		in.Update(tea.KeyMsg{Type: tea.KeyRight})
	}
	got = in.View(width)
	if w := Width(got); w != width {
		t.Fatalf("中间光标宽 %d, 期望 %d", w, width)
	}
	if !strings.Contains(got, cursorMark) {
		t.Fatalf("中间光标不可见: %q", got)
	}

	start := time.Now()
	for i := 0; i < 100; i++ {
		_ = in.View(width)
	}
	per := time.Since(start) / 100
	if per > 5*time.Millisecond {
		t.Fatalf("1000 字符单次 View 平均 %v，疑似退化为 O(n²)", per)
	}
}

// TestInputPlaceholderFaintCursor 锁定 BUG-014 / SPEC U-04a：
// 空输入时 placeholder 用 Faint 且保留光标，40 列不越界/不折行，输入后恢复正常。
func TestInputPlaceholderFaintCursor(t *testing.T) {
	forceANSI256(t)
	const width = 40
	const hint = "https://example.com/file.bin"
	var in Input
	got := in.ViewWithPlaceholder(width, hint)
	if strings.Contains(got, "\n") {
		t.Fatalf("占位文案折行: %q", got)
	}
	visible := stripSGR(got)
	if !strings.HasPrefix(visible, cursorMark) {
		t.Fatalf("光标应可见且在输入位置: %q", visible)
	}
	if !strings.Contains(visible, hint) {
		t.Fatalf("40 列应能完整显示占位文案: %q", visible)
	}
	if got == visible {
		t.Fatalf("占位文案应带 Faint 着色: %q", got)
	}
	if !strings.Contains(got, FaintText(hint)) {
		t.Fatalf("占位文案未使用 ui.FaintText: %q", got)
	}
	if w := Width(visible); w > width {
		t.Fatalf("width=%d 可见宽度 %d 超限: %q", width, w, visible)
	}

	// 占位文案超长时使用 width-1 列（扣掉光标），可见宽度恰好 width。
	var longPlaceholder Input
	wide := longPlaceholder.ViewWithPlaceholder(width, strings.Repeat("中", width))
	if w := Width(stripSGR(wide)); w != width {
		t.Fatalf("超长占位文案可见宽度 = %d, want %d: %q", w, width, wide)
	}
	if !strings.Contains(stripSGR(wide), "…") {
		t.Fatalf("超长占位文案应省略号截断: %q", wide)
	}

	// 极窄宽度：只要 width>=1 就必须保留光标且不超宽。
	for _, w := range []int{1, 2, 5, 12, 39, 41} {
		got := in.ViewWithPlaceholder(w, strings.Repeat("中", 30))
		visible := stripSGR(got)
		if !strings.Contains(visible, cursorMark) {
			t.Fatalf("width=%d 光标不可见: %q", w, visible)
		}
		if got := Width(visible); got > w {
			t.Fatalf("width=%d 可见宽度 %d 超限: %q", w, got, visible)
		}
	}

	// 有输入后恢复普通 View：不再显示占位文案。
	in.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("abc"), Paste: true})
	after := in.ViewWithPlaceholder(width, hint)
	if after != in.View(width) {
		t.Fatalf("有输入时应与 View 一致: %q vs %q", after, in.View(width))
	}
	if strings.Contains(after, hint) {
		t.Fatalf("有输入后不应再显示占位文案: %q", after)
	}

	// width<=0 安全返回空串。
	if got := (Input{}).ViewWithPlaceholder(0, hint); got != "" {
		t.Fatalf("width=0 应返回空串，得到 %q", got)
	}
	// 空 placeholder 与 View 一致（不显示光标以外内容）。
	if got := (Input{}).ViewWithPlaceholder(width, ""); got != (Input{}).View(width) {
		t.Fatalf("空 placeholder 应与 View 一致: %q", got)
	}
}

// TestInputPlaceholderNoANSIInPlainProfile 非彩色环境下占位文案不得注入 ANSI
// （离屏测试默认 Ascii profile；与强制颜色环境的行为区分开）。
func TestInputPlaceholderNoANSIInPlainProfile(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })

	var in Input
	got := in.ViewWithPlaceholder(20, "请输入路径")
	if strings.Contains(got, "\x1b") {
		t.Fatalf("Ascii profile 下不应含 ANSI: %q", got)
	}
	if !strings.Contains(got, cursorMark) {
		t.Fatalf("占位文案必须保留光标: %q", got)
	}
	if w := Width(got); w > 20 {
		t.Fatalf("可见宽度 %d 超限: %q", w, got)
	}
}
