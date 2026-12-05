// strings.go 集中 internal/netprobe 面向用户的文案、状态词与格式模板（AGENTS C-04）。
//
// 逻辑文件里不得再出现中文文案；新增文案一律先放这里，便于将来翻译。
package netprobe

import (
	"errors"
	"fmt"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// 模块顶栏上下文（SPEC U-01）。
const (
	contextPing = "网络 Ping"
	contextDNS  = "网络 DNS"
)

// Ping 布局与选项文案（SPEC NP-01/NP-02）。
const (
	labelPingHost       = "主机/域名"
	labelProtocol       = "协议"
	labelCount          = "次数"
	labelInterval       = "间隔"
	labelTCPPort        = "TCP端口"
	labelPortCustom     = "自定义端口"
	placeholderPingHost = "example.com 或 1.1.1.1"

	protocolICMP = "ICMP"
	protocolTCP  = "TCP"
	valueCustom  = "自定义"
	// valueDash 表示「该项无数据」。
	valueDash = "-"
	// recordTypeUnknown 是未知记录类型的显示名。
	recordTypeUnknown = "TYPE?"

	// defaultCustomPortText 是「自定义端口」输入框的默认值。
	defaultCustomPortText = "443"
)

// Ping 结果、统计与错误文案（SPEC NP-03/NP-04）。
const (
	msgPingMethodICMP       = "方式：ICMP"
	msgPingMethodTCP        = "方式：TCP"
	msgPingMethodTCPFailure = "方式：TCP（ICMP 不可用：%s）"
	msgPingResolveFailed    = "域名解析失败：%w"
	msgPingNeedHost         = "请输入主机或域名"
	msgPingIdleHint         = "输入主机或域名，按 Enter 开始"
	msgPingStatsTitle       = "--- 统计 ---"
	msgPingInterrupted      = "已中断（Ctrl+C），统计保留"
	msgPingStarting         = "解析中…"
	msgPingBadPort          = "TCP 端口必须是 1-65535 的整数"
	msgICMPIPv6Fallback     = "目标为 IPv6，手写 ICMP 仅支持 IPv4"

	fmtPingResultLine  = "seq=%d  ttl=%s  rtt=%s"
	fmtPingTimeoutLine = "seq=%d  ttl=-  timeout"
	fmtPingErrorLine   = "seq=%d  ttl=-  失败：%s"
	fmtPingStatsCount  = "%d 次，成功 %d，丢包 %s"
	fmtPingStatsTail   = "min=%s  avg=%s  max=%s  mdev=%s"
)

// reasonNoRawSocket 是 ICMP raw socket 无权限时展示给用户的原因（ENV E-05）。
const reasonNoRawSocket = "Operation not permitted"

// 引擎层的哨兵错误；展示文案见上方 msg* 常量。
var (
	// ErrNoRawSocket 表示无法创建 raw ICMP socket（通常是权限不足）。
	ErrNoRawSocket = errors.New("raw ICMP socket unavailable")
	// ErrTimeout 表示单次探测超时。
	ErrTimeout = errors.New("timeout")
)

// DNS 布局与选项文案（SPEC ND-01/ND-02）。
const (
	labelDNSHost           = "域名"
	labelRecordType        = "记录类型"
	labelServer            = "服务器"
	labelTransport         = "传输"
	labelCustomServer      = "自定义服务器"
	placeholderDNSHost     = "example.com"
	placeholderCustomServe = "223.5.5.5 或 dns.alidns.com"

	serverDefaultLabel = "默认（系统）"
	serverAliLabel     = "阿里 223.5.5.5"
	serverTencentLabel = "腾讯 119.29.29.29"
	serverCustomLabel  = "自定义"

	transportUDPLabel = "UDP"
	transportTCPLabel = "TCP"
	transportDoHLabel = "DoH"
)

// DNS 结果、状态与错误文案（SPEC ND-03）。
const (
	msgDNSQuerying       = "查询中…（Ctrl+C 中断）"
	msgDNSNeedHost       = "请输入域名"
	msgDNSFailed         = "查询失败：%s"
	msgDNSNoAnswer       = "（无记录）"
	msgDNSInterrupted    = "已中断，无结果"
	msgDNSIdleHint       = "输入域名，按 Enter 查询"
	msgDNSTTLUnavailable = "（TTL 不可用，显示为 —）"
	msgDNSTruncated      = "（UDP 响应被截断，已自动改用 TCP）"

	fmtDNSHeaderServer = ";; 服务器 %s  传输 %s  类型 %s"
	fmtDNSHeaderStatus = ";; 状态 %s  耗时 %s"
	fmtDNSRecordLine   = "%-24s %6s  IN  %-5s %s"
	fmtDNSSOALine      = "%-24s %6s  IN  SOA"
	fmtDNSSOAMName     = "  mname=%s"
	fmtDNSSOARName     = "  rname=%s"
	fmtDNSSOAFields    = "  serial=%d refresh=%d retry=%d expire=%d minimum=%d"
	fmtDNSUnknownType  = "TYPE%d  0x%s"

	fmtDNSRecordTTLMissing = "—"

	errDNSHostEmpty         = "请输入域名"
	errDNSNameEmpty         = "域名不能为空"
	errDNSLabelEmpty        = "域名包含空标签"
	errDNSLabelTooLong      = "域名标签超过 %d 字节"
	errDNSNameTooLong       = "域名编码后超过 %d 字节"
	errDNSNonASCII          = "域名含非 ASCII 字符，请改用 punycode"
	errDNSResponseShort     = "DNS 响应不完整"
	errDNSBadPointer        = "DNS 响应压缩指针非法"
	errDNSResponseMismatch  = "DNS 应答事务 ID/QR 不匹配"
	errDNSCustomServerEmpty = "自定义 DNS 服务器不能为空"
	errDNSInvalidServer     = "UDP/TCP 服务器应为 IP 或域名（URL 仅用于 DoH）"
	errDoHInsecureURL       = "DoH 自定义 URL 必须是 https（仅回环地址允许 http）"
	errDoHBadScheme         = "DoH URL 只支持 http/https"
	errDoHStatus            = "DoH 服务器返回 HTTP %d"
	errDNSNoAddress         = "没有解析到可用地址"
	errDNSSOAFieldsMissing  = "SOA 记录字段不完整"
	errDNSTCPLength         = "DNS TCP 响应长度非法"
	errDNSUnsupportedNative = "该记录类型只能用手写报文查询"
)

// dnsRcodeNames 是 DNS 应答码的显示名（RFC 1035）。
var dnsRcodeNames = map[int]string{
	0: "NOERROR",
	1: "FORMERR",
	2: "SERVFAIL",
	3: "NXDOMAIN",
	4: "NOTIMP",
	5: "REFUSED",
}

// dnsRecordTypeLabels 按 RecordType 顺序排列的显示名（ND-02）。
var dnsRecordTypeLabels = []string{
	"A", "AAAA", "MX", "TXT", "NS", "CNAME", "SOA", "SRV",
}

// dnsRcodeName 把应答码转成显示名；未知码显示 RCODE<n>。
func dnsRcodeName(code int) string {
	if name, ok := dnsRcodeNames[code]; ok {
		return name
	}
	return fmt.Sprintf("RCODE%d", code)
}

// 底栏提示（SPEC U-02）；按优先级排列，窄屏由 ui.FitHints 从尾部丢弃。
var (
	pingHints = []ui.Hint{
		{Keys: "↑↓", Desc: "移动"},
		{Keys: "←→", Desc: "改值"},
		{Keys: "⏎", Desc: "执行/切换"},
		{Keys: "esc", Desc: "返回"},
		{Keys: "ctrl+c", Desc: "中断"},
	}
	dnsHints = []ui.Hint{
		{Keys: "↑↓", Desc: "移动"},
		{Keys: "←→", Desc: "改值"},
		{Keys: "⏎", Desc: "查询/切换"},
		{Keys: "esc", Desc: "返回"},
		{Keys: "ctrl+c", Desc: "中断"},
	}
)
