// downloader_test.go 覆盖下载核心的端到端行为：Range 续传、ETag 校验、
// 4 段并发顺序、暂停后续传、重试退避、文件名推导与滑动窗口测速。
package download

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// newTestDownloader 返回重试退避缩短到 1ms 的下载器，测试不访问公网。
func newTestDownloader() *Downloader {
	downloader := NewDownloader(Options{})
	downloader.retryDelay = func(int) time.Duration { return time.Millisecond }
	return downloader
}

// seedPartial 预先写入临时数据与续传元数据，模拟历史下载。
func seedPartial(t *testing.T, dest, rawURL, etag string, total int64, prefix []byte) {
	t.Helper()
	if err := os.WriteFile(partPath(dest), prefix, 0o644); err != nil {
		t.Fatalf("写入临时文件失败: %v", err)
	}
	meta := &partMeta{
		URL:          rawURL,
		ETag:         etag,
		LastModified: "Mon, 01 Jan 2024 00:00:00 GMT",
		Total:        total,
	}
	if err := savePartMeta(metaPath(dest), meta); err != nil {
		t.Fatalf("写入续传元数据失败: %v", err)
	}
}

// assertFileContent 断言目标文件内容与期望一致。
func assertFileContent(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s 内容不一致：len(got)=%d len(want)=%d", path, len(got), len(want))
	}
}

// assertNoTempFiles 断言临时文件与元数据已清理。
func assertNoTempFiles(t *testing.T, dest string) {
	t.Helper()
	if _, err := os.Stat(partPath(dest)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("不应残留 %s", partPath(dest))
	}
	if _, err := os.Stat(metaPath(dest)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("不应残留 %s", metaPath(dest))
	}
}

// TestDownloadRangeResume 验证从已有 .truxpart 断点续传：Range 起始非 0 且内容正确。
func TestDownloadRangeResume(t *testing.T) {
	content := testContent(300 * 1024)
	server := newTestFileServer(t, content)
	url := server.URL("/resume.bin")
	dest := filepath.Join(t.TempDir(), "resume.bin")
	const prefixSize = 100 * 1024
	seedPartial(t, dest, url, server.etag, int64(len(content)), content[:prefixSize])

	downloader := newTestDownloader()
	result, err := downloader.Download(context.Background(), DownloadRequest{URL: url, Dest: dest}, nil)
	if err != nil {
		t.Fatalf("续传下载失败: %v", err)
	}
	if result.Total != int64(len(content)) {
		t.Fatalf("Total=%d，期望 %d", result.Total, len(content))
	}
	assertFileContent(t, dest, content)
	assertNoTempFiles(t, dest)

	foundResumeStart := false
	for _, recorded := range server.recordedRanges() {
		if recorded.start == prefixSize {
			foundResumeStart = true
		}
	}
	if !foundResumeStart {
		t.Fatalf("续传 Range 起始应为 %d，实际 %v", prefixSize, server.recordedRanges())
	}
}

// TestDownloadETagMismatch 验证 ETag 变化返回 ErrETagMismatch，Force 可重下。
func TestDownloadETagMismatch(t *testing.T) {
	content := testContent(200 * 1024)
	server := newTestFileServer(t, content)
	server.setETag(`"new"`)
	url := server.URL("/changed.bin")
	dest := filepath.Join(t.TempDir(), "changed.bin")
	seedPartial(t, dest, url, `"old"`, int64(len(content)), content[:50*1024])

	downloader := newTestDownloader()
	if _, err := downloader.Download(context.Background(), DownloadRequest{URL: url, Dest: dest}, nil); !errors.Is(err, ErrETagMismatch) {
		t.Fatalf("期望 ErrETagMismatch，实际 %v", err)
	}

	// 用户确认重下后（Force）应成功。
	if _, err := downloader.Download(context.Background(), DownloadRequest{URL: url, Dest: dest, Force: true}, nil); err != nil {
		t.Fatalf("强制重下失败: %v", err)
	}
	assertFileContent(t, dest, content)
	assertNoTempFiles(t, dest)
}

// TestDownloadConcurrentSegments 验证 4 段不同内容合并后字节序正确。
func TestDownloadConcurrentSegments(t *testing.T) {
	const blockSize = 256 * 1024
	content := blockContent(blockSize, 4)
	server := newTestFileServer(t, content)
	dest := filepath.Join(t.TempDir(), "segments.bin")
	url := server.URL("/segments.bin")

	downloader := newTestDownloader()
	downloader.segments = 4
	if _, err := downloader.Download(context.Background(), DownloadRequest{URL: url, Dest: dest}, nil); err != nil {
		t.Fatalf("并发分段下载失败: %v", err)
	}
	assertFileContent(t, dest, content)

	starts := make(map[int64]bool)
	for _, recorded := range server.recordedRanges() {
		starts[recorded.start] = true
	}
	for index := 0; index < 4; index++ {
		want := int64(index * blockSize)
		if !starts[want] {
			t.Fatalf("缺少从 %d 开始的段，实际起始集合 %v", want, starts)
		}
	}
}

