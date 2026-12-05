// engine_test.go 覆盖任务管理器行为：默认目录回退与文件名冲突（DL-04）、
// 状态机 Pending→Running→Done/Paused/Canceled（DL-02）。
package download

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// waitStatus 轮询等待任务到达期望状态。
func waitStatus(t *testing.T, engine *Engine, id string, want Status, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		task, ok := engine.Task(id)
		if !ok {
			t.Fatalf("任务 %s 不存在", id)
		}
		if task.Status == want {
			return
		}
		if task.Status == StatusFailed && want != StatusFailed {
			t.Fatalf("任务 %s 失败: %v", id, task.Err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	task, _ := engine.Task(id)
	t.Fatalf("等待任务 %s 到达状态 %v 超时，当前 %v", id, want, task.Status)
}

// waitDonePositive 轮询等待任务进度大于 0。
func waitDonePositive(t *testing.T, engine *Engine, id string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		task, ok := engine.Task(id)
		if !ok {
			t.Fatalf("任务 %s 不存在", id)
		}
		if task.Status == StatusFailed {
			t.Fatalf("任务 %s 失败: %v", id, task.Err)
		}
		if task.Done > 0 {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("等待任务 %s 产生进度超时", id)
}

// TestDownloadNoStorageFallback 验证默认目录回退与文件名冲突避让（DL-04）。
func TestDownloadNoStorageFallback(t *testing.T) {
	home := t.TempDir()

	dir, fallback := DefaultDownloadDir(home)
	if !fallback {
		t.Fatalf("不存在 %s 时应回退并提示未授权存储", filepath.Join(home, "storage", "downloads"))
	}
	if dir != home {
		t.Fatalf("回退目录应为 %s，实际 %s", home, dir)
	}

	engine := NewEngine(Options{HomeDir: home})
	t.Cleanup(engine.Close)
	task, err := engine.Add("http://example.com/files/a.bin")
	if err != nil {
		t.Fatalf("添加任务失败: %v", err)
	}
	if filepath.Dir(task.Dest) != home {
		t.Fatalf("Dest 应落在 HomeDir，实际 %s", task.Dest)
	}
	if filepath.Base(task.Dest) != "a.bin" {
		t.Fatalf("文件名应为 a.bin，实际 %s", filepath.Base(task.Dest))
	}

	// 目标已存在时加「 (1)」。
	if err := os.WriteFile(task.Dest, []byte("occupied"), 0o644); err != nil {
		t.Fatalf("创建占位文件失败: %v", err)
	}
	second, err := engine.Add("http://example.com/files/a.bin")
	if err != nil {
		t.Fatalf("添加第二个任务失败: %v", err)
	}
	if filepath.Base(second.Dest) != "a (1).bin" {
		t.Fatalf("冲突文件名应为 a (1).bin，实际 %s", filepath.Base(second.Dest))
	}

	// 有 ~/storage/downloads 时不回退。
	downloads := filepath.Join(home, "storage", "downloads")
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatalf("创建下载目录失败: %v", err)
	}
	dir, fallback = DefaultDownloadDir(home)
	if fallback || dir != downloads {
		t.Fatalf("存在下载目录时应直接使用，dir=%s fallback=%v", dir, fallback)
	}
	engineWithStorage := NewEngine(Options{HomeDir: home})
	t.Cleanup(engineWithStorage.Close)
	third, err := engineWithStorage.Add("http://example.com/files/b.bin")
	if err != nil {
		t.Fatalf("添加任务失败: %v", err)
	}
	want := filepath.Join(downloads, "b.bin")
	if third.Dest != want {
		t.Fatalf("Dest 应为 %s，实际 %s", want, third.Dest)
	}
}

// TestStatusTransitions 验证任务状态机与临时文件生命周期。
func TestStatusTransitions(t *testing.T) {
	content := testContent(2 * 1024 * 1024)
	server := newTestFileServer(t, content)
	server.setThrottle(6 * time.Millisecond)
	home := t.TempDir()
	engine := NewEngine(Options{HomeDir: home})
	t.Cleanup(engine.Close)

	// 完整下载：Pending → Running → Done。
	completeTask, err := engine.Add(server.URL("/a.bin"))
	if err != nil {
		t.Fatalf("添加任务失败: %v", err)
	}
	if completeTask.Status != StatusPending {
		t.Fatalf("新任务应为 Pending，实际 %v", completeTask.Status)
	}
	engine.Start(completeTask.ID)
	running, ok := engine.Task(completeTask.ID)
	if !ok || running.Status != StatusRunning {
		t.Fatalf("Start 后应立即 Running，实际 %v", running.Status)
	}
	waitStatus(t, engine, completeTask.ID, StatusDone, 10*time.Second)
	assertFileContent(t, completeTask.Dest, content)
	assertNoTempFiles(t, completeTask.Dest)

	// 暂停 → 续传 → 完成。
	pauseTask, err := engine.Add(server.URL("/b.bin"))
	if err != nil {
		t.Fatalf("添加任务失败: %v", err)
	}
	engine.Start(pauseTask.ID)
	waitDonePositive(t, engine, pauseTask.ID, 10*time.Second)
	engine.Pause(pauseTask.ID)
	waitStatus(t, engine, pauseTask.ID, StatusPaused, 10*time.Second)
	paused, _ := engine.Task(pauseTask.ID)
	if paused.Done == 0 {
		t.Fatal("暂停时应保留已完成进度")
	}
	if _, ok := fileSize(partPath(paused.Dest)); !ok {
		t.Fatal("暂停后应保留 .truxpart")
	}
	engine.Start(pauseTask.ID)
	waitStatus(t, engine, pauseTask.ID, StatusDone, 10*time.Second)
	assertFileContent(t, pauseTask.Dest, content)
	assertNoTempFiles(t, pauseTask.Dest)

	// 取消：Canceled 且清理临时文件。
	cancelTask, err := engine.Add(server.URL("/c.bin"))
	if err != nil {
		t.Fatalf("添加任务失败: %v", err)
	}
	engine.Start(cancelTask.ID)
	waitDonePositive(t, engine, cancelTask.ID, 10*time.Second)
	engine.Cancel(cancelTask.ID)
	waitStatus(t, engine, cancelTask.ID, StatusCanceled, 10*time.Second)
	canceled, _ := engine.Task(cancelTask.ID)
	if _, ok := fileSize(partPath(canceled.Dest)); ok {
		t.Fatal("取消后不应保留 .truxpart")
	}
	if _, ok := fileSize(metaPath(canceled.Dest)); ok {
		t.Fatal("取消后不应保留 .truxmeta")
	}
}
