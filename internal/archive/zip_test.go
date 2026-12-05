// zip_test.go 覆盖 zip 原生解压：GBK 文件名、zip slip、zip bomb、权限与进度
// （SPEC AR-02 / AR-03，M2 第 2 节）。
package archive

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// writeZip 在 path 创建 zip，由 build 写入条目。
func writeZip(t *testing.T, path string, build func(*zip.Writer)) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 zip 失败: %v", err)
	}
	zw := zip.NewWriter(f)
	build(zw)
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip writer 失败: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("关闭 zip 文件失败: %v", err)
	}
}

// addZipFile 往 zip 里写一个文件条目；mode 为 0 表示不写权限位（解压时走默认 0644）。
func addZipFile(t *testing.T, zw *zip.Writer, name, content string, mode os.FileMode) {
	t.Helper()
	fh := &zip.FileHeader{Name: name, Method: zip.Deflate}
	if mode != 0 {
		fh.SetMode(mode)
	}
	w, err := zw.CreateHeader(fh)
	if err != nil {
		t.Fatalf("创建条目 %q 失败: %v", name, err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		t.Fatalf("写入条目 %q 失败: %v", name, err)
	}
}

// addZipDir 往 zip 里写一个目录条目。
func addZipDir(t *testing.T, zw *zip.Writer, name string) {
	t.Helper()
	fh := &zip.FileHeader{Name: name, Method: zip.Store}
	fh.SetMode(os.ModeDir | 0o755)
	if _, err := zw.CreateHeader(fh); err != nil {
		t.Fatalf("创建目录条目 %q 失败: %v", name, err)
	}
}

// addRawZipEntry 用 CreateRaw 伪造一个解压后超大、实际无数据的条目（构造 zip bomb）。
func addRawZipEntry(t *testing.T, zw *zip.Writer, name string, size uint64) {
	t.Helper()
	_, err := zw.CreateRaw(&zip.FileHeader{
		Name:               name,
		Method:             zip.Store,
		CompressedSize64:   0,
		UncompressedSize64: size,
	})
	if err != nil {
		t.Fatalf("伪造条目 %q 失败: %v", name, err)
	}
}

func TestExtractZipBasic(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "basic.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "hello.txt", "你好", 0)
		addZipFile(t, zw, "sub/world.txt", "world", 0o600)
		addZipDir(t, zw, "sub/")
	})
	dst := filepath.Join(dir, "out")

	var progresses [][2]int
	err := ExtractZip(context.Background(), src, dst, func(done, total int) {
		progresses = append(progresses, [2]int{done, total})
	})
	if err != nil {
		t.Fatalf("ExtractZip 失败: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dst, "hello.txt"))
	if err != nil {
		t.Fatalf("读取 hello.txt 失败: %v", err)
	}
	if string(got) != "你好" {
		t.Fatalf("hello.txt 内容 = %q, want %q", got, "你好")
	}
	got, err = os.ReadFile(filepath.Join(dst, "sub", "world.txt"))
	if err != nil {
		t.Fatalf("读取 sub/world.txt 失败: %v", err)
	}
	if string(got) != "world" {
		t.Fatalf("sub/world.txt 内容 = %q, want %q", got, "world")
	}

	// 权限：归档权限为 0 时文件 0644、目录 0755；显式 0600 保留。
	if info, err := os.Stat(filepath.Join(dst, "hello.txt")); err != nil {
		t.Fatalf("stat hello.txt 失败: %v", err)
	} else if perm := info.Mode().Perm(); perm != 0o644 {
		t.Fatalf("hello.txt 权限 = %o, want 644", perm)
	}
	if info, err := os.Stat(filepath.Join(dst, "sub", "world.txt")); err != nil {
		t.Fatalf("stat sub/world.txt 失败: %v", err)
	} else if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("sub/world.txt 权限 = %o, want 600", perm)
	}
	if info, err := os.Stat(filepath.Join(dst, "sub")); err != nil {
		t.Fatalf("stat sub 失败: %v", err)
	} else if perm := info.Mode().Perm(); perm != 0o755 {
		t.Fatalf("sub 权限 = %o, want 755", perm)
	}

	// 进度：先报 (0,total)，之后每条目递增到 total。
	if len(progresses) != 4 {
		t.Fatalf("进度回调次数 = %d, want 4: %v", len(progresses), progresses)
	}
	for i, p := range progresses {
		if p[1] != 3 {
			t.Fatalf("第 %d 次进度 total = %d, want 3", i, p[1])
		}
		if p[0] != i {
			t.Fatalf("第 %d 次进度 done = %d, want %d", i, p[0], i)
		}
	}
}

