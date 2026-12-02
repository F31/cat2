package ratelimit

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestMemoryLimitAndReset(t *testing.T) {
	l := NewMemory(Policy{Limit: 3, Window: time.Minute})
	ctx := context.Background()
	key := "ip:1.2.3.4"

	for i := 0; i < 3; i++ {
		if ok, err := l.Allow(ctx, key); err != nil || !ok {
			t.Fatalf("第 %d 次应放行: %v %v", i+1, ok, err)
		}
		if err := l.Add(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	if ok, _ := l.Allow(ctx, key); ok {
		t.Fatal("达到上限后应拒绝")
	}
	// 其它 key 不受影响
	if ok, _ := l.Allow(ctx, "ip:5.6.7.8"); !ok {
		t.Fatal("不同 key 应独立计数")
	}
	// 成功登录后清零
	if err := l.Reset(ctx, key); err != nil {
		t.Fatal(err)
	}
	if ok, _ := l.Allow(ctx, key); !ok {
		t.Fatal("Reset 后应恢复放行")
	}
}

func TestMemoryWindowExpiry(t *testing.T) {
	l := NewMemory(Policy{Limit: 1, Window: 50 * time.Millisecond})
	ctx := context.Background()
	key := "k"
	_ = l.Add(ctx, key)
	if ok, _ := l.Allow(ctx, key); ok {
		t.Fatal("窗口内应拒绝")
	}
	time.Sleep(70 * time.Millisecond)
	if ok, _ := l.Allow(ctx, key); !ok {
		t.Fatal("窗口过期后应放行")
	}
}

// TestMemoryAllowDoesNotCreateEntries Allow 只读，不应被随机 key 撑大内部表。
func TestMemoryAllowDoesNotCreateEntries(t *testing.T) {
	l := NewMemory(Policy{Limit: 1, Window: time.Minute})
	ctx := context.Background()
	for i := 0; i < 100; i++ {
		_, _ = l.Allow(ctx, "k"+strconv.Itoa(i))
	}
	l.mu.Lock()
	n := len(l.m)
	l.mu.Unlock()
	if n != 0 {
		t.Fatalf("Allow 不应建键，实际 %d 条", n)
	}
}

// TestMemoryBoundedByMaxKeys 大量失败（海量源 IP）时内部表必须被清理到上限内。
func TestMemoryBoundedByMaxKeys(t *testing.T) {
	l := NewMemory(Policy{Limit: 5, Window: 10 * time.Millisecond})
	ctx := context.Background()
	for i := 0; i < memMaxKeys+200; i++ {
		_ = l.Add(ctx, "k"+strconv.Itoa(i))
	}
	time.Sleep(20 * time.Millisecond)
	_ = l.Add(ctx, "trigger") // 触发清理
	l.mu.Lock()
	n := len(l.m)
	l.mu.Unlock()
	if n > memMaxKeys+1 {
		t.Fatalf("过期键未清理，表大小 %d", n)
	}
}

// fakeBackend 内存版 Redis 计数后端，可注入错误。
type fakeBackend struct {
	mu         sync.Mutex
	data       map[string]int
	ttls       map[string]time.Duration
	failIt     bool
	failExpire bool
	gets       int
	expires    int
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{data: map[string]int{}, ttls: map[string]time.Duration{}}
}

var errBackendDown = errors.New("backend down")

func (b *fakeBackend) Get(_ context.Context, key string) ([]byte, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gets++
	if b.failIt {
		return nil, false, errBackendDown
	}
	v, ok := b.data[key]
	if !ok {
		return nil, false, nil
	}
	return []byte(strconv.Itoa(v)), true, nil
}

func (b *fakeBackend) Incr(_ context.Context, key string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failIt {
		return 0, errBackendDown
	}
	b.data[key]++
	return int64(b.data[key]), nil
}

func (b *fakeBackend) Expire(_ context.Context, key string, ttl time.Duration) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.expires++
	if b.failIt || b.failExpire {
		return errBackendDown
	}
	b.ttls[key] = ttl
	return nil
}

func (b *fakeBackend) Del(_ context.Context, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.data, key)
	return nil
}

func TestRedisLimiter(t *testing.T) {
	b := newFakeBackend()
	l := NewRedis(b, Policy{Limit: 2, Window: 10 * time.Minute})
	ctx := context.Background()
	key := "admin:login:1.2.3.4"

	if ok, err := l.Allow(ctx, key); err != nil || !ok {
		t.Fatalf("首次应放行: %v %v", ok, err)
	}
	for i := 0; i < 2; i++ {
		if err := l.Add(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	if b.ttls[key] != 10*time.Minute {
		t.Fatalf("Add 应设置窗口 TTL，实际 %v", b.ttls[key])
	}
	if ok, _ := l.Allow(ctx, key); ok {
		t.Fatal("达到上限后应拒绝")
	}
	if err := l.Reset(ctx, key); err != nil {
		t.Fatal(err)
	}
	if ok, _ := l.Allow(ctx, key); !ok {
		t.Fatal("Reset 后应恢复放行")
	}
}

func TestRedisLimiterBackendError(t *testing.T) {
	b := newFakeBackend()
	b.failIt = true
	l := NewRedis(b, Policy{Limit: 1, Window: time.Minute})
	if _, err := l.Allow(context.Background(), "k"); err == nil {
		t.Fatal("后端故障应返回错误（由 Composite 决定降级）")
	}
	if err := l.Add(context.Background(), "k"); err == nil {
		t.Fatal("后端故障 Add 应返回错误")
	}
}

// TestCompositeDegradesToLocal Redis 故障时降级为进程内限流，阈值仍然生效。
func TestCompositeDegradesToLocal(t *testing.T) {
	b := newFakeBackend()
	var degraded int
	l := New(b, Policy{Limit: 2, Window: time.Minute}, func(error) { degraded++ })
	ctx := context.Background()
	key := "admin:login:9.9.9.9"

	// 正常态：计数在 Redis
	_ = l.Add(ctx, key)
	_ = l.Add(ctx, key)
	if ok, _ := l.Allow(ctx, key); ok {
		t.Fatal("Redis 侧达上限应拒绝")
	}

	// 故障态：切到进程内，从零开始计数，但仍受 2 次上限约束
	b.mu.Lock()
	b.failIt = true
	b.mu.Unlock()
	for i := 0; i < 2; i++ {
		if ok, err := l.Allow(ctx, key); err != nil || !ok {
			t.Fatalf("降级后第 %d 次应放行: %v %v", i+1, ok, err)
		}
		if err := l.Add(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	if ok, _ := l.Allow(ctx, key); ok {
		t.Fatal("降级期间本地阈值也应生效")
	}
	if degraded == 0 {
		t.Fatal("应触发降级回调")
	}
}

func TestPolicyDisabled(t *testing.T) {
	ctx := context.Background()
	l := New(nil, Policy{}, nil)
	for i := 0; i < 100; i++ {
		_ = l.Add(ctx, "k")
	}
	if ok, _ := l.Allow(ctx, "k"); !ok {
		t.Fatal("Limit=0 表示不限流")
	}
}
