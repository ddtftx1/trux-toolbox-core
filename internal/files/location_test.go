// location_test.go 覆盖位置屏的未授权存储分支与路径展开（FM-11, ENV E-03）。
package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestLocationUnauthorizedStorage 验证 ~/storage/* 不存在时显示未授权并禁止进入（E-03）。
func TestLocationUnauthorizedStorage(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	// 用一个没有 storage 子目录的临时目录模拟主目录。
	model.home = t.TempDir()
	model.openLocation()
	if model.screen != screenLocation || model.location == nil {
		t.Fatalf("应打开位置屏")
	}
	items := model.location.items
	if len(items) != 5 {
		t.Fatalf("位置项数 = %d, want 5", len(items))
	}
	if !items[0].available {
		t.Fatalf("主目录应可用")
	}
	for _, index := range []int{1, 2, 3} {
		if items[index].available {
			t.Fatalf("~ /storage 项应不可用: %q", items[index].label)
		}
		if items[index].reason != locUnauthorizedReason {
			t.Fatalf("未授权原因 = %q, want %q", items[index].reason, locUnauthorizedReason)
		}
	}
	rows := model.locationRows(80, 20)
	if !strings.Contains(rowsJoined(rows), "未授权存储") {
		t.Fatalf("位置屏应显示未授权存储文案")
	}
	// 不可用项 Enter 只提示、不进入。
	model.location.cursor = 1
	update(model, keyEnter)
	if model.screen != screenLocation {
		t.Fatalf("未授权项 Enter 不应跳转")
	}
	if model.location.notice != locUnauthorizedReason {
		t.Fatalf("未授权项 Enter 应提示原因（裸文案），notice = %q", model.location.notice)
	}
}

// TestLocationAvailableStorage 验证已授权目录可进入。
func TestLocationAvailableStorage(t *testing.T) {
	home := t.TempDir()
	shared := filepath.Join(home, "storage", "shared")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatalf("创建 storage 目录失败: %v", err)
	}
	model := newTestModel(t, t.TempDir())
	model.home = home
	model.openLocation()
	if !model.location.items[1].available {
		t.Fatalf("已存在的 shared 目录应可用")
	}
	model.location.cursor = 1
	update(model, keyEnter)
	if model.screen != screenList {
		t.Fatalf("可用位置 Enter 后应回列表，screen=%v", model.screen)
	}
	if model.dir != shared {
		t.Fatalf("目录 = %q, want %q", model.dir, shared)
	}
}

// TestLocationInputPath 验证路径输入：~ 展开、不存在红字、目录校验（FM-11）。
func TestLocationInputPath(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, "work")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	model := newTestModel(t, t.TempDir())
	model.home = home
	model.openLocation()
	inputIndex := len(model.location.items) - 1
	model.location.cursor = inputIndex
	update(model, keyEnter)
	if model.modal == nil || model.modal.kind != modalInput {
		t.Fatalf("输入路径… 应打开输入框")
	}
	model.modal.input.SetValue("~/work")
	update(model, keyEnter)
	if model.screen != screenList {
		t.Fatalf("合法路径应进入列表，screen=%v", model.screen)
	}
	if model.dir != target {
		t.Fatalf("~ 展开后目录 = %q, want %q", model.dir, target)
	}
	// 不存在的路径：红字且不离开弹窗。
	model.openLocation()
	model.location.cursor = len(model.location.items) - 1
	update(model, keyEnter)
	model.modal.input.SetValue("~/not-exist")
	update(model, keyEnter)
	if model.modal == nil || model.modal.inputErr != noticePathNotExist {
		t.Fatalf("不存在路径应红字提示，modal=%+v", model.modal)
	}
}

// TestExpandHome 验证 ~ 展开规则。
func TestExpandHome(t *testing.T) {
	home := "/home/tester"
	tests := []struct {
		input string
		want  string
	}{
		{"~", home},
		{"~/work", filepath.Join(home, "work")},
		{"/abs/path", "/abs/path"},
		{"rel/path", filepath.Join(home, "rel/path")},
	}
	for _, test := range tests {
		if got := expandHome(test.input, home); got != test.want {
			t.Fatalf("expandHome(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

// TestLocationEscReturns 验证位置屏 Esc 返回列表。
func TestLocationEscReturns(t *testing.T) {
	model := newTestModel(t, t.TempDir())
	model.openLocation()
	update(model, tea.KeyMsg{Type: tea.KeyEsc})
	if model.screen != screenList || model.location != nil {
		t.Fatalf("位置屏 Esc 应返回列表")
	}
}
