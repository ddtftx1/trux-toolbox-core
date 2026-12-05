// downloader.go 实现单任务下载核心（SPEC DL-02）：
// HEAD 探测 Content-Length/ETag/Last-Modified → 写续传元数据 → 4 路 Range 并发分段
// （WriteAt 按偏移落盘）→ 失败指数退避重试 → 完成后 .truxpart 原子 Rename 为 dest，
// 并删除 .truxmeta。暂停/中断只 cancel ctx，保留 .truxpart 与 .truxmeta 供续传。
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// defaultSegments 是默认并发分段数（SPEC DL-02）。
	defaultSegments = 4
	// defaultAttempts 是单个请求的总尝试次数：首次 + 3 次重试。
	defaultAttempts = 4
	// progressInterval 是进度回调节流间隔（约 10Hz）。
	progressInterval = 100 * time.Millisecond
	// copyBufferSize 是分段拷贝缓冲区大小。
	copyBufferSize = 32 * 1024
	// defaultIdleTimeout 是单次请求/数据读取的空闲超时。
	defaultIdleTimeout = 60 * time.Second
	// probeTimeout 是 HEAD/Range 探测（含响应体读取）的总超时。
	probeTimeout = 30 * time.Second
)

// 内部错误。
var (
	// errRangeUnsupported 表示请求 Range 却收到 200，需要退化为单段下载。
	errRangeUnsupported = errors.New(errRangeUnsupportedText)
	// errIdleTimeout 表示连接长时间没有数据（作为 context 取消原因传递）。
	errIdleTimeout = errors.New(errIdleTimeoutText)
)

// Downloader 执行单个下载任务，可被 Engine 或多个测试独立使用。
type Downloader struct {
	client      *http.Client
	segments    int
	attempts    int
	idleTimeout time.Duration
	retryDelay  func(attempt int) time.Duration
	now         func() time.Time
}

// DownloadRequest 描述一次下载。
type DownloadRequest struct {
	// URL 是 http/https 下载链接。
	URL string
	// Dest 是最终文件路径（.truxpart 与 .truxmeta 由引擎在同目录生成）。
	Dest string
	// Force 为 true 时忽略已有临时文件与元数据，强制从零下载。
	Force bool
	// Log 接收面向用户的日志；可为 nil。
	Log func(text string)
}

// DownloadResult 是一次下载的结果。
type DownloadResult struct {
	Total int64
	Done  int64
}

// probeResult 是 HEAD/Range 探测结果。
type probeResult struct {
	Total        int64
	ETag         string
	LastModified string
	AcceptRanges bool
}

// segmentState 是一段的字节区间与已写入长度。
type segmentState struct {
	Start int64
	End   int64
	Index int
	Count int
	done  atomic.Int64
}

// NewDownloader 创建下载器。
func NewDownloader(opts Options) *Downloader {
	return &Downloader{
		client:      newHTTPClient(opts),
		segments:    defaultSegments,
		attempts:    defaultAttempts,
		idleTimeout: defaultIdleTimeout,
		retryDelay:  exponentialDelay,
		now:         time.Now,
	}
}

// exponentialDelay 返回指数退避：1s / 2s / 4s ...（仅重试场景使用）。
func exponentialDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 10 {
		attempt = 10
	}
	return time.Duration(1<<uint(attempt-1)) * time.Second
}