// TestDownloadResumeAfterPause 验证真正暂停（ctx cancel）后能续传并保持内容正确。
func TestDownloadResumeAfterPause(t *testing.T) {
	content := testContent(4 * 1024 * 1024)
	server := newTestFileServer(t, content)
	server.setThrottle(10 * time.Millisecond)
	url := server.URL("/pause.bin")
	dest := filepath.Join(t.TempDir(), "pause.bin")

	downloader := newTestDownloader()
	ctx, cancel := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	go func() {
		_, err := downloader.Download(ctx, DownloadRequest{URL: url, Dest: dest}, nil)
		firstDone <- err
	}()

	// 等到临时文件出现（至少有数据落盘）再暂停。
	deadline := time.Now().Add(5 * time.Second)
	var partSize int64
	for time.Now().Before(deadline) {
		if size, ok := fileSize(partPath(dest)); ok && size > 0 {
			partSize = size
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if partSize == 0 {
		t.Fatal("暂停前没有写入任何数据")
	}
	cancel()
	if err := <-firstDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("暂停应返回 context.Canceled，实际 %v", err)
	}
	if _, ok := fileSize(partPath(dest)); !ok {
		t.Fatal("暂停后应保留 .truxpart")
	}
	if _, ok := fileSize(metaPath(dest)); !ok {
		t.Fatal("暂停后应保留 .truxmeta")
	}

	rangesBeforeResume := len(server.recordedRanges())
	if _, err := downloader.Download(context.Background(), DownloadRequest{URL: url, Dest: dest}, nil); err != nil {
		t.Fatalf("续传失败: %v", err)
	}
	assertFileContent(t, dest, content)
	assertNoTempFiles(t, dest)

	resumed := server.recordedRanges()[rangesBeforeResume:]
	resumedFromOffset := false
	for _, recorded := range resumed {
		if recorded.start > 0 {
			resumedFromOffset = true
		}
	}
	if !resumedFromOffset {
		t.Fatalf("续传的 Range 起始应非 0，实际 %v", resumed)
	}
}

// TestRetryBackoff 验证 5xx 会重试成功、4xx 不重试。
func TestRetryBackoff(t *testing.T) {
	content := testContent(128 * 1024)
	dest := filepath.Join(t.TempDir(), "retry.bin")

	retryServer := newTestFileServer(t, content)
	retryServer.setNoRangeSupport(true)
	retryServer.setFailGets(2)
	retryURL := retryServer.URL("/retry.bin")
	downloader := newTestDownloader()
	if _, err := downloader.Download(context.Background(), DownloadRequest{URL: retryURL, Dest: dest}, nil); err != nil {
		t.Fatalf("重试后应成功，实际 %v", err)
	}
	assertFileContent(t, dest, content)
	// 2 次注入 500 → 第 3 次 Range 探测成功；服务器忽略 Range 后再单段下载 1 次。
	if gets := retryServer.totalGets(); gets != 4 {
		t.Fatalf("期望 4 次 GET（2 次 500 + Range 探测 + 单段下载），实际 %d", gets)
	}
	assertNoTempFiles(t, dest)

	failDest := filepath.Join(t.TempDir(), "notfound.bin")
	failServer := newTestFileServer(t, content)
	failServer.setNoRangeSupport(true)
	failServer.setStatusCode(404)
	if _, err := downloader.Download(context.Background(), DownloadRequest{URL: failServer.URL("/missing.bin"), Dest: failDest}, nil); err == nil {
		t.Fatal("4xx 应直接失败")
	}
	// Range 探测 1 次 + 单段下载 1 次；4xx 不重试。
	if gets := failServer.totalGets(); gets != 2 {
		t.Fatalf("4xx 不应重试，期望 2 次 GET，实际 %d", gets)
	}
}

// TestFilenameFromURL 验证从 URL 推导本地文件名。
func TestFilenameFromURL(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{name: "普通路径", raw: "https://example.com/files/demo.iso", want: "demo.iso"},
		{name: "带查询串", raw: "http://example.com/a/file.zip?token=1", want: "file.zip"},
		{name: "百分号编码", raw: "https://example.com/a/file%20name.zip", want: "file name.zip"},
		{name: "根路径", raw: "https://example.com/", want: "download"},
		{name: "无路径", raw: "https://example.com", want: "download"},
		{name: "目录结尾", raw: "https://example.com/dir/", want: "download"},
		{name: "非 http 协议", raw: "ftp://example.com/a.bin", wantErr: true},
		{name: "非法链接", raw: "not a url", wantErr: true},
		{name: "空链接", raw: "   ", wantErr: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := FilenameFromURL(testCase.raw)
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("期望错误，实际得到 %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("不应出错: %v", err)
			}
			if got != testCase.want {
				t.Fatalf("got=%q want=%q", got, testCase.want)
			}
		})
	}
}

// TestSpeedWindow 验证 2 秒滑动窗口测速（注入时钟）。
func TestSpeedWindow(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	meter := newSpeedMeter(clock)

	meter.Add(1000)
	if got := meter.Speed(); got != 0 {
		t.Fatalf("刚记录时速度应为 0，实际 %d", got)
	}

	now = now.Add(time.Second)
	if got := meter.Speed(); got != 1000 {
		t.Fatalf("1 秒后速度应为 1000 B/s，实际 %d", got)
	}

	meter.Add(1000)
	if got := meter.Speed(); got != 2000 {
		t.Fatalf("两个样本共 2000 字节/1 秒应为 2000 B/s，实际 %d", got)
	}

	now = now.Add(time.Second)
	if got := meter.Speed(); got != 500 {
		t.Fatalf("窗口内仅剩 1000 字节/2 秒应为 500 B/s，实际 %d", got)
	}

	now = now.Add(3 * time.Second)
	if got := meter.Speed(); got != 0 {
		t.Fatalf("窗口外样本应清零，实际 %d", got)
	}

	meter.Reset()
	if got := meter.Speed(); got != 0 {
		t.Fatalf("Reset 后速度应为 0，实际 %d", got)
	}
}
