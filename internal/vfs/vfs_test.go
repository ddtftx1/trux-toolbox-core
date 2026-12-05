// vfs_test.go 覆盖 SAF 路径判断与错误哨兵。
package vfs

import (
	"errors"
	"testing"
)

func TestIsSAF(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"saf:/":                true,
		"saf:":                 true,
		"saf:/Download":        true,
		"saf:/Download/a.txt":  true,
		"SAF:/Download":        true,
		"/data/local/tmp":      false,
		"http://example.com/x": false,
		"saf":                  false,
		"saf:foo":              false,
		"":                     false,
	}
	for path, want := range cases {
		if got := IsSAF(path); got != want {
			t.Fatalf("IsSAF(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()
	if !errors.Is(ErrUnavailable, ErrUnavailable) || ErrUnavailable.Error() != "本地存储不可用" {
		t.Fatalf("ErrUnavailable = %v", ErrUnavailable)
	}
	if ErrNotSAF.Error() != "不是本地存储路径" {
		t.Fatalf("ErrNotSAF = %v", ErrNotSAF)
	}
}
