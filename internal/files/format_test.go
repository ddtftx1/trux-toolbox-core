// format_test.go 覆盖大小/权限/时间格式化（FM-02/FM-03/FM-13）。
package files

import (
	"os"
	"testing"
	"time"
)

// TestFormatSize 覆盖 B/KB/MB/GB 边界（FM-02）。
func TestFormatSize(t *testing.T) {
	tests := []struct {
		name string
		size int64
		want string
	}{
		{"zero", 0, "0 B"},
		{"one byte", 1, "1 B"},
		{"less than 1KB", 1023, "1023 B"},
		{"exactly 1KB", 1024, "1.0 KB"},
		{"1.5MB", 1024*1024 + 512*1024, "1.5 MB"},
		{"3GB", 3 * 1024 * 1024 * 1024, "3.0 GB"},
		{"negative clamps to zero", -5, "0 B"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := FormatSize(test.size); got != test.want {
				t.Fatalf("FormatSize(%d) = %q, want %q", test.size, got, test.want)
			}
		})
	}
}

// TestFormatEntrySizeDirectory 验证目录大小恒为 —（FM-03）。
func TestFormatEntrySizeDirectory(t *testing.T) {
	dir := DirEntry{IsDir: true, Size: 12345}
	if got := FormatEntrySize(dir); got != dashText {
		t.Fatalf("目录大小 = %q, want %q", got, dashText)
	}
	file := DirEntry{Size: 2048}
	if got := FormatEntrySize(file); got != "2.0 KB" {
		t.Fatalf("文件大小 = %q, want 2.0 KB", got)
	}
}

// TestFormatMode 验证 -rw-r--r-- / drwxr-xr-x 形式（FM-13）。
func TestFormatMode(t *testing.T) {
	tests := []struct {
		name string
		mode os.FileMode
		want string
	}{
		{"regular 644", 0o644, "-rw-r--r--"},
		{"dir 755", os.ModeDir | 0o755, "drwxr-xr-x"},
		{"symlink", os.ModeSymlink | 0o777, "lrwxrwxrwx"},
		{"executable", 0o755, "-rwxr-xr-x"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := FormatMode(test.mode); got != test.want {
				t.Fatalf("FormatMode(%v) = %q, want %q", test.mode, got, test.want)
			}
		})
	}
}

// TestFormatTime 验证列表时间格式为 2006-01-02 15:04（FM-01）。
func TestFormatTime(t *testing.T) {
	stamp := time.Date(2026, 12, 1, 10, 22, 33, 0, time.Local)
	if got := FormatTime(stamp); got != "2026-12-01 10:22" {
		t.Fatalf("FormatTime = %q", got)
	}
	if got := FormatTimeSeconds(stamp); got != "2026-12-01 10:22:33" {
		t.Fatalf("FormatTimeSeconds = %q", got)
	}
	if got := FormatTimeSeconds(time.Time{}); got != dashText {
		t.Fatalf("零值时间 = %q, want %q", got, dashText)
	}
}

// TestFormatOwner 验证所有者显示为数字 uid:gid（FM-13）。
func TestFormatOwner(t *testing.T) {
	if got := FormatOwner(10123, 10123); got != "10123:10123" {
		t.Fatalf("FormatOwner = %q", got)
	}
}

// TestKindIcons 验证图标与类型文案（FM-01）。
func TestKindIcons(t *testing.T) {
	tests := []struct {
		kind Kind
		icon string
		typ  string
	}{
		{KindDir, "d", typeDir},
		{KindFile, "-", typeFile},
		{KindSymlink, "l", typeSymlink},
		{KindArchive, "a", typeArchive},
		{KindText, "-", typeText},
		{KindWeb, "-", typeWeb},
		{KindImage, "p", typeImage},
		{KindAudio, "m", typeAudio},
		{KindVideo, "v", typeVideo},
		{KindDoc, "b", typeDoc},
		{KindDiskImage, "i", typeDiskImage},
		{KindFont, "f", typeFont},
		{KindExecutable, "*", typeExecutable},
	}
	for _, test := range tests {
		if got := Icon(test.kind); got != test.icon {
			t.Fatalf("Icon(%v) = %q, want %q", test.kind, got, test.icon)
		}
		if got := TypeLabel(test.kind); got != test.typ {
			t.Fatalf("TypeLabel(%v) = %q, want %q", test.kind, got, test.typ)
		}
	}
}

// TestClassify 验证按扩展名/权限位分流（FM-04）。
func TestClassify(t *testing.T) {
	tests := []struct {
		name string
		file DirEntry
		want Kind
	}{
		{"dir", DirEntry{IsDir: true}, KindDir},
		{"symlink", DirEntry{IsSymlink: true}, KindSymlink},
		{"zip", DirEntry{Name: "a.zip"}, KindArchive},
		{"tar.gz", DirEntry{Name: "a.tar.gz"}, KindArchive},
		{"html", DirEntry{Name: "a.html"}, KindWeb},
		{"markdown", DirEntry{Name: "a.md"}, KindText},
		{"exec permission only", DirEntry{Name: "a", Mode: 0o755}, KindFile},
		{"plain unknown", DirEntry{Name: "a.unknown"}, KindFile},
		{"disk image bin", DirEntry{Name: "a.bin"}, KindDiskImage},
		{"image jpg", DirEntry{Name: "a.JPG"}, KindImage},
		{"audio mp3", DirEntry{Name: "a.mp3"}, KindAudio},
		{"video mp4", DirEntry{Name: "a.mp4"}, KindVideo},
		{"doc pdf", DirEntry{Name: "a.pdf"}, KindDoc},
		{"font ttf", DirEntry{Name: "a.ttf"}, KindFont},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := classify(test.file); got != test.want {
				t.Fatalf("classify = %v, want %v", got, test.want)
			}
		})
	}
}
