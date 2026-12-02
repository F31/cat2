package idempotency

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeStore 内存实现：键为 scope+"|"+key，模拟真实存储的作用域语义。
type fakeStore struct {
	mu     sync.Mutex
	done   map[string]string // scope|key -> body
	begun  map[string]bool
	scopes []string
}

func newFakeStore() *fakeStore {
	return &fakeStore{done: map[string]string{}, begun: map[string]bool{}}
}

func (s *fakeStore) Begin(_ context.Context, scope, key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := scope + "|" + key
	if s.begun[k] {
		return false, nil
	}
	s.begun[k] = true
	s.scopes = append(s.scopes, scope)
	return true, nil
}

func (s *fakeStore) Complete(_ context.Context, scope, key string, _ int, body []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done[scope+"|"+key] = string(body)
	return nil
}

func (s *fakeStore) Get(_ context.Context, scope, key string) (int, []byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.done[scope+"|"+key]; ok {
		return http.StatusOK, []byte(b), true, nil
	}
	return 0, nil, false, nil
}

func do(store Store, scope string, hdr string) *httptest.ResponseRecorder {
	h := Middleware(store, func(*http.Request) string { return scope })(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("created:" + scope))
	})
	req := httptest.NewRequest(http.MethodPost, "/api/mp/v1/orders", nil)
	if hdr != "" {
		req.Header.Set(HeaderKey, hdr)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestSameScopeReplays 同一主体重复提交同一幂等键 → 第二次是回放。
func TestSameScopeReplays(t *testing.T) {
	st := newFakeStore()
	first := do(st, "user:1", "k1")
	if first.Code != http.StatusOK || first.Header().Get("X-Idempotent-Replay") != "" {
		t.Fatalf("首次应正常执行: %d %q", first.Code, first.Header().Get("X-Idempotent-Replay"))
	}
	second := do(st, "user:1", "k1")
	if second.Header().Get("X-Idempotent-Replay") != "true" {
		t.Fatal("同主体同 key 应回放")
	}
	if second.Body.String() != first.Body.String() {
		t.Fatalf("回放内容应与首次一致: %q vs %q", second.Body.String(), first.Body.String())
	}
}

// TestDifferentScopeNotReplayed 不同主体用同一 key 不能命中彼此的响应（跨用户回放）。
func TestDifferentScopeNotReplayed(t *testing.T) {
	st := newFakeStore()
	a := do(st, "user:1", "k1")
	b := do(st, "user:2", "k1")
	if b.Header().Get("X-Idempotent-Replay") == "true" {
		t.Fatal("不同主体的同一 key 不应回放")
	}
	if a.Body.String() == b.Body.String() {
		t.Fatalf("两个主体应各自执行: %q", b.Body.String())
	}
	if !strings.Contains(b.Body.String(), "user:2") {
		t.Fatalf("B 应执行自己的逻辑: %q", b.Body.String())
	}
}

// TestMissingKeyRejected 缺少幂等键必须拒绝。
func TestMissingKeyRejected(t *testing.T) {
	rec := do(newFakeStore(), "user:1", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺少幂等键应 400，实际 %d", rec.Code)
	}
}

// TestInFlightConflict 同一 scope+key 并发中 → 409。
func TestInFlightConflict(t *testing.T) {
	st := newFakeStore()
	// 先 Begin 占位但不 Complete，模拟处理中
	if first, err := st.Begin(context.Background(), "user:1", "k1"); err != nil || !first {
		t.Fatalf("Begin: %v %v", first, err)
	}
	rec := do(st, "user:1", "k1")
	if rec.Code != http.StatusConflict {
		t.Fatalf("处理中应 409，实际 %d", rec.Code)
	}
}
