// fix_test.go 覆盖 M4 审查修复项：Ping 取消终止事件必达、统计过滤、解析取消映射、
// Esc blur、DNS ctx 中断、事务 ID/QR 校验、注入 resolver、网络文本净化。
package netprobe

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// waitModelEvent 从模型事件通道取一条事件并交给模型处理（测试用，不经过 bubbletea）。
func waitModelEvent(t *testing.T, m *PingModel, timeout time.Duration) bool {
	t.Helper()
	select {
	case event := <-m.events:
		updated, _ := m.Update(pingEventMsg{runID: m.runID, event: event})
		next, ok := updated.(*PingModel)
		if !ok {
			t.Fatalf("PingModel.Update 返回了 %T", updated)
		}
		*m = *next
		return true
	case <-time.After(timeout):
		return false
	}
}

// TestPingCancelTerminalEventAlwaysDelivered 反复 100 次 Ctrl+C，断言 Done 终止事件必达、
// running 归位且统计可见（修复 select 与 ctx.Done 竞争导致约 50% 卡死）。
func TestPingCancelTerminalEventAlwaysDelivered(t *testing.T) {
	for run := 0; run < 100; run++ {
		model := NewPing(Options{})
		updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		model = updated.(*PingModel)
		model.host.SetValue("127.0.0.1")
		model.protocolIdx = 1 // 强制 TCP，避免依赖 ICMP 权限
		model.countIdx = 0    // 1 次
		model.portIdx = 0     // 端口 80
		model.start()

		updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		model = updated.(*PingModel)
		if !model.interrupted {
			t.Fatalf("第 %d 轮：Ctrl+C 后 interrupted 应为 true", run)
		}

		done := false
		for !done {
			if !waitModelEvent(t, model, 2*time.Second) {
				t.Fatalf("第 %d 轮：取消后 2s 内没有收到终止事件（Done 被丢弃）", run)
			}
			if !model.running {
				done = true
			}
		}
		if model.failed {
			t.Fatalf("第 %d 轮：取消不应标记为失败（errLine=%q）", run, model.errLine)
		}
		if !model.done {
			t.Fatalf("第 %d 轮：取消后 done 应为 true", run)
		}

		// 被取消的 result 不计入 Sent/丢包。
		canceled := 0
		for _, result := range model.results {
			if result.Err != nil && errors.Is(result.Err, context.Canceled) {
				canceled++
			}
		}
		if want := len(model.results) - canceled; model.stats.Sent != want {
			t.Fatalf("第 %d 轮：Sent=%d，期望 %d（不统计被取消的探测）", run, model.stats.Sent, want)
		}
		if view := model.View(); !strings.Contains(view, msgPingStatsTitle) {
			t.Fatalf("第 %d 轮：中断后应显示统计，当前 View：\n%s", run, view)
		}
	}
}

// TestPingStatsExcludeCanceled 验证 ctx 取消的探测既不算发送也不算丢包。
func TestPingStatsExcludeCanceled(t *testing.T) {
	stats := ComputeStats([]PingResult{
		{Seq: 1, RTT: 10 * time.Millisecond},
		{Seq: 2, Err: context.Canceled},
		{Seq: 3, Err: ErrTimeout},
	})
	if stats.Sent != 2 || stats.Recv != 1 {
		t.Fatalf("Sent/Recv = %d/%d，期望 2/1", stats.Sent, stats.Recv)
	}
	if stats.LossRate != 0.5 {
		t.Fatalf("LossRate = %v，期望 0.5", stats.LossRate)
	}
}

// TestPingResolveCancelIsContextCanceled 验证解析阶段取消返回可被 errors.Is 识别的取消错误。
func TestPingResolveCancelIsContextCanceled(t *testing.T) {
	blocking := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	_, err := Ping(ctx, "example.com", PingConfig{Protocol: ProtocolTCP, Count: 1, Resolver: blocking}, nil)
	if err == nil {
		t.Fatal("解析被取消时应返回错误")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("错误 %v 应包装 context.Canceled（UI 才能显示「已中断」）", err)
	}
}

// TestDNSCancelInterruptsUDP 验证 Ctrl+C 能立即打断无响应的 UDP DNS 查询。
func TestDNSCancelInterruptsUDP(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听 UDP: %v", err)
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err = Lookup(ctx, "example.com", DNSConfig{
		Server:    ServerConfig{Kind: ServerCustom, Custom: conn.LocalAddr().String()},
		Transport: TransportUDP,
		Type:      RecordA,
	})
	elapsed := time.Since(start)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("UDP 取消错误 = %v，期望 context.Canceled", err)
	}
	if elapsed > time.Second {
		t.Fatalf("UDP 取消耗时 %v，应远小于 1s", elapsed)
	}
}

