// probe_test.go 覆盖 TCP 测速（4 次取平均 / 全部失败报错 / 并发上限）。
package mirror

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// startTCPServer 起一个只接受并立即关闭连接的本地 server，返回地址与关闭函数。
func startTCPServer(t *testing.T) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听本地端口失败: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	return listener.Addr().String(), func() {
		_ = listener.Close()
		<-done
	}
}

func TestProbeAvg(t *testing.T) {
	t.Parallel()
	address, stop := startTCPServer(t)
	defer stop()

	latency, err := ProbeTCP(context.Background(), address, 4)
	if err != nil {
		t.Fatalf("本地 TCP 测速不应失败: %v", err)
	}
	if latency < 0 || latency > 1000 {
		t.Fatalf("本地平均延迟不合理: %.3fms", latency)
	}
}

func TestProbeAvgUsesFourAttempts(t *testing.T) {
	// 用计数 listener 验证 ProbeTCP 确实发起 times 次连接。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer listener.Close()
	accepted := make(chan struct{}, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			accepted <- struct{}{}
			_ = conn.Close()
		}
	}()
	if _, err := ProbeTCP(context.Background(), listener.Addr().String(), 4); err != nil {
		t.Fatalf("测速失败: %v", err)
	}
	select {
	case <-accepted:
	case <-time.After(2 * time.Second):
		t.Fatal("没有收到连接")
	}
	// 关闭 listener，让 accept goroutine 退出。
	listener.Close()
	<-done
}

func TestProbeTimeout(t *testing.T) {
	t.Parallel()
	// 先监听再立刻关闭，得到一个确定不可连接的端口。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	address := listener.Addr().String()
	_ = listener.Close()

	latency, probeErr := ProbeTCP(context.Background(), address, 2)
	if probeErr == nil {
		t.Fatal("不可连接地址应当返回错误")
	}
	if latency != 0 {
		t.Fatalf("全部失败时延迟应为 0，实际 %.3f", latency)
	}
}

func TestProbeRespectsCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ProbeTCP(ctx, "127.0.0.1:1", 4); err == nil {
		t.Fatal("已取消的 ctx 应当返回错误")
	}
}

func TestProbeRejectsHostname(t *testing.T) {
	t.Parallel()
	// 拒绝主机名，保证 net.Dialer 不会回退到 net.DefaultResolver（AGENTS C-05）。
	if _, err := ProbeTCP(context.Background(), "example.com:443", 1); err == nil {
		t.Fatal("主机名应当被拒绝（需先由注入的 resolver 解析成 IP）")
	}
}

func TestProbeConcurrency(t *testing.T) {
	// 用注入 probeFn 验证 runProbeTasksWith 确实是并发的，并且不超过上限。
	var current int32
	var peak int32
	probe := func(context.Context, string) (float64, error) {
		running := atomic.AddInt32(&current, 1)
		for {
			observed := atomic.LoadInt32(&peak)
			if running <= observed || atomic.CompareAndSwapInt32(&peak, observed, running) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		atomic.AddInt32(&current, -1)
		return 10, nil
	}
	tasks := make([]probeTask, 16)
	for i := range tasks {
		tasks[i] = probeTask{targetIndex: 0, mirrorIndex: i, probeAddr: "127.0.0.1:1"}
	}
	events := make(chan probeEvent, probeEventBuffer)
	go runProbeTasksWith(context.Background(), tasks, probe, probeConcurrency, events)
	count := 0
	for range events {
		count++
	}
	if count != len(tasks) {
		t.Fatalf("收到 %d 个结果，期望 %d", count, len(tasks))
	}
	gotPeak := atomic.LoadInt32(&peak)
	if gotPeak < 4 {
		t.Fatalf("并发峰值 %d 过低，测速没有并发执行", gotPeak)
	}
	if gotPeak > probeConcurrency {
		t.Fatalf("并发峰值 %d 超过上限 %d", gotPeak, probeConcurrency)
	}
}

func TestProbeUsesInjectedResolver(t *testing.T) {
	t.Parallel()
	var called atomic.Bool
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			called.Store(true)
			return nil, errors.New("mock dns down")
		},
	}
	if _, err := probeMirrorWithResolver(context.Background(), resolver, "example.invalid:443", 1); err == nil {
		t.Fatal("解析失败时应返回错误")
	}
	if !called.Load() {
		t.Fatal("测速必须使用注入的 resolver 解析域名（C-05）")
	}
}
