package obs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// TestRecoverMiddlewareReturnsJSON500 panic 必须转成结构化 500，并计数。
func TestRecoverMiddlewareReturnsJSON500(t *testing.T) {
	before := Default().Counter("catcube_panic_total")
	h := RequestIDMiddleware(RecoverMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mp/v1/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("状态码 = %d，期望 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if body := rec.Body.String(); !strings.Contains(body, `"code":9`) {
		t.Fatalf("响应体缺少统一错误码: %s", body)
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("应带 X-Request-ID")
	}
	if after := Default().Counter("catcube_panic_total"); after != before+1 {
		t.Fatalf("panic 计数 = %v，期望 %v", after, before+1)
	}
}

// TestRecoverMiddlewareKeepsWrittenResponse 已经写出响应后 panic 不应二次写头。
func TestRecoverMiddlewareKeepsWrittenResponse(t *testing.T) {
	h := RecoverMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
		panic("after write")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("状态码应保持 202，实际 %d", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, `"ok":true`) {
		t.Fatalf("原响应体不应被覆盖: %s", body)
	}
}

// TestRecoverMiddlewareRethrowsAbort panic(http.ErrAbortHandler) 属于主动中断，必须继续上抛。
func TestRecoverMiddlewareRethrowsAbort(t *testing.T) {
	h := RecoverMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer func() {
		if rec := recover(); rec != http.ErrAbortHandler {
			t.Fatalf("应继续抛出 ErrAbortHandler，实际 %v", rec)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

// TestRequestIDTrustRules 客户端 X-Request-ID 只在格式合法时被采信。
func TestRequestIDTrustRules(t *testing.T) {
	cases := []struct {
		name   string
		header string
		keep   bool
	}{
		{"合法", "abc-123_XYZ.9", true},
		{"太短", "abc", false},
		{"含换行（日志注入）", "abc\r\ndef-1234", false},
		{"超长", strings.Repeat("a", 65), false},
		{"含空格", "abc def 1234", false},
		{"空", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := RequestIDMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if c.header != "" {
				req.Header.Set("X-Request-ID", c.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			got := rec.Header().Get("X-Request-ID")
			if c.keep && got != c.header {
				t.Fatalf("合法 ID 应被保留，得到 %q", got)
			}
			if !c.keep && (got == c.header || got == "") {
				t.Fatalf("非法 ID 应被替换，得到 %q", got)
			}
		})
	}
}

// TestRequestIDConcurrentUnique 并发下生成的 ID 必须唯一（同时覆盖序号竞争）。
func TestRequestIDConcurrentUnique(t *testing.T) {
	h := RequestIDMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	const n = 200
	var mu sync.Mutex
	seen := make(map[string]bool, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil))
			id := rec.Header().Get("X-Request-ID")
			mu.Lock()
			seen[id] = true
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(seen) != n {
		t.Fatalf("并发生成的 request_id 有重复：%d 个唯一值 / %d 次请求", len(seen), n)
	}
}
