// dns.go 实现 DNS 查询引擎：默认服务器用注入 resolver 的原生 LookupXxx，
// 指定服务器 / SOA / DoH 用手写报文；UDP 遇 TC 标志自动重试 TCP（SPEC ND-03）。
package netprobe

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/netcert"
)

// ServerKind 是 DNS 服务器选项（SPEC ND-02）。
type ServerKind int

const (
	// ServerDefault 表示使用注入的系统 resolver。
	ServerDefault ServerKind = iota
	// ServerAli 是阿里 223.5.5.5。
	ServerAli
	// ServerTencent 是腾讯 119.29.29.29。
	ServerTencent
	// ServerCustom 表示用户自定义服务器。
	ServerCustom
)

// 公共 DNS 地址；DoH 按 M4 提示词使用 223.5.5.5 / 1.12.12.12。
const (
	serverAliAddress     = "223.5.5.5"
	serverTencentAddress = "119.29.29.29"
	dohDefaultAddress    = "223.5.5.5"
	dohTencentAddress    = "1.12.12.12"
	// defaultDNSTimeout 是单次查询的总超时。
	defaultDNSTimeout = 10 * time.Second
	// dohMaxResponseBytes 是 DoH 响应的读取上限。
	dohMaxResponseBytes = 1 << 20
	// dohTLSHandshakeTimeout 是 DoH TLS 握手超时。
	dohTLSHandshakeTimeout = 10 * time.Second
	// dohIdleConnTimeout 是 DoH 空闲连接回收时间。
	dohIdleConnTimeout = 30 * time.Second
)

// Transport 是 DNS 传输方式（SPEC ND-02）。
type Transport int

const (
	// TransportUDP 是经典 UDP。
	TransportUDP Transport = iota
	// TransportTCP 是 TCP 回退传输。
	TransportTCP
	// TransportDoH 是 DNS over HTTPS（RFC 8484）。
	TransportDoH
)

// String 返回传输方式的显示名。
func (t Transport) String() string {
	switch t {
	case TransportTCP:
		return transportTCPLabel
	case TransportDoH:
		return transportDoHLabel
	default:
		return transportUDPLabel
	}
}

// ServerConfig 是服务器选项与自定义值。
type ServerConfig struct {
	Kind   ServerKind
	Custom string
}

// DNSConfig 是一次 DNS 查询的配置。
type DNSConfig struct {
	// Resolver 是注入的 resolver；nil 时用 8.8.8.8 兜底（C-05）。
	Resolver *net.Resolver
	// Type 是记录类型。
	Type RecordType
	// Server 是服务器选择。
	Server ServerConfig
	// Transport 是传输方式。
	Transport Transport
	// Timeout 是整次查询超时，<=0 时按 10s。
	Timeout time.Duration
}

// DNSResult 是查询结果的展示数据。
type DNSResult struct {
	Server    string
	Transport string
	Type      string
	Status    string
	Elapsed   time.Duration
	Answers   []DNSAnswer
	// Note 是必须展示的降级说明（A-11），例如 TTL 不可用。
	Note string
}

// Lookup 执行一次 DNS 查询；所有 I/O 都受 ctx 约束（C-02）。
//
// 服务器为「默认」且传输为 UDP 时，按 ND-03 使用 resolver.LookupXxx；
// 其余情况（指定服务器 / SOA / TCP / DoH）手写报文以拿到 TTL 与应答码。
func Lookup(ctx context.Context, host string, cfg DNSConfig) (*DNSResult, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, errors.New(errDNSHostEmpty)
	}
	if cfg.Type == 0 {
		cfg.Type = RecordA
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultDNSTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	resolver := cfg.Resolver
	if resolver == nil {
		resolver = fallbackResolver()
	}
	display, endpoint, err := cfg.serverEndpoint()
	if err != nil {
		return nil, err
	}

	start := time.Now()
	if cfg.Transport == TransportDoH {
		return lookupDoH(ctx, resolver, host, cfg, display, endpoint, timeout)
	}
	if usesNativeLookup(cfg) {
		return lookupNativeWithTTL(ctx, resolver, host, cfg, display, start)
	}
	return lookupWireResult(ctx, resolver, endpoint, host, cfg, display, start)
}

