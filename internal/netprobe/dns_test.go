// dns_test.go 覆盖手写 DNS 报文、QNAME 编码与 SOA 七字段解析（SPEC ND-03）。
package netprobe

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestDNSPacketBuild 构造 example.com 的 A 查询，断言长度与关键字段。
func TestDNSPacketBuild(t *testing.T) {
	msg, err := buildDNSQuery(0x1234, "example.com", dnsTypeA)
	if err != nil {
		t.Fatalf("buildDNSQuery 报错: %v", err)
	}
	// 12(header) + 1+7("example") + 1+3("com") + 1(root) + 2(qtype) + 2(qclass) = 29
	if len(msg) != 29 {
		t.Fatalf("报文长度 = %d, 期望 29", len(msg))
	}
	if got := binary.BigEndian.Uint16(msg[0:2]); got != 0x1234 {
		t.Errorf("ID = %#x, 期望 0x1234", got)
	}
	if got := binary.BigEndian.Uint16(msg[2:4]); got != 0x0100 {
		t.Errorf("flags = %#x, 期望 0x0100（RD=1）", got)
	}
	if got := binary.BigEndian.Uint16(msg[4:6]); got != 1 {
		t.Errorf("QDCOUNT = %d, 期望 1", got)
	}
	if msg[12] != 7 || string(msg[13:20]) != "example" {
		t.Errorf("QNAME 第一段 = %q, 期望 7/example", msg[12:20])
	}
	if msg[20] != 3 || string(msg[21:24]) != "com" {
		t.Errorf("QNAME 第二段 = %q, 期望 3/com", msg[20:24])
	}
	if msg[24] != 0 {
		t.Errorf("QNAME 根标签 = %d, 期望 0", msg[24])
	}
	if got := binary.BigEndian.Uint16(msg[25:27]); got != dnsTypeA {
		t.Errorf("QTYPE = %d, 期望 %d", got, dnsTypeA)
	}
	if got := binary.BigEndian.Uint16(msg[27:29]); got != dnsClassIN {
		t.Errorf("QCLASS = %d, 期望 %d", got, dnsClassIN)
	}
}

// TestDNSNameEncode 覆盖单段、多段、最大长度与非法输入。
func TestDNSNameEncode(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []byte
		wantErr bool
	}{
		{name: "单段", input: "a", want: []byte{1, 'a', 0}},
		{name: "多段", input: "example.com", want: []byte{7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0}},
		{name: "尾点等价", input: "example.com.", want: []byte{7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0}},
		{name: "根", input: ".", want: []byte{0}},
		{name: "空域名", input: "", wantErr: true},
		{name: "空标签", input: "a..b", wantErr: true},
		{name: "非ASCII", input: "例子.com", wantErr: true},
		{name: "标签超长", input: strings.Repeat("a", 64) + ".com", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := encodeDNSName(test.input)
			if test.wantErr {
				if err == nil {
					t.Fatalf("encodeDNSName(%q) 期望报错，得到 %v", test.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("encodeDNSName(%q) 报错: %v", test.input, err)
			}
			if string(got) != string(test.want) {
				t.Errorf("encodeDNSName(%q) = %v, 期望 %v", test.input, got, test.want)
			}
		})
	}
}

// TestDNSNameEncodeMaxLength 验证 255 字节上限的边界。
func TestDNSNameEncodeMaxLength(t *testing.T) {
	maxName := strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." +
		strings.Repeat("c", 63) + "." + strings.Repeat("d", 61)
	encoded, err := encodeDNSName(maxName)
	if err != nil {
		t.Fatalf("255 字节域名应可编码，得到错误: %v", err)
	}
	if len(encoded) != 255 {
		t.Errorf("编码长度 = %d, 期望 255", len(encoded))
	}
	tooLong := strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." +
		strings.Repeat("c", 63) + "." + strings.Repeat("d", 63)
	if _, err := encodeDNSName(tooLong); err == nil {
		t.Error("257 字节域名应报错")
	}
}