// TestDNSCancelInterruptsTCP 验证 Ctrl+C 能立即打断无响应的 TCP DNS 查询。
func TestDNSCancelInterruptsTCP(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听 TCP: %v", err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(io.Discard, c)
			}(conn)
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err = Lookup(ctx, "example.com", DNSConfig{
		Server:    ServerConfig{Kind: ServerCustom, Custom: listener.Addr().String()},
		Transport: TransportTCP,
		Type:      RecordA,
	})
	elapsed := time.Since(start)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("TCP 取消错误 = %v，期望 context.Canceled", err)
	}
	if elapsed > time.Second {
		t.Fatalf("TCP 取消耗时 %v，应远小于 1s", elapsed)
	}
}

// TestDNSResponseValidation 验证事务 ID/QR 校验函数。
func TestDNSResponseValidation(t *testing.T) {
	msg := make([]byte, 12)
	binary.BigEndian.PutUint16(msg[0:2], 0x1234)
	msg[2] = 0x81
	if !isDNSResponseFor(msg, 0x1234) {
		t.Error("ID 匹配 + QR=1 应通过")
	}
	if isDNSResponseFor(msg, 0x4321) {
		t.Error("ID 不匹配应拒绝")
	}
	msg[2] = 0x01 // QR=0（查询包）
	if isDNSResponseFor(msg, 0x1234) {
		t.Error("QR=0 应拒绝")
	}
	if isDNSResponseFor(msg[:5], 0x1234) {
		t.Error("过短报文应拒绝")
	}
}

// TestDNSMismatchedIDRejected 验证 TCP 应答事务 ID 不匹配时报错而不是被当成结果。
func TestDNSMismatchedIDRejected(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听 TCP: %v", err)
	}
	defer listener.Close()
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		var lengthBuf [2]byte
		if _, readErr := io.ReadFull(conn, lengthBuf[:]); readErr != nil {
			return
		}
		length := int(binary.BigEndian.Uint16(lengthBuf[:]))
		query := make([]byte, length)
		if _, readErr := io.ReadFull(conn, query); readErr != nil {
			return
		}
		response := fakeAResponse(query)
		response[0] ^= 0xff // 破坏事务 ID
		framed := make([]byte, 2+len(response))
		binary.BigEndian.PutUint16(framed[:2], uint16(len(response)))
		copy(framed[2:], response)
		_, _ = conn.Write(framed)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err = Lookup(ctx, "example.com", DNSConfig{
		Server:    ServerConfig{Kind: ServerCustom, Custom: listener.Addr().String()},
		Transport: TransportTCP,
		Type:      RecordA,
	})
	if err == nil || !strings.Contains(err.Error(), errDNSResponseMismatch) {
		t.Fatalf("错误 = %v，期望包含 %q", err, errDNSResponseMismatch)
	}
}

// TestDNSStrayUDPReplySkipped 验证 UDP 先收到不匹配应答时继续等正确应答。
func TestDNSStrayUDPReplySkipped(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听 UDP: %v", err)
	}
	defer conn.Close()
	go func() {
		buf := make([]byte, 512)
		n, addr, readErr := conn.ReadFrom(buf)
		if readErr != nil {
			return
		}
		query := append([]byte(nil), buf[:n]...)
		stray := make([]byte, 12)
		binary.BigEndian.PutUint16(stray[0:2], 0xdead) // 错误 ID
		stray[2] = 0x81
		_, _ = conn.WriteTo(stray, addr)
		_, _ = conn.WriteTo(fakeAResponse(query), addr)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result, err := Lookup(ctx, "example.com", DNSConfig{
		Server:    ServerConfig{Kind: ServerCustom, Custom: conn.LocalAddr().String()},
		Transport: TransportUDP,
		Type:      RecordA,
	})
	if err != nil {
		t.Fatalf("Lookup 报错: %v", err)
	}
	if len(result.Answers) != 1 || result.Answers[0].Value != "93.184.216.34" {
		t.Fatalf("结果 = %+v", result.Answers)
	}
}

// startFakeAResolver 启动本地 UDP DNS 服务器（把任意 A 查询解析为 answer IP），
// 并返回使用它的注入 resolver 与命中计数。
func startFakeAResolver(t *testing.T, answer net.IP) (*net.Resolver, *int32) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听 fake resolver: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	var hits int32
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, readErr := conn.ReadFrom(buf)
			if readErr != nil {
				return
			}
			query := append([]byte(nil), buf[:n]...)
			atomic.AddInt32(&hits, 1)
			_, _ = conn.WriteTo(fakeAnswerForQuery(query, answer), addr)
		}
	}()
	target := conn.LocalAddr().String()
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, target)
		},
	}
	return resolver, &hits
}