// lookupWireResult 手写报文查询并转成结果（指定服务器 / SOA / TCP / DoH 共用）。
func lookupWireResult(ctx context.Context, resolver *net.Resolver, endpoint, host string, cfg DNSConfig, display string, start time.Time) (*DNSResult, error) {
	msg, err := exchangeWire(ctx, resolver, endpoint, cfg.Transport, host, cfg.Type)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			// Ctrl+C 取消统一返回 context.Canceled，供 UI 显示「已中断」。
			return nil, ctxErr
		}
		return nil, err
	}
	parsed, err := parseDNSResponse(msg)
	if err != nil {
		return nil, err
	}
	return wireResult(parsed, display, cfg, time.Since(start)), nil
}

// usesNativeLookup 判断是否走 net.Resolver 原生查询：仅「默认服务器 + UDP + 非 SOA」。
func usesNativeLookup(cfg DNSConfig) bool {
	return cfg.Server.Kind == ServerDefault && cfg.Transport == TransportUDP && cfg.Type != RecordSOA
}

// serverEndpoint 返回展示用服务器名与实际查询目标；target 为空表示走 resolver 自身。
func (cfg DNSConfig) serverEndpoint() (display, target string, err error) {
	switch cfg.Server.Kind {
	case ServerDefault:
		if cfg.Transport == TransportDoH {
			return dohDefaultAddress, dohDefaultAddress, nil
		}
		return serverDefaultLabel, "", nil
	case ServerAli:
		if cfg.Transport == TransportDoH {
			return dohDefaultAddress, dohDefaultAddress, nil
		}
		return serverAliLabel, serverAliAddress, nil
	case ServerTencent:
		if cfg.Transport == TransportDoH {
			return dohTencentAddress, dohTencentAddress, nil
		}
		return serverTencentLabel, serverTencentAddress, nil
	case ServerCustom:
		custom := strings.TrimSpace(cfg.Server.Custom)
		if custom == "" {
			return "", "", errors.New(errDNSCustomServerEmpty)
		}
		return custom, custom, nil
	default:
		return serverDefaultLabel, "", nil
	}
}

// wireResult 把解析后的报文转成结果。
func wireResult(parsed *dnsMessage, display string, cfg DNSConfig, elapsed time.Duration) *DNSResult {
	result := &DNSResult{
		Server:    display,
		Transport: cfg.Transport.String(),
		Type:      cfg.Type.String(),
		Status:    dnsRcodeName(parsed.RCode),
		Elapsed:   elapsed,
		Answers:   parsed.Answers,
	}
	if parsed.Truncated && cfg.Transport == TransportUDP {
		result.Note = msgDNSTruncated
	}
	return result
}

// lookupNativeWithTTL 用 net.Resolver 原生查询，再附加一次原始查询取 TTL。
func lookupNativeWithTTL(ctx context.Context, resolver *net.Resolver, host string, cfg DNSConfig, display string, start time.Time) (*DNSResult, error) {
	answers, err := lookupNative(ctx, resolver, host, cfg.Type)
	if err != nil {
		// 原生查询失败时补一次原始查询：NXDOMAIN 等应答码要能显示在结果区（ND-03）。
		if result, wireErr := lookupWireResult(ctx, resolver, "", host, cfg, display, start); wireErr == nil {
			return result, nil
		}
		return nil, err
	}
	result := &DNSResult{
		Server:    display,
		Transport: cfg.Transport.String(),
		Type:      cfg.Type.String(),
		Status:    dnsRcodeName(0),
		Answers:   answers,
	}
	ttls, ttlErr := lookupTTLs(ctx, resolver, host, cfg.Type, cfg.Transport)
	if ttlErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
	}
	if ttlErr == nil && applyTTLs(answers, ttls) {
		result.Elapsed = time.Since(start)
		return result, nil
	}
	// 不静默降级：TTL 拿不到必须在结果区说明（A-11）。
	result.Note = msgDNSTTLUnavailable
	result.Elapsed = time.Since(start)
	return result, nil
}