// Download 下载 URL 到 Dest，完成后返回结果；失败/取消时保留临时文件与元数据。
func (d *Downloader) Download(ctx context.Context, req DownloadRequest, onProgress func(Progress)) (DownloadResult, error) {
	var result DownloadResult
	logf := req.Log
	if logf == nil {
		logf = func(string) {}
	}
	if err := validateURL(req.URL); err != nil {
		return result, err
	}
	if req.Dest == "" {
		return result, errors.New(errEmptyDestText)
	}

	finalPath := req.Dest
	part := partPath(finalPath)
	metaTarget := metaPath(finalPath)

	if req.Force {
		removeFile(part)
		removeFile(metaTarget)
	}
	if dir := filepath.Dir(finalPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return result, fmt.Errorf(errMkdirText, err)
		}
	}

	probe, err := d.probe(ctx, req.URL, logf)
	if err != nil {
		return result, err
	}
	result.Total = probe.Total

	stored, partSize, partExists, resumeErr := d.loadResumeState(finalPath, req.URL, probe, req.Force, logf)
	if resumeErr != nil {
		return result, resumeErr
	}
	// 临时文件比远端还大：必然不是有效前缀，直接丢弃重下。
	if partExists && probe.Total > 0 && partSize > probe.Total {
		logf(logPartTooLargeText)
		removeFile(part)
		removeFile(metaTarget)
		stored = nil
		partExists = false
		partSize = 0
	}

	useRange := probe.AcceptRanges && probe.Total > 0
	if partExists && !useRange && partSize > 0 {
		logf(logRestartNoRangeText)
		removeFile(part)
		removeFile(metaTarget)
		stored = nil
		partExists = false
		partSize = 0
	}

	// 已有分段计划：验证是否仍可续传。
	var resumeStates []*segmentState
	initialDone := int64(0)
	if useRange && partExists && stored != nil && len(stored.Segments) > 0 {
		resumeStates = resumePlanFromMeta(stored, probe.Total, partSize)
		if resumeStates == nil {
			logf(logMetaStaleText)
			removeFile(part)
			removeFile(metaTarget)
			stored = nil
			partExists = false
			partSize = 0
		}
	}

	// 临时文件恰好等于远端大小：说明已下完（优先按分段计划校验）。
	if partExists && probe.Total > 0 && partSize == probe.Total {
		if resumeStates == nil || segmentsAllDone(resumeStates) {
			if err := os.Rename(part, finalPath); err != nil {
				return result, fmt.Errorf(errRenameText, err)
			}
			removeFile(metaTarget)
			result.Done = probe.Total
			logf(fmt.Sprintf(logFinalizeText, finalPath))
			if onProgress != nil {
				onProgress(Progress{Done: result.Total, Total: result.Total})
			}
			return result, nil
		}
		logf(logPartTooLargeText)
		removeFile(part)
		removeFile(metaTarget)
		resumeStates = nil
		partExists = false
		partSize = 0
	}

	if resumeStates != nil {
		for _, state := range resumeStates {
			initialDone += state.done.Load()
		}
		logf(fmt.Sprintf(logResumeText, formatBytes(initialDone), formatBytes(probe.Total)))
	} else if useRange {
		base := int64(0)
		if partExists {
			base = partSize
		}
		resumeStates = planSegments(base, probe.Total, d.segments)
		initialDone = base
		if base > 0 {
			logf(fmt.Sprintf(logResumeText, formatBytes(base), formatBytes(probe.Total)))
		}
	}

	file, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return result, fmt.Errorf(errOpenPartText, err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = file.Close()
		}
	}()

	if useRange {
		result.Done, err = d.runSegmented(ctx, file, req.URL, metaTarget, probe, resumeStates, initialDone, onProgress, logf)
		if errors.Is(err, errRangeUnsupported) {
			logf(logFallbackStreamText)
			if truncateErr := file.Truncate(0); truncateErr != nil {
				return result, fmt.Errorf(errOpenPartText, truncateErr)
			}
			result.Done, err = d.runStream(ctx, file, req.URL, metaTarget, probe, onProgress, logf)
		}
	} else {
		result.Done, err = d.runStream(ctx, file, req.URL, metaTarget, probe, onProgress, logf)
	}
	if err != nil {
		_ = file.Sync()
		return result, err
	}

	if syncErr := file.Sync(); syncErr != nil {
		return result, fmt.Errorf(errFinalizeText, syncErr)
	}
	if closeErr := file.Close(); closeErr != nil {
		closed = true
		return result, fmt.Errorf(errFinalizeText, closeErr)
	}
	closed = true
	if probe.Total <= 0 {
		result.Total = result.Done
	}
	// 完成前校验落盘大小与远端声明一致（gzip/截断/短响应都可能让 Done 与 Total 不符）。
	if probe.Total > 0 {
		if size, ok := fileSize(part); !ok || size != probe.Total || result.Done != probe.Total {
			return result, fmt.Errorf(errIncompleteSizeText, result.Done, probe.Total)
		}
	}
	if renameErr := os.Rename(part, finalPath); renameErr != nil {
		return result, fmt.Errorf(errRenameText, renameErr)
	}
	removeFile(metaTarget)
	logf(fmt.Sprintf(logFinalizeText, finalPath))
	if onProgress != nil {
		onProgress(Progress{Done: result.Total, Total: result.Total})
	}
	return result, nil
}

