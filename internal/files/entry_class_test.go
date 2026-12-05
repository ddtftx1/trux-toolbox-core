// entry_class_test.go 覆盖 v0.2 分类（FM-04a..FM-04d）：FUSE 假 +x、内容判据、
// 六类扩充后缀与磁盘镜像分流。
package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// classifyByContent 在临时目录创建文件后按真实路径分类。
func classifyByContent(t *testing.T, name, content string, mode os.FileMode) Kind {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("创建测试文件失败: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat 失败: %v", err)
	}
	return newDirEntry(name, path, info).Kind
}

// TestClassifyFUSEFakeExecutable 验证共享存储的 0o770/+x 不被当成可执行（FM-04a）。
func TestClassifyFUSEFakeExecutable(t *testing.T) {
	// FUSE 下所有文件报告 0o770；csv 属文本白名单，权限位不参与判定。
	if got := classifyByContent(t, "data.csv", "a,b,c", 0o770); got != KindText {
		t.Fatalf("FUSE CSV 分类 = %v, want KindText", got)
	}
	// 无后缀未知内容：FUSE 假 +x 不得让它变成可执行。
	entry := DirEntry{Name: "prog", Path: "/sdcard/prog", Mode: 0o770}
	if got := classify(entry); got == KindExecutable {
		t.Fatalf("FUSE 假 +x 不应判为可执行")
	}
	if got := classify(entry); got != KindFile {
		t.Fatalf("FUSE 未知内容分类 = %v, want KindFile", got)
	}
}

// TestClassifyMediaDocsFonts 验证 FM-04d 六类后缀（大小写不敏感）。
func TestClassifyMediaDocsFonts(t *testing.T) {
	tests := []struct {
		name string
		kind Kind
	}{
		{"a.jpg", KindImage}, {"b.JPEG", KindImage}, {"c.png", KindImage},
		{"d.mp3", KindAudio}, {"e.flac", KindAudio},
		{"f.mp4", KindVideo}, {"g.MKV", KindVideo},
		{"h.pdf", KindDoc}, {"i.epub", KindDoc},
		{"j.img", KindDiskImage}, {"k.ISO", KindDiskImage}, {"l.bin", KindDiskImage},
		{"m.ttf", KindFont}, {"n.woff2", KindFont},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := classifyByContent(t, test.name, "x", 0o644); got != test.kind {
				t.Fatalf("%s 分类 = %v, want %v", test.name, got, test.kind)
			}
		})
	}
}

// TestClassifyExecutableContent 验证可执行只由内容判据决定（FM-04b）。
func TestClassifyExecutableContent(t *testing.T) {
	elf := "\x7fELF\x02\x01\x01\x00rest"
	shebang := "#!/bin/sh\necho hi\n"
	tests := []struct {
		name    string
		content string
		mode    os.FileMode
		want    Kind
	}{
		{"real ELF", elf, 0o644, KindExecutable},
		{"shebang", shebang, 0o644, KindExecutable},
		{"plain no extension", "hello world", 0o644, KindText},
		{"text whitelist before sniff", "hello", 0o755, KindText},
		{"permission only", "hello world", 0o755, KindText},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			name := "plain-file"
			if test.name == "text whitelist before sniff" {
				name = "notes.txt"
			}
			if got := classifyByContent(t, name, test.content, test.mode); got != test.want {
				t.Fatalf("%s 分类 = %v, want %v", test.name, got, test.want)
			}
		})
	}
}