// lookupNative 用标准库 net.Resolver 的 LookupXxx 查询（SOA 除外）。
func lookupNative(ctx context.Context, resolver *net.Resolver, host string, recordType RecordType) ([]DNSAnswer, error) {
	name := fqdn(host)
	switch recordType {
	case RecordA:
		ips, err := resolver.LookupIP(ctx, "ip4", host)
		if err != nil {
			return nil, err
		}
		answers := make([]DNSAnswer, 0, len(ips))
		for _, ip := range ips {
			answers = append(answers, DNSAnswer{Name: name, Type: RecordA, Code: dnsTypeA, Value: ip.String()})
		}
		return answers, nil
	case RecordAAAA:
		ips, err := resolver.LookupIP(ctx, "ip6", host)
		if err != nil {
			return nil, err
		}
		answers := make([]DNSAnswer, 0, len(ips))
		for _, ip := range ips {
			answers = append(answers, DNSAnswer{Name: name, Type: RecordAAAA, Code: dnsTypeAAAA, Value: ip.String()})
		}
		return answers, nil
	case RecordMX:
		records, err := resolver.LookupMX(ctx, host)
		if err != nil {
			return nil, err
		}
		answers := make([]DNSAnswer, 0, len(records))
		for _, mx := range records {
			answers = append(answers, DNSAnswer{
				Name: name, Type: RecordMX, Code: dnsTypeMX,
				Value: fmt.Sprintf("%d %s", mx.Pref, fqdn(mx.Host)),
			})
		}
		return answers, nil
	case RecordTXT:
		records, err := resolver.LookupTXT(ctx, host)
		if err != nil {
			return nil, err
		}
		answers := make([]DNSAnswer, 0, len(records))
		for _, txt := range records {
			answers = append(answers, DNSAnswer{
				Name: name, Type: RecordTXT, Code: dnsTypeTXT,
				Value: strconv.Quote(txt),
			})
		}
		return answers, nil
	case RecordNS:
		records, err := resolver.LookupNS(ctx, host)
		if err != nil {
			return nil, err
		}
		answers := make([]DNSAnswer, 0, len(records))
		for _, ns := range records {
			answers = append(answers, DNSAnswer{
				Name: name, Type: RecordNS, Code: dnsTypeNS, Value: fqdn(ns.Host),
			})
		}
		return answers, nil
	case RecordCNAME:
		canonical, err := resolver.LookupCNAME(ctx, host)
		if err != nil {
			return nil, err
		}
		return []DNSAnswer{{
			Name: name, Type: RecordCNAME, Code: dnsTypeCNAME, Value: fqdn(canonical),
		}}, nil
	case RecordSRV:
		_, records, err := resolver.LookupSRV(ctx, "", "", host)
		if err != nil {
			return nil, err
		}
		answers := make([]DNSAnswer, 0, len(records))
		for _, srv := range records {
			answers = append(answers, DNSAnswer{
				Name: name, Type: RecordSRV, Code: dnsTypeSRV,
				Value: fmt.Sprintf("%d %d %d %s", srv.Priority, srv.Weight, srv.Port, fqdn(srv.Target)),
			})
		}
		return answers, nil
	default:
		return nil, errors.New(errDNSUnsupportedNative)
	}
}

