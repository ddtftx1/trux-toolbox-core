// fix_test.go 覆盖 M4 审查修复项：Dest 预约/Start 校验、meta 缺失信任、超大 part、
// Accept-Ranges 探测、gzip 关闭、完成大小校验、Last-Modified 比较、Close/Resume、
// 单 waiter、Pause/Cancel 优先级、idle 超时与网络文本净化。
package download

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// TestDestReservedAcrossPendingTasks 验证同一 URL 连续新增两次得到不同 Dest。
func TestDestReservedAcrossPendingTasks(t *testing.T) {
	home := t.TempDir()
	engine := NewEngine(Options{HomeDir: home})
	t.Cleanup(engine.Close)

	first, err := engine.Add("http://example.com/files/same.bin")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	second, err := engine.Add("http://example.com/files/same.bin")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if first.Dest == second.Dest {
		t.Fatalf("两个待开始任务的 Dest 不应相同：%s", first.Dest)
	}
	if filepath.Base(second.Dest) != "same (1).bin" {
		t.Fatalf("第二个任务文件名 = %s，期望 same (1).bin", filepath.Base(second.Dest))
	}

	// 已存在的 .truxpart 也不能被新任务抢用。
	occupied := filepath.Join(home, "occupied.bin")
	if err := os.WriteFile(partPath(occupied), []byte("partial"), 0o644); err != nil {
		t.Fatalf("写入占位 part: %v", err)
	}
	third, err := engine.Add("http://example.com/files/occupied.bin")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if third.Dest == occupied {
		t.Fatalf("存在 %s 时新任务应避让，实际 %s", partPath(occupied), third.Dest)
	}
}

