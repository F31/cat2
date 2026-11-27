// Package adminauth 后台认证/授权统一守卫。
// 认证状态、authz_ver、管理员准入与权限点只在这里判断一次，避免 wire/BFF/模块三套逻辑漂移。
package adminauth

import (
	"context"
	"net/http"
	"strings"
)

// Scope 后台数据范围。Restricted=false 表示超管/全域。
type Scope struct {
	Codes      []string
	Subtree    bool
	Restricted bool
}

func (s Scope) Allowed(region string) bool {
	if !s.Restricted {
		return true
	}
	if region == "" || len(s.Codes) == 0 {
		return false
	}
	for _, c := range s.Codes {
		if c == region {
			return true
		}
		if s.Subtree {
			prefix := c
			switch {
			case len(c) >= 2 && strings.HasSuffix(c, "0000"):
				prefix = c[:2] // 省级 code
			case len(c) >= 4 && strings.HasSuffix(c, "00"):
				prefix = c[:4] // 市级 code
			}
			if strings.HasPrefix(region, prefix) {
				return true
			}
		}
	}
	return false
}

type scopeKey struct{}

type userIDKey struct{}

func WithUserID(ctx context.Context, uid int64) context.Context {
	return context.WithValue(ctx, userIDKey{}, uid)
}

func UserIDFrom(ctx context.Context) (int64, bool) {
	uid, ok := ctx.Value(userIDKey{}).(int64)
	return uid, ok
}

func WithScope(ctx context.Context, s Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, s)
}

func ScopeFrom(ctx context.Context) (Scope, bool) {
	s, ok := ctx.Value(scopeKey{}).(Scope)
	return s, ok
}

// Guard 由装配根注入具体查询函数，避免 kernel 直接依赖模块 contract。
type Guard struct {
	Authenticate func(ctx context.Context, token string) (uid int64, ver int, err error)
	UserBrief    func(ctx context.Context, uid int64) (ver int, status int16, err error)
	IsAdmin      func(ctx context.Context, uid int64) (bool, error)
	HasPerm      func(ctx context.Context, uid int64, perm string) (bool, error)
}

// Error 可直接映射为 HTTP 响应。
type Error struct {
	Status  int
	Code    int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Check 统一执行：验签 → authz_ver/状态 → 管理员准入 → 权限点。
func (g Guard) Check(ctx context.Context, token, perm string) (int64, *Error) {
	if token == "" {
		return 0, &Error{Status: http.StatusUnauthorized, Code: 2, Message: "未登录"}
	}
	uid, ver, err := g.Authenticate(ctx, token)
	if err != nil {
		return 0, &Error{Status: http.StatusUnauthorized, Code: 2, Message: "登录已失效"}
	}
	briefVer, status, err := g.UserBrief(ctx, uid)
	if err != nil || briefVer != ver || (status != 0 && status != 1) {
		return 0, &Error{Status: http.StatusUnauthorized, Code: 2, Message: "权限已变更，请重新登录"}
	}
	admin, err := g.IsAdmin(ctx, uid)
	if err != nil || !admin {
		return 0, &Error{Status: http.StatusForbidden, Code: 3, Message: "无后台权限"}
	}
	if perm != "" {
		ok, err := g.HasPerm(ctx, uid, perm)
		if err != nil || !ok {
			return 0, &Error{Status: http.StatusForbidden, Code: 3, Message: "无操作权限"}
		}
	}
	return uid, nil
}