// loadResumeState 读取并校验续传元数据，返回可用元数据与临时文件状态。
// 远端文件已变化时返回 ErrETagMismatch，交给 UI 询问是否重下。
func (d *Downloader) loadResumeState(finalPath, rawURL string, probe probeResult, force bool, logf func(string)) (*partMeta, int64, bool, error) {
	part := partPath(finalPath)
	metaTarget := metaPath(finalPath)
	partSize, partExists := fileSize(part)
	if force {
		return nil, 0, false, nil
	}
	stored, loadErr := loadPartMeta(metaTarget)
	switch {
	case loadErr == nil:
		if stored.URL != rawURL {
			logf(logMetaStaleText)
			removeFile(part)
			removeFile(metaTarget)
			return nil, 0, false, nil
		}
		if !partExists {
			return nil, 0, false, nil
		}
		if mismatchErr := checkMetaUnchanged(stored, probe); mismatchErr != nil {
			// 原样返回 ErrETagMismatch；保留临时文件与元数据，等用户确认。
			return stored, partSize, partExists, mismatchErr
		}
		return stored, partSize, partExists, nil
	case errors.Is(loadErr, os.ErrNotExist):
		if partExists {
			// 没有元数据就无法证明 .truxpart 是连续有效前缀（分段下载可能有空洞），
			// 按大小续传/当完成品会静默产出坏文件；宁可丢弃重下（DL-02）。
			logf(logMetaMissingText)
			removeFile(part)
			removeFile(metaTarget)
			return nil, 0, false, nil
		}
		return nil, 0, false, nil
	default:
		if partExists {
			logf(logMetaCorruptText)
			removeFile(part)
			removeFile(metaTarget)
			return nil, 0, false, nil
		}
		removeFile(metaTarget)
		return nil, 0, false, nil
	}
}

// checkMetaUnchanged 校验远端文件是否与续传元数据一致（DL-02）。
func checkMetaUnchanged(meta *partMeta, probe probeResult) error {
	if meta.Total > 0 && probe.Total > 0 && meta.Total != probe.Total {
		return ErrETagMismatch
	}
	// Last-Modified 只要双方都有就始终比较（即使 ETag 存在，也避免服务器停发 ETag 时漏检）。
	if meta.LastModified != "" && probe.LastModified != "" && meta.LastModified != probe.LastModified {
		return ErrETagMismatch
	}
	if meta.ETag != "" && probe.ETag != "" && meta.ETag != probe.ETag {
		return ErrETagMismatch
	}
	return nil
}

// runSegmented 并发执行所有分段，返回已写入字节数与错误。
func (d *Downloader) runSegmented(ctx context.Context, file *os.File, rawURL, metaTarget string, probe probeResult, states []*segmentState, initialDone int64, onProgress func(Progress), logf func(string)) (int64, error) {
	if len(states) == 0 {
		return initialDone, nil
	}
	emitter := newProgressEmitter(probe.Total, initialDone, d.now, onProgress)
	if saveErr := savePartMeta(metaTarget, buildPartMeta(rawURL, probe, states)); saveErr != nil {
		// 元数据写不进去就无法安全续传，直接中断（避免留下不可信临时文件）。
		return initialDone, fmt.Errorf(errMetaSaveText, saveErr)
	}
	for _, state := range states {
		logf(logSegmentStartLine(state.Index+1, state.Count, state.Start+state.done.Load(), state.End))
	}

	segmentCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	errs := make([]error, len(states))
	var wait sync.WaitGroup
	var failed atomic.Bool
	for index, state := range states {
		wait.Add(1)
		go func(index int, state *segmentState) {
			defer wait.Done()
			if fetchErr := d.fetchSegment(segmentCtx, file, rawURL, state, emitter, logf); fetchErr != nil {
				errs[index] = fetchErr
				failed.Store(true)
				cancel()
			}
		}(index, state)
	}
	wait.Wait()
	done := emitter.done.Load()
	emitter.flush()
	// 这里只是尽力保存续传进度；失败不改变本次下载结果（失败/暂停时下次仍会安全校验）。
	if saveErr := savePartMeta(metaTarget, buildPartMeta(rawURL, probe, states)); saveErr != nil {
		logf(fmt.Sprintf(logMetaSaveFailedText, saveErr))
	}

	var firstRealErr error
	for _, fetchErr := range errs {
		if fetchErr == nil || errors.Is(fetchErr, context.Canceled) {
			continue
		}
		firstRealErr = fetchErr
		break
	}
	if firstRealErr != nil {
		return done, firstRealErr
	}
	if ctx.Err() != nil {
		return done, ctx.Err()
	}
	if failed.Load() {
		return done, context.Canceled
	}
	return done, nil
}