// buildSOAResponse 手工构造一条 example.com 的 SOA 应答。
func buildSOAResponse(t *testing.T) []byte {
	t.Helper()
	mname, err := encodeDNSName("ns1.example.com")
	if err != nil {
		t.Fatalf("编码 mname: %v", err)
	}
	rname, err := encodeDNSName("hostmaster.example.com")
	if err != nil {
		t.Fatalf("编码 rname: %v", err)
	}
	rdata := make([]byte, 0, len(mname)+len(rname)+20)
	rdata = append(rdata, mname...)
	rdata = append(rdata, rname...)
	for _, value := range []uint32{2024010101, 7200, 3600, 1209600, 300} {
		var buf [4]byte
		binary.BigEndian.PutUint32(buf[:], value)
		rdata = append(rdata, buf[:]...)
	}

	question, err := encodeDNSName("example.com")
	if err != nil {
		t.Fatalf("编码 QNAME: %v", err)
	}

	msg := make([]byte, 12)
	binary.BigEndian.PutUint16(msg[0:2], 0xabcd)
	binary.BigEndian.PutUint16(msg[2:4], 0x8180) // QR=1 RD=1 RA=1 NOERROR
	binary.BigEndian.PutUint16(msg[4:6], 1)      // QDCOUNT
	binary.BigEndian.PutUint16(msg[6:8], 1)      // ANCOUNT
	msg = append(msg, question...)
	msg = appendUint16(msg, dnsTypeSOA)
	msg = appendUint16(msg, dnsClassIN)

	msg = append(msg, 0xC0, 0x0C) // 名字压缩指针 → question 的 QNAME
	msg = appendUint16(msg, dnsTypeSOA)
	msg = appendUint16(msg, dnsClassIN)
	var ttl [4]byte
	binary.BigEndian.PutUint32(ttl[:], 3600)
	msg = append(msg, ttl[:]...)
	msg = appendUint16(msg, uint16(len(rdata)))
	msg = append(msg, rdata...)
	return msg
}

// TestSOAParse 验证 SOA 应答中 7 个字段的解析与格式化。
func TestSOAParse(t *testing.T) {
	parsed, err := parseDNSResponse(buildSOAResponse(t))
	if err != nil {
		t.Fatalf("parseDNSResponse 报错: %v", err)
	}
	if parsed.RCode != 0 {
		t.Errorf("RCode = %d, 期望 0", parsed.RCode)
	}
	if parsed.Truncated {
		t.Error("Truncated 应为 false")
	}
	if len(parsed.Answers) != 1 {
		t.Fatalf("ANSWER 数量 = %d, 期望 1", len(parsed.Answers))
	}
	answer := parsed.Answers[0]
	if answer.SOA == nil {
		t.Fatal("SOA 字段未解析")
	}
	if answer.Name != "example.com." {
		t.Errorf("记录名 = %q, 期望 example.com.", answer.Name)
	}
	if !answer.HasTTL || answer.TTL != 3600 {
		t.Errorf("TTL = %d (has=%v), 期望 3600", answer.TTL, answer.HasTTL)
	}
	soa := answer.SOA
	if soa.MName != "ns1.example.com." {
		t.Errorf("MName = %q", soa.MName)
	}
	if soa.RName != "hostmaster.example.com." {
		t.Errorf("RName = %q", soa.RName)
	}
	if soa.Serial != 2024010101 {
		t.Errorf("Serial = %d", soa.Serial)
	}
	if soa.Refresh != 7200 || soa.Retry != 3600 || soa.Expire != 1209600 || soa.Minimum != 300 {
		t.Errorf("SOA 数值字段 = %+v", soa)
	}

	lines := FormatAnswer(answer)
	if len(lines) != 4 {
		t.Fatalf("SOA 格式化行数 = %d, 期望 4（类型行 + 7 字段分 3 行）", len(lines))
	}
	joined := strings.Join(lines, "\n")
	for _, field := range []string{
		"mname=ns1.example.com.", "rname=hostmaster.example.com.",
		"serial=2024010101", "refresh=7200", "retry=3600",
		"expire=1209600", "minimum=300", "IN  SOA",
	} {
		if !strings.Contains(joined, field) {
			t.Errorf("SOA 展示缺少 %q:\n%s", field, joined)
		}
	}
}

// TestDNSAnswerFormat 验证普通记录行与 TTL 缺失标记。
func TestDNSAnswerFormat(t *testing.T) {
	wire := DNSAnswer{Name: "example.com.", TTL: 300, HasTTL: true, Type: RecordA, Value: "93.184.216.34"}
	line := FormatAnswer(wire)[0]
	if !strings.Contains(line, "300") || !strings.Contains(line, "IN  A") || !strings.Contains(line, "93.184.216.34") {
		t.Errorf("A 记录行 = %q 字段不全", line)
	}
	native := DNSAnswer{Name: "example.com.", Type: RecordA, Value: "93.184.216.34"}
	if line := FormatAnswer(native)[0]; !strings.Contains(line, fmtDNSRecordTTLMissing) {
		t.Errorf("TTL 缺失时应显示 %q，得到 %q", fmtDNSRecordTTLMissing, line)
	}
	mx := DNSAnswer{Name: "qq.com.", TTL: 600, HasTTL: true, Type: RecordMX, Value: "10 mx1.qq.com."}
	if line := FormatAnswer(mx)[0]; !strings.Contains(line, "IN  MX") || !strings.Contains(line, "10 mx1.qq.com.") {
		t.Errorf("MX 记录行 = %q 字段不全", line)
	}
}

