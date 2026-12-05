// ping.go 实现 Ping 引擎：标准库手写 ICMP echo，无权限时自动回退 TCP 连接计时
// （SPEC NP-03/NP-04，ENV E-05）。
//
// 依赖禁令：不得引入 golang.org/x/net/icmp，不得调用外部 ping 命令。
package netprobe

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Method 是实际使用的探测方式；UI 必须展示（A-11）。
type Method string

const (
	// MethodICMP 表示使用 ICMP echo。
	MethodICMP Method = "ICMP"
	// MethodTCP 表示使用 TCP 连接计时。
	MethodTCP Method = "TCP"
)

// Protocol 是用户选择的协议（SPEC NP-02）。
type Protocol int

const (
	// ProtocolAuto 表示 ICMP 优先，失败时自动回退 TCP。
	ProtocolAuto Protocol = iota
	// ProtocolTCP 表示强制使用 TCP。
	ProtocolTCP
)

// PingResult 是单次探测结果；Err 非空表示该次失败。
type PingResult struct {
	Seq int
	RTT time.Duration
	TTL int // TCP 无 TTL，填 -1
	Err error
}

// PingConfig 是一次 Ping 运行的配置。
type PingConfig struct {
	// Protocol 是协议选择（自动回退 / 强制 TCP）。
	Protocol Protocol
	// Count 是探测次数，<=0 时按 1 次。
	Count int
	// Interval 是两次探测之间的间隔。
	Interval time.Duration
	// Port 是 TCP 探测端口，<=0 时按 443。
	Port int
	// Resolver 用于解析域名；nil 时用 8.8.8.8 兜底（C-05）。
	Resolver *net.Resolver
	// OnMethod 在开始探测前回调一次，报告实际方式与 ICMP 不可用原因。
	OnMethod func(Method, error)
}

const (
	// pingProbeTimeout 是单次 ICMP/TCP 探测的超时。
	pingProbeTimeout = 2 * time.Second
	// pingDefaultPort 是 TCP 探测的默认端口。
	pingDefaultPort = 443
	// icmpMaxReplyBuffer 是读取 ICMP 应答的缓冲区大小。
	icmpMaxReplyBuffer = 1500
)

// icmpListen 是创建 ICMP 连接的入口；测试注入该变量模拟无权限（ENV E-05）。
var icmpListen = net.ListenPacket

// icmpPayload 是 echo 请求的固定负载，32 字节。
var icmpPayload = []byte("trux-toolbox-ping-payload-32byte")

// Ping 执行 count 次探测，每次通过 onResult 回调（边跑边刷）。
//
// 返回实际使用的方式；域名解析失败返回 error（UI 在结果区首行展示）。
// ICMP 不可用不是致命错误：记入 OnMethod 后自动回退 TCP（NP-03）。
func Ping(ctx context.Context, host string, cfg PingConfig, onResult func(PingResult)) (Method, error) {
	if cfg.Count <= 0 {
		cfg.Count = 1
	}
	if cfg.Port <= 0 {
		cfg.Port = pingDefaultPort
	}
	if cfg.Interval < 0 {
		cfg.Interval = 0
	}

	ip, err := resolvePingIP(ctx, cfg.Resolver, host)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			// 解析阶段被 Ctrl+C 取消：统一返回 context.Canceled，供 UI 显示「已中断」。
			return "", ctxErr
		}
		return "", fmt.Errorf(msgPingResolveFailed, err)
	}
	ipv4 := ip.To4()

	method := MethodTCP
	var icmpErr error
	var conn net.PacketConn
	switch {
	case cfg.Protocol == ProtocolTCP:
		// 强制 TCP：不创建 ICMP 连接。
	case ipv4 == nil:
		// 手写 ICMP 只覆盖 IPv4；IPv6 目标明确告知并回退 TCP（A-11）。
		icmpErr = errors.New(msgICMPIPv6Fallback)
	default:
		ip = ipv4
		conn, icmpErr = icmpListen("ip4:icmp", "0.0.0.0")
		if icmpErr != nil {
			icmpErr = describeICMPError(icmpErr)
		} else {
			method = MethodICMP
		}
	}
	if conn != nil {
		defer conn.Close()
	}
	if cfg.OnMethod != nil {
		cfg.OnMethod(method, icmpErr)
	}

	id := uint16(os.Getpid() & 0xffff)
	for seq := 1; seq <= cfg.Count; seq++ {
		if ctx.Err() != nil {
			break
		}
		result := pingOnce(ctx, method, conn, ip, id, uint16(seq), cfg.Port)
		result.Seq = seq
		if onResult != nil {
			onResult(result)
		}
		if seq == cfg.Count {
			break
		}
		if cfg.Interval > 0 {
			timer := time.NewTimer(cfg.Interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return method, nil
			case <-timer.C:
			}
		}
	}
	return method, nil
}