// idleWatchdog 在单次请求/读取空闲超时后以 errIdleTimeout 取消 attempt ctx。
type idleWatchdog struct {
	timer  *time.Timer
	cancel context.CancelCauseFunc
	window time.Duration
}

// newAttemptContext 为一次请求创建带空闲超时的 ctx；watchdog.touch 表示仍有数据。
func (d *Downloader) newAttemptContext(parent context.Context) (context.Context, *idleWatchdog) {
	window := d.idleTimeout
	if window <= 0 {
		window = defaultIdleTimeout
	}
	ctx, cancel := context.WithCancelCause(parent)
	watchdog := &idleWatchdog{
		cancel: cancel,
		window: window,
		timer:  time.AfterFunc(window, func() { cancel(errIdleTimeout) }),
	}
	return ctx, watchdog
}

// touch 重置空闲计时器。
func (w *idleWatchdog) touch() {
	if w.timer != nil {
		w.timer.Reset(w.window)
	}
}

// stop 停止计时并释放 attempt ctx；不覆盖已记录的首个取消原因。
func (w *idleWatchdog) stop() {
	if w.timer != nil {
		w.timer.Stop()
	}
	w.cancel(context.Canceled)
}

// attemptRetryable 判断一次尝试失败是否应重试（网络错误 / 5xx / 空闲超时）。
func attemptRetryable(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(context.Cause(ctx), errIdleTimeout) {
		return true
	}
	if isRetryableStatus(err) {
		return true
	}
	return isRetryableError(err)
}

// isRetryableStatus 判断错误是否是 5xx HTTP 状态（4xx 不重试）。
func isRetryableStatus(err error) bool {
	var statusErr *statusError
	if errors.As(err, &statusErr) {
		return statusErr.code >= 500 && statusErr.code <= 599
	}
	return false
}

// fetchSegment 下载单独一段；单次请求失败时按 Range 当前位置重试。
func (d *Downloader) fetchSegment(ctx context.Context, file *os.File, rawURL string, state *segmentState, emitter *progressEmitter, logf func(string)) error {
	var lastErr error
	for attempt := 1; attempt <= d.attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		current := state.Start + state.done.Load()
		if current > state.End {
			return nil
		}
		attemptCtx, watchdog := d.newAttemptContext(ctx)
		fetchErr := d.fetchSegmentOnce(attemptCtx, watchdog, file, rawURL, state, current, emitter)
		idle := errors.Is(context.Cause(attemptCtx), errIdleTimeout)
		watchdog.stop()
		if fetchErr == nil {
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(fetchErr, errRangeUnsupported) {
			return fetchErr
		}
		lastErr = fetchErr
		if idle {
			lastErr = fmt.Errorf("%w：%v", errIdleTimeout, fetchErr)
			if logf != nil {
				logf(logIdleTimeoutText)
			}
		}
		if !attemptRetryable(attemptCtx, fetchErr) {
			return lastErr
		}
		if attempt >= d.attempts {
			return d.wrapAttemptError(attempt, lastErr)
		}
		if !d.sleepBackoff(ctx, attempt, lastErr, logf) {
			return ctx.Err()
		}
	}
	return d.wrapAttemptError(d.attempts, lastErr)
}

// fetchSegmentOnce 执行一次分段请求并把响应体写入临时文件。
func (d *Downloader) fetchSegmentOnce(ctx context.Context, watchdog *idleWatchdog, file *os.File, rawURL string, state *segmentState, current int64, emitter *progressEmitter) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf(errRequestCreateText, err)
	}
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", current, state.End))
	response, err := d.client.Do(request)
	if err != nil {
		return err
	}
	switch response.StatusCode {
	case http.StatusPartialContent:
		contentRange, rangeOK := parseContentRange(response.Header.Get("Content-Range"))
		if !rangeOK || contentRange.Start != current {
			drainAndClose(response.Body)
			return errors.New(errBadContentRangeText)
		}
		watchdog.touch()
		copyErr := d.copySegment(ctx, watchdog, file, response.Body, current, state, emitter)
		drainAndClose(response.Body)
		return copyErr
	case http.StatusOK:
		drainAndClose(response.Body)
		return errRangeUnsupported
	default:
		statusErr := newStatusError(response)
		drainAndClose(response.Body)
		return statusErr
	}
}