func TestZipGBKFilename(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "gbk.zip")

	gbkName, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("中文名.txt"))
	if err != nil {
		t.Fatalf("GBK 编码测试文件名失败: %v", err)
	}
	writeZip(t, src, func(zw *zip.Writer) {
		// NonUTF8 使 Writer 不置 0x800 标志，模拟 Windows 下生成的 GBK 文件名 zip。
		fh := &zip.FileHeader{Name: string(gbkName), Method: zip.Store, NonUTF8: true}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatalf("创建 GBK 条目失败: %v", err)
		}
		if _, err := w.Write([]byte("内容")); err != nil {
			t.Fatalf("写入 GBK 条目失败: %v", err)
		}
	})

	// 前置断言：构造出的条目确实未置 UTF-8 标志、且名字不是合法 UTF-8，
	// 否则这个用例覆盖不到 AR-03。
	r, err := zip.OpenReader(src)
	if err != nil {
		t.Fatalf("打开测试 zip 失败: %v", err)
	}
	if len(r.File) != 1 {
		r.Close()
		t.Fatalf("测试 zip 条目数 = %d, want 1", len(r.File))
	}
	if r.File[0].Flags&zipUTF8Flag != 0 {
		r.Close()
		t.Fatalf("测试 zip 置了 UTF-8 标志，无法覆盖 AR-03")
	}
	if utf8.ValidString(r.File[0].Name) {
		r.Close()
		t.Fatalf("GBK 文件名是合法 UTF-8，无法覆盖 AR-03")
	}
	r.Close()

	dst := filepath.Join(dir, "out")
	if err := ExtractZip(context.Background(), src, dst, nil); err != nil {
		t.Fatalf("ExtractZip 失败: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "中文名.txt"))
	if err != nil {
		t.Fatalf("GBK 文件名未正确解码，读取 中文名.txt 失败: %v", err)
	}
	if string(got) != "内容" {
		t.Fatalf("中文名.txt 内容 = %q, want %q", got, "内容")
	}
}

func TestZipSlipRejected(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "slip.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "../../evil.txt", "evil", 0)
		addZipFile(t, zw, "nested/../../evil2.txt", "evil", 0)
		addZipFile(t, zw, "ok.txt", "ok", 0)
	})
	dst := filepath.Join(dir, "out")

	var logs []string
	err := ExtractZipWithOptions(context.Background(), src, dst, Options{
		Log: func(line string) { logs = append(logs, line) },
	})
	if err != nil {
		t.Fatalf("ExtractZip 失败: %v", err)
	}
	// 越界条目被跳过，正常条目仍解压。
	if _, err := os.Stat(filepath.Join(dst, "ok.txt")); err != nil {
		t.Fatalf("正常条目未解压: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "..", "..", "evil.txt")); !os.IsNotExist(err) {
		t.Fatalf("越界条目被写到目标目录外: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "..", "..", "evil2.txt")); !os.IsNotExist(err) {
		t.Fatalf("嵌套越界条目被写到目标目录外: %v", err)
	}

	// 警告必须交给日志回调（A-11 不静默降级）。
	if len(logs) != 2 {
		t.Fatalf("越界警告条数 = %d, want 2: %v", len(logs), logs)
	}
	for _, line := range logs {
		if !strings.Contains(line, "已跳过越界条目") {
			t.Fatalf("警告文案缺少「已跳过越界条目」: %q", line)
		}
	}
}

func TestZipBombGuard(t *testing.T) {
	t.Parallel()
	t.Run("单条目超过4GB", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		src := filepath.Join(dir, "bomb.zip")
		writeZip(t, src, func(zw *zip.Writer) {
			addRawZipEntry(t, zw, "bomb.bin", maxZipUncompressedBytes+1)
		})
		dst := filepath.Join(dir, "out")
		err := ExtractZip(context.Background(), src, dst, nil)
		if !errors.Is(err, ErrZipBomb) {
			t.Fatalf("错误 = %v, want ErrZipBomb", err)
		}
		// 防 bomb 必须在创建任何目标文件之前。
		if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
			t.Fatalf("返回 ErrZipBomb 前已创建目标目录: %v", statErr)
		}
	})
	t.Run("多条目累计超过4GB", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		src := filepath.Join(dir, "bomb-sum.zip")
		writeZip(t, src, func(zw *zip.Writer) {
			addRawZipEntry(t, zw, "part1.bin", 3<<30)
			addRawZipEntry(t, zw, "part2.bin", 3<<30)
		})
		err := ExtractZip(context.Background(), src, filepath.Join(dir, "out"), nil)
		if !errors.Is(err, ErrZipBomb) {
			t.Fatalf("错误 = %v, want ErrZipBomb", err)
		}
	})
	t.Run("刚好等于4GB不拦截", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		src := filepath.Join(dir, "edge.zip")
		writeZip(t, src, func(zw *zip.Writer) {
			addRawZipEntry(t, zw, "edge.bin", 2<<30)
			addRawZipEntry(t, zw, "edge2.bin", 2<<30)
		})
		// 阈值判断为「超过 4GB」才拦截；刚好 4GB 不返回 ErrZipBomb
		// （随后解压会因内容缺失失败，但错误类型不应是 ErrZipBomb）。
		err := ExtractZip(context.Background(), src, filepath.Join(dir, "out"), nil)
		if errors.Is(err, ErrZipBomb) {
			t.Fatalf("刚好 4GB 不应触发 ErrZipBomb: %v", err)
		}
	})
}

