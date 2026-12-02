// Package deactguard 注销前置守卫注册表。
//
// 背景：注销的合法性判断依赖各业务模块自己的数据（例如"仍是进行中猫立方的猫王"），
// 但 identity 是 R0，按依赖阶梯不能依赖 cube(R3) 这类上层模块。
// 于是把"判断"下放给数据所有者：各模块在装配根注册一个 Guard，identity 在注销
// 流程中回调；identity 不再需要知道任何业务表。
//
// 与事件驱动的区别：这里保留"有资产则不允许注销"的语义（在事务内拦住），
// 而不是"先注销再由业务模块事后处置"（不可逆，且属于产品决策）。
package deactguard

import (
	"context"
	"errors"
	"sync"

	"catcube/internal/kernel/db"
)

// Guard 注销前置检查：返回 Blocked 表示不允许注销；返回其它错误视为内部故障。
//
// 实现方应用传入的 q 查询（同一事务内可见未提交数据），不要自己开新事务。
type Guard interface {
	CheckDeactivation(ctx context.Context, q db.Querier, userID int64) error
}

// Blocked 业务拒绝（用户可见的原因）。
type Blocked struct {
	Reason string
}

func (b *Blocked) Error() string { return b.Reason }

// Block 构造一个业务拒绝错误（reason 直接展示给用户）。
func Block(reason string) error { return &Blocked{Reason: reason} }

// IsBlocked 判断是否为业务拒绝（区别于内部故障）。
func IsBlocked(err error) bool {
	var b *Blocked
	return errors.As(err, &b)
}

// ReasonOf 取业务拒绝原因；非 Blocked 返回空串。
func ReasonOf(err error) string {
	var b *Blocked
	if errors.As(err, &b) {
		return b.Reason
	}
	return ""
}

type namedGuard struct {
	name  string
	guard Guard
}

// Registry 守卫注册表（装配期注册，运行期只读）。
type Registry struct {
	mu     sync.RWMutex
	guards []namedGuard
}

// NewRegistry 创建注册表。
func NewRegistry() *Registry { return &Registry{} }

// Register 注册一个守卫；name 用于错误定位（模块名）。
func (r *Registry) Register(name string, g Guard) {
	if r == nil || g == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.guards = append(r.guards, namedGuard{name: name, guard: g})
}

// Names 已注册的守卫名（运维排查用）。
func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.guards))
	for _, g := range r.guards {
		out = append(out, g.name)
	}
	return out
}

// Check 依次执行守卫：第一个 Blocked 直接返回；内部错误也立即返回（判不准就不放行注销）。
func (r *Registry) Check(ctx context.Context, q db.Querier, userID int64) error {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	guards := make([]namedGuard, len(r.guards))
	copy(guards, r.guards)
	r.mu.RUnlock()
	for _, g := range guards {
		if err := g.guard.CheckDeactivation(ctx, q, userID); err != nil {
			return err
		}
	}
	return nil
}