// copySegment 把响应体写入临时文件的指定偏移，直到该段结束或出错。
func (d *Downloader) copySegment(ctx context.Context, watchdog *idleWatchdog, file *os.File, body io.Reader, offset int64, state *segmentState, emitter *progressEmitter) error {
	buffer := make([]byte, copyBufferSize)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if watchdog != nil {
			watchdog.touch()
		}
		read, readErr := body.Read(buffer)
		if read > 0 {
			if watchdog != nil {
				watchdog.touch()
			}
			remaining := state.End - offset + 1
			if remaining <= 0 {
				return nil
			}
			writeN := read
			if int64(writeN) > remaining {
				writeN = int(remaining)
			}
			if _, writeErr := file.WriteAt(buffer[:writeN], offset); writeErr != nil {
				return fmt.Errorf(errWritePartText, writeErr)
			}
			offset += int64(writeN)
			state.done.Add(int64(writeN))
			emitter.add(int64(writeN))
			if offset > state.End {
				return nil
			}
		}
		if readErr == io.EOF {
			if offset <= state.End {
				return io.ErrUnexpectedEOF
			}
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

// runStream 不支持 Range 时从头单段下载；失败重试会清空临时文件重新开始。
func (d *Downloader) runStream(ctx context.Context, file *os.File, rawURL, metaTarget string, probe probeResult, onProgress func(Progress), logf func(string)) (int64, error) {
	emitter := newProgressEmitter(probe.Total, 0, d.now, onProgress)
	if saveErr := savePartMeta(metaTarget, &partMeta{URL: rawURL, ETag: probe.ETag, LastModified: probe.LastModified, Total: probe.Total}); saveErr != nil {
		// 没有元数据就无法安全续传，直接中断本次下载。
		return 0, fmt.Errorf(errMetaSaveText, saveErr)
	}
	var lastErr error
	for attempt := 1; attempt <= d.attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return emitter.done.Load(), err
		}
		if attempt > 1 {
			if truncateErr := file.Truncate(0); truncateErr != nil {
				return emitter.done.Load(), fmt.Errorf(errOpenPartText, truncateErr)
			}
			emitter.reset()
		}
		attemptCtx, watchdog := d.newAttemptContext(ctx)
		streamErr := d.streamOnce(attemptCtx, watchdog, file, rawURL, emitter)
		idle := errors.Is(context.Cause(attemptCtx), errIdleTimeout)
		watchdog.stop()
		if streamErr == nil {
			return emitter.done.Load(), nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return emitter.done.Load(), ctxErr
		}
		lastErr = streamErr
		if idle {
			lastErr = fmt.Errorf("%w：%v", errIdleTimeout, streamErr)
			if logf != nil {
				logf(logIdleTimeoutText)
			}
		}
		if !attemptRetryable(attemptCtx, streamErr) {
			return emitter.done.Load(), lastErr
		}
		if attempt >= d.attempts {
			return emitter.done.Load(), d.wrapAttemptError(attempt, lastErr)
		}
		if !d.sleepBackoff(ctx, attempt, lastErr, logf) {
			return emitter.done.Load(), ctx.Err()
		}
	}
	return emitter.done.Load(), d.wrapAttemptError(d.attempts, lastErr)
}

// streamOnce 执行一次单段下载请求。
func (d *Downloader) streamOnce(ctx context.Context, watchdog *idleWatchdog, file *os.File, rawURL string, emitter *progressEmitter) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf(errRequestCreateText, err)
	}
	response, err := d.client.Do(request)
	if err != nil {
		return err
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		watchdog.touch()
		copyErr := d.copyStream(ctx, watchdog, file, response.Body, emitter)
		drainAndClose(response.Body)
		return copyErr
	}
	statusErr := newStatusError(response)
	drainAndClose(response.Body)
	return statusErr
}

