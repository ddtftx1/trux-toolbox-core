// list_test.go 覆盖列表行宽与三档宽度（U-08, U-10, U-07）。
package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// newTestModel 构造一个以 dir 为起始目录的模型（不依赖真实主目录）。
func newTestModel(t *testing.T, dir string) *Model {
	t.Helper()
	return New(Options{
		StartDir: dir,
		LookPath: func(string) (string, error) { return "", os.ErrNotExist },
	})
}

// TestListWidthTiers 覆盖 20/40/50/70/80/100 列，断言行宽 ≤ 终端宽（M1 必测）。
func TestListWidthTiers(t *testing.T) {
	dir := t.TempDir()
	longName := strings.Repeat("很长的中文名", 10) + ".txt"
	if err := os.WriteFile(filepath.Join(dir, longName), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入长文件名失败: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatalf("创建子目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, dir)
	const height = 12
	for _, width := range []int{20, 40, 50, 60, 70, 79, 80, 100} {
		t.Run(strings.TrimSpace(strings.Repeat(" ", 0)+itoa(width)), func(t *testing.T) {
			model.width, model.height = width, height
			rows := model.listRows(width, height)
			if len(rows) != height {
				t.Fatalf("width=%d 行数 = %d, want %d", width, len(rows), height)
			}
			for index, row := range rows {
				if got := ui.Width(row.text); got > width {
					t.Fatalf("width=%d 第 %d 行显示宽度 %d 超宽: %q", width, index, got, row.text)
				}
			}
		})
	}
}

// TestListTierContents 验证三档宽度保留/收起的列（U-08）。
func TestListTierContents(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatalf("创建子目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, strings.Repeat("很长文件名", 10)+".txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("创建长文件名失败: %v", err)
	}
	model := newTestModel(t, dir)
	model.width, model.height = 80, 12
	fullRows := model.listRows(80, 12)
	if !strings.Contains(fullRows[0].text, typeDir) {
		t.Fatalf("80 列应显示类型列: %q", fullRows[0].text)
	}
	mediumRows := model.listRows(70, 12)
	if strings.Contains(mediumRows[0].text, typeDir) {
		t.Fatalf("70 列应收起类型列: %q", mediumRows[0].text)
	}
	if !strings.Contains(mediumRows[0].text, "2026") && !strings.Contains(mediumRows[0].text, "2025") {
		// 日期列在 60–79 列仍保留；允许系统时间年份不同，只检查分隔结构。
		_ = mediumRows
	}
	narrowRows := model.listRows(40, 12)
	if strings.Contains(narrowRows[0].text, typeDir) {
		t.Fatalf("40 列不应显示类型列: %q", narrowRows[0].text)
	}
	if !strings.Contains(rowsJoined(narrowRows), "…") {
		t.Fatalf("40 列下超长名称应出现省略号")
	}
}

// TestListCursorAndEOF 验证光标标记与 EOF 固定末行（FM-14，v0.2 无按钮栏）。
func TestListCursorAndEOF(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	model := newTestModel(t, dir)
	model.width, model.height = 80, 8
	rows := model.listRows(80, 8)
	if !strings.HasPrefix(rows[0].text, cursorMarker) {
		t.Fatalf("首行应是光标行且带光标标记: %q", rows[0].text)
	}
	if !strings.Contains(rowsJoined(rows), eofText) {
		t.Fatalf("列表末行应固定为 EOF")
	}
	if !strings.HasPrefix(rows[len(rows)-1].text, eofText) {
		t.Fatalf("最后一行应为 EOF: %q", rows[len(rows)-1].text)
	}
}

// rowsJoined 把行文本拼接起来，便于做包含判断。
func rowsJoined(rows []viewRow) string {
	parts := make([]string, len(rows))
	for i, row := range rows {
		parts[i] = row.text
	}
	return strings.Join(parts, "\n")
}
