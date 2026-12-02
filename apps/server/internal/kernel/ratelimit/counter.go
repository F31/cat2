package ratelimit

import (
	"context"
	"sync"
	"time"
)

// WindowCounter 计数型限流（"每窗口 N 次"）：调用即计数，返回窗口内累计次数。
// 固定窗口语义：第一次计数开启窗口，窗口内后续计数不再顺延；
// 与 Limiter 的区别是"计数发生在调用方决定是否放行之前"，适合"检查即占用"的场景（如媒体上传/取签名 URL）。
type WindowCounter interface {
	Hit(ctx context.Context, key string, window time.Duration) (int64, error)
}

// MemoryCounter 进程内固定窗口计数。
type MemoryCounter struct {
	now func() time.Time

	mu sync.Mutex
	m  map[string]*memEntry
}

// NewMemoryCounter 构造进程内计数限流。
func NewMemoryCounter() *MemoryCounter {
	return &MemoryCounter{now: time.Now, m: map[string]*memEntry{}}
}

func (c *MemoryCounter) Hit(_ context.Context, key string, window time.Duration) (int64, error) {
	if window <= 0 {
		return 0, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	e, ok := c.m[key]
	if !ok || !now.Before(e.exp) {
		e = &memEntry{exp: now.Add(window)}
		c.m[key] = e
	}
	e.count++
	pruneExpired(c.m, now)
	return int64(e.count), nil
}

// pruneExpired 表规模超限时清理过期键（防止被海量 key 撑爆内存）。
func pruneExpired(m map[string]*memEntry, now time.Time) {
	if len(m) <= memMaxKeys {
		return
	}
	for k, e := range m {
		if !now.Before(e.exp) {
			delete(m, k)
		}
	}
}

// RedisCounter 跨副本固定窗口计数。
type RedisCounter struct{ b Backend }

// NewRedisCounter 构造 Redis 计数限流。
func NewRedisCounter(b Backend) *RedisCounter { return &RedisCounter{b: b} }

func (c *RedisCounter) Hit(ctx context.Context, key string, window time.Duration) (int64, error) {
	if window <= 0 {
		return 0, nil
	}
	n, err := c.b.Incr(ctx, key)
	if err != nil {
		return 0, err
	}
	if n == 1 {
		if err := c.b.Expire(ctx, key, window); err != nil {
			// 键已建立但没设上 TTL：删除避免计数永不过期，并把错误上抛以触发降级
			_ = c.b.Del(ctx, key)
			return 0, err
		}
	}
	return n, nil
}

// CompositeCounter 优先 Redis，失败降级进程内并回调告警。
type CompositeCounter struct {
	primary WindowCounter
	local   WindowCounter
	onErr   func(error)
}

// NewCompositeCounter 构造主备计数限流。
func NewCompositeCounter(primary, local WindowCounter, onErr func(error)) *CompositeCounter {
	return &CompositeCounter{primary: primary, local: local, onErr: onErr}
}

func (c *CompositeCounter) Hit(ctx context.Context, key string, window time.Duration) (int64, error) {
	if c.primary != nil {
		n, err := c.primary.Hit(ctx, key, window)
		if err == nil {
			return n, nil
		}
		if c.onErr != nil {
			c.onErr(err)
		}
	}
	return c.local.Hit(ctx, key, window)
}

// NewCounter 便捷构造：backend 为 nil（未配置 Redis）时使用纯进程内实现。
func NewCounter(backend Backend, onErr func(error)) WindowCounter {
	if backend == nil {
		return NewMemoryCounter()
	}
	return NewCompositeCounter(NewRedisCounter(backend), NewMemoryCounter(), onErr)
}
