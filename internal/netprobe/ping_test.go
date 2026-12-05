// ping_test.go 覆盖 Ping 的 TCP 自动回退与手写 ICMP 报文（SPEC NP-03，ENV E-05）。
package netprobe

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestPingTCPFallback 模拟 raw socket 无权限，断言回退 TCP 且首行含原因。
func TestPingTCPFallback(t *testing.T) {
	original := icmpListen
	icmpListen = func(network, address string) (net.PacketConn, error) {
		return nil, &net.OpError{Op: "listen", Net: network, Err: syscall.EPERM}
	}
	t.Cleanup(func() { icmpListen = original })

	var reportedMethod Method
	var icmpErr error
	var results []PingResult

	method, err := Ping(context.Background(), "127.0.0.1", PingConfig{
		Protocol: ProtocolAuto,
		Count:    1,
		Interval: 0,
		Port:     1, // 本机 1 端口必然连不上，但方法仍应是 TCP
		OnMethod: func(reported Method, unavailable error) {
			reportedMethod = reported
			icmpErr = unavailable
		},
	}, func(result PingResult) {
		results = append(results, result)
	})
	if err != nil {
		t.Fatalf("Ping 返回致命错误: %v", err)
	}
	if method != MethodTCP {
		t.Errorf("Ping 返回值 method = %q, 期望 %q", method, MethodTCP)
	}
	if reportedMethod != MethodTCP {
		t.Errorf("OnMethod 回调 = %q, 期望 %q", reportedMethod, MethodTCP)
	}
	if !errors.Is(icmpErr, ErrNoRawSocket) {
		t.Errorf("OnMethod 错误 = %v, 期望包装 ErrNoRawSocket", icmpErr)
	}
	firstLine := pingMethodLine(method, icmpErr)
	if !strings.Contains(firstLine, "方式：TCP") {
		t.Errorf("结果区首行 %q 不含「方式：TCP」", firstLine)
	}
	if !strings.Contains(firstLine, "Operation not permitted") {
		t.Errorf("结果区首行 %q 不含 ICMP 不可用原因", firstLine)
	}
	if len(results) != 1 {
		t.Fatalf("结果条数 = %d, 期望 1", len(results))
	}
	if results[0].Seq != 1 {
		t.Errorf("结果 Seq = %d, 期望 1", results[0].Seq)
	}
	if results[0].Err == nil {
		t.Error("TCP 连 127.0.0.1:1 应当失败，结果却无错误")
	}
}

// TestPingTCPForcedMethod 验证强制 TCP 时不尝试 ICMP。
func TestPingTCPForcedMethod(t *testing.T) {
	original := icmpListen
	called := false
	icmpListen = func(network, address string) (net.PacketConn, error) {
		called = true
		return nil, syscall.EPERM
	}
	t.Cleanup(func() { icmpListen = original })

	method, err := Ping(context.Background(), "127.0.0.1", PingConfig{
		Protocol: ProtocolTCP,
		Count:    1,
		Port:     1,
	}, nil)
	if err != nil {
		t.Fatalf("Ping 返回致命错误: %v", err)
	}
	if called {
		t.Error("强制 TCP 时不应创建 ICMP 连接")
	}
	if method != MethodTCP {
		t.Errorf("method = %q, 期望 %q", method, MethodTCP)
	}
}

// TestICMPChecksum 验证 16 位反码和：正确报文整体再求和为 0。
func TestICMPChecksum(t *testing.T) {
	packet := icmpEchoRequest(0x1234, 7, icmpPayload)
	if len(packet) != 8+len(icmpPayload) {
		t.Fatalf("报文长度 = %d, 期望 %d", len(packet), 8+len(icmpPayload))
	}
	if packet[0] != 8 || packet[1] != 0 {
		t.Errorf("type/code = %d/%d, 期望 8/0", packet[0], packet[1])
	}
	if got := binary.BigEndian.Uint16(packet[4:6]); got != 0x1234 {
		t.Errorf("id = %#x, 期望 0x1234", got)
	}
	if got := binary.BigEndian.Uint16(packet[6:8]); got != 7 {
		t.Errorf("seq = %d, 期望 7", got)
	}
	if binary.BigEndian.Uint16(packet[2:4]) == 0 {
		t.Error("校验和不应为 0")
	}
	if got := icmpChecksum(packet); got != 0 {
		t.Errorf("完整报文校验和 = %#x, 期望 0（校验和正确）", got)
	}
}

