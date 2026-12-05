// sort_test.go 覆盖排序比较器（FM-10）。
package files

import (
	"testing"
	"time"
)

// sortFixture 构造排序测试数据：两个目录 + 三个文件，各字段互不相同。
func sortFixture() []DirEntry {
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	return []DirEntry{
		{Name: "b.txt", IsDir: false, Size: 300, ModTime: base.Add(2 * time.Hour), Kind: KindText},
		{Name: "zdir", IsDir: true, Size: 0, ModTime: base.Add(5 * time.Hour), Kind: KindDir},
		{Name: "a.zip", IsDir: false, Size: 100, ModTime: base.Add(1 * time.Hour), Kind: KindArchive},
		{Name: "adir", IsDir: true, Size: 0, ModTime: base.Add(4 * time.Hour), Kind: KindDir},
		{Name: "c.bin", IsDir: false, Size: 200, ModTime: base.Add(3 * time.Hour), Kind: KindFile},
	}
}

// sortedNames 返回排序后的名称列表。
func sortedNames(entries []DirEntry) []string {
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name
	}
	return names
}

// TestSortEntries 覆盖 4 字段 × 2 方向，并验证目录优先规则（不受方向影响）。
func TestSortEntries(t *testing.T) {
	tests := []struct {
		name  string
		field SortField
		desc  bool
		want  []string
	}{
		{"name asc", SortByName, false, []string{"adir", "zdir", "a.zip", "b.txt", "c.bin"}},
		{"name desc", SortByName, true, []string{"zdir", "adir", "c.bin", "b.txt", "a.zip"}},
		{"date asc", SortByDate, false, []string{"adir", "zdir", "a.zip", "b.txt", "c.bin"}},
		{"date desc", SortByDate, true, []string{"zdir", "adir", "c.bin", "b.txt", "a.zip"}},
		{"size asc", SortBySize, false, []string{"adir", "zdir", "a.zip", "c.bin", "b.txt"}},
		{"size desc", SortBySize, true, []string{"adir", "zdir", "b.txt", "c.bin", "a.zip"}},
		{"kind asc", SortByKind, false, []string{"adir", "zdir", "c.bin", "b.txt", "a.zip"}},
		{"kind desc", SortByKind, true, []string{"adir", "zdir", "a.zip", "b.txt", "c.bin"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := sortedNames(sortEntries(sortFixture(), test.field, test.desc))
			if len(got) != len(test.want) {
				t.Fatalf("长度 = %d, want %d", len(got), len(test.want))
			}
			for i := range got {
				if got[i] != test.want[i] {
					t.Fatalf("排序结果 = %v, want %v", got, test.want)
				}
			}
		})
	}
}

// TestSortDirectoriesFirst 显式验证目录优先规则。
func TestSortDirectoriesFirst(t *testing.T) {
	for _, desc := range []bool{false, true} {
		entries := sortEntries(sortFixture(), SortByName, desc)
		for _, entry := range entries[:2] {
			if !entry.IsDir {
				t.Fatalf("desc=%v 时前两项应为目录，实际顺序 %v", desc, sortedNames(entries))
			}
		}
	}
}

// TestParseSortField 验证非法字段回落到默认值。
func TestParseSortField(t *testing.T) {
	if got := ParseSortField("date"); got != SortByDate {
		t.Fatalf("ParseSortField(date) = %v", got)
	}
	if got := ParseSortField("bogus"); got != DefaultSortField {
		t.Fatalf("非法字段应回落默认值，实际 %v", got)
	}
}
