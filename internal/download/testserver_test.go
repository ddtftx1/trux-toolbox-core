// testserver_test.go 提供只监听本机的 httptest 下载服务器（不访问公网），
// 支持 HEAD 探测、Range 206、限速、注入 5xx/4xx 与请求记录。
package download

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// recordedRange 是一条被服务器接受的 Range 请求。
type recordedRange struct {
	start int64
	end   int64
}

// testFileServer 是支持断点续传语义的本地测试服务器。
type testFileServer struct {
	server  *httptest.Server
	content []byte

	etag         string
	lastModified string

	mu             sync.Mutex
	ranges         []recordedRange
	getCount       int
	failGets       int
	statusCode     int
	noRangeSupport bool
	throttle       time.Duration
	chunkSize      int
}

// newTestFileServer 启动测试服务器，并在测试结束时关闭。
func newTestFileServer(t *testing.T, content []byte) *testFileServer {
	t.Helper()
	files := &testFileServer{
		content:      content,
		etag:         `"v1"`,
		lastModified: "Mon, 01 Jan 2024 00:00:00 GMT",
		chunkSize:    16 * 1024,
	}
	files.server = httptest.NewServer(files)
	t.Cleanup(files.server.Close)
	return files
}

// URL 返回某个路径的完整测试地址。
func (s *testFileServer) URL(path string) string { return s.server.URL + path }

// setETag 修改响应的 ETag。
func (s *testFileServer) setETag(etag string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.etag = etag
}

// setLastModified 修改响应的 Last-Modified。
func (s *testFileServer) setLastModified(lastModified string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastModified = lastModified
}

// setThrottle 设置每块写出后的停顿。
func (s *testFileServer) setThrottle(delay time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.throttle = delay
}

// setNoRangeSupport 关闭 Range 支持。
func (s *testFileServer) setNoRangeSupport(disabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noRangeSupport = disabled
}

// setFailGets 让前 n 次 GET 返回 500。
func (s *testFileServer) setFailGets(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failGets = n
}

// setStatusCode 让所有 GET 返回指定状态码。
func (s *testFileServer) setStatusCode(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.statusCode = code
}

// recordedRanges 返回被接受的 Range 请求副本。
func (s *testFileServer) recordedRanges() []recordedRange {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedRange(nil), s.ranges...)
}

// totalGets 返回 GET 请求次数。
func (s *testFileServer) totalGets() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getCount
}

// ServeHTTP 实现 HEAD 与带 Range 的 GET。
func (s *testFileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var fail bool
	if r.Method == http.MethodGet {
		s.getCount++
		fail = s.failGets > 0 && s.getCount <= s.failGets
	}
	statusOverride := s.statusCode
	etag := s.etag
	lastModified := s.lastModified
	noRange := s.noRangeSupport
	throttle := s.throttle
	chunkSize := s.chunkSize
	s.mu.Unlock()

	if r.Method == http.MethodHead {
		s.writeCommonHeaders(w, etag, lastModified, noRange)
		w.Header().Set("Content-Length", strconv.Itoa(len(s.content)))
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if statusOverride != 0 {
		http.Error(w, "forced status", statusOverride)
		return
	}
	if fail {
		http.Error(w, "injected server error", http.StatusInternalServerError)
		return
	}

	rangeHeader := r.Header.Get("Range")
	if noRange || rangeHeader == "" {
		s.writeCommonHeaders(w, etag, lastModified, noRange)
		w.Header().Set("Content-Length", strconv.Itoa(len(s.content)))
		w.WriteHeader(http.StatusOK)
		s.writeBody(w, r, s.content, throttle, chunkSize)
		return
	}

	start, end, ok := parseTestRange(rangeHeader, int64(len(s.content)))
	if !ok {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	s.mu.Lock()
	s.ranges = append(s.ranges, recordedRange{start: start, end: end})
	s.mu.Unlock()

	s.writeCommonHeaders(w, etag, lastModified, noRange)
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(s.content)))
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(http.StatusPartialContent)
	s.writeBody(w, r, s.content[start:end+1], throttle, chunkSize)
}

// writeCommonHeaders 写出 ETag / Last-Modified / Accept-Ranges。
func (s *testFileServer) writeCommonHeaders(w http.ResponseWriter, etag, lastModified string, noRange bool) {
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	if lastModified != "" {
		w.Header().Set("Last-Modified", lastModified)
	}
	if !noRange {
		w.Header().Set("Accept-Ranges", "bytes")
	}
}

// writeBody 分块写出并在限速时等待；请求取消立即退出。
func (s *testFileServer) writeBody(w http.ResponseWriter, r *http.Request, body []byte, throttle time.Duration, chunkSize int) {
	if chunkSize <= 0 {
		chunkSize = 16 * 1024
	}
	flusher, _ := w.(http.Flusher)
	for offset := 0; offset < len(body); offset += chunkSize {
		end := offset + chunkSize
		if end > len(body) {
			end = len(body)
		}
		if _, err := w.Write(body[offset:end]); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
		if throttle > 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(throttle):
			}
		}
	}
}

// parseTestRange 解析「bytes=a-b」。
func parseTestRange(header string, total int64) (int64, int64, bool) {
	const prefix = "bytes="
	if !strings.HasPrefix(header, prefix) {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(header, prefix)
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= total {
		return 0, 0, false
	}
	end := total - 1
	if parts[1] != "" {
		parsed, parseErr := strconv.ParseInt(parts[1], 10, 64)
		if parseErr != nil {
			return 0, 0, false
		}
		end = parsed
	}
	if end < start {
		return 0, 0, false
	}
	if end >= total {
		end = total - 1
	}
	return start, end, true
}

// testContent 生成可校验的确定性内容。
func testContent(size int) []byte {
	content := make([]byte, size)
	for index := range content {
		content[index] = byte(index*31 + 7)
	}
	return content
}

// blockContent 生成 blocks 个大小 blockSize、内容各不相同的块，用于验证分段顺序。
func blockContent(blockSize, blocks int) []byte {
	content := make([]byte, blockSize*blocks)
	for block := 0; block < blocks; block++ {
		fill := byte(0x10 * (block + 1))
		for index := 0; index < blockSize; index++ {
			content[block*blockSize+index] = fill
		}
	}
	return content
}
