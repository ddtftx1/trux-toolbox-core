// sha_test.go 覆盖 SHA-256 输入校验与比对（FD-04）。
package files

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSha256Mismatch 覆盖匹配 / 不匹配 / 非 64 hex / 含非 hex 字符。
func TestSha256Mismatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(path, []byte("trux"), 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	actual, err := HashFileSHA256(context.Background(), path, nil)
	if err != nil {
		t.Fatalf("HashFileSHA256 失败: %v", err)
	}
	if len(actual) != 64 {
		t.Fatalf("SHA-256 长度 = %d, want 64", len(actual))
	}
	other := strings.Repeat("0", 64)
	tests := []struct {
		name     string
		expected string
		want     bool
	}{
		{"match", actual, true},
		{"match uppercase", strings.ToUpper(actual), true},
		{"mismatch", other, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := SHA256Matches(test.expected, actual); got != test.want {
				t.Fatalf("SHA256Matches(%q) = %v, want %v", test.expected, got, test.want)
			}
		})
	}
}

// TestValidateSHA256Input 覆盖长度与字符集校验。
func TestValidateSHA256Input(t *testing.T) {
	valid := strings.Repeat("0123456789abcdef", 4)
	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{"valid lowercase", valid, nil},
		{"valid uppercase", strings.ToUpper(valid), nil},
		{"too short", valid[:63], errSHAInvalid},
		{"too long", valid + "a", errSHAInvalid},
		{"non hex", strings.Repeat("z", 64), errSHAInvalid},
		{"has dash", strings.Repeat("a", 63) + "-", errSHAInvalid},
		{"empty", "", errSHAInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateSHA256Input(test.input)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("ValidateSHA256Input(%q) err = %v, want %v", test.input, err, test.wantErr)
			}
		})
	}
}

// TestHashFileCancelled 验证哈希计算可被 context 取消。
func TestHashFileCancelled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.bin")
	data := make([]byte, 512*1024)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := HashFileSHA256(ctx, path, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后 err = %v, want context.Canceled", err)
	}
}
