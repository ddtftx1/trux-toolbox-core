// name_test.go 覆盖名称校验（FM-09, FD-05）。
package files

import (
	"errors"
	"strings"
	"testing"
)

// TestParseName 覆盖非法名拒绝：空、/、.、..、超长、NUL。
func TestParseName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{"empty", "", errNameEmpty},
		{"slash", "a/b", errNameSlash},
		{"dot", ".", errNameDot},
		{"dotdot", "..", errNameDot},
		{"nul", "a\x00b", errNameNUL},
		{"too long", strings.Repeat("a", maxNameBytes+1), errNameTooLong},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ParseName(test.input)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("ParseName(%q) err = %v, want %v", test.input, err, test.wantErr)
			}
		})
	}
}

// TestParseNameValid 验证合法名原样返回（含中文与 255 字节边界）。
func TestParseNameValid(t *testing.T) {
	valid := []string{"a.txt", "中文文件.md", "with space", strings.Repeat("a", maxNameBytes)}
	for _, name := range valid {
		got, err := ParseName(name)
		if err != nil {
			t.Fatalf("ParseName(%q) 意外失败: %v", name, err)
		}
		if got != name {
			t.Fatalf("ParseName(%q) = %q", name, got)
		}
	}
}