// fakeAnswerForQuery 按查询的 QTYPE 返回 A（IPv4）或空 AAAA 应答。
func fakeAnswerForQuery(query []byte, answer net.IP) []byte {
	header := copyResponseHeader(query, 0x8180, 0)
	header = append(header, questionSection(query)...)
	qtype, ok := queryType(query)
	if !ok || qtype != dnsTypeA {
		return header // AAAA 等：空 NOERROR
	}
	binary.BigEndian.PutUint16(header[6:8], 1) // ANCOUNT=1
	header = append(header, 0xC0, 0x0C)
	header = appendUint16(header, dnsTypeA)
	header = appendUint16(header, dnsClassIN)
	header = append(header, 0, 0, 0, 60)
	header = appendUint16(header, 4)
	return append(header, answer.To4()...)
}

// questionSection 只截取 DNS 问题段（不含 EDNS OPT 等附加段），供假服务器回显。
func questionSection(query []byte) []byte {
	offset := dnsHeaderLen
	for offset < len(query) {
		length := int(query[offset])
		if length == 0 {
			end := offset + 1 + 4
			if end > len(query) {
				return query[dnsHeaderLen:]
			}
			return query[dnsHeaderLen:end]
		}
		if length&0xC0 != 0 {
			return query[dnsHeaderLen:]
		}
		offset += 1 + length
	}
	return query[dnsHeaderLen:]
}

// queryType 从查询报文里取 QTYPE。
func queryType(query []byte) (uint16, bool) {
	offset := dnsHeaderLen
	for offset < len(query) {
		length := int(query[offset])
		if length == 0 {
			offset++
			if offset+4 > len(query) {
				return 0, false
			}
			return binary.BigEndian.Uint16(query[offset : offset+2]), true
		}
		if length&0xC0 != 0 {
			return 0, false
		}
		offset += 1 + length
	}
	return 0, false
}

// TestDNSCustomServerHostnameUsesResolver 验证自定义 DNS 服务器域名用注入 resolver 解析（C-05）。
func TestDNSCustomServerHostnameUsesResolver(t *testing.T) {
	server, _ := startFakeDNSServer(t)
	serverHost, serverPort, err := net.SplitHostPort(server)
	if err != nil {
		t.Fatalf("拆分地址: %v", err)
	}
	resolver, hits := startFakeAResolver(t, net.ParseIP(serverHost))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := Lookup(ctx, "example.com", DNSConfig{
		Server:    ServerConfig{Kind: ServerCustom, Custom: "fake-dns.test:" + serverPort},
		Transport: TransportTCP,
		Type:      RecordA,
		Resolver:  resolver,
	})
	if err != nil {
		t.Fatalf("Lookup 报错: %v", err)
	}
	if atomic.LoadInt32(hits) == 0 {
		t.Fatal("自定义服务器域名应通过注入 resolver 解析")
	}
	if len(result.Answers) != 1 || result.Answers[0].Value != "93.184.216.34" {
		t.Fatalf("结果 = %+v", result.Answers)
	}
}

// TestDNSCustomServerIPSkipsResolver 验证字面 IP 服务器不触发 resolver 查询。
func TestDNSCustomServerIPSkipsResolver(t *testing.T) {
	server, _ := startFakeDNSServer(t)
	resolver, hits := startFakeAResolver(t, net.ParseIP("127.0.0.1"))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := Lookup(ctx, "example.com", DNSConfig{
		Server:    ServerConfig{Kind: ServerCustom, Custom: server},
		Transport: TransportTCP,
		Type:      RecordA,
		Resolver:  resolver,
	}); err != nil {
		t.Fatalf("Lookup 报错: %v", err)
	}
	if got := atomic.LoadInt32(hits); got != 0 {
		t.Fatalf("字面 IP 服务器不应查询 resolver，命中 %d 次", got)
	}
}

// TestDoHTransportUsesResolver 验证 DoH 的 Transport DialContext 用注入 resolver 解析域名（C-05）。
func TestDoHTransportUsesResolver(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听 TCP: %v", err)
	}
	defer listener.Close()
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			_ = conn.Close()
		}
	}()
	ipHost, ipPort, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatalf("拆分地址: %v", err)
	}
	resolver, hits := startFakeAResolver(t, net.ParseIP(ipHost))

	client := newDoHHTTPClient(resolver, 2*time.Second)
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport 类型 = %T", client.Transport)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := transport.DialContext(ctx, "tcp", "doh.test:"+ipPort)
	if err != nil {
		t.Fatalf("DialContext 失败: %v", err)
	}
	_ = conn.Close()
	if atomic.LoadInt32(hits) == 0 {
		t.Fatal("DoH 域名端点应通过注入 resolver 解析")
	}
}