// TestStartRevalidatesDest 验证 Start 前再次校验 Dest，冲突时重新分配。
func TestStartRevalidatesDest(t *testing.T) {
	content := testContent(64 * 1024)
	server := newTestFileServer(t, content)
	engine := NewEngine(Options{HomeDir: t.TempDir()})
	t.Cleanup(engine.Close)

	first, err := engine.Add(server.URL("/a.bin"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	second, err := engine.Add(server.URL("/b.bin"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	// 人为制造冲突，模拟历史状态/异常写入。
	engine.mu.Lock()
	engine.tasks[1].Dest = engine.tasks[0].Dest
	engine.mu.Unlock()

	engine.Start(second.ID)
	waitStatus(t, engine, second.ID, StatusDone, 10*time.Second)
	firstTask, _ := engine.Task(first.ID)
	secondTask, _ := engine.Task(second.ID)
	if firstTask.Dest == secondTask.Dest {
		t.Fatalf("Start 前应重新分配冲突的 Dest，实际都是 %s", secondTask.Dest)
	}
	assertFileContent(t, secondTask.Dest, content)
}

// TestMetaMissingPartDiscarded 验证没有 .truxmeta 时不信任 .truxpart，重新下载得到正确内容。
func TestMetaMissingPartDiscarded(t *testing.T) {
	content := testContent(300 * 1024)
	server := newTestFileServer(t, content)
	url := server.URL("/missingmeta.bin")
	dest := filepath.Join(t.TempDir(), "missingmeta.bin")

	// 空洞的 .truxpart（大小恰好等于远端），没有 meta。
	sparse := make([]byte, len(content))
	copy(sparse[len(sparse)-4096:], content[len(sparse)-4096:])
	if err := os.WriteFile(partPath(dest), sparse, 0o644); err != nil {
		t.Fatalf("写入 sparse part: %v", err)
	}

	result, err := newTestDownloader().Download(context.Background(), DownloadRequest{URL: url, Dest: dest}, nil)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if result.Total != int64(len(content)) || result.Done != int64(len(content)) {
		t.Fatalf("result = %+v，期望 %d 字节", result, len(content))
	}
	assertFileContent(t, dest, content)
	assertNoTempFiles(t, dest)
}

// TestOversizedPartDiscarded 验证大于远端的 .truxpart 被丢弃后重新下载。
func TestOversizedPartDiscarded(t *testing.T) {
	content := testContent(200 * 1024)
	server := newTestFileServer(t, content)
	url := server.URL("/oversized.bin")
	dest := filepath.Join(t.TempDir(), "oversized.bin")

	stale := make([]byte, 400*1024)
	for i := range stale {
		stale[i] = 0xAA
	}
	if err := os.WriteFile(partPath(dest), stale, 0o644); err != nil {
		t.Fatalf("写入超大 part: %v", err)
	}
	result, err := newTestDownloader().Download(context.Background(), DownloadRequest{URL: url, Dest: dest}, nil)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if result.Total != int64(len(content)) {
		t.Fatalf("result.Total = %d，期望 %d", result.Total, len(content))
	}
	assertFileContent(t, dest, content)
}

// TestAcceptRangesDetectedWithoutHeader 验证服务器不发 Accept-Ranges 但支持 Range 时仍能分段。
func TestAcceptRangesDetectedWithoutHeader(t *testing.T) {
	content := testContent(128 * 1024)
	total := int64(len(content))
	var rangeRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.FormatInt(total, 10))
			w.WriteHeader(http.StatusOK)
			return
		}
		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "" {
			w.Header().Set("Content-Length", strconv.FormatInt(total, 10))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return
		}
		start, end, ok := parseTestRange(rangeHeader, total)
		if !ok {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		rangeRequests.Add(1)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(content[start : end+1])
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "noheader.bin")
	result, err := newTestDownloader().Download(context.Background(), DownloadRequest{URL: server.URL + "/f.bin", Dest: dest}, nil)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if result.Total != total {
		t.Fatalf("result.Total = %d，期望 %d", result.Total, total)
	}
	if rangeRequests.Load() == 0 {
		t.Fatal("应当在 Accept-Ranges 缺失时用 Range 探测并分段下载")
	}
	assertFileContent(t, dest, content)
}

// TestGzipDisabledKeepsRawBytes 验证禁止自动解压：落盘字节与远端实体一致、不发送 Accept-Encoding。
func TestGzipDisabledKeepsRawBytes(t *testing.T) {
	entity := []byte("raw entity bytes that must not be decompressed")
	total := int64(len(entity))
	var sentAcceptEncoding bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if encoding := r.Header.Get("Accept-Encoding"); encoding != "" {
			sentAcceptEncoding = true
		}
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.FormatInt(total, 10))
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Length", strconv.FormatInt(total, 10))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(entity)
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "raw.bin")
	result, err := newTestDownloader().Download(context.Background(), DownloadRequest{URL: server.URL + "/raw.bin", Dest: dest}, nil)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if sentAcceptEncoding {
		t.Fatal("下载 Transport 应禁用自动压缩（DisableCompression）")
	}
	if result.Total != total || result.Done != total {
		t.Fatalf("result = %+v，期望 %d/%d", result, total, total)
	}
	got, readErr := os.ReadFile(dest)
	if readErr != nil {
		t.Fatalf("读取: %v", readErr)
	}
	if string(got) != string(entity) {
		t.Fatalf("落盘内容 = %q，期望原始实体 %q", got, entity)
	}
}

// TestStreamSizeMismatchFails 验证单段下载完成时大小与远端声明不一致会失败。
func TestStreamSizeMismatchFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "1000")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Length", "500")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 500))
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "short.bin")
	_, err := newTestDownloader().Download(context.Background(), DownloadRequest{URL: server.URL + "/short.bin", Dest: dest}, nil)
	if err == nil || !strings.Contains(err.Error(), "不一致") {
		t.Fatalf("错误 = %v，期望大小不一致错误", err)
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Fatal("大小不一致时不应生成完成文件")
	}
}

// TestLastModifiedMismatchDetected 验证 ETag 相同但 Last-Modified 变化时也判定远端已变化。
func TestLastModifiedMismatchDetected(t *testing.T) {
	content := testContent(200 * 1024)
	server := newTestFileServer(t, content)
	server.setETag(`"same"`)
	server.setLastModified("Tue, 02 Jan 2024 00:00:00 GMT")
	url := server.URL("/lm.bin")
	dest := filepath.Join(t.TempDir(), "lm.bin")
	seedPartial(t, dest, url, `"same"`, int64(len(content)), content[:50*1024])

	_, err := newTestDownloader().Download(context.Background(), DownloadRequest{URL: url, Dest: dest}, nil)
	if !errors.Is(err, ErrETagMismatch) {
		t.Fatalf("错误 = %v，期望 ErrETagMismatch", err)
	}
}