// resolvePingIP 把主机名解析成 IPv4 地址；字面 IP 直接返回，不走 DNS。
func resolvePingIP(ctx context.Context, resolver *net.Resolver, host string) (net.IP, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, errors.New(msgPingNeedHost)
	}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
		return ip, nil
	}
	if resolver == nil {
		resolver = fallbackResolver()
	}
	ips, err := resolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		// 纯 IPv6 域名：再查一次任意地址族，命中 IPv6 时由调用方明确回退 TCP。
		ips, err = resolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
	}
	if len(ips) > 0 {
		return ips[0], nil
	}
	return nil, errors.New(errDNSNoAddress)
}

// describeICMPError 把 raw socket 权限错误转成用户可读原因；其余错误原样返回。
func describeICMPError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) ||
		errors.Is(err, os.ErrPermission) || looksLikePermissionError(err) {
		return &noRawSocketError{cause: err}
	}
	return err
}

// noRawSocketError 在保留 ErrNoRawSocket 判断的同时，Error() 只给用户看的原因。
type noRawSocketError struct {
	cause error
}

// Error 返回面向用户的权限原因，不夹带哨兵错误的英文文案。
func (e *noRawSocketError) Error() string {
	return reasonNoRawSocket
}

// Unwrap 暴露原始错误与 ErrNoRawSocket 哨兵，便于 errors.Is 判断。
func (e *noRawSocketError) Unwrap() error {
	return e.cause
}

// Is 让 errors.Is(err, ErrNoRawSocket) 成立。
func (e *noRawSocketError) Is(target error) bool {
	return target == ErrNoRawSocket
}

// looksLikePermissionError 兜住不同平台包装过的权限错误文案。
func looksLikePermissionError(err error) bool {
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "operation not permitted") ||
		strings.Contains(lower, "permission denied")
}

// pingOnce 按实际方式执行一次探测。
func pingOnce(ctx context.Context, method Method, conn net.PacketConn, ip net.IP, id, seq uint16, port int) PingResult {
	if method == MethodICMP && conn != nil {
		return icmpProbe(ctx, conn, ip, id, seq)
	}
	return tcpProbe(ctx, ip, port)
}

