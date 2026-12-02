package deactguard

import (
	"context"
	"errors"
	"testing"

	"catcube/internal/kernel/db"
	"github.com/jackc/pgx/v5"
)

type fakeGuard struct {
	err   error
	calls int
}

func (g *fakeGuard) CheckDeactivation(_ context.Context, _ db.Querier, _ int64) error {
	g.calls++
	return g.err
}

func TestEmptyRegistryAllows(t *testing.T) {
	r := NewRegistry()
	if err := r.Check(context.Background(), nil, 1); err != nil {
		t.Fatalf("空注册表应放行: %v", err)
	}
	// nil 注册表（未配置）也必须放行，避免装配遗漏导致无法注销
	var nilReg *Registry
	if err := nilReg.Check(context.Background(), nil, 1); err != nil {
		t.Fatalf("nil 注册表应放行: %v", err)
	}
}

func TestBlockPropagatesReason(t *testing.T) {
	r := NewRegistry()
	r.Register("cube", &fakeGuard{err: Block("您仍是进行中猫立方的猫王")})
	err := r.Check(context.Background(), nil, 1)
	if err == nil {
		t.Fatal("应拒绝注销")
	}
	if !IsBlocked(err) {
		t.Fatalf("应为业务拒绝: %v", err)
	}
	if got := ReasonOf(err); got != "您仍是进行中猫立方的猫王" {
		t.Fatalf("原因不符: %q", got)
	}
}

func TestInternalErrorStopsChain(t *testing.T) {
	first := &fakeGuard{err: errors.New("db down")}
	second := &fakeGuard{}
	r := NewRegistry()
	r.Register("cube", first)
	r.Register("trade", second)
	err := r.Check(context.Background(), nil, 1)
	if err == nil {
		t.Fatal("内部错误应中断注销")
	}
	if IsBlocked(err) {
		t.Fatal("内部错误不应被当成业务拒绝（否则会返回 403 掩盖故障）")
	}
	if second.calls != 0 {
		t.Fatal("第一个守卫出错后不应继续调用后续守卫")
	}
}

func TestAllGuardsRunInOrder(t *testing.T) {
	a, b := &fakeGuard{}, &fakeGuard{}
	r := NewRegistry()
	r.Register("cube", a)
	r.Register("trade", b)
	if err := r.Check(context.Background(), nil, 1); err != nil {
		t.Fatalf("全部放行时应成功: %v", err)
	}
	if a.calls != 1 || b.calls != 1 {
		t.Fatalf("两个守卫都应被调用: %d/%d", a.calls, b.calls)
	}
	if names := r.Names(); len(names) != 2 || names[0] != "cube" || names[1] != "trade" {
		t.Fatalf("注册顺序不符: %v", names)
	}
}

func TestRegisterNilGuardIgnored(t *testing.T) {
	r := NewRegistry()
	r.Register("noop", nil)
	if len(r.Names()) != 0 {
		t.Fatal("nil 守卫不应被注册")
	}
}

// 编译期保证 pgx.Tx 与 *db.Pool 都满足 db.Querier（守卫在事务内/池上都能用）。
var (
	_ db.Querier = (*db.Pool)(nil)
	_ db.Querier = pgx.Tx(nil)
)