// TestMetaSaveFailureAbortsDownload 验证 .truxmeta 写失败时中断下载（不能留下不可信临时文件）。
func TestMetaSaveFailureAbortsDownload(t *testing.T) {
	content := testContent(64 * 1024)
	server := newTestFileServer(t, content)
	dest := filepath.Join(t.TempDir(), "metafail.bin")
	// 占住 savePartMeta 的临时路径，使 WriteFile 失败。
	if err := os.Mkdir(metaPath(dest)+".tmp", 0o755); err != nil {
		t.Fatalf("创建占位目录: %v", err)
	}
	_, err := newTestDownloader().Download(context.Background(), DownloadRequest{URL: server.URL("/m.bin"), Dest: dest}, nil)
	if err == nil || !strings.Contains(err.Error(), "元数据") {
		t.Fatalf("错误 = %v，期望续传元数据写入失败", err)
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Fatal("元数据写失败时不应生成完成文件")
	}
}

// TestIdleTimeoutRetriesAndFails 验证连接空闲超时会重试并在耗尽后失败（不会永久挂起）。
func TestIdleTimeoutRetriesAndFails(t *testing.T) {
	const total = 1024
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(total))
			w.WriteHeader(http.StatusOK)
			return
		}
		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "" {
			w.Header().Set("Content-Length", strconv.Itoa(total))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(make([]byte, total))
			return
		}
		start, end, ok := parseTestRange(rangeHeader, total)
		if !ok {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.WriteHeader(http.StatusPartialContent)
		if start == 0 && end == 0 {
			// Range 探测请求：正常返回 1 字节（避免探测阶段自己超时）。
			_, _ = w.Write([]byte{0})
			return
		}
		if flusher, okFlush := w.(http.Flusher); okFlush {
			flusher.Flush()
		}
		// 写完响应头后不再发送数据，等待客户端超时取消。
		<-r.Context().Done()
	}))
	defer server.Close()

	downloader := newTestDownloader()
	downloader.idleTimeout = 80 * time.Millisecond
	dest := filepath.Join(t.TempDir(), "idle.bin")
	start := time.Now()
	_, err := downloader.Download(context.Background(), DownloadRequest{URL: server.URL + "/idle.bin", Dest: dest}, nil)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("空闲连接应在重试耗尽后失败")
	}
	if elapsed > 5*time.Second {
		t.Fatalf("空闲超时耗时 %v 过长（应每次 attempt 快速失败）", elapsed)
	}
}

