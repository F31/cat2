package ratelimit

import (
	"context"
	"testing"
	"time"
)

func TestMemoryCounterFixedWindow(t *testing.T) {
	c := NewMemoryCounter()
	ctx := context.Background()
	key := "media:upload:7"

	for i := 1; i <= 3; i++ {
		n, err := c.Hit(ctx, key, time.Minute)
		if err != nil || n != int64(i) {
			t.Fatalf("第 %d 次计数应为 %d，实际 %d %v", i, i, n, err)
		}
	}
	// 不同 key 独立
	if n, _ := c.Hit(ctx, "media:upload:8", time.Minute); n != 1 {
		t.Fatalf("不同 key 应独立计数，实际 %d", n)
	}
}

func TestMemoryCounterWindowReset(t *testing.T) {
	c := NewMemoryCounter()
	ctx := context.Background()
	key := "k"
	// 注入可控时钟，避免 sleep
	base := time.Now()
	c.now = func() time.Time { return base }
	if n, _ := c.Hit(ctx, key, time.Minute); n != 1 {
		t.Fatalf("首次计数 = %d", n)
	}
	// 25 秒后仍属同一窗口
	base = base.Add(25 * time.Second)
	if n, _ := c.Hit(ctx, key, time.Minute); n != 2 {
		t.Fatalf("窗口内计数 = %d", n)
	}
	// 超过 1 分钟：窗口重置
	base = base.Add(40 * time.Second)
	if n, _ := c.Hit(ctx, key, time.Minute); n != 1 {
		t.Fatalf("窗口过期后应重新计数，实际 %d", n)
	}
}

func TestRedisCounter(t *testing.T) {
	b := newFakeBackend()
	c := NewRedisCounter(b)
	ctx := context.Background()
	key := "media:url:7"

	for i := 1; i <= 3; i++ {
		n, err := c.Hit(ctx, key, time.Minute)
		if err != nil || n != int64(i) {
			t.Fatalf("第 %d 次计数应为 %d，实际 %d %v", i, i, n, err)
		}
	}
	// 只有第一次计数设置 TTL（固定窗口，不在窗口内顺延）
	b.mu.Lock()
	expires := b.expires
	ttl := b.ttls[key]
	b.mu.Unlock()
	if expires != 1 {
		t.Fatalf("Expire 应只调用 1 次，实际 %d", expires)
	}
	if ttl != time.Minute {
		t.Fatalf("TTL = %v", ttl)
	}
}

func TestRedisCounterExpireFailureCleansKey(t *testing.T) {
	b := newFakeBackend()
	b.failExpire = true
	c := NewRedisCounter(b)
	if _, err := c.Hit(context.Background(), "k", time.Minute); err == nil {
		t.Fatal("EXPIRE 失败应上抛错误")
	}
	b.mu.Lock()
	_, exists := b.data["k"]
	b.mu.Unlock()
	if exists {
		t.Fatal("EXPIRE 失败后应删除键，避免计数永不过期")
	}
}

func TestCompositeCounterDegrades(t *testing.T) {
	b := newFakeBackend()
	var degraded int
	c := NewCounter(b, func(error) { degraded++ })
	ctx := context.Background()
	key := "k"

	if n, err := c.Hit(ctx, key, time.Minute); err != nil || n != 1 {
		t.Fatalf("正常态计数失败: %d %v", n, err)
	}
	b.mu.Lock()
	b.failIt = true
	b.mu.Unlock()
	n, err := c.Hit(ctx, key, time.Minute)
	if err != nil {
		t.Fatalf("降级后不应报错: %v", err)
	}
	if n != 1 {
		t.Fatalf("降级后本地应重新计数，实际 %d", n)
	}
	if degraded == 0 {
		t.Fatal("应触发降级回调")
	}
}

func TestNewCounterNilBackendUsesMemory(t *testing.T) {
	c := NewCounter(nil, nil)
	n, err := c.Hit(context.Background(), "k", time.Minute)
	if err != nil || n != 1 {
		t.Fatalf("未配置 Redis 时应使用进程内计数: %d %v", n, err)
	}
}