// lookupTTLs 附加一次原始查询，返回「类型 + 值」到 TTL 的映射。
func lookupTTLs(ctx context.Context, resolver *net.Resolver, host string, recordType RecordType, transport Transport) (map[string]uint32, error) {
	msg, err := exchangeWire(ctx, resolver, "", transport, host, recordType)
	if err != nil {
		return nil, err
	}
	parsed, err := parseDNSResponse(msg)
	if err != nil {
		return nil, err
	}
	ttls := make(map[string]uint32, len(parsed.Answers))
	for _, answer := range parsed.Answers {
		ttls[ttlKey(answer)] = answer.TTL
	}
	return ttls, nil
}

// applyTTLs 把 TTL 填进原生结果；返回是否至少命中一条。
func applyTTLs(answers []DNSAnswer, ttls map[string]uint32) bool {
	applied := false
	for i := range answers {
		if ttl, ok := ttls[ttlKey(answers[i])]; ok {
			answers[i].TTL = ttl
			answers[i].HasTTL = true
			applied = true
		}
	}
	return applied
}

// ttlKey 生成类型 + 值的 TTL 匹配键；TXT 忽略引号与空格差异。
func ttlKey(answer DNSAnswer) string {
	value := strings.ToLower(strings.TrimSpace(answer.Value))
	if answer.Type == RecordTXT {
		value = strings.ReplaceAll(value, "\"", "")
		value = strings.ReplaceAll(value, " ", "")
	}
	return answer.Type.String() + "|" + value
}

// fqdn 规范化域名显示：IP 原样返回，域名补尾点。
func fqdn(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "." {
		return "."
	}
	if net.ParseIP(name) != nil {
		return name
	}
	if strings.HasSuffix(name, ".") {
		return name
	}
	return name + "."
}

// randomDNSID 生成随机查询 ID。
func randomDNSID() uint16 {
	var buf [2]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return uint16(time.Now().UnixNano())
	}
	return binary.BigEndian.Uint16(buf[:])
}

// exchangeWire 构造查询并按传输方式收发；UDP 遇 TC 标志自动重试 TCP。
func exchangeWire(ctx context.Context, resolver *net.Resolver, server string, transport Transport, name string, recordType RecordType) ([]byte, error) {
	query, err := buildDNSQuery(randomDNSID(), name, recordTypeCode(recordType))
	if err != nil {
		return nil, err
	}
	id := binary.BigEndian.Uint16(query[0:2])
	if transport == TransportTCP {
		return exchangeTCP(ctx, resolver, server, query, id)
	}
	msg, truncated, err := exchangeUDP(ctx, resolver, server, query, id)
	if err != nil {
		return nil, err
	}
	if truncated {
		return exchangeTCP(ctx, resolver, server, query, id)
	}
	return msg, nil
}

// dnsMaxStrayReplies 是 UDP 读取时允许跳过的非匹配应答包数。
const dnsMaxStrayReplies = 8

// exchangeUDP 发送 UDP 查询；返回报文与 TC 标志。
// 读到事务 ID 不匹配或非应答（QR=0）的包会继续读，最多跳过 dnsMaxStrayReplies 个。
func exchangeUDP(ctx context.Context, resolver *net.Resolver, server string, query []byte, id uint16) ([]byte, bool, error) {
	conn, err := dialDNS(ctx, resolver, "udp", server)
	if err != nil {
		return nil, false, err
	}
	defer conn.Close()
	setConnDeadline(ctx, conn, defaultDNSTimeout)
	stop := watchConnCancel(ctx, conn)
	defer stop()
	if _, err := conn.Write(query); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, false, ctxErr
		}
		return nil, false, err
	}
	buf := make([]byte, dnsUDPReadBuffer)
	for attempt := 0; attempt < dnsMaxStrayReplies; attempt++ {
		n, err := conn.Read(buf)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, false, ctxErr
			}
			return nil, false, err
		}
		if n < dnsHeaderLen {
			continue
		}
		msg := buf[:n]
		if !isDNSResponseFor(msg, id) {
			// 过期/伪造/不匹配的应答，继续等正确的包。
			continue
		}
		truncated := binary.BigEndian.Uint16(msg[2:4])&0x0200 != 0
		if n == len(buf) {
			// 缓冲区被打满，即使服务器没置 TC 也不能信任这条应答。
			truncated = true
		}
		return msg, truncated, nil
	}
	return nil, false, errors.New(errDNSResponseMismatch)
}

