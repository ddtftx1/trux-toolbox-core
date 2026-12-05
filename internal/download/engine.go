// engine.go 是下载任务管理器：负责任务增删、状态机、暂停/取消、事件分发，
// 并把路径解析（DL-04）与下载核心（DL-02）串起来供 UI 使用。
package download

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
)

// eventBuffer 是事件通道缓冲；UI 按需消费，进度事件已按 10Hz 节流。
const eventBuffer = 1024

// intent 表示 ctx 取消的意图：暂停（保留临时文件）或取消（清理临时文件）。
type intent int

const (
	intentNone intent = iota
	intentPause
	intentCancel
)

// Engine 管理所有下载任务。
type Engine struct {
	downloader *Downloader
	home       string
	homeErr    error
	dir        string
	fallback   bool

	mu      sync.Mutex
	tasks   []*Task
	cancels map[string]context.CancelFunc
	intents map[string]intent
	used    map[string]string // Dest -> TaskID，任务级预约，避免两个任务抢同一临时文件
	seq     int
	closed  bool

	events chan Event
}

// NewEngine 创建下载引擎；不发起任何网络请求。
func NewEngine(opts Options) *Engine {
	engine := &Engine{
		downloader: NewDownloader(opts),
		cancels:    make(map[string]context.CancelFunc),
		intents:    make(map[string]intent),
		used:       make(map[string]string),
		events:     make(chan Event, eventBuffer),
	}
	home, err := ResolveHomeDir(opts.HomeDir)
	if err != nil {
		engine.homeErr = err
		return engine
	}
	engine.home = home
	engine.dir, engine.fallback = DefaultDownloadDir(home)
	return engine
}

// Events 返回事件通道，UI 通过它接收状态、进度与日志。
func (e *Engine) Events() <-chan Event { return e.events }

// DownloadDir 返回默认下载目录，以及是否因为未授权存储而回退（DL-04）。
func (e *Engine) DownloadDir() (string, bool) { return e.dir, e.fallback }

// Add 创建一个任务：校验 URL、确定默认目录与不冲突的文件名。
// Dest 在锁内从引擎的预约表中分配，含 .truxpart/.truxmeta 在内都不会与其他任务冲突。
func (e *Engine) Add(rawURL string) (*Task, error) {
	if e.homeErr != nil {
		return nil, e.homeErr
	}
	if e.dir == "" {
		return nil, errors.New(errNoDownloadDirText)
	}
	trimmed := strings.TrimSpace(rawURL)
	name, err := FilenameFromURL(trimmed)
	if err != nil {
		return nil, err
	}

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, errors.New(errEngineClosedText)
	}
	e.seq++
	id := fmt.Sprintf("dl-%d", e.seq)
	dest := uniqueDest(e.dir, name, e.used, id)
	task := &Task{
		ID:     id,
		URL:    trimmed,
		Dest:   dest,
		Status: StatusPending,
	}
	e.used[dest] = id
	e.tasks = append(e.tasks, task)
	snapshot := *task
	e.mu.Unlock()

	e.emit(Event{Kind: eventLog, TaskID: task.ID, Message: fmt.Sprintf(logAddedText, filepath.Base(dest))})
	return &snapshot, nil
}

// Tasks 返回任务快照列表（按创建顺序）。
func (e *Engine) Tasks() []Task {
	e.mu.Lock()
	defer e.mu.Unlock()
	snapshot := make([]Task, len(e.tasks))
	for index, task := range e.tasks {
		snapshot[index] = *task
	}
	return snapshot
}

// Task 返回单个任务快照。
func (e *Engine) Task(id string) (Task, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	task := e.findLocked(id)
	if task == nil {
		return Task{}, false
	}
	return *task, true
}

// Start 开始或继续一个任务。
func (e *Engine) Start(id string) { e.start(id, false) }

// StartForce 忽略已有临时文件与元数据，强制重新下载（ETag 变化确认后用）。
func (e *Engine) StartForce(id string) { e.start(id, true) }