// TestParseICMPReply 验证带 IPv4 头与裸 ICMP 两种读取结果的解析。
func TestParseICMPReply(t *testing.T) {
	icmp := make([]byte, 8)
	icmp[0] = 0 // echo reply
	binary.BigEndian.PutUint16(icmp[4:6], 0xbeef)
	binary.BigEndian.PutUint16(icmp[6:8], 9)

	ipHeader := make([]byte, 20)
	ipHeader[0] = 0x45
	ipHeader[8] = 57 // TTL
	full := append(ipHeader, icmp...)
	reply, ok := parseICMPReply(full)
	if !ok {
		t.Fatal("带 IPv4 头的应答解析失败")
	}
	if reply.TTL != 57 {
		t.Errorf("TTL = %d, 期望 57", reply.TTL)
	}
	if reply.ID != 0xbeef || reply.Seq != 9 {
		t.Errorf("id/seq = %#x/%d, 期望 0xbeef/9", reply.ID, reply.Seq)
	}

	bare, ok := parseICMPReply(icmp)
	if !ok {
		t.Fatal("裸 ICMP 应答解析失败")
	}
	if bare.TTL != -1 {
		t.Errorf("裸 ICMP TTL = %d, 期望 -1", bare.TTL)
	}

	if _, ok := parseICMPReply([]byte{8, 0, 0, 0, 0, 0, 0, 1}); ok {
		t.Error("echo request（type=8）不应被当作应答")
	}
}

// TestFormatPingResult 验证单行结果的 seq/ttl/rtt 与超时展示。
func TestFormatPingResult(t *testing.T) {
	line := formatPingResult(PingResult{Seq: 2, RTT: 38123 * time.Microsecond, TTL: 64})
	if !strings.Contains(line, "seq=2") || !strings.Contains(line, "ttl=64") || !strings.Contains(line, "38.1ms") {
		t.Errorf("结果行 = %q, 字段不符", line)
	}
	timeout := formatPingResult(PingResult{Seq: 3, TTL: -1, Err: ErrTimeout})
	if !strings.Contains(timeout, "seq=3") || !strings.Contains(timeout, "timeout") {
		t.Errorf("超时行 = %q, 字段不符", timeout)
	}
	if line := formatPingResult(PingResult{Seq: 4, Err: context.Canceled}); line != "" {
		t.Errorf("取消的探测应不显示，得到 %q", line)
	}
}

// TestPingIPv6ForcesTCP 验证 IPv6 目标不尝试 IPv4 ICMP，直接明确回退 TCP。
func TestPingIPv6ForcesTCP(t *testing.T) {
	original := icmpListen
	called := false
	icmpListen = func(network, address string) (net.PacketConn, error) {
		called = true
		return nil, syscall.EPERM
	}
	t.Cleanup(func() { icmpListen = original })

	var icmpErr error
	method, err := Ping(context.Background(), "::1", PingConfig{
		Protocol: ProtocolAuto,
		Count:    1,
		Port:     1,
		OnMethod: func(_ Method, unavailable error) { icmpErr = unavailable },
	}, nil)
	if err != nil {
		t.Fatalf("Ping 返回致命错误: %v", err)
	}
	if called {
		t.Error("IPv6 目标不应创建 ip4:icmp 连接")
	}
	if method != MethodTCP {
		t.Errorf("method = %q, 期望 TCP", method)
	}
	if icmpErr == nil || !strings.Contains(icmpErr.Error(), "IPv6") {
		t.Errorf("OnMethod 原因 = %v, 期望说明 IPv6 不支持手写 ICMP", icmpErr)
	}
}
