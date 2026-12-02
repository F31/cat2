// Package ratelimit 固定窗口限流：进程内实现 + Redis 分布式实现（带降级）。
//
// 语义统一为「最近 Window 内计数 < Limit 才放行」：
//   - Allow 只做预检，不改变计数；
//   - Add 记一次（失败/发送），并把窗口顺延到 Add 之后（等价"最近 N 分钟内的次数"）；
//   - Reset 清零（登录成功后）。
//
// Redis 实现用 INCR + EXPIRE，天然跨副本共享；后端不可用时降级到进程内，
// 保证限流不会因为缓存故障而整体失效（只是退化为单机阈值）。
package ratelimit

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Policy 限流策略：窗口 Window 内允许 Limit 次。Limit<=0 或 Window<=0 表示不限流。
type Policy struct {
	Limit  int
	Window time.Duration
}

func (p Policy) enabled() bool { return p.Limit > 0 && p.Window > 0 }

// Limiter 限流器。
type Limiter interface {
	Allow(ctx context.Context, key string) (bool, error)
	Add(ctx context.Context, key string) error
	Reset(ctx context.Context, key string) error
}

// ---- 进程内实现 ----

// memMaxKeys 进程内表规模上限，超过即清理过期键（防止被海量源 IP 撑爆内存）。
const memMaxKeys = 4096

type memEntry struct {
	count int
	exp   time.Time
}

// Memory 进程内滑动窗口计数。
type Memory struct {
	policy Policy
	now    func() time.Time

	mu sync.Mutex
	m  map[string]*memEntry
}

// NewMemory 构造进程内限流器。
func NewMemory(p Policy) *Memory {
	return &Memory{policy: p, now: time.Now, m: map[string]*memEntry{}}
}

func (l *Memory) Allow(_ context.Context, key string) (bool, error) {
	if !l.policy.enabled() {
		return true, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.countLocked(key) < l.policy.Limit, nil
}

func (l *Memory) Add(_ context.Context, key string) error {
	if !l.policy.enabled() {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.m[key]
	if !ok || !l.now().Before(e.exp) {
		e = &memEntry{}
		l.m[key] = e
	}
	e.count++
	e.exp = l.now().Add(l.policy.Window)
	l.pruneLocked()
	return nil
}

func (l *Memory) Reset(_ context.Context, key string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, key)
	return nil
}

// countLocked 当前有效窗口内的计数（Allow 不建键，避免被随机 key 撑大表）。
func (l *Memory) countLocked(key string) int {
	e, ok := l.m[key]
	if !ok || !l.now().Before(e.exp) {
		return 0
	}
	return e.count
}

func (l *Memory) pruneLocked() {
	if len(l.m) <= memMaxKeys {
		return
	}
	now := l.now()
	for k, e := range l.m {
		if !now.Before(e.exp) {
			delete(l.m, k)
		}
	}
}

// ---- Redis 实现 ----

// Backend 分布式计数后端（*redis.Client 满足：Get/Incr/Expire/Del）。
type Backend interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Incr(ctx context.Context, key string) (int64, error)
	Expire(ctx context.Context, key string, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

// Redis 跨副本固定窗口计数。
type Redis struct {
	b      Backend
	policy Policy
}

// NewRedis 构造 Redis 限流器。
func NewRedis(b Backend, p Policy) *Redis { return &Redis{b: b, policy: p} }

func (l *Redis) Allow(ctx context.Context, key string) (bool, error) {
	if !l.policy.enabled() {
		return true, nil
	}
	raw, ok, err := l.b.Get(ctx, key)
	if err != nil {
		return false, err
	}
	if !ok {
		return true, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || n < 0 {
		return true, nil // 脏值按未计数处理，避免误锁
	}
	return n < l.policy.Limit, nil
}

func (l *Redis) Add(ctx context.Context, key string) error {
	if !l.policy.enabled() {
		return nil
	}
	if _, err := l.b.Incr(ctx, key); err != nil {
		return err
	}
	// 每次 Add 都刷新 TTL：既是"最近 N 分钟"语义，也避免 INCR 与 EXPIRE 之间失败导致键永不过期。
	return l.b.Expire(ctx, key, l.policy.Window)
}

func (l *Redis) Reset(ctx context.Context, key string) error {
	return l.b.Del(ctx, key)
}

// ---- 主备组合 ----

// Composite 优先 Redis，失败时降级进程内并回调告警。
// 降级期间阈值退化为单机口径（副本数×Limit），但远好于限流整体失效。
type Composite struct {
	primary Limiter
	local   Limiter
	onErr   func(error)
}

// NewComposite 构造主备限流器；primary 为 nil 时等价于只用本地。
func NewComposite(primary, local Limiter, onErr func(error)) *Composite {
	return &Composite{primary: primary, local: local, onErr: onErr}
}

func (c *Composite) degraded(err error) {
	if err != nil && c.onErr != nil {
		c.onErr(err)
	}
}

func (c *Composite) Allow(ctx context.Context, key string) (bool, error) {
	if c.primary != nil {
		ok, err := c.primary.Allow(ctx, key)
		if err == nil {
			return ok, nil
		}
		c.degraded(err)
	}
	return c.local.Allow(ctx, key)
}

func (c *Composite) Add(ctx context.Context, key string) error {
	if c.primary != nil {
		err := c.primary.Add(ctx, key)
		if err == nil {
			return nil
		}
		c.degraded(err)
	}
	return c.local.Add(ctx, key)
}

func (c *Composite) Reset(ctx context.Context, key string) error {
	if c.primary != nil {
		if err := c.primary.Reset(ctx, key); err != nil {
			c.degraded(err)
		}
	}
	return c.local.Reset(ctx, key)
}

// New 便捷构造：backend 为 nil（未配置 Redis）时使用纯进程内实现。
func New(backend Backend, p Policy, onErr func(error)) Limiter {
	local := NewMemory(p)
	if backend == nil {
		return local
	}
	return NewComposite(NewRedis(backend, p), local, onErr)
}
