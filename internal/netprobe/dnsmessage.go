// dnsmessage.go 手写最简 DNS 报文编解码：QNAME 编码、查询构造、应答解析与 SOA
// 七字段解析（SPEC ND-03）。只用标准库，不依赖 dig/nslookup。
package netprobe

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// DNS 记录类型码（RFC 1035 / 2782）。
const (
	dnsTypeA     uint16 = 1
	dnsTypeNS    uint16 = 2
	dnsTypeCNAME uint16 = 5
	dnsTypeSOA   uint16 = 6
	dnsTypeMX    uint16 = 15
	dnsTypeTXT   uint16 = 16
	dnsTypeAAAA  uint16 = 28
	dnsTypeSRV   uint16 = 33
	// dnsClassIN 是 Internet 类。
	dnsClassIN uint16 = 1
)

const (
	// dnsHeaderLen 是 DNS 报文头长度。
	dnsHeaderLen = 12
	// dnsMaxNameWire 是域名编码后的最大字节数（含根标签）。
	dnsMaxNameWire = 255
	// dnsMaxLabelLen 是单个 label 的最大字节数。
	dnsMaxLabelLen = 63
	// dnsMaxCompressionHops 防止压缩指针死循环。
	dnsMaxCompressionHops = 128
	// dnsUDPReadBuffer 是 UDP 应答的读取缓冲区。
	dnsUDPReadBuffer = 4096
)

// RecordType 是用户可选的记录类型（SPEC ND-02）。
type RecordType int

const (
	// RecordA 是 IPv4 地址。
	RecordA RecordType = iota + 1
	// RecordAAAA 是 IPv6 地址。
	RecordAAAA
	// RecordMX 是邮件交换记录。
	RecordMX
	// RecordTXT 是文本记录。
	RecordTXT
	// RecordNS 是权威服务器记录。
	RecordNS
	// RecordCNAME 是别名记录。
	RecordCNAME
	// RecordSOA 是起始授权记录。
	RecordSOA
	// RecordSRV 是服务记录。
	RecordSRV
)

// String 返回记录类型的显示名。
func (t RecordType) String() string {
	if int(t) >= 1 && int(t) <= len(dnsRecordTypeLabels) {
		return dnsRecordTypeLabels[t-1]
	}
	return recordTypeUnknown
}

// recordTypeCode 返回记录类型对应的 DNS 类型码。
func recordTypeCode(t RecordType) uint16 {
	switch t {
	case RecordA:
		return dnsTypeA
	case RecordAAAA:
		return dnsTypeAAAA
	case RecordMX:
		return dnsTypeMX
	case RecordTXT:
		return dnsTypeTXT
	case RecordNS:
		return dnsTypeNS
	case RecordCNAME:
		return dnsTypeCNAME
	case RecordSOA:
		return dnsTypeSOA
	case RecordSRV:
		return dnsTypeSRV
	default:
		return dnsTypeA
	}
}

// recordTypeFromCode 把 DNS 类型码转成 RecordType；未知类型返回 0。
func recordTypeFromCode(code uint16) RecordType {
	switch code {
	case dnsTypeA:
		return RecordA
	case dnsTypeAAAA:
		return RecordAAAA
	case dnsTypeMX:
		return RecordMX
	case dnsTypeTXT:
		return RecordTXT
	case dnsTypeNS:
		return RecordNS
	case dnsTypeCNAME:
		return RecordCNAME
	case dnsTypeSOA:
		return RecordSOA
	case dnsTypeSRV:
		return RecordSRV
	default:
		return 0
	}
}

// SOARecord 是 SOA 记录的七个字段（SPEC ND-03）。
type SOARecord struct {
	MName   string
	RName   string
	Serial  uint32
	Refresh uint32
	Retry   uint32
	Expire  uint32
	Minimum uint32
}

// DNSAnswer 是应答中的一条记录。
type DNSAnswer struct {
	Name   string
	TTL    uint32
	HasTTL bool // 原生 LookupXxx 不返回 TTL，补查成功前为 false
	Type   RecordType
	Code   uint16 // 原始类型码，未知类型用于展示
	Value  string
	SOA    *SOARecord
}

// dnsHeader 是 DNS 报文头。
type dnsHeader struct {
	ID      uint16
	Flags   uint16
	QDCount uint16
	ANCount uint16
	NSCount uint16
	ARCount uint16
}

// dnsMessage 是我们关心的应答内容。
type dnsMessage struct {
	Header    dnsHeader
	Truncated bool
	RCode     int
	Answers   []DNSAnswer
}