// TestDoHURL 验证 DoH 端点拼接（含 IPv6 与带端口的自定义服务器）。
func TestDoHURL(t *testing.T) {
	tests := []struct {
		server string
		want   string
		bad    bool
	}{
		{server: "223.5.5.5", want: "https://223.5.5.5/dns-query"},
		{server: "https://dns.alidns.com", want: "https://dns.alidns.com/dns-query"},
		{server: "https://dns.alidns.com/dns-query", want: "https://dns.alidns.com/dns-query"},
		{server: "1.1.1.1:8443", want: "https://1.1.1.1:8443/dns-query"},
		{server: "2606:4700:4700::1111", want: "https://[2606:4700:4700::1111]/dns-query"},
		{server: "", bad: true},
	}
	for _, test := range tests {
		got, err := dohURL(test.server)
		if test.bad {
			if err == nil {
				t.Errorf("dohURL(%q) 期望报错，得到 %q", test.server, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("dohURL(%q) 报错: %v", test.server, err)
			continue
		}
		if got != test.want {
			t.Errorf("dohURL(%q) = %q, 期望 %q", test.server, got, test.want)
		}
	}
}

// TestServerEndpoint 验证服务器选项到实际查询目标的映射。
func TestServerEndpoint(t *testing.T) {
	tests := []struct {
		config      DNSConfig
		wantDisplay string
		wantTarget  string
		bad         bool
	}{
		{config: DNSConfig{Server: ServerConfig{Kind: ServerDefault}}, wantDisplay: serverDefaultLabel},
		{config: DNSConfig{Server: ServerConfig{Kind: ServerAli}, Transport: TransportUDP}, wantDisplay: serverAliLabel, wantTarget: serverAliAddress},
		{config: DNSConfig{Server: ServerConfig{Kind: ServerTencent}, Transport: TransportTCP}, wantDisplay: serverTencentLabel, wantTarget: serverTencentAddress},
		{config: DNSConfig{Server: ServerConfig{Kind: ServerCustom, Custom: "9.9.9.9"}, Transport: TransportTCP}, wantDisplay: "9.9.9.9", wantTarget: "9.9.9.9"},
		{config: DNSConfig{Server: ServerConfig{Kind: ServerCustom}, Transport: TransportUDP}, bad: true},
		{config: DNSConfig{Server: ServerConfig{Kind: ServerDefault}, Transport: TransportDoH}, wantDisplay: dohDefaultAddress, wantTarget: dohDefaultAddress},
		{config: DNSConfig{Server: ServerConfig{Kind: ServerTencent}, Transport: TransportDoH}, wantDisplay: dohTencentAddress, wantTarget: dohTencentAddress},
	}
	for _, test := range tests {
		display, target, err := test.config.serverEndpoint()
		if test.bad {
			if err == nil {
				t.Errorf("serverEndpoint(%+v) 期望报错", test.config.Server)
			}
			continue
		}
		if err != nil {
			t.Errorf("serverEndpoint(%+v) 报错: %v", test.config.Server, err)
			continue
		}
		if display != test.wantDisplay || target != test.wantTarget {
			t.Errorf("serverEndpoint(%+v) = (%q,%q), 期望 (%q,%q)",
				test.config.Server, display, target, test.wantDisplay, test.wantTarget)
		}
	}
}

// TestDNSTCFallback 用本地假服务器验证 UDP 收到 TC 标志后自动重试 TCP。
func TestDNSTCFallback(t *testing.T) {
	address, tcpHits := startFakeDNSServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := Lookup(ctx, "example.com", DNSConfig{
		Server:    ServerConfig{Kind: ServerCustom, Custom: address},
		Transport: TransportUDP,
		Type:      RecordA,
	})
	if err != nil {
		t.Fatalf("Lookup 报错: %v", err)
	}
	if atomic.LoadInt32(tcpHits) == 0 {
		t.Error("UDP 应答带 TC 标志后应自动重试 TCP")
	}
	if result.Status != "NOERROR" {
		t.Errorf("Status = %q, 期望 NOERROR", result.Status)
	}
	if len(result.Answers) != 1 {
		t.Fatalf("ANSWER 数量 = %d, 期望 1", len(result.Answers))
	}
	answer := result.Answers[0]
	if answer.Value != "93.184.216.34" {
		t.Errorf("A 记录 = %q, 期望 93.184.216.34", answer.Value)
	}
	if !answer.HasTTL || answer.TTL != 60 {
		t.Errorf("TTL = %d (has=%v), 期望 60", answer.TTL, answer.HasTTL)
	}
	if result.Transport != transportUDPLabel {
		t.Errorf("Transport = %q, 期望 UDP", result.Transport)
	}
	if !strings.Contains(result.Server, address) {
		t.Errorf("Server = %q, 期望包含 %q", result.Server, address)
	}
}

// TestDoHRequest 用明文 httptest 服务器验证 DoH 的 POST 报文与应答解析。
func TestDoHRequest(t *testing.T) {
	var sawPost, sawContentType bool
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodPost {
			sawPost = true
		}
		if request.Header.Get("Content-Type") == "application/dns-message" {
			sawContentType = true
		}
		query, err := io.ReadAll(request.Body)
		if err != nil {
			http.Error(writer, "read", http.StatusBadRequest)
			return
		}
		writer.Header().Set("Content-Type", "application/dns-message")
		_, _ = writer.Write(fakeAResponse(query))
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := Lookup(ctx, "example.com", DNSConfig{
		Server:    ServerConfig{Kind: ServerCustom, Custom: server.URL},
		Transport: TransportDoH,
		Type:      RecordA,
	})
	if err != nil {
		t.Fatalf("DoH Lookup 报错: %v", err)
	}
	if !sawPost {
		t.Error("DoH 应使用 POST")
	}
	if !sawContentType {
		t.Error("DoH 请求 Content-Type 应为 application/dns-message")
	}
	if len(result.Answers) != 1 || result.Answers[0].Value != "93.184.216.34" {
		t.Errorf("DoH 结果 = %+v", result.Answers)
	}
}

// startFakeDNSServer 在本地同一端口启动 UDP（返回 TC）与 TCP（返回 A）假 DNS 服务器。
func startFakeDNSServer(t *testing.T) (string, *int32) {
	t.Helper()
	tcpListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听 TCP: %v", err)
	}
	address := tcpListener.Addr().String()
	udpConn, err := net.ListenPacket("udp", address)
	if err != nil {
		tcpListener.Close()
		t.Fatalf("监听 UDP: %v", err)
	}
	t.Cleanup(func() {
		tcpListener.Close()
		udpConn.Close()
	})

	var tcpHits int32
	go func() {
		for {
			conn, err := tcpListener.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				atomic.AddInt32(&tcpHits, 1)
				var lengthBuf [2]byte
				if _, err := io.ReadFull(conn, lengthBuf[:]); err != nil {
					return
				}
				length := int(binary.BigEndian.Uint16(lengthBuf[:]))
				query := make([]byte, length)
				if _, err := io.ReadFull(conn, query); err != nil {
					return
				}
				response := fakeAResponse(query)
				framed := make([]byte, 2+len(response))
				binary.BigEndian.PutUint16(framed[:2], uint16(len(response)))
				copy(framed[2:], response)
				_, _ = conn.Write(framed)
			}(conn)
		}
	}()
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, err := udpConn.ReadFrom(buf)
			if err != nil {
				return
			}
			query := append([]byte(nil), buf[:n]...)
			_, _ = udpConn.WriteTo(fakeTruncatedResponse(query), addr)
		}
	}()
	return address, &tcpHits
}