// start 是 Start / StartForce 的实现。
func (e *Engine) start(id string, force bool) {
	e.mu.Lock()
	task := e.findLocked(id)
	if task == nil || e.closed || task.Status == StatusRunning {
		e.mu.Unlock()
		return
	}
	e.ensureDestLocked(task)
	ctx, cancel := context.WithCancel(context.Background())
	e.cancels[id] = cancel
	e.intents[id] = intentNone
	task.Status = StatusRunning
	task.Err = nil
	task.Speed = 0
	if force {
		task.Done = 0
		task.Total = 0
	}
	rawURL := task.URL
	dest := task.Dest
	e.mu.Unlock()

	if force {
		removeFile(partPath(dest))
		removeFile(metaPath(dest))
	}
	e.emit(Event{Kind: eventState, TaskID: id, Status: StatusRunning})
	e.emit(Event{Kind: eventLog, TaskID: id, Message: logStartText})
	go e.run(ctx, id, rawURL, dest, force)
}

// run 在后台执行一次下载并更新任务状态。
func (e *Engine) run(ctx context.Context, id, rawURL, dest string, force bool) {
	logf := func(text string) {
		e.emit(Event{Kind: eventLog, TaskID: id, Message: text})
	}
	onProgress := func(progress Progress) {
		e.mu.Lock()
		if task := e.findLocked(id); task != nil {
			task.Done = progress.Done
			task.Total = progress.Total
			task.Speed = progress.Speed
		}
		e.mu.Unlock()
		e.emit(Event{
			Kind:   eventProgress,
			TaskID: id,
			Done:   progress.Done,
			Total:  progress.Total,
			Speed:  progress.Speed,
		})
	}

	result, err := e.downloader.Download(ctx, DownloadRequest{
		URL:   rawURL,
		Dest:  dest,
		Force: force,
		Log:   logf,
	}, onProgress)

	e.mu.Lock()
	task := e.findLocked(id)
	statusIntent := e.intents[id]
	delete(e.intents, id)
	if cancel, ok := e.cancels[id]; ok {
		cancel()
		delete(e.cancels, id)
	}
	if task == nil {
		e.mu.Unlock()
		return
	}
	var status Status
	var taskErr error
	switch {
	case err == nil:
		status = StatusDone
		taskErr = nil
	case errors.Is(err, context.Canceled):
		if statusIntent == intentCancel {
			status = StatusCanceled
		} else {
			status = StatusPaused
		}
		taskErr = nil
	default:
		status = StatusFailed
		taskErr = err
	}
	e.mu.Unlock()

	// 取消语义：先清理临时文件，再发布 Canceled，保证 UI 看到状态时已清理完成。
	if status == StatusCanceled {
		removeFile(partPath(dest))
		removeFile(metaPath(dest))
	}

	e.mu.Lock()
	if current := e.findLocked(id); current != nil {
		current.Status = status
		current.Err = taskErr
		current.Speed = 0
		switch status {
		case StatusDone:
			current.Done = result.Total
			current.Total = result.Total
		case StatusPaused:
			current.Done = result.Done
			if result.Total > 0 {
				current.Total = result.Total
			}
		case StatusFailed:
			current.Done = result.Done
			if result.Total > 0 {
				current.Total = result.Total
			}
		}
	}
	done, total := result.Done, result.Total
	if status == StatusDone {
		done, total = result.Total, result.Total
	}
	e.mu.Unlock()

	switch status {
	case StatusPaused:
		e.emit(Event{Kind: eventLog, TaskID: id, Message: logPausedText})
	case StatusCanceled:
		e.emit(Event{Kind: eventLog, TaskID: id, Message: logCanceledText})
	case StatusFailed:
		e.emit(Event{Kind: eventLog, TaskID: id, Message: fmt.Sprintf(logFailedText, taskErr)})
	}
	e.emit(Event{
		Kind:   eventState,
		TaskID: id,
		Status: status,
		Err:    taskErr,
		Done:   done,
		Total:  total,
	})
}