// TestDoHURLSecurity 验证自定义 DoH URL 的 scheme 安全约束。
func TestDoHURLSecurity(t *testing.T) {
	cases := []struct {
		server string
		bad    bool
	}{
		{server: "https://dns.google/dns-query"},
		{server: "http://127.0.0.1:8080/dns-query"},
		{server: "http://localhost/dns-query"},
		{server: "http://evil.example.com/dns-query", bad: true},
		{server: "ftp://dns.google", bad: true},
	}
	for _, testCase := range cases {
		got, err := dohURL(testCase.server)
		if testCase.bad {
			if err == nil {
				t.Errorf("dohURL(%q) 期望报错，得到 %q", testCase.server, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("dohURL(%q) 报错: %v", testCase.server, err)
		}
	}
}

// assertInjectedControlRemoved 断言外部注入的 ESC/换行没有进入 View。
//
// 强制颜色环境（CLICOLOR_FORCE=1）下 View 本来就会包含合法的 SGR 样式序列，
// 因此不能笼统断言「View 不含 ESC」：先剥掉完整 SGR，再检查是否有残留 ESC
// （即注入的控制字符没被 ui.Sanitize 去掉），并断言注入的独特序列不存在。
// 返回剥掉合法样式后的可见文本，供调用方做内容断言。
func assertInjectedControlRemoved(t *testing.T, view string, height int, injected []string) string {
	t.Helper()
	stripped := stripANSI(view)
	if strings.Contains(stripped, "\x1b") {
		t.Fatalf("剥除合法 SGR 后仍残留 ESC（外部注入的控制字符未被净化）：%q", stripped)
	}
	for _, sequence := range injected {
		if strings.Contains(view, sequence) {
			t.Fatalf("View 未净化外部注入序列 %q：%q", sequence, view)
		}
	}
	if strings.Contains(view, "\r") {
		t.Fatalf("View 中残留回车符：%q", view)
	}
	if got := len(strings.Split(view, "\n")); got != height {
		t.Fatalf("View 行数 = %d，期望 %d（换行不应注入新行）", got, height)
	}
	return stripped
}

// TestDNSViewSanitizesNetworkText 验证 DNS 应答/服务器名里的 ESC/换行不会进入 View。
func TestDNSViewSanitizesNetworkText(t *testing.T) {
	model := NewDNS(Options{})
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model = updated.(*DNSModel)
	model.lines = buildDNSLines(&DNSResult{
		Server:    "evil\x1b[2Jserver\x1b]0;trux-injection\ntail",
		Transport: "UDP",
		Type:      "A",
		Status:    "NOERROR\x1b[2K",
		Answers: []DNSAnswer{{
			Name:   "bad\x1b[2K.example.",
			TTL:    60,
			HasTTL: true,
			Type:   RecordA,
			Value:  "1.2.3.4\x1b[2J\r\ninjected",
		}},
	}, nil)

	view := model.View()
	stripped := assertInjectedControlRemoved(t, view, 20, []string{
		"\x1b[2J", "\x1b[2K", "\x1b]0;trux-injection",
	})
	// 净化后数据仍应正常显示（只是控制字符被去掉）。
	for _, want := range []string{"evil", "server", "1.2.3.4", "injected"} {
		if !strings.Contains(stripped, want) {
			t.Errorf("净化后应保留可打印内容 %q，实际可见文本：\n%s", want, stripped)
		}
	}
}

// TestDNSViewShowsInterruptedOnCancel 验证 DNS 查询被取消时 UI 显示「已中断」。
func TestDNSViewShowsInterruptedOnCancel(t *testing.T) {
	model := NewDNS(Options{})
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model = updated.(*DNSModel)
	model.running = true
	model.runID = 1
	updated, _ = model.Update(dnsDoneMsg{runID: 1, err: context.Canceled})
	model = updated.(*DNSModel)
	if model.running {
		t.Fatal("取消后 running 应为 false")
	}
	if view := model.View(); !strings.Contains(view, msgDNSInterrupted) {
		t.Fatalf("取消后应显示「已中断」，当前 View：\n%s", view)
	}
}

// TestPingViewSanitizesHostAndError 验证主机名与失败原因在 View 前被净化。
func TestPingViewSanitizesHostAndError(t *testing.T) {
	model := NewPing(Options{})
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model = updated.(*PingModel)
	// SetText 把光标放在开头，保证整串（含尾部）都显示在输入框内。
	model.host.SetText("evil\x1b[2Jhost\x1b]0;trux-injection\nnext")
	model.errLine = "失败\x1b[2J原因\r\n注入"
	view := model.View()
	stripped := assertInjectedControlRemoved(t, view, 20, []string{
		"\x1b[2J", "\x1b]0;trux-injection",
	})
	for _, want := range []string{"evil", "host", "next", "失败", "注入"} {
		if !strings.Contains(stripped, want) {
			t.Errorf("净化后应保留可打印内容 %q，实际可见文本：\n%s", want, stripped)
		}
	}
}
