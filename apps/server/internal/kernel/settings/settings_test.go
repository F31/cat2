package settings

import (
	"context"
	"sync"
	"testing"
	"time"
)

// fakeStore 记录读取次数，用于验证缓存命中/失效。
type fakeStore struct {
	mu     sync.Mutex
	gets   int
	sets   int
	values map[string]string
}

func newFakeStore() *fakeStore { return &fakeStore{values: map[string]string{}} }

func (s *fakeStore) Get(_ context.Context, scope, key string) (Entry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gets++
	v, ok := s.values[scope+"\x00"+key]
	if !ok {
		return Entry{}, false, nil
	}
	return Entry{Scope: scope, Key: key, Value: v}, true, nil
}

func (s *fakeStore) Set(_ context.Context, e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sets++
	s.values[e.Scope+"\x00"+e.Key] = e.Value
	return nil
}

func (s *fakeStore) List(context.Context, string) ([]Entry, error) { return nil, nil }

func (s *fakeStore) getCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gets
}

func TestRegistryCacheHitAndInvalidate(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store)
	reg.Register([]Schema{{Key: "k", Default: "def"}})
	ctx := context.Background()

	// 未配置：负缓存也应命中，避免每次穿透
	if v, err := reg.Get(ctx, 1, "k"); err != nil || v != "def" {
		t.Fatalf("未配置应回退默认值: %q %v", v, err)
	}
	if v, _ := reg.Get(ctx, 1, "k"); v != "def" {
		t.Fatalf("第二次读取异常: %q", v)
	}
	if n := store.getCount(); n != 1 {
		t.Fatalf("未配置结果应被缓存，实际查库 %d 次", n)
	}

	// 写入：立即失效并读到新值
	if err := reg.Set(ctx, 1, "k", "v1", 7); err != nil {
		t.Fatal(err)
	}
	if v, _ := reg.Get(ctx, 1, "k"); v != "v1" {
		t.Fatalf("写入后应读到新值，实际 %q", v)
	}

	// 之后的读取不应再打库
	before := store.getCount()
	for i := 0; i < 5; i++ {
		if _, err := reg.Get(ctx, 1, "k"); err != nil {
			t.Fatal(err)
		}
	}
	if store.getCount() != before {
		t.Fatalf("缓存期内不应再查库（%d -> %d）", before, store.getCount())
	}
}

func TestRegistryCacheTTLExpiry(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store)
	reg.SetTTL(15 * time.Millisecond)
	reg.Register([]Schema{{Key: "k", Default: "def"}})
	ctx := context.Background()

	if _, err := reg.Get(ctx, 1, "k"); err != nil {
		t.Fatal(err)
	}
	// 绕过 Registry 直接改库（模拟另一副本写入）：缓存期内仍读旧值
	store.values["platform\x00k"] = "external"
	if v, _ := reg.Get(ctx, 1, "k"); v != "def" {
		t.Fatalf("缓存期内应保持旧值，实际 %q", v)
	}
	time.Sleep(25 * time.Millisecond)
	if v, _ := reg.Get(ctx, 1, "k"); v != "external" {
		t.Fatalf("TTL 过期后应读到新值，实际 %q", v)
	}
}

func TestRegistrySpaceScopePrecedence(t *testing.T) {
	store := newFakeStore()
	store.values["platform\x00k"] = "platform-val"
	store.values["space:9\x00k"] = "space-val"
	reg := NewRegistry(store)
	reg.Register([]Schema{{Key: "k", Default: "def"}})
	ctx := context.Background()

	if v, _ := reg.Get(ctx, 9, "k"); v != "space-val" {
		t.Fatalf("space 优先，实际 %q", v)
	}
	if v, _ := reg.Get(ctx, 1, "k"); v != "platform-val" {
		t.Fatalf("主站回退 platform，实际 %q", v)
	}
}

func TestRegistryCacheDisabledWhenTTLZero(t *testing.T) {
	store := newFakeStore()
	reg := NewRegistry(store)
	reg.SetTTL(0)
	reg.Register([]Schema{{Key: "k", Default: "def"}})
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := reg.Get(ctx, 1, "k"); err != nil {
			t.Fatal(err)
		}
	}
	if n := store.getCount(); n != 3 {
		t.Fatalf("关闭缓存后应每次查库，实际 %d 次", n)
	}
}
