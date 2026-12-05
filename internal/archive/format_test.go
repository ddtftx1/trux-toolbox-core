// format_test.go 覆盖归档格式识别（SPEC AR-01 / M2 第 1 节）。
package archive

import "testing"

func TestDetectFormat(t *testing.T) {
	t.Parallel()
	cases := []struct {
		path string
		want Format
	}{
		{"demo.7z", SevenZ},
		{"demo.zip", Zip},
		{"demo.rar", Rar},
		{"demo.tar.gz", TarGz},
		{"demo.tgz", TarGz},
		{"demo.ZIP", Zip},
		{"demo.7Z", SevenZ},
		{"demo.RAR", Rar},
		{"demo.TAR.GZ", TarGz},
		{"demo.TGZ", TarGz},
		{"/tmp/目录/demo.zip", Zip},
		{"无扩展名", Unknown},
		{"demo.txt", Unknown},
		{"demo.tar", Unknown},
		{"demo.gz", Unknown},
		{"", Unknown},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			if got := DetectFormat(tc.path); got != tc.want {
				t.Fatalf("DetectFormat(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestFormatString(t *testing.T) {
	t.Parallel()
	cases := []struct {
		format Format
		want   string
	}{
		{SevenZ, "7z"},
		{Zip, "zip"},
		{Rar, "rar"},
		{TarGz, "tar.gz"},
		{Unknown, "未知"},
		{Format(99), "未知"},
	}
	for _, tc := range cases {
		if got := tc.format.String(); got != tc.want {
			t.Fatalf("Format(%d).String() = %q, want %q", int(tc.format), got, tc.want)
		}
	}
}
