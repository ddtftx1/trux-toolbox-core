// helpers_test.go 提供 internal/mirror 测试共用的隔离 Options 与断言工具。
package mirror

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// fixedTime 是测试用固定时间，避免依赖真实时钟。
var fixedTime = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

// ansiPattern 用于去掉颜色控制序列后测量显示宽度。
var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*[a-zA-Z]")

// plainText 去掉 ANSI 控制序列。
func plainText(text string) string {
	return ansiPattern.ReplaceAllString(text, "")
}

// missingLookPath 模拟所有命令都未安装。
func missingLookPath(string) (string, error) {
	return "", os.ErrNotExist
}

// testOptions 返回隔离的 Options：临时主目录、临时 PREFIX、命令不存在、固定时间。
func testOptions(t *testing.T) Options {
	t.Helper()
	return Options{
		HomeDir:  t.TempDir(),
		Prefix:   filepath.Join(t.TempDir(), "prefix"),
		LookPath: missingLookPath,
		Now:      func() time.Time { return fixedTime },
	}
}

// updateModel 调用 Update 并断言返回的仍是 *Model。
func updateModel(t *testing.T, model *Model, msg tea.Msg) (*Model, tea.Cmd) {
	t.Helper()
	next, cmd := model.Update(msg)
	updated, ok := next.(*Model)
	if !ok {
		t.Fatalf("Update 返回的不是 *Model: %T", next)
	}
	return updated, cmd
}

// assertViewFits 断言 View 恰好 height 行、每行显示宽度不超过 width。
func assertViewFits(t *testing.T, model *Model, width, height int) []string {
	t.Helper()
	lines := strings.Split(model.View(), "\n")
	if len(lines) != height {
		t.Fatalf("View 行数 = %d，期望 %d", len(lines), height)
	}
	for index, line := range lines {
		visible := plainText(line)
		if got := ui.Width(visible); got > width {
			t.Fatalf("第 %d 行宽度 %d 超过 %d：%q", index, got, width, visible)
		}
	}
	return lines
}