// copyResponseHeader 构造回显查询 ID/问题的应答头。
func copyResponseHeader(query []byte, flags, answers uint16) []byte {
	header := make([]byte, 12)
	if len(query) >= 12 {
		binary.BigEndian.PutUint16(header[0:2], binary.BigEndian.Uint16(query[0:2]))
	}
	binary.BigEndian.PutUint16(header[2:4], flags)
	binary.BigEndian.PutUint16(header[4:6], 1)
	binary.BigEndian.PutUint16(header[6:8], answers)
	return header
}

// fakeTruncatedResponse 返回只带 TC 标志、没有 ANSWER 的 UDP 应答。
func fakeTruncatedResponse(query []byte) []byte {
	header := copyResponseHeader(query, 0x8380, 0) // QR|TC|RD|RA
	if len(query) > 12 {
		header = append(header, query[12:]...)
	}
	return header
}

// fakeAResponse 返回带一条 A 记录（93.184.216.34）的完整应答。
func fakeAResponse(query []byte) []byte {
	header := copyResponseHeader(query, 0x8180, 1) // QR|RD|RA|NOERROR
	if len(query) > 12 {
		header = append(header, query[12:]...)
	}
	header = append(header, 0xC0, 0x0C) // 指向问题的 QNAME
	header = appendUint16(header, dnsTypeA)
	header = appendUint16(header, dnsClassIN)
	var ttl [4]byte
	binary.BigEndian.PutUint32(ttl[:], 60)
	header = append(header, ttl[:]...)
	header = appendUint16(header, 4)
	return append(header, 93, 184, 216, 34)
}