// TestEngineClosePauses 验证 Engine.Close 语义为暂停（保留 .truxpart 与 meta）。
func TestEngineClosePauses(t *testing.T) {
	content := testContent(2 * 1024 * 1024)
	server := newTestFileServer(t, content)
	server.setThrottle(5 * time.Millisecond)
	engine := NewEngine(Options{HomeDir: t.TempDir()})
	task, err := engine.Add(server.URL("/close.bin"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	engine.Start(task.ID)
	waitDonePositive(t, engine, task.ID, 10*time.Second)
	engine.Close()
	waitStatus(t, engine, task.ID, StatusPaused, 10*time.Second)

	paused, _ := engine.Task(task.ID)
	if _, ok := fileSize(partPath(paused.Dest)); !ok {
		t.Fatal("Close 后应保留 .truxpart")
	}
	if _, ok := fileSize(metaPath(paused.Dest)); !ok {
		t.Fatal("Close 后应保留 .truxmeta")
	}
	// 已关闭后不再接受新任务。
	if _, addErr := engine.Add("http://example.com/files/new.bin"); addErr == nil {
		t.Fatal("Close 后 Add 应返回错误")
	}
}

// TestPauseCancelPriority 验证取消优先于暂停（两个顺序都成立）。
func TestPauseCancelPriority(t *testing.T) {
	content := testContent(2 * 1024 * 1024)
	server := newTestFileServer(t, content)
	server.setThrottle(5 * time.Millisecond)

	first := NewEngine(Options{HomeDir: t.TempDir()})
	t.Cleanup(first.Close)
	task, err := first.Add(server.URL("/pc1.bin"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	first.Start(task.ID)
	waitDonePositive(t, first, task.ID, 10*time.Second)
	first.Pause(task.ID)
	first.Cancel(task.ID) // 暂停之后立刻取消：取消应胜出
	waitStatus(t, first, task.ID, StatusCanceled, 10*time.Second)
	canceled, _ := first.Task(task.ID)
	if _, ok := fileSize(partPath(canceled.Dest)); ok {
		t.Fatal("取消后不应保留 .truxpart")
	}

	second := NewEngine(Options{HomeDir: t.TempDir()})
	t.Cleanup(second.Close)
	task2, err := second.Add(server.URL("/pc2.bin"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	second.Start(task2.ID)
	waitDonePositive(t, second, task2.ID, 10*time.Second)
	second.Cancel(task2.ID)
	second.Pause(task2.ID) // 取消之后暂停不得覆盖取消
	waitStatus(t, second, task2.ID, StatusCanceled, 10*time.Second)
}

// TestModelWaiterSingleAndResume 验证同一时刻只有一个轮询 waiter，Resume 不重复起。
func TestModelWaiterSingleAndResume(t *testing.T) {
	model := New(Options{HomeDir: t.TempDir()})
	cmd := model.Init()
	if cmd == nil || !model.waiting {
		t.Fatal("Init 应启动事件轮询 waiter")
	}
	if extra := model.waitEvent(); extra != nil {
		t.Fatal("已有 waiter 时不应重复启动")
	}
	if resume := model.Resume(); resume != nil {
		t.Fatal("已有 waiter 时 Resume 不应重复启动")
	}
	updated, next := model.Update(downloadPollMsg{})
	model = updated.(*Model)
	if next == nil || !model.waiting {
		t.Fatal("轮询消息处理后应重置并重新挂起 waiter")
	}
	// Close 后旧 tick 会失效，再次 Resume 必须能重新挂起（恢复离开模块期间的丢消息）。
	model.Close()
	if model.waiting {
		t.Fatal("Close 应清除等待标记")
	}
	if resume := model.Resume(); resume == nil {
		t.Fatal("Close 后 Resume 应重新挂起 waiter")
	}
}

// TestModelClosePausesAndResumeRefreshes 验证下载模块 Close 暂停任务、Resume 刷新快照。
func TestModelClosePausesAndResumeRefreshes(t *testing.T) {
	content := testContent(2 * 1024 * 1024)
	server := newTestFileServer(t, content)
	server.setThrottle(5 * time.Millisecond)
	model := New(Options{HomeDir: t.TempDir()})
	task, err := model.engine.Add(server.URL("/model.bin"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	model.refresh()
	model.engine.Start(task.ID)
	waitDonePositive(t, model.engine, task.ID, 10*time.Second)

	model.Close()
	waitStatus(t, model.engine, task.ID, StatusPaused, 10*time.Second)
	paused, _ := model.engine.Task(task.ID)
	if _, ok := fileSize(partPath(paused.Dest)); !ok {
		t.Fatal("Model.Close 后应保留 .truxpart 供续传")
	}

	model.waiting = false
	if cmd := model.Resume(); cmd == nil {
		t.Fatal("Resume 应恢复一个 waiter")
	}
	found := false
	for _, snapshot := range model.tasks {
		if snapshot.ID == task.ID && snapshot.Status == StatusPaused {
			found = true
		}
	}
	if !found {
		t.Fatal("Resume 应刷新任务快照为暂停状态")
	}
}

// TestViewSanitizesNetworkText 验证下载日志/文件名中的控制字符不会进入 View。
func TestViewSanitizesNetworkText(t *testing.T) {
	model := New(Options{HomeDir: t.TempDir()})
	model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	model.logs = append(model.logs, "[00:00:00] 失败\x1b[2J注入\n换行")
	model.tasks = append(model.tasks, Task{
		ID:     "dl-1",
		URL:    "http://example.com/x.bin",
		Dest:   filepath.Join(t.TempDir(), "bad\x1b[2Jname.bin"),
		Status: StatusPending,
	})
	view := model.View()
	if strings.Contains(view, "\x1b") {
		t.Fatalf("View 残留 ESC：%q", view)
	}
	if strings.Contains(view, "\r") {
		t.Fatalf("View 残留回车：%q", view)
	}
}