// TestClassifySuffixTables 验证 FM-04c/04d 后缀全表命中（网页类先于文本）。
func TestClassifySuffixTables(t *testing.T) {
	textExts := []string{
		".txt", ".md", ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg",
		".log", ".sh", ".bash", ".py", ".go", ".js", ".ts", ".css", ".xml",
		".c", ".h", ".cpp", ".csv", ".tsv", ".sql", ".rst", ".tex", ".svg",
		".diff", ".patch", ".env", ".properties", ".gradle", ".rs", ".java",
		".kt", ".swift", ".rb", ".php", ".lua", ".pl", ".r", ".scala", ".m",
	}
	for index, ext := range textExts {
		name := "file" + itoa(index) + ext
		if got := classifyByContent(t, name, "x", 0o644); got != KindText {
			t.Fatalf("%s 分类 = %v, want KindText", ext, got)
		}
	}
	// 网页类先于文本类（.html/.htm 在文本表中也出现）。
	for _, ext := range []string{".html", ".htm", ".xhtml", ".mht"} {
		if got := classifyByContent(t, "page"+ext, "x", 0o644); got != KindWeb {
			t.Fatalf("%s 分类 = %v, want KindWeb", ext, got)
		}
	}
	categoryCases := []struct {
		ext  string
		kind Kind
	}{
		{".png", KindImage}, {".wav", KindAudio}, {".avi", KindVideo},
		{".docx", KindDoc}, {".qcow2", KindDiskImage}, {".otf", KindFont},
	}
	for _, test := range categoryCases {
		if got := classifyByContent(t, "file"+test.ext, "x", 0o644); got != test.kind {
			t.Fatalf("%s 分类 = %v, want %v", test.ext, got, test.kind)
		}
	}
}

// TestKindFileNoExtensionTextFallback 验证手工 KindFile 的无后缀文本仍按文本分流。
func TestKindFileNoExtensionTextFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes")
	if err := os.WriteFile(path, []byte("hello, world"), 0o644); err != nil {
		t.Fatalf("写入文本文件失败: %v", err)
	}
	entry := DirEntry{Name: "notes", Path: path, Kind: KindFile}
	if !IsTextPath(entry) {
		t.Fatalf("无后缀可打印文本应判定为文本")
	}
	model := newTestModel(t, dir)
	model.entries = []DirEntry{entry}
	model.cursor = 1
	update(model, keyEnter)
	if model.screen != screenEditorMissing {
		t.Fatalf("无后缀文本 Enter 应进编辑器流程（LookPath 缺失进提示屏），screen=%v", model.screen)
	}
}

// testImgEntry 构造一个真实存在的 .img 目录项。
func testImgEntry(t *testing.T) DirEntry {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "disk.img")
	if err := os.WriteFile(path, []byte("not really an image"), 0o644); err != nil {
		t.Fatalf("创建磁盘镜像失败: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat 失败: %v", err)
	}
	return newDirEntry("disk.img", path, info)
}

// TestDiskImageModal 验证磁盘镜像弹窗给出手动挂载提示且不调 termux-open（FM-04 第 6 类）。
func TestDiskImageModal(t *testing.T) {
	entry := testImgEntry(t)
	model := newTestModel(t, filepath.Dir(entry.Path))
	model.cursor = 1
	cmd := update(model, keyEnter)
	if cmd != nil {
		t.Fatalf("磁盘镜像不应调用 termux-open")
	}
	if model.modal == nil || model.modal.kind != modalDiskImage {
		t.Fatalf("应弹出磁盘镜像提示弹窗")
	}
	body := strings.Join(model.modal.body, "\n")
	if !strings.Contains(body, "手动挂载") || !strings.Contains(body, "losetup") {
		t.Fatalf("磁盘镜像提示 = %q", body)
	}
	update(model, keyEsc)
	if model.modal != nil {
		t.Fatalf("Esc 应关闭磁盘镜像弹窗")
	}
}

// TestMediaOpenExternal 验证图片等类别走 termux-open（缺失时提示安装，A-11）。
func TestMediaOpenExternal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatalf("写入图片失败: %v", err)
	}
	model := newTestModel(t, dir)
	model.cursor = 1
	cmd := update(model, keyEnter)
	if cmd == nil {
		t.Fatalf("图片 Enter 应返回打开命令")
	}
	update(model, cmd())
	if !strings.Contains(model.notice, "termux-open") {
		t.Fatalf("缺少 termux-open 应提示，notice=%q", model.notice)
	}
}