// exchangeTCP 发送 TCP 查询（2 字节长度前缀），并校验应答事务 ID/QR。
func exchangeTCP(ctx context.Context, resolver *net.Resolver, server string, query []byte, id uint16) ([]byte, error) {
	conn, err := dialDNS(ctx, resolver, "tcp", server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	setConnDeadline(ctx, conn, defaultDNSTimeout)
	stop := watchConnCancel(ctx, conn)
	defer stop()
	framed := make([]byte, 2+len(query))
	binary.BigEndian.PutUint16(framed[0:2], uint16(len(query)))
	copy(framed[2:], query)
	if _, err := conn.Write(framed); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	var lengthBuf [2]byte
	if _, err := io.ReadFull(conn, lengthBuf[:]); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	length := int(binary.BigEndian.Uint16(lengthBuf[:]))
	if length <= 0 {
		return nil, errors.New(errDNSTCPLength)
	}
	response := make([]byte, length)
	if _, err := io.ReadFull(conn, response); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	if !isDNSResponseFor(response, id) {
		return nil, errors.New(errDNSResponseMismatch)
	}
	return response, nil
}

// isDNSResponseFor 校验一条报文是否是事务 ID 匹配且 QR=1 的应答。
func isDNSResponseFor(msg []byte, id uint16) bool {
	if len(msg) < dnsHeaderLen {
		return false
	}
	return binary.BigEndian.Uint16(msg[0:2]) == id && msg[2]&0x80 != 0
}

// watchConnCancel 在 ctx 取消时立刻打断阻塞中的 Read，保证 Ctrl+C 可以中断查询。
func watchConnCancel(ctx context.Context, conn net.Conn) func() {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.SetDeadline(time.Now())
		case <-done:
		}
	}()
	return func() { close(done) }
}

// dialDNS 建立到 DNS 服务器的连接；server 为空时通过注入 resolver 的 Dial 下发。
func dialDNS(ctx context.Context, resolver *net.Resolver, network, server string) (net.Conn, error) {
	if server != "" {
		return dialDNSServer(ctx, resolver, network, server)
	}
	address := net.JoinHostPort(fallbackDNSServer, "53")
	if resolver != nil && resolver.Dial != nil {
		return resolver.Dial(ctx, network, address)
	}
	return dialWithResolver(ctx, resolver, network, address)
}

// dialDNSServer 连接指定服务器；允许 host 或 host:port。
// 域名形式的服务器必须用注入 resolver 解析（C-05 / ENV E-04），不得走 net.DefaultResolver。
func dialDNSServer(ctx context.Context, resolver *net.Resolver, network, server string) (net.Conn, error) {
	if strings.Contains(server, "://") {
		return nil, errors.New(errDNSInvalidServer)
	}
	address := server
	if _, _, err := net.SplitHostPort(server); err != nil {
		address = net.JoinHostPort(strings.Trim(server, "[]"), "53")
	}
	return dialWithResolver(ctx, resolver, network, address)
}

// setConnDeadline 按 ctx 截止时间或默认超时设置读写 deadline。
func setConnDeadline(ctx context.Context, conn net.Conn, fallback time.Duration) {
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
		return
	}
	_ = conn.SetDeadline(time.Now().Add(fallback))
}