// encodeDNSName 把域名编码为 QNAME（label 序列 + 根 0）。
// 拒绝空 label、超长 label、超长域名与非 ASCII 字符（需 punycode）。
func encodeDNSName(name string) ([]byte, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, errors.New(errDNSNameEmpty)
	}
	if trimmed == "." {
		return []byte{0}, nil
	}
	trimmed = strings.TrimSuffix(trimmed, ".")
	labels := strings.Split(trimmed, ".")
	out := make([]byte, 0, len(trimmed)+2)
	total := 1 // 末尾根标签
	for _, label := range labels {
		if label == "" {
			return nil, errors.New(errDNSLabelEmpty)
		}
		if len(label) > dnsMaxLabelLen {
			return nil, fmt.Errorf(errDNSLabelTooLong, dnsMaxLabelLen)
		}
		if !isASCII(label) {
			return nil, errors.New(errDNSNonASCII)
		}
		total += 1 + len(label)
		if total > dnsMaxNameWire {
			return nil, fmt.Errorf(errDNSNameTooLong, dnsMaxNameWire)
		}
		out = append(out, byte(len(label)))
		out = append(out, label...)
	}
	out = append(out, 0)
	return out, nil
}

// isASCII 判断字符串是否全部为 ASCII 字节。
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// buildDNSQuery 构造标准查询报文：header + QNAME + QTYPE + QCLASS。
func buildDNSQuery(id uint16, name string, qtype uint16) ([]byte, error) {
	qname, err := encodeDNSName(name)
	if err != nil {
		return nil, err
	}
	msg := make([]byte, dnsHeaderLen, dnsHeaderLen+len(qname)+4)
	binary.BigEndian.PutUint16(msg[0:2], id)
	binary.BigEndian.PutUint16(msg[2:4], 0x0100) // RD=1
	binary.BigEndian.PutUint16(msg[4:6], 1)      // QDCOUNT=1
	msg = append(msg, qname...)
	msg = appendUint16(msg, qtype)
	msg = appendUint16(msg, dnsClassIN)
	return msg, nil
}

// appendUint16 追加一个大端 uint16。
func appendUint16(dst []byte, value uint16) []byte {
	var buf [2]byte
	binary.BigEndian.PutUint16(buf[:], value)
	return append(dst, buf[:]...)
}

// parseDNSResponse 解析应答头并遍历 ANSWER 段。
func parseDNSResponse(msg []byte) (*dnsMessage, error) {
	if len(msg) < dnsHeaderLen {
		return nil, errors.New(errDNSResponseShort)
	}
	header := dnsHeader{
		ID:      binary.BigEndian.Uint16(msg[0:2]),
		Flags:   binary.BigEndian.Uint16(msg[2:4]),
		QDCount: binary.BigEndian.Uint16(msg[4:6]),
		ANCount: binary.BigEndian.Uint16(msg[6:8]),
		NSCount: binary.BigEndian.Uint16(msg[8:10]),
		ARCount: binary.BigEndian.Uint16(msg[10:12]),
	}
	parsed := &dnsMessage{
		Header:    header,
		Truncated: header.Flags&0x0200 != 0,
		RCode:     int(header.Flags & 0x000f),
	}
	offset := dnsHeaderLen
	for i := 0; i < int(header.QDCount); i++ {
		_, next, err := decodeDNSName(msg, offset)
		if err != nil {
			return nil, err
		}
		offset = next + 4
		if offset > len(msg) {
			return nil, errors.New(errDNSResponseShort)
		}
	}
	for i := 0; i < int(header.ANCount); i++ {
		answer, next, err := parseAnswer(msg, offset)
		if err != nil {
			return nil, err
		}
		parsed.Answers = append(parsed.Answers, answer)
		offset = next
	}
	return parsed, nil
}

// decodeDNSName 解码域名并返回其结束偏移；支持压缩指针。
func decodeDNSName(msg []byte, offset int) (string, int, error) {
	labels := make([]string, 0, 4)
	next := offset
	jumped := false
	for hops := 0; hops < dnsMaxCompressionHops; hops++ {
		if offset < 0 || offset >= len(msg) {
			return "", 0, errors.New(errDNSResponseShort)
		}
		length := int(msg[offset])
		switch {
		case length == 0:
			offset++
			if !jumped {
				next = offset
			}
			if len(labels) == 0 {
				return ".", next, nil
			}
			return strings.Join(labels, ".") + ".", next, nil
		case length&0xC0 == 0xC0:
			if offset+1 >= len(msg) {
				return "", 0, errors.New(errDNSResponseShort)
			}
			pointer := int(msg[offset]&0x3F)<<8 | int(msg[offset+1])
			if !jumped {
				next = offset + 2
			}
			if pointer >= len(msg) || pointer >= offset {
				return "", 0, errors.New(errDNSBadPointer)
			}
			offset = pointer
			jumped = true
		case length&0xC0 != 0:
			return "", 0, errors.New(errDNSBadPointer)
		default:
			if offset+1+length > len(msg) {
				return "", 0, errors.New(errDNSResponseShort)
			}
			labels = append(labels, string(msg[offset+1:offset+1+length]))
			offset += 1 + length
			if !jumped {
				next = offset
			}
		}
	}
	return "", 0, errors.New(errDNSBadPointer)
}