func TestExtractZipHonorsContext(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "ctx.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "a.txt", "a", 0)
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := ExtractZip(ctx, src, filepath.Join(dir, "out"), nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("错误 = %v, want context.Canceled", err)
	}
}

func TestByteBudget(t *testing.T) {
	t.Parallel()
	budget := &byteBudget{remaining: 4}
	var buf bytes.Buffer
	w := budget.wrap(&buf)
	if _, err := w.Write([]byte("1234")); err != nil {
		t.Fatalf("预算内写入失败: %v", err)
	}
	// 超出预算：不写入并返回 ErrZipBomb（防伪造头部大小的 zip bomb）。
	if _, err := w.Write([]byte("5")); !errors.Is(err, ErrZipBomb) {
		t.Fatalf("超预算写入错误 = %v, want ErrZipBomb", err)
	}
	if buf.Len() != 4 {
		t.Fatalf("超预算内容被写入: %q", buf.String())
	}
}

// TestZipBombAllowOverLimit 验证「确认后继续」：阈值内注入较小上限，
// 未允许时返回 ErrZipBomb 且不落盘；Options.AllowOverLimit 时跳过预算并成功解压。
func TestZipBombAllowOverLimit(t *testing.T) {
	orig := maxZipUncompressedBytes
	maxZipUncompressedBytes = 8
	t.Cleanup(func() { maxZipUncompressedBytes = orig })

	dir := t.TempDir()
	src := filepath.Join(dir, "confirm.zip")
	content := strings.Repeat("x", 100)
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "data.bin", content, 0)
	})

	dstBlocked := filepath.Join(dir, "blocked")
	if err := ExtractZip(context.Background(), src, dstBlocked, nil); !errors.Is(err, ErrZipBomb) {
		t.Fatalf("未确认时错误 = %v, want ErrZipBomb", err)
	}
	if _, err := os.Stat(dstBlocked); !os.IsNotExist(err) {
		t.Fatalf("ErrZipBomb 阶段不应创建目标目录: %v", err)
	}

	dstAllowed := filepath.Join(dir, "allowed")
	if err := ExtractZipWithOptions(context.Background(), src, dstAllowed, Options{AllowOverLimit: true}); err != nil {
		t.Fatalf("确认后解压失败: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dstAllowed, "data.bin"))
	if err != nil {
		t.Fatalf("读取解压结果失败: %v", err)
	}
	if string(got) != content {
		t.Fatalf("解压内容 = %q, want %d 字节", string(got), len(content))
	}
}

// TestZipAllowOverLimitHonorsContext 允许超额后 ctx 取消仍然生效。
func TestZipAllowOverLimitHonorsContext(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "ctx.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "a.txt", "a", 0)
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := ExtractZipWithOptions(ctx, src, filepath.Join(dir, "out"), Options{AllowOverLimit: true})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("错误 = %v, want context.Canceled", err)
	}
}

