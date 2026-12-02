package redis

import (
	"context"
	"sync"
	"time"

	"catcube/internal/ports"
)

// 熔断默认参数：连续失败 3 次后短路 10 秒。
const (
	defaultFailThreshold = 3
	defaultCooldown      = 10 * time.Second
)

// Fallback 主备缓存：主（Redis）失败时读写回退到备（进程内），并回调 onErr 便于告警。
// 降级语义（p6 §4.4）：Redis 不可用不中断业务，仅退化为单机缓存。
//
// 熔断：连续失败达阈值后短路一段时间，期间直接走备。
// 否则 Redis 长时间故障时，每个请求都要先等一次操作超时（默认 500ms）才降级。
type Fallback struct {
	Primary ports.Cache
	Backup  ports.Cache
	OnError func(error)

	threshold int
	cooldown  time.Duration

	mu        sync.Mutex
	fails     int
	openUntil time.Time
}

// NewFallback 构造主备缓存。
func NewFallback(primary, backup ports.Cache, onErr func(error)) *Fallback {
	return &Fallback{
		Primary: primary, Backup: backup, OnError: onErr,
		threshold: defaultFailThreshold, cooldown: defaultCooldown,
	}
}

// SetBreaker 覆盖熔断参数并清空当前熔断状态（阈值<=0 表示不熔断；测试/运维用）。
func (f *Fallback) SetBreaker(threshold int, cooldown time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.threshold = threshold
	f.cooldown = cooldown
	f.fails = 0
	f.openUntil = time.Time{}
}

func (f *Fallback) degraded(err error) {
	if err != nil && f.OnError != nil {
		f.OnError(err)
	}
}

// primaryAllowed 是否允许尝试主库（熔断打开期间返回 false）。
func (f *Fallback) primaryAllowed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.threshold <= 0 {
		return true
	}
	return !time.Now().Before(f.openUntil)
}

// note 记录主库调用结果：成功清零，失败累计并在达阈值后打开熔断。
func (f *Fallback) note(err error) {
	f.mu.Lock()
	if err == nil {
		f.fails = 0
		f.mu.Unlock()
		return
	}
	f.fails++
	if f.threshold > 0 && f.fails >= f.threshold {
		f.openUntil = time.Now().Add(f.cooldown)
		f.fails = 0
	}
	f.mu.Unlock()
	f.degraded(err)
}

func (f *Fallback) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if !f.primaryAllowed() {
		return f.Backup.Get(ctx, key)
	}
	v, ok, err := f.Primary.Get(ctx, key)
	f.note(err)
	if err != nil {
		return f.Backup.Get(ctx, key)
	}
	return v, ok, nil
}

func (f *Fallback) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	// 双写：主恢复后立即可用，降级期间备也有值。
	if f.primaryAllowed() {
		f.note(f.Primary.Set(ctx, key, val, ttl))
	}
	return f.Backup.Set(ctx, key, val, ttl)
}

func (f *Fallback) Del(ctx context.Context, key string) error {
	if f.primaryAllowed() {
		f.note(f.Primary.Del(ctx, key))
	}
	return f.Backup.Del(ctx, key)
}

var _ ports.Cache = (*Fallback)(nil)
