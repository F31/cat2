//go:build integration

package app

import (
	"net/http"
	"testing"
)

// TestIntegrationLogoutRevokesSession 登出后同一 Access Token 必须立即失效（P0-5）。
// 修复前 Authenticate 只验签不看 sid，"登出/踢下线/改密"在 2 小时有效期内都不生效。
func TestIntegrationLogoutRevokesSession(t *testing.T) {
	h := newTestApp(t)
	_, token := loginUser(t, h)

	if status, env := h.do(http.MethodGet, "/api/mp/v1/users/me", token, nil); status != http.StatusOK || env.Code != 0 {
		t.Fatalf("登出前应可访问: %d %+v", status, env)
	}

	if status, env := h.do(http.MethodPost, "/api/mp/v1/auth/logout", token, nil); status != http.StatusOK || env.Code != 0 {
		t.Fatalf("登出失败: %d %+v", status, env)
	}

	if status, _ := h.do(http.MethodGet, "/api/mp/v1/users/me", token, nil); status != http.StatusUnauthorized {
		t.Fatalf("登出后同一令牌应立即 401，实际 %d", status)
	}

	// 幂等：令牌已失效时再次登出仍返回成功
	if status, env := h.do(http.MethodPost, "/api/mp/v1/auth/logout", token, nil); status != http.StatusOK || env.Code != 0 {
		t.Fatalf("重复登出应幂等成功: %d %+v", status, env)
	}
}