// parseAnswer 解析一条资源记录。
func parseAnswer(msg []byte, offset int) (DNSAnswer, int, error) {
	name, next, err := decodeDNSName(msg, offset)
	if err != nil {
		return DNSAnswer{}, 0, err
	}
	if next+10 > len(msg) {
		return DNSAnswer{}, 0, errors.New(errDNSResponseShort)
	}
	code := binary.BigEndian.Uint16(msg[next : next+2])
	ttl := binary.BigEndian.Uint32(msg[next+4 : next+8])
	rdlength := int(binary.BigEndian.Uint16(msg[next+8 : next+10]))
	rdata := next + 10
	end := rdata + rdlength
	if end > len(msg) {
		return DNSAnswer{}, 0, errors.New(errDNSResponseShort)
	}
	answer := DNSAnswer{Name: name, TTL: ttl, HasTTL: true, Type: recordTypeFromCode(code), Code: code}
	switch code {
	case dnsTypeA:
		if rdlength == 4 {
			answer.Value = net.IP(msg[rdata:end]).String()
		} else {
			answer.Value = hex.EncodeToString(msg[rdata:end])
		}
	case dnsTypeAAAA:
		if rdlength == 16 {
			answer.Value = net.IP(msg[rdata:end]).String()
		} else {
			answer.Value = hex.EncodeToString(msg[rdata:end])
		}
	case dnsTypeNS, dnsTypeCNAME:
		value, _, err := decodeDNSName(msg, rdata)
		if err != nil {
			return DNSAnswer{}, 0, err
		}
		answer.Value = value
	case dnsTypeMX:
		if rdlength < 3 {
			return DNSAnswer{}, 0, errors.New(errDNSResponseShort)
		}
		preference := binary.BigEndian.Uint16(msg[rdata : rdata+2])
		value, _, err := decodeDNSName(msg, rdata+2)
		if err != nil {
			return DNSAnswer{}, 0, err
		}
		answer.Value = fmt.Sprintf("%d %s", preference, value)
	case dnsTypeTXT:
		text, err := parseTXT(msg, rdata, end)
		if err != nil {
			return DNSAnswer{}, 0, err
		}
		answer.Value = text
	case dnsTypeSOA:
		soa, err := parseSOARecord(msg, rdata, end)
		if err != nil {
			return DNSAnswer{}, 0, err
		}
		answer.SOA = soa
	case dnsTypeSRV:
		if rdlength < 7 {
			return DNSAnswer{}, 0, errors.New(errDNSResponseShort)
		}
		priority := binary.BigEndian.Uint16(msg[rdata : rdata+2])
		weight := binary.BigEndian.Uint16(msg[rdata+2 : rdata+4])
		port := binary.BigEndian.Uint16(msg[rdata+4 : rdata+6])
		value, _, err := decodeDNSName(msg, rdata+6)
		if err != nil {
			return DNSAnswer{}, 0, err
		}
		answer.Value = fmt.Sprintf("%d %d %d %s", priority, weight, port, value)
	default:
		answer.Value = fmt.Sprintf(fmtDNSUnknownType, code, hex.EncodeToString(msg[rdata:end]))
	}
	return answer, end, nil
}

// parseTXT 解析 TXT 记录的若干 character-string，按空格拼接后加引号。
func parseTXT(msg []byte, offset, end int) (string, error) {
	segments := make([]string, 0, 2)
	for offset < end {
		length := int(msg[offset])
		offset++
		if offset+length > end {
			return "", errors.New(errDNSResponseShort)
		}
		segments = append(segments, string(msg[offset:offset+length]))
		offset += length
	}
	return strconv.Quote(strings.Join(segments, " ")), nil
}

// parseSOARecord 解析 SOA 的 7 个字段；end 是 rdata 结束偏移。
func parseSOARecord(msg []byte, offset, end int) (*SOARecord, error) {
	mname, next, err := decodeDNSName(msg, offset)
	if err != nil {
		return nil, err
	}
	rname, next, err := decodeDNSName(msg, next)
	if err != nil {
		return nil, err
	}
	if next+20 > end {
		return nil, errors.New(errDNSSOAFieldsMissing)
	}
	soa := &SOARecord{
		MName:   mname,
		RName:   rname,
		Serial:  binary.BigEndian.Uint32(msg[next : next+4]),
		Refresh: binary.BigEndian.Uint32(msg[next+4 : next+8]),
		Retry:   binary.BigEndian.Uint32(msg[next+8 : next+12]),
		Expire:  binary.BigEndian.Uint32(msg[next+12 : next+16]),
		Minimum: binary.BigEndian.Uint32(msg[next+16 : next+20]),
	}
	return soa, nil
}
