// probe.go 实现 TCP 测速：4 次 connect 取算术平均，并发上限 8，带进度回调
// （docs/SPEC.md MR-04，docs/ENV.md E-05：ICMP 不可用，只能 TCP）。
package mirror

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// probeTimes 是每个镜像的探测次数（SPEC MR-04：4 次取算术平均）。
	probeTimes = 4
	// probeDialTimeout 是单次 TCP connect 超时。
	probeDialTimeout = 2 * time.Second
	// probeConcurrency 是并发上限（手机核少，别开太多）。
	probeConcurrency = 8
	// probeEventBuffer 是进度事件缓冲，避免 worker 阻塞在发送上。
	probeEventBuffer = 64
	// probeMaxAddrs 是单个镜像最多尝试的解析地址数，避免 IPv6 不可达时反复等待。
	probeMaxAddrs = 2
)

// ProbeResult 是单个镜像的测速结果。
type ProbeResult struct {
	LatencyMS float64 // 平均延迟（毫秒），仅在 Measured 为 true 时有效
	Measured  bool    // 是否测到有效延迟
	TimedOut  bool    // 是否全部探测失败
}

// ProbeTCP 对 addr 做 times 次 TCP connect，返回成功次数的算术平均毫秒数。
// 全部失败时返回错误（UI 显示「超时」）。addr 必须是已解析的 IP:port：生产路径会先由
// 注入的 resolver 解析成 IP 再调用它（见 probeMirrorWithResolver），这里拒绝主机名，
// 确保 net.Dialer 不触碰 net.DefaultResolver（AGENTS C-05）。
func ProbeTCP(ctx context.Context, addr string, times int) (float64, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, err
	}
	if net.ParseIP(host) == nil {
		return 0, fmt.Errorf(errMsgProbeNeedsIP, addr)
	}
	if times <= 0 {
		times = probeTimes
	}
	dialer := &net.Dialer{Timeout: probeDialTimeout}
	var (
		total   time.Duration
		ok      int
		lastErr error
	)
	for i := 0; i < times; i++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		start := time.Now()
		conn, err := dialer.DialContext(ctx, "tcp", addr)
		elapsed := time.Since(start)
		if err != nil {
			lastErr = err
			continue
		}
		_ = conn.Close()
		total += elapsed
		ok++
	}
	if ok == 0 {
		if lastErr == nil {
			lastErr = context.DeadlineExceeded
		}
		return 0, lastErr
	}
	avg := float64(total) / float64(ok) / float64(time.Millisecond)
	return avg, nil
}

// probeMirrorWithResolver 先用注入 resolver 解析目标主机，再对解析出的 IP 做 TCP 测速，
// 避免 net.Dialer 内部回退到 net.DefaultResolver（AGENTS C-05）。
func probeMirrorWithResolver(ctx context.Context, resolver *net.Resolver, probeAddr string, times int) (float64, error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	host, port, err := net.SplitHostPort(probeAddr)
	if err != nil {
		return 0, err
	}
	addrs, err := resolveHost(ctx, resolver, host)
	if err != nil {
		return 0, err
	}
	if len(addrs) > probeMaxAddrs {
		addrs = addrs[:probeMaxAddrs]
	}
	var lastErr error
	for _, ip := range addrs {
		latency, probeErr := ProbeTCP(ctx, net.JoinHostPort(ip, port), times)
		if probeErr == nil {
			return latency, nil
		}
		lastErr = probeErr
	}
	if lastErr == nil {
		lastErr = context.DeadlineExceeded
	}
	return 0, lastErr
}

// probeTask 标识一次「目标 × 镜像」测速任务。
type probeTask struct {
	targetIndex int
	mirrorIndex int
	probeAddr   string
}

// probeEvent 是测速进度/结果事件。
type probeEvent struct {
	task      probeTask
	latencyMS float64
	err       error
	done      int // 已完成任务数（含失败）
	total     int // 任务总数
}

// runProbeTasks 并发执行全部测速任务（上限 probeConcurrency），通过 out 回报进度；
// ctx 取消后停止派发新任务，已启动的任务会因 ctx 取消而快速返回（K-MR-04）。
func runProbeTasks(ctx context.Context, resolver *net.Resolver, tasks []probeTask, out chan<- probeEvent) {
	probe := func(ctx context.Context, addr string) (float64, error) {
		return probeMirrorWithResolver(ctx, resolver, addr, probeTimes)
	}
	runProbeTasksWith(ctx, tasks, probe, probeConcurrency, out)
}

// probeFunc 是对单个 host:port 做一次测速的函数。
type probeFunc func(ctx context.Context, probeAddr string) (float64, error)

// runProbeTasksWith 是 runProbeTasks 的可测试版本：并发上限与探测函数均可注入。
func runProbeTasksWith(ctx context.Context, tasks []probeTask, probe probeFunc, limit int, out chan<- probeEvent) {
	defer close(out)
	if len(tasks) == 0 {
		return
	}
	if limit < 1 {
		limit = 1
	}
	sem := make(chan struct{}, limit)
	var (
		wg   sync.WaitGroup
		done int32
	)
dispatch:
	for _, task := range tasks {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			break dispatch
		}
		wg.Add(1)
		go func(t probeTask) {
			defer wg.Done()
			defer func() { <-sem }()
			latency, err := probe(ctx, t.probeAddr)
			n := int(atomic.AddInt32(&done, 1))
			event := probeEvent{
				task:      t,
				latencyMS: latency,
				err:       err,
				done:      n,
				total:     len(tasks),
			}
			select {
			case out <- event:
			case <-ctx.Done():
			}
		}(task)
	}
	wg.Wait()
}