// lookupDoH 通过 RFC 8484 DoH 查询（POST application/dns-message）。
func lookupDoH(ctx context.Context, resolver *net.Resolver, host string, cfg DNSConfig, display, endpoint string, timeout time.Duration) (*DNSResult, error) {
	query, err := buildDNSQuery(randomDNSID(), host, recordTypeCode(cfg.Type))
	if err != nil {
		return nil, err
	}
	id := binary.BigEndian.Uint16(query[0:2])
	requestURL, err := dohURL(endpoint)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(query))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/dns-message")
	request.Header.Set("Accept", "application/dns-message")
	client := newDoHHTTPClient(resolver, timeout)
	response, err := client.Do(request)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(errDoHStatus, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, dohMaxResponseBytes))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	if !isDNSResponseFor(body, id) {
		return nil, errors.New(errDNSResponseMismatch)
	}
	parsed, err := parseDNSResponse(body)
	if err != nil {
		return nil, err
	}
	return wireResult(parsed, display, cfg, time.Since(start)), nil
}

// newDoHHTTPClient 构造 DoH 客户端：DialContext 用注入 resolver 解析域名（C-05），
// 显式禁用代理（SPEC NG-08），并限制握手/响应头超时。
func newDoHHTTPClient(resolver *net.Resolver, timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy:           nil,
		TLSClientConfig: &tls.Config{RootCAs: netcert.Pool()},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialWithResolver(ctx, resolver, network, address)
		},
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   dohTLSHandshakeTimeout,
		ResponseHeaderTimeout: timeout,
		IdleConnTimeout:       dohIdleConnTimeout,
	}
	return &http.Client{Transport: transport, Timeout: timeout}
}

// dohURL 把服务器值转成 https://<server>/dns-query。
// 自定义 URL 只允许 https；http 仅允许回环地址（本地测试/本地 DoH）。
func dohURL(server string) (string, error) {
	server = strings.TrimSpace(server)
	if server == "" {
		return "", errors.New(errDNSCustomServerEmpty)
	}
	if strings.Contains(server, "://") {
		parsed, err := url.Parse(server)
		if err != nil {
			return "", err
		}
		if parsed.Host == "" {
			return "", errors.New(errDNSCustomServerEmpty)
		}
		switch parsed.Scheme {
		case "https":
		case "http":
			if !isLoopbackHost(parsed.Hostname()) {
				return "", errors.New(errDoHInsecureURL)
			}
		default:
			return "", errors.New(errDoHBadScheme)
		}
		if parsed.Path == "" || parsed.Path == "/" {
			parsed.Path = "/dns-query"
		}
		return parsed.String(), nil
	}
	hostPart, portPart := server, ""
	if host, port, err := net.SplitHostPort(server); err == nil {
		hostPart, portPart = host, port
	}
	if ip := net.ParseIP(hostPart); ip != nil && ip.To4() == nil {
		hostPart = "[" + hostPart + "]"
	}
	if portPart != "" {
		hostPart = hostPart + ":" + portPart
	}
	return "https://" + hostPart + "/dns-query", nil
}

// isLoopbackHost 判断主机名/地址是否为回环（允许本地明文 DoH 测试）。
func isLoopbackHost(host string) bool {
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// FormatAnswer 把一条记录格式化为结果行；SOA 额外展开七字段。
func FormatAnswer(answer DNSAnswer) []string {
	ttl := fmtDNSRecordTTLMissing
	if answer.HasTTL {
		ttl = strconv.FormatUint(uint64(answer.TTL), 10)
	}
	if answer.SOA != nil {
		lines := []string{
			fmt.Sprintf(fmtDNSSOALine, answer.Name, ttl),
			fmt.Sprintf(fmtDNSSOAMName, answer.SOA.MName),
			fmt.Sprintf(fmtDNSSOARName, answer.SOA.RName),
			fmt.Sprintf(fmtDNSSOAFields, answer.SOA.Serial, answer.SOA.Refresh, answer.SOA.Retry, answer.SOA.Expire, answer.SOA.Minimum),
		}
		return lines
	}
	return []string{fmt.Sprintf(fmtDNSRecordLine, answer.Name, ttl, answer.Type.String(), answer.Value)}
}