// copyStream 从偏移 0 顺序写入临时文件。
func (d *Downloader) copyStream(ctx context.Context, watchdog *idleWatchdog, file *os.File, body io.Reader, emitter *progressEmitter) error {
	buffer := make([]byte, copyBufferSize)
	var offset int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if watchdog != nil {
			watchdog.touch()
		}
		read, readErr := body.Read(buffer)
		if read > 0 {
			if watchdog != nil {
				watchdog.touch()
			}
			if _, writeErr := file.WriteAt(buffer[:read], offset); writeErr != nil {
				return fmt.Errorf(errWritePartText, writeErr)
			}
			offset += int64(read)
			emitter.add(int64(read))
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

// sleepBackoff 按指数退避等待；ctx 结束时返回 false。
func (d *Downloader) sleepBackoff(ctx context.Context, attempt int, cause error, logf func(string)) bool {
	delay := d.retryDelay(attempt)
	logf(logRetryLine(attempt, delay, cause))
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// wrapAttemptError 在重试耗尽时给出「重试 N 次后仍失败」的错误。
func (d *Downloader) wrapAttemptError(attempts int, cause error) error {
	if cause == nil {
		cause = errors.New(errUnknownFailureText)
	}
	retries := attempts - 1
	if retries < 0 {
		retries = 0
	}
	return fmt.Errorf(errRetryExhaustedText, retries, cause)
}

// probe 用 HEAD 探测远端大小与校验信息；HEAD 不可用时退回 Range 探测。
func (d *Downloader) probe(ctx context.Context, rawURL string, logf func(string)) (probeResult, error) {
	// 探测也要有上限，避免服务器只发响应头不结束响应体时无限等待。
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	ctx = probeCtx
	response, err := d.request(ctx, http.MethodHead, rawURL, nil, logf)
	if err != nil {
		return probeResult{}, fmt.Errorf(errProbeText, err)
	}
	if response.StatusCode == http.StatusMethodNotAllowed ||
		response.StatusCode == http.StatusNotImplemented ||
		response.StatusCode == http.StatusForbidden ||
		response.StatusCode == http.StatusBadRequest {
		drainAndClose(response.Body)
		return d.probeByRange(ctx, rawURL, logf)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		probeErr := newStatusError(response)
		drainAndClose(response.Body)
		return probeResult{}, fmt.Errorf(errProbeText, probeErr)
	}
	result := probeResult{
		ETag:         response.Header.Get("ETag"),
		LastModified: response.Header.Get("Last-Modified"),
		AcceptRanges: strings.Contains(strings.ToLower(response.Header.Get("Accept-Ranges")), "bytes"),
		Total:        responseContentLength(response),
	}
	drainAndClose(response.Body)
	if result.Total > 0 {
		// 不盲信 Accept-Ranges 头：HEAD 之后实际发一次 Range: bytes=0-0，
		// 206 才认为支持分段/续传；服务器忽略 Range 返回 200 时保持单段下载。
		rangeResult, rangeErr := d.probeByRange(ctx, rawURL, logf)
		if rangeErr == nil {
			result.AcceptRanges = rangeResult.AcceptRanges
			if rangeResult.AcceptRanges {
				if rangeResult.Total > 0 {
					result.Total = rangeResult.Total
				}
				if result.ETag == "" {
					result.ETag = rangeResult.ETag
				}
				if result.LastModified == "" {
					result.LastModified = rangeResult.LastModified
				}
			}
		} else {
			result.AcceptRanges = false
		}
		if !result.AcceptRanges {
			logf(logNoRangeSupportText)
		}
		return result, nil
	}
	// 远端未给大小：用 Range 探测拿总长与分段能力。
	rangeResult, rangeErr := d.probeByRange(ctx, rawURL, logf)
	if rangeErr != nil {
		logf(logUnknownLengthText)
		return probeResult{ETag: result.ETag, LastModified: result.LastModified}, nil
	}
	return rangeResult, nil
}

// probeByRange 用 Range: bytes=0-0 探测文件大小与分段能力。
func (d *Downloader) probeByRange(ctx context.Context, rawURL string, logf func(string)) (probeResult, error) {
	header := http.Header{"Range": []string{"bytes=0-0"}}
	response, err := d.request(ctx, http.MethodGet, rawURL, header, logf)
	if err != nil {
		return probeResult{}, err
	}
	defer drainAndClose(response.Body)
	result := probeResult{
		ETag:         response.Header.Get("ETag"),
		LastModified: response.Header.Get("Last-Modified"),
	}
	switch response.StatusCode {
	case http.StatusPartialContent:
		contentRange, ok := parseContentRange(response.Header.Get("Content-Range"))
		if !ok || !contentRange.HasTotal || contentRange.Total <= 0 {
			return probeResult{}, errors.New(errBadContentRangeText)
		}
		result.Total = contentRange.Total
		result.AcceptRanges = true
		return result, nil
	case http.StatusOK:
		result.Total = responseContentLength(response)
		result.AcceptRanges = false
		return result, nil
	default:
		return probeResult{}, newStatusError(response)
	}
}

// request 发起探测请求，对 5xx 与网络错误按指数退避重试。
func (d *Downloader) request(ctx context.Context, method, rawURL string, header http.Header, logf func(string)) (*http.Response, error) {
	var lastErr error
	for attempt := 1; attempt <= d.attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		request, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
		if err != nil {
			return nil, fmt.Errorf(errRequestCreateText, err)
		}
		for key, values := range header {
			for _, value := range values {
				request.Header.Add(key, value)
			}
		}
		response, err := d.client.Do(request)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !isRetryableError(err) || attempt >= d.attempts {
				return nil, err
			}
			if !d.sleepBackoff(ctx, attempt, err, logf) {
				return nil, ctx.Err()
			}
			continue
		}
		if response.StatusCode >= 500 && response.StatusCode <= 599 {
			statusErr := newStatusError(response)
			drainAndClose(response.Body)
			lastErr = statusErr
			if attempt >= d.attempts {
				return nil, statusErr
			}
			if !d.sleepBackoff(ctx, attempt, statusErr, logf) {
				return nil, ctx.Err()
			}
			continue
		}
		return response, nil
	}
	return nil, d.wrapAttemptError(d.attempts, lastErr)
}

// buildPartMeta 把当前分段进度转成待落盘的元数据。
func buildPartMeta(rawURL string, probe probeResult, states []*segmentState) *partMeta {
	meta := &partMeta{
		URL:          rawURL,
		ETag:         probe.ETag,
		LastModified: probe.LastModified,
		Total:        probe.Total,
		Segments:     make([]segmentInfo, 0, len(states)),
	}
	for _, state := range states {
		meta.Segments = append(meta.Segments, segmentInfo{
			Start: state.Start,
			End:   state.End,
			Done:  state.done.Load(),
		})
	}
	return meta
}

// planSegments 把 [base,total) 切成最多 n 段。
func planSegments(base, total int64, n int) []*segmentState {
	remaining := total - base
	if remaining <= 0 {
		return nil
	}
	if n < 1 {
		n = 1
	}
	if int64(n) > remaining {
		n = int(remaining)
		if n < 1 {
			n = 1
		}
	}
	size := remaining / int64(n)
	if size < 1 {
		size = 1
	}
	states := make([]*segmentState, 0, n)
	for index := 0; index < n; index++ {
		start := base + int64(index)*size
		end := start + size - 1
		if index == n-1 {
			end = total - 1
		}
		if end < start {
			break
		}
		states = append(states, &segmentState{Start: start, End: end, Index: index, Count: n})
	}
	return states
}

// resumePlanFromMeta 从元数据恢复分段计划；不可信时返回 nil。
func resumePlanFromMeta(meta *partMeta, total, partSize int64) []*segmentState {
	if meta == nil || len(meta.Segments) == 0 || total <= 0 {
		return nil
	}
	states := make([]*segmentState, 0, len(meta.Segments))
	next := int64(0)
	for _, info := range meta.Segments {
		if info.Start != next || info.End < info.Start || info.End >= total {
			return nil
		}
		length := info.End - info.Start + 1
		if info.Done < 0 || info.Done > length {
			return nil
		}
		if info.Done > 0 && info.Start+info.Done > partSize {
			return nil
		}
		state := &segmentState{Start: info.Start, End: info.End, Index: len(states), Count: len(meta.Segments)}
		state.done.Store(info.Done)
		states = append(states, state)
		next = info.End + 1
	}
	if next != total {
		return nil
	}
	return states
}

// segmentsAllDone 判断所有段是否已写完。
func segmentsAllDone(states []*segmentState) bool {
	for _, state := range states {
		if state.done.Load() != state.End-state.Start+1 {
			return false
		}
	}
	return true
}

// validateURL 校验下载链接。
func validateURL(raw string) error {
	_, err := parseDownloadURL(raw)
	return err
}

// contentRange 是 Content-Range 响应头的解析结果。
type contentRange struct {
	Start    int64
	End      int64
	Total    int64
	HasTotal bool
}

// parseContentRange 解析「bytes a-b/c」。
func parseContentRange(value string) (contentRange, bool) {
	var result contentRange
	const prefix = "bytes "
	if !strings.HasPrefix(value, prefix) {
		return result, false
	}
	body := strings.TrimPrefix(value, prefix)
	parts := strings.SplitN(body, "/", 2)
	if len(parts) != 2 {
		return result, false
	}
	bounds := strings.SplitN(parts[0], "-", 2)
	if len(bounds) != 2 {
		return result, false
	}
	start, err := strconv.ParseInt(strings.TrimSpace(bounds[0]), 10, 64)
	if err != nil {
		return result, false
	}
	end, err := strconv.ParseInt(strings.TrimSpace(bounds[1]), 10, 64)
	if err != nil {
		return result, false
	}
	result.Start = start
	result.End = end
	if parts[1] != "*" {
		total, totalErr := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if totalErr != nil {
			return result, false
		}
		result.Total = total
		result.HasTotal = true
	}
	return result, true
}

// responseContentLength 读取响应声明的 Content-Length；HEAD 响应也生效。
func responseContentLength(response *http.Response) int64 {
	if response.ContentLength > 0 {
		return response.ContentLength
	}
	raw := response.Header.Get("Content-Length")
	if raw == "" {
		return -1
	}
	length, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || length < 0 {
		return -1
	}
	return length
}

// statusError 是 HTTP 非 2xx 状态错误。
type statusError struct {
	code   int
	status string
}

// Error 返回面向用户的错误文本。
func (e *statusError) Error() string {
	return fmt.Sprintf(errHTTPStatusText, e.status)
}

// newStatusError 从响应构造状态错误。
func newStatusError(response *http.Response) error {
	return &statusError{code: response.StatusCode, status: response.Status}
}

// drainAndClose 尽力读掉少量响应体再关闭，便于连接复用。
func drainAndClose(body io.ReadCloser) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 64*1024))
	_ = body.Close()
}