// TestZipSymlinkParentRejected 预置符号链接目录不得被 zip 写出（防预置 symlink 逃逸）。
func TestZipSymlinkParentRejected(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dst := filepath.Join(base, "out")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dst, "linkdir")); err != nil {
		t.Skipf("环境不支持符号链接: %v", err)
	}
	src := filepath.Join(base, "symlink.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "linkdir/pwn.txt", "pwned", 0)
		addZipFile(t, zw, "ok.txt", "ok", 0)
	})

	var logs []string
	err := ExtractZipWithOptions(context.Background(), src, dst, Options{Log: func(line string) { logs = append(logs, line) }})
	if err != nil {
		t.Fatalf("ExtractZip 失败: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(outside, "pwn.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("写穿了预置符号链接目录: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(dst, "ok.txt")); statErr != nil {
		t.Fatalf("正常条目应解压: %v", statErr)
	}
	found := false
	for _, line := range logs {
		if strings.Contains(line, "已跳过经过符号链接的条目") {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少经过符号链接跳过警告: %v", logs)
	}
}

// TestZipExistingSymlinkTargetRejected 目标文件本身是预置符号链接时不得跟随写穿。
func TestZipExistingSymlinkTargetRejected(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dst := filepath.Join(base, "out")
	outsideFile := filepath.Join(base, "secret.txt")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(dst, "evil.txt")); err != nil {
		t.Skipf("环境不支持符号链接: %v", err)
	}
	src := filepath.Join(base, "target.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "evil.txt", "pwned", 0)
	})
	if err := ExtractZip(context.Background(), src, dst, nil); err != nil {
		t.Fatalf("ExtractZip 失败: %v", err)
	}
	data, err := os.ReadFile(outsideFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original" {
		t.Fatalf("符号链接目标被覆盖: %q", string(data))
	}
}

// TestZipDirPermissionAfterImplicitParent 目录权限在最后回放：先文件后目录条目、
// 以及目标目录已存在时，归档声明的目录权限都必须生效。
func TestZipDirPermissionAfterImplicitParent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "mode.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		addZipFile(t, zw, "d/f.txt", "x", 0)
		fh := &zip.FileHeader{Name: "d/", Method: zip.Store}
		fh.SetMode(os.ModeDir | 0o700)
		if _, err := zw.CreateHeader(fh); err != nil {
			t.Fatalf("创建目录条目失败: %v", err)
		}
		addZipDir(t, zw, "existing/")
	})
	dst := filepath.Join(dir, "out")
	if err := os.MkdirAll(filepath.Join(dst, "existing"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ExtractZip(context.Background(), src, dst, nil); err != nil {
		t.Fatalf("ExtractZip 失败: %v", err)
	}
	if info, err := os.Stat(filepath.Join(dst, "d")); err != nil {
		t.Fatal(err)
	} else if perm := info.Mode().Perm(); perm != 0o700 {
		t.Fatalf("隐式创建的目录权限 = %o, want 700", perm)
	}
	if info, err := os.Stat(filepath.Join(dst, "existing")); err != nil {
		t.Fatal(err)
	} else if perm := info.Mode().Perm(); perm != 0o755 {
		t.Fatalf("已存在目录权限 = %o, want 755", perm)
	}
}

// TestZipGBKInvalidBytesFallback 非法 GBK 字节回退原始名并记录警告。
func TestZipGBKInvalidBytesFallback(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "badgbk.zip")
	raw := string([]byte{0x81, 0x20, '.', 't', 'x', 't'}) // 0x81 后缺第二字节，非法 GBK
	writeZip(t, src, func(zw *zip.Writer) {
		fh := &zip.FileHeader{Name: raw, Method: zip.Store, NonUTF8: true}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatalf("创建非法 GBK 条目失败: %v", err)
		}
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	})
	dst := filepath.Join(dir, "out")
	var logs []string
	if err := ExtractZipWithOptions(context.Background(), src, dst, Options{Log: func(line string) { logs = append(logs, line) }}); err != nil {
		t.Fatalf("ExtractZip 失败: %v", err)
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("解压条目数 = %d, want 1", len(entries))
	}
	if got := entries[0].Name(); got != raw {
		t.Fatalf("文件名 = %q, want 原始字节 %q", got, raw)
	}
	warned := false
	for _, line := range logs {
		if strings.Contains(line, "GBK") {
			warned = true
		}
	}
	if !warned {
		t.Fatalf("缺少 GBK 回退警告: %v", logs)
	}
}

// TestZipSymlinkEntrySkipped 归档内符号链接条目被跳过并记录。
func TestZipSymlinkEntrySkipped(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "links.zip")
	writeZip(t, src, func(zw *zip.Writer) {
		fh := &zip.FileHeader{Name: "link", Method: zip.Store}
		fh.SetMode(os.ModeSymlink | 0o777)
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("/etc/passwd"))
	})
	dst := filepath.Join(dir, "out")
	var logs []string
	if err := ExtractZipWithOptions(context.Background(), src, dst, Options{Log: func(line string) { logs = append(logs, line) }}); err != nil {
		t.Fatalf("ExtractZip 失败: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "link")); !os.IsNotExist(err) {
		t.Fatalf("符号链接条目被创建: %v", err)
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "已跳过符号链接条目") {
		t.Fatalf("缺少符号链接跳过警告: %v", logs)
	}
}