// Pause 暂停正在运行的任务；ctx 取消后保留 .truxpart 与元数据。
func (e *Engine) Pause(id string) {
	e.mu.Lock()
	task := e.findLocked(id)
	if task == nil || task.Status != StatusRunning {
		e.mu.Unlock()
		return
	}
	// 用户已取消或引擎已关闭时，cancel/pause 语义有优先级：不能被暂停覆盖。
	if intent := e.intents[id]; intent == intentCancel {
		e.mu.Unlock()
		return
	}
	e.intents[id] = intentPause
	cancel := e.cancels[id]
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Cancel 取消任务；运行中的会保留临时文件直到后台退出，再清理临时文件。
func (e *Engine) Cancel(id string) {
	e.mu.Lock()
	task := e.findLocked(id)
	if task == nil {
		e.mu.Unlock()
		return
	}
	switch task.Status {
	case StatusRunning:
		e.intents[id] = intentCancel
		cancel := e.cancels[id]
		e.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return
	case StatusPending, StatusPaused, StatusFailed:
		task.Status = StatusCanceled
		task.Err = nil
		task.Done = 0
		task.Total = 0
		task.Speed = 0
		dest := task.Dest
		e.mu.Unlock()
		removeFile(partPath(dest))
		removeFile(metaPath(dest))
		e.emit(Event{Kind: eventLog, TaskID: id, Message: logCanceledText})
		e.emit(Event{Kind: eventState, TaskID: id, Status: StatusCanceled})
		return
	default:
		e.mu.Unlock()
	}
}

// ClearDone 移除已完成任务，返回移除数量。
func (e *Engine) ClearDone() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	kept := make([]*Task, 0, len(e.tasks))
	cleared := 0
	for _, task := range e.tasks {
		if task.Status == StatusDone {
			cleared++
			if holder, ok := e.used[task.Dest]; ok && holder == task.ID {
				delete(e.used, task.Dest)
			}
			continue
		}
		kept = append(kept, task)
	}
	e.tasks = kept
	return cleared
}

// Close 暂停所有运行中的任务并关闭引擎；引擎不再接受新任务。
// 语义是「暂停」：保留 .truxpart/.truxmeta 供下次续传，不删除数据。
func (e *Engine) Close() {
	e.mu.Lock()
	e.closed = true
	cancels := make([]context.CancelFunc, 0, len(e.cancels))
	for id, cancel := range e.cancels {
		// 用户已请求取消的任务保持取消；其余按暂停处理（保留临时文件）。
		if e.intents[id] != intentCancel {
			e.intents[id] = intentPause
		}
		cancels = append(cancels, cancel)
	}
	e.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// findLocked 按 ID 查找任务，调用方需持有锁。
func (e *Engine) findLocked(id string) *Task {
	for _, task := range e.tasks {
		if task.ID == id {
			return task
		}
	}
	return nil
}

// ensureDestLocked 在开始下载前再次校验 Dest 独占性；若与其他任务冲突则重新分配。
// 调用方需持有 e.mu。
func (e *Engine) ensureDestLocked(task *Task) {
	for _, other := range e.tasks {
		if other.ID == task.ID || other.Dest != task.Dest {
			continue
		}
		name := filepath.Base(task.Dest)
		oldDest := task.Dest
		if holder, ok := e.used[oldDest]; ok && holder == task.ID {
			delete(e.used, oldDest)
		}
		task.Dest = uniqueDest(e.dir, name, e.used, task.ID)
		e.used[task.Dest] = task.ID
		return
	}
	if _, ok := e.used[task.Dest]; !ok {
		e.used[task.Dest] = task.ID
	}
}

// emit 非阻塞发送事件；UI 未消费时丢弃，不阻塞下载协程。
func (e *Engine) emit(event Event) {
	select {
	case e.events <- event:
	default:
	}
}
