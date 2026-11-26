package adminauth

import (
	"context"
	"testing"
)

func TestScopeAllowed(t *testing.T) {
	if !(Scope{}).Allowed("") {
		t.Fatal("非受限范围应全域放行")
	}
	restricted := Scope{Restricted: true}
	if restricted.Allowed("310000") {
		t.Fatal("受限但无区域应 fail-closed")
	}
	exact := Scope{Codes: []string{"310000"}, Restricted: true}
	if !exact.Allowed("310000") || exact.Allowed("310100") {
		t.Fatal("精确范围只允许自身")
	}
	sub := Scope{Codes: []string{"310000"}, Subtree: true, Restricted: true}
	if !sub.Allowed("310105") || sub.Allowed("110000") {
		t.Fatal("子树范围应按前缀允许")
	}
}

func TestGuardCheck(t *testing.T) {
	ctx := context.Background()
	base := Guard{
		Authenticate: func(context.Context, string) (int64, int, error) { return 7, 3, nil },
		UserBrief:    func(context.Context, int64) (int, int16, error) { return 3, 1, nil },
		IsAdmin:      func(context.Context, int64) (bool, error) { return true, nil },
		HasPerm:      func(context.Context, int64, string) (bool, error) { return true, nil },
	}
	if uid, err := base.Check(ctx, "tok", "ops:x"); err != nil || uid != 7 {
		t.Fatalf("正常管理员应通过：uid=%d err=%+v", uid, err)
	}
	if _, err := base.Check(ctx, "", ""); err == nil || err.Status != 401 {
		t.Fatal("空 token 应 401")
	}
	stale := base
	stale.UserBrief = func(context.Context, int64) (int, int16, error) { return 2, 1, nil }
	if _, err := stale.Check(ctx, "tok", ""); err == nil || err.Status != 401 {
		t.Fatal("authz_ver 不一致应 401")
	}
	disabled := base
	disabled.UserBrief = func(context.Context, int64) (int, int16, error) { return 3, 2, nil }
	if _, err := disabled.Check(ctx, "tok", ""); err == nil || err.Status != 401 {
		t.Fatal("封禁账号应 401")
	}
	noAdmin := base
	noAdmin.IsAdmin = func(context.Context, int64) (bool, error) { return false, nil }
	if _, err := noAdmin.Check(ctx, "tok", ""); err == nil || err.Status != 403 {
		t.Fatal("非管理员应 403")
	}
	noPerm := base
	noPerm.HasPerm = func(context.Context, int64, string) (bool, error) { return false, nil }
	if _, err := noPerm.Check(ctx, "tok", "ops:x"); err == nil || err.Status != 403 {
		t.Fatal("缺权限应 403")
	}
}
