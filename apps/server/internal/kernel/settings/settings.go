// Package settings 业务配置：模块注册 SettingsSchema，后台据此自动生成配置界面；
// 带版本、生效时间、操作人审计；scope 支持 platform/space，取值顺序 space → platform。
package settings

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// defaultCacheTTL 配置读缓存有效期。
// sys_settings 只有几十行，却是后台每请求、媒体上传、推荐权重计算等热路径的读点，
// 每次 Get 都是一次 DB 往返。写路径（Set）会立即失效本进程缓存；
// 多副本部署下最长滞后一个 TTL，且绕过 Store 直接改库（仅测试/运维）不会触发失效。
const defaultCacheTTL = 30 * time.Second

// ValueType 配置值类型。
type ValueType string

const (
	TypeInt    ValueType = "int"
	TypeFen    ValueType = "fen"  // 金额分
	TypeRate   ValueType = "rate" // 折扣系数万分比
	TypeBool   ValueType = "bool"
	TypeString ValueType = "string"
)

// AdminPasswordHashKey 后台主管理员口令哈希（DB 覆盖 env；不在配置中心展示/修改）。
const AdminPasswordHashKey = "admin.security.password_hash"

// Schema 配置项声明。
type Schema struct {
	Key         string
	Type        ValueType
	Default     string
	Description string
	Sensitive   bool // 敏感配置（值在后台脱敏展示）
	Hidden      bool // 不在配置中心展示，也不能通过配置接口修改
}

// Entry 一条配置值。
type Entry struct {
	Scope    string // "platform" 或 "space:<id>"
	Key      string
	Value    string
	Version  int
	Operator int64
}

// Store 配置存储（sys_settings）。
type Store interface {
	Get(ctx context.Context, scope, key string) (Entry, bool, error)
	Set(ctx context.Context, e Entry) error
	List(ctx context.Context, scope string) ([]Entry, error)
}

// GetSchema 取配置声明（校验键是否登记）。
func (r *Registry) GetSchema(key string) (Schema, error) {
	s, ok := r.schemas[key]
	if !ok {
		return Schema{}, fmt.Errorf("settings: 未登记的配置键 %q", key)
	}
	return s, nil
}

// Set 写入配置（scope=platform/space:<id>）。
func (r *Registry) Set(ctx context.Context, spaceID int16, key, value string, operator int64) error {
	if _, err := r.GetSchema(key); err != nil {
		return err
	}
	if r.store == nil {
		return fmt.Errorf("settings: 未配置存储")
	}
	scope := "platform"
	if spaceID > 1 {
		scope = fmt.Sprintf("space:%d", spaceID)
	}
	if err := r.store.Set(ctx, Entry{Scope: scope, Key: key, Value: value, Operator: operator}); err != nil {
		return err
	}
	r.invalidateKey(scope, key)
	return nil
}

// Registry 配置注册与读取。
type Registry struct {
	schemas map[string]Schema
	order   []string
	store   Store

	ttl   time.Duration
	mu    sync.RWMutex
	cache map[string]cachedValue
}

// cachedValue 一条缓存（含「库中不存在」的负缓存，避免反复穿透）。
type cachedValue struct {
	entry Entry
	found bool
	exp   time.Time
}

func NewRegistry(store Store) *Registry {
	return &Registry{schemas: map[string]Schema{}, store: store, ttl: defaultCacheTTL, cache: map[string]cachedValue{}}
}

// SetTTL 覆盖缓存有效期（0 关闭缓存；测试用）。
func (r *Registry) SetTTL(d time.Duration) { r.ttl = d }

// Invalidate 清空本进程缓存（运维/测试用；写路径按 key 精确失效）。
func (r *Registry) Invalidate() {
	r.mu.Lock()
	r.cache = map[string]cachedValue{}
	r.mu.Unlock()
}

func (r *Registry) Register(ss []Schema) {
	for _, s := range ss {
		if _, seen := r.schemas[s.Key]; !seen {
			r.order = append(r.order, s.Key)
		}
		r.schemas[s.Key] = s
	}
}

// Schemas 全部声明（后台自动生成配置界面）。
func (r *Registry) Schemas() []Schema {
	out := make([]Schema, 0, len(r.schemas))
	seen := make(map[string]bool, len(r.schemas))
	for _, k := range r.order {
		if s, ok := r.schemas[k]; ok {
			out = append(out, s)
			seen[k] = true
		}
	}
	// 兜底：理论上不会遗漏，避免并发注册遗留
	for k, s := range r.schemas {
		if !seen[k] {
			out = append(out, s)
		}
	}
	return out
}

// Get 读取配置：space → platform → schema 默认值。
func (r *Registry) Get(ctx context.Context, spaceID int16, key string) (string, error) {
	if r.store != nil {
		if spaceID > 1 {
			if e, ok, err := r.cachedGet(ctx, fmt.Sprintf("space:%d", spaceID), key); err != nil {
				return "", err
			} else if ok {
				return e.Value, nil
			}
		}
		if e, ok, err := r.cachedGet(ctx, "platform", key); err != nil {
			return "", err
		} else if ok {
			return e.Value, nil
		}
	}
	if s, ok := r.schemas[key]; ok {
		return s.Default, nil
	}
	return "", fmt.Errorf("settings: 未登记的配置键 %q", key)
}

// cachedGet 带 TTL 的存储读取：命中直接返回（含未配置的负缓存），写路径精确失效。
func (r *Registry) cachedGet(ctx context.Context, scope, key string) (Entry, bool, error) {
	if r.ttl <= 0 {
		return r.store.Get(ctx, scope, key)
	}
	ck := scope + "\x00" + key
	r.mu.RLock()
	c, hit := r.cache[ck]
	r.mu.RUnlock()
	if hit && time.Now().Before(c.exp) {
		return c.entry, c.found, nil
	}
	e, found, err := r.store.Get(ctx, scope, key)
	if err != nil {
		return Entry{}, false, err
	}
	r.mu.Lock()
	r.cache[ck] = cachedValue{entry: e, found: found, exp: time.Now().Add(r.ttl)}
	r.mu.Unlock()
	return e, found, nil
}

// invalidateKey 写后失效对应缓存项。
func (r *Registry) invalidateKey(scope, key string) {
	r.mu.Lock()
	delete(r.cache, scope+"\x00"+key)
	r.mu.Unlock()
}

// Int 读取整数配置。
func (r *Registry) Int(ctx context.Context, spaceID int16, key string) (int64, error) {
	v, err := r.Get(ctx, spaceID, key)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}
