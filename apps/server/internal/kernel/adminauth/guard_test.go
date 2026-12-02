package adminauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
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

// TestWrapAdminAppliesIPAllowlistAndStepUp 后台硬门槛必须包含 IP 白名单与二次验证：
// wire 路由与 BFF 聚合路由都复用同一实现，任何一处不得绕过。
func TestWrapAdminAppliesIPAllowlistAndStepUp(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	base := Guard{
		Authenticate: func(context.Context, string) (int64, int, error) { return 7, 3, nil },
		UserBrief:    func(context.Context, int64) (int, int16, error) { return 3, 1, nil },
		IsAdmin:      func(context.Context, int64) (bool, error) { return true, nil },
		HasPerm:      func(context.Context, int64, string) (bool, error) { return true, nil },
	}

	// 白名单：来源 IP 不在名单内 → 403，且记 denied 审计
	var denied []string
	g := base
	g.IPAllowlist = func(context.Context) string { return "10.0.0." }
	g.OnDenied = func(_ context.Context, _ *http.Request, _ int64, action string) { denied = append(denied, action) }
	req := httptest.NewRequest(http.MethodGet, "/api/admin/v1/users/1/360", nil)
	req.Header.Set("X-Admin-Token", "tok")
	req.RemoteAddr = "203.0.113.9:1234" // httptest 默认 192.0.2.1，这里显式给一个不在白名单的地址
	rec := httptest.NewRecorder()
	g.WrapAdmin(ok).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("IP 不在白名单应 403，实际 %d", rec.Code)
	}
	if len(denied) != 1 || denied[0] != "admin:ip:denied" {
		t.Fatalf("应记 admin:ip:denied，实际 %v", denied)
	}

	// 白名单内 → 放行
	req = httptest.NewRequest(http.MethodGet, "/api/admin/v1/users/1/360", nil)
	req.Header.Set("X-Admin-Token", "tok")
	req.RemoteAddr = "10.0.0.5:1234"
	rec = httptest.NewRecorder()
	g.WrapAdmin(ok).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("白名单内应放行，实际 %d", rec.Code)
	}

	// 未通过短信二次验证 → 403 code 4
	g = base
	g.StepUpRequired = func(context.Context, int64) (bool, error) { return true, nil }
	rec = httptest.NewRecorder()
	g.WrapAdmin(ok).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":4`) {
		t.Fatalf("应要求二次验证（403/code=4），实际 %d %s", rec.Code, rec.Body.String())
	}

	// 注入 uid 与数据范围，供 RequirePerm / 模块读取
	var gotUID int64
	var gotScope Scope
	var gotScoped bool
	g = base
	g.IsSuper = func(context.Context, int64) (bool, error) { return false, nil }
	g.RegionScope = func(context.Context, int64) ([]string, bool, error) { return []string{"310000"}, true, nil }
	g.WrapAdmin(func(_ http.ResponseWriter, req *http.Request) {
		gotUID, _ = UserIDFrom(req.Context())
		gotScope, gotScoped = ScopeFrom(req.Context())
	}).ServeHTTP(httptest.NewRecorder(), req)
	if gotUID != 7 || !gotScoped || !gotScope.Restricted || !gotScope.Allowed("310105") {
		t.Fatalf("应注入 uid=%d 与受限范围，实际 uid=%d scope=%+v ok=%v", 7, gotUID, gotScope, gotScoped)
	}
}

func TestTokenAndIPAllowed(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if Token(req) != "" {
		t.Fatal("无令牌应返回空")
	}
	req.Header.Set("Authorization", "Bearer abc")
	if Token(req) != "abc" {
		t.Fatal("应兼容 Authorization: Bearer")
	}
	req.Header.Set("X-Admin-Token", "xyz")
	if Token(req) != "xyz" {
		t.Fatal("X-Admin-Token 应优先")
	}
	if IPAllowed("", "10.0.0.") {
		t.Fatal("空 IP 必须 fail-closed")
	}
	if !IPAllowed("10.0.0.5", "10.0.0.") || !IPAllowed("10.0.0.5", "1.2.3.4,10.0.0.5") {
		t.Fatal("前缀与精确匹配都应放行")
	}
	if IPAllowed("10.0.1.5", "10.0.0.") {
		t.Fatal("前缀不匹配应拒绝")
	}
}
