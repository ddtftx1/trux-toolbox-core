// synctime.go 拉取镜像「最后同步时间」（docs/SPEC.md MR-08）：
// apt 取 dists/stable/Release 的 Date:，其他目标取首页 Last-Modified。
package mirror

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/netcert"
)

const (
	// syncTimeTimeout 是单个镜像的拉取超时（SPEC MR-08：3s）。
	syncTimeTimeout = 3 * time.Second
	// syncBodyLimit 是 Release 文件读取上限，避免异常响应撑爆内存。
	syncBodyLimit = 512 * 1024
	// syncCacheTTL 是同步时间的内存缓存时长（M3 提示词第 5 节：5 分钟）。
	syncCacheTTL = 5 * time.Minute
)

// syncDateLayouts 覆盖 apt Release 里常见的几种 Date 格式：
// 实测清华返回 "Fri, 4 Dec 2026 19:20:21 UTC"（单数字日 + UTC）。
var syncDateLayouts = []string{
	time.RFC1123Z,
	time.RFC1123,
	"Mon, 2 Jan 2006 15:04:05 MST",
	"Mon, 02 Jan 2006 15:04:05 MST",
	"Mon, 2 Jan 2006 15:04:05 -0700",
	time.RFC3339,
}

// FetchSyncTime 拉取镜像最后同步时间；失败返回零值（UI 显示「—」）。
// 使用 fallback resolver（8.8.8.8），模块内部会用注入的 resolver 调用 fetchSyncTime。
func FetchSyncTime(ctx context.Context, mirror Mirror, kind Kind) (time.Time, error) {
	return fetchSyncTime(ctx, mirror, kind, fallbackResolver())
}

// fetchSyncTime 用指定 resolver 拉取同步时间（C-05：不使用 net.DefaultResolver）。
func fetchSyncTime(ctx context.Context, mirror Mirror, kind Kind, resolver *net.Resolver) (time.Time, error) {
	if mirror.BaseURL == "" {
		return time.Time{}, fmt.Errorf(errMsgNoResolvedFormat, mirror.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, syncTimeTimeout)
	defer cancel()
	client := &http.Client{Timeout: syncTimeTimeout, Transport: newSyncTransport(resolver)}
	if kind == KindAptSources {
		return fetchAptReleaseDate(ctx, client, mirror.BaseURL)
	}
	return fetchLastModified(ctx, client, mirror.BaseURL)
}

// newSyncTransport 构造只走注入 resolver 的 HTTP Transport。
func newSyncTransport(resolver *net.Resolver) *http.Transport {
	return &http.Transport{
		Proxy:           nil,
		TLSClientConfig: &tls.Config{RootCAs: netcert.Pool()},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialResolved(ctx, resolver, network, address, syncTimeTimeout)
		},
		TLSHandshakeTimeout:   syncTimeTimeout,
		ResponseHeaderTimeout: syncTimeTimeout,
		DisableKeepAlives:     true,
	}
}

// fetchAptReleaseDate 拉取 apt Release 并解析 Date:。
func fetchAptReleaseDate(ctx context.Context, client *http.Client, baseURL string) (time.Time, error) {
	releaseURL := strings.TrimRight(baseURL, "/") + "/dists/stable/Release"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL, nil)
	if err != nil {
		return time.Time{}, err
	}
	response, err := client.Do(request)
	if err != nil {
		return time.Time{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return time.Time{}, fmt.Errorf(errMsgSyncStatusFormat, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, syncBodyLimit))
	if err != nil {
		return time.Time{}, err
	}
	return parseReleaseDate(body)
}

// fetchLastModified 用 HEAD 请求取 Last-Modified；服务器不支持 HEAD（404/405）时回退 GET。
func fetchLastModified(ctx context.Context, client *http.Client, baseURL string) (time.Time, error) {
	response, err := syncRequest(ctx, client, http.MethodHead, baseURL)
	if err != nil {
		return time.Time{}, err
	}
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusMethodNotAllowed {
		_ = response.Body.Close()
		response, err = syncRequest(ctx, client, http.MethodGet, baseURL)
		if err != nil {
			return time.Time{}, err
		}
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusBadRequest {
		return time.Time{}, fmt.Errorf(errMsgSyncStatusFormat, response.StatusCode)
	}
	value := response.Header.Get("Last-Modified")
	if value == "" {
		return time.Time{}, errors.New(errMsgSyncNoLastModified)
	}
	parsed, err := http.ParseTime(value)
	if err != nil {
		return time.Time{}, fmt.Errorf(errMsgSyncBadDateFormat, value)
	}
	return parsed, nil
}

// syncRequest 发起一次同步时间探测请求。
func syncRequest(ctx context.Context, client *http.Client, method, rawURL string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	return client.Do(request)
}

// parseReleaseDate 从 Release 文本中找 Date: 行并解析。
func parseReleaseDate(body []byte) (time.Time, error) {
	scanner := bufio.NewScanner(bytes.NewReader(body))
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) >= len("Date:") && strings.EqualFold(line[:len("Date:")], "Date:") {
			value := strings.TrimSpace(line[len("Date:"):])
			return parseMailDate(value)
		}
	}
	if err := scanner.Err(); err != nil {
		return time.Time{}, err
	}
	return time.Time{}, errors.New(errMsgSyncNoDate)
}

// parseMailDate 尝试多种邮件日期格式。
func parseMailDate(value string) (time.Time, error) {
	for _, layout := range syncDateLayouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf(errMsgSyncBadDateFormat, value)
}