// isRetryableError 判断错误是否可重试：网络错误与 EOF 类可重试，ctx 取消不可重试。
func isRetryableError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}

// progressEmitter 以约 10Hz 节流进度回调，并驱动滑动窗口测速。
type progressEmitter struct {
	mu         sync.Mutex
	done       atomic.Int64
	total      int64
	onProgress func(Progress)
	meter      *SpeedMeter
	now        func() time.Time
	lastEmit   time.Time
}

// newProgressEmitter 创建进度发射器。
func newProgressEmitter(total, done int64, now func() time.Time, onProgress func(Progress)) *progressEmitter {
	emitter := &progressEmitter{
		total:      total,
		onProgress: onProgress,
		meter:      newSpeedMeter(now),
		now:        now,
	}
	emitter.done.Store(done)
	return emitter
}

// add 累计字节并尝试按节流间隔回调。
func (e *progressEmitter) add(n int64) {
	e.done.Add(n)
	e.meter.Add(n)
	if e.onProgress == nil {
		return
	}
	now := e.now()
	e.mu.Lock()
	if now.Sub(e.lastEmit) < progressInterval {
		e.mu.Unlock()
		return
	}
	e.lastEmit = now
	e.mu.Unlock()
	e.emit()
}

// emit 立即回调一次进度。
func (e *progressEmitter) emit() {
	if e.onProgress == nil {
		return
	}
	e.onProgress(Progress{Done: e.done.Load(), Total: e.total, Speed: e.meter.Speed()})
}

// flush 强制回调一次当前进度。
func (e *progressEmitter) flush() {
	if e.onProgress == nil {
		return
	}
	e.emit()
}

// reset 在单段下载重试前清零进度与测速窗口。
func (e *progressEmitter) reset() {
	e.done.Store(0)
	e.meter.Reset()
	e.mu.Lock()
	e.lastEmit = time.Time{}
	e.mu.Unlock()
}
