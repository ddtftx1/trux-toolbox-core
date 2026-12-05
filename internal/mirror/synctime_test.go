// synctime_test.go 覆盖最后同步时间解析（SPEC MR-08）：apt Release 的 Date 与 HEAD 的 Last-Modified。
package mirror

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFetchSyncTime(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/dists/stable/Release", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "Origin: termux-main stable\nSuite: stable\nDate: Fri, 4 Dec 2026 19:20:21 UTC\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Last-Modified", "Wed, 03 Dec 2026 10:00:00 GMT")
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	aptMirror := Mirror{Name: "apt", BaseURL: server.URL}
	got, err := FetchSyncTime(context.Background(), aptMirror, KindAptSources)
	if err != nil {
		t.Fatalf("拉取 apt 同步时间失败: %v", err)
	}
	want := time.Date(2026, 12, 4, 19, 20, 21, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("apt 同步时间 = %v，期望 %v", got, want)
	}

	otherMirror := Mirror{Name: "npm", BaseURL: server.URL}
	got, err = FetchSyncTime(context.Background(), otherMirror, KindKeyValue)
	if err != nil {
		t.Fatalf("拉取 Last-Modified 失败: %v", err)
	}
	want = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("Last-Modified = %v，期望 %v", got, want)
	}
}

func TestFetchSyncTimeFailure(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	if _, err := FetchSyncTime(context.Background(), Mirror{Name: "x", BaseURL: server.URL}, KindKeyValue); err == nil {
		t.Fatal("404 应当返回错误（UI 显示 —）")
	}
}

func TestParseReleaseDate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		want time.Time
		ok   bool
	}{
		{
			name: "单数字日 + UTC（清华实测格式）",
			body: "Suite: stable\nDate: Fri, 4 Dec 2026 19:20:21 UTC\n",
			want: time.Date(2026, 12, 4, 19, 20, 21, 0, time.UTC),
			ok:   true,
		},
		{
			name: "两位数字日 + 数字时区",
			body: "Date: Fri, 04 Dec 2026 19:20:21 +0800\n",
			want: time.Date(2026, 12, 4, 19, 20, 21, 0, time.FixedZone("", 8*3600)),
			ok:   true,
		},
		{
			name: "没有 Date 行",
			body: "Suite: stable\n",
			ok:   false,
		},
		{
			name: "Date 行不可解析",
			body: "Date: not-a-date\n",
			ok:   false,
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseReleaseDate([]byte(testCase.body))
			if testCase.ok {
				if err != nil {
					t.Fatalf("解析失败: %v", err)
				}
				if !got.Equal(testCase.want) {
					t.Fatalf("解析结果 = %v，期望 %v", got, testCase.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("期望失败，实际得到 %v", got)
			}
		})
	}
}

func TestFetchSyncTimeGETFallback(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Last-Modified", "Wed, 03 Dec 2026 10:00:00 GMT")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	got, err := FetchSyncTime(context.Background(), Mirror{Name: "x", BaseURL: server.URL}, KindKeyValue)
	if err != nil {
		t.Fatalf("GET 回退失败: %v", err)
	}
	want := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("GET 回退时间 = %v，期望 %v", got, want)
	}
}