// icmpProbe 发送一个 echo 请求并等待匹配的 echo 应答。
func icmpProbe(ctx context.Context, conn net.PacketConn, ip net.IP, id, seq uint16) PingResult {
	packet := icmpEchoRequest(id, seq, icmpPayload)
	start := time.Now()
	if _, err := conn.WriteTo(packet, &net.IPAddr{IP: ip}); err != nil {
		return PingResult{TTL: -1, Err: err}
	}
	deadline := time.Now().Add(pingProbeTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := conn.SetReadDeadline(deadline); err != nil {
		return PingResult{TTL: -1, Err: err}
	}
	// Ctrl+C 时立刻打断 ReadFrom，保证「中断」不必等满探测超时（SPEC U-05）。
	stopWatch := make(chan struct{})
	defer close(stopWatch)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.SetReadDeadline(time.Now())
		case <-stopWatch:
		}
	}()
	buf := make([]byte, icmpMaxReplyBuffer)
	for {
		if err := ctx.Err(); err != nil {
			return PingResult{TTL: -1, Err: err}
		}
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return PingResult{TTL: -1, Err: ctxErr}
			}
			if isTimeoutError(err) {
				return PingResult{TTL: -1, Err: ErrTimeout}
			}
			return PingResult{TTL: -1, Err: err}
		}
		reply, ok := parseICMPReply(buf[:n])
		if !ok || reply.ID != id || reply.Seq != seq {
			continue
		}
		if peer, ok := addr.(*net.IPAddr); ok && peer.IP != nil && !peer.IP.Equal(ip) {
			continue
		}
		return PingResult{RTT: time.Since(start), TTL: reply.TTL}
	}
}

// tcpProbe 用 TCP 握手耗时近似 RTT；无法得到 TTL（填 -1）。
func tcpProbe(ctx context.Context, ip net.IP, port int) PingResult {
	probeCtx, cancel := context.WithTimeout(ctx, pingProbeTimeout)
	defer cancel()
	start := time.Now()
	dialer := &net.Dialer{}
	conn, err := dialer.DialContext(probeCtx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	rtt := time.Since(start)
	if err != nil {
		if isTimeoutError(err) || errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
			return PingResult{TTL: -1, Err: ErrTimeout}
		}
		return PingResult{TTL: -1, Err: err}
	}
	conn.Close()
	return PingResult{RTT: rtt, TTL: -1}
}

// icmpEchoRequest 构造 ICMP echo 请求报文并填入校验和。
func icmpEchoRequest(id, seq uint16, payload []byte) []byte {
	packet := make([]byte, 8+len(payload))
	packet[0] = 8 // echo request
	packet[1] = 0
	binary.BigEndian.PutUint16(packet[4:6], id)
	binary.BigEndian.PutUint16(packet[6:8], seq)
	copy(packet[8:], payload)
	binary.BigEndian.PutUint16(packet[2:4], icmpChecksum(packet))
	return packet
}

// icmpChecksum 计算 RFC 1071 的 16 位反码和。
func icmpChecksum(data []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(data); i += 2 {
		sum += uint32(data[i])<<8 | uint32(data[i+1])
	}
	if len(data)%2 == 1 {
		sum += uint32(data[len(data)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

// icmpReply 是从应答报文中提取的字段。
type icmpReply struct {
	TTL int
	ID  uint16
	Seq uint16
}

// parseICMPReply 解析应答；兼容带/不带 IPv4 头的两种 raw socket 读取结果。
func parseICMPReply(data []byte) (icmpReply, bool) {
	reply := icmpReply{TTL: -1}
	msg := data
	if len(data) >= 20 && data[0]>>4 == 4 {
		ihl := int(data[0]&0x0f) * 4
		if ihl < 20 || len(data) < ihl+8 {
			return reply, false
		}
		reply.TTL = int(data[8])
		msg = data[ihl:]
	}
	if len(msg) < 8 || msg[0] != 0 || msg[1] != 0 {
		return reply, false
	}
	reply.ID = binary.BigEndian.Uint16(msg[4:6])
	reply.Seq = binary.BigEndian.Uint16(msg[6:8])
	return reply, true
}

// isTimeoutError 判断错误是否为超时。
func isTimeoutError(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// pingMethodLine 生成结果区首行（方式 + ICMP 不可用原因），测试与 UI 共用。
func pingMethodLine(method Method, icmpErr error) string {
	if method == MethodICMP {
		return msgPingMethodICMP
	}
	if icmpErr != nil {
		return fmt.Sprintf(msgPingMethodTCPFailure, icmpErr.Error())
	}
	return msgPingMethodTCP
}
