// Package adminauth 后台认证/授权统一守卫。
// 认证状态、authz_ver、管理员准入、IP 白名单、二次验证与权限点只在这里判断一次，
// 避免 wire/BFF/模块多套逻辑漂移。
package adminauth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"catcube/internal/kernel/netutil"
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
	// IsSuper / RegionScope 用于数据范围注入；任一为 nil 时不注入 scope（保持旧行为）。
	IsSuper     func(ctx context.Context, uid int64) (bool, error)
	RegionScope func(ctx context.Context, uid int64) (codes []string, subtree bool, err error)
	// IPAllowlist 后台 IP 白名单（逗号分隔，精确或前缀）；nil 或空串表示不限制。
	IPAllowlist func(ctx context.Context) string
	// StepUpRequired 登录失败达阈值后是否要求短信二次验证；nil 表示不启用。
	StepUpRequired func(ctx context.Context, uid int64) (bool, error)
	// OnDenied 记拒绝审计（权限不足/IP 拒绝/后台准入拒绝）。
	OnDenied func(ctx context.Context, req *http.Request, uid int64, action string)
	// WriteError 错误响应写出；nil 时统一输出 application/json 的 {"code","message"}。
	WriteError func(w http.ResponseWriter, status, code int, message string)
}

// Error 可直接映射为 HTTP 响应。
type Error struct {
	Status  int
	Code    int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Token 提取后台令牌：优先 X-Admin-Token（便于 Nginx Basic Auth 占用 Authorization），
// 兼容标准 Authorization: Bearer（脚本/测试）。
func Token(req *http.Request) string {
	if t := strings.TrimSpace(req.Header.Get("X-Admin-Token")); t != "" {
		return t
	}
	if h := req.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return ""
}

// IPAllowed 白名单匹配：逗号分隔；支持精确与前缀（如 10.0.0.）。
// 空 ip 一律拒绝（fail-closed）。
func IPAllowed(ip, list string) bool {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return false
	}
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if ip == item || strings.HasPrefix(ip, item) {
			return true
		}
	}
	return false
}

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

// WrapAdmin 后台硬门槛：认证 → 管理员准入 → IP 白名单 → 短信二次验证 → 注入 uid/scope。
// 所有后台入口（wire 路由、BFF 聚合路由、运维脚本）都应经由此处，保证策略一致。
func (g Guard) WrapAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		uid, gerr := g.Check(ctx, Token(req), "")
		if gerr != nil {
			if gerr.Status == http.StatusForbidden {
				g.deny(ctx, req, uid, "admin:access:denied")
			}
			g.writeError(w, gerr)
			return
		}
		// IP 白名单（超管后台可配；空=不限制，支持前缀）
		if g.IPAllowlist != nil {
			if list := strings.TrimSpace(g.IPAllowlist(ctx)); list != "" && !IPAllowed(netutil.ClientIP(req), list) {
				g.deny(ctx, req, uid, "admin:ip:denied")
				g.writeError(w, &Error{Status: http.StatusForbidden, Code: 3, Message: "IP 不在允许范围"})
				return
			}
		}
		// 短信二次验证（登录失败达阈值，超管可配阈值/开关）
		if g.StepUpRequired != nil {
			if need, err := g.StepUpRequired(ctx, uid); err == nil && need {
				g.writeError(w, &Error{Status: http.StatusForbidden, Code: 4, Message: "需短信二次验证"})
				return
			}
		}
		next(w, req.WithContext(g.withScope(ctx, uid)))
	}
}

// RequirePerm 权限点门槛（需先经 WrapAdmin，从 ctx 取已认证 uid）。
func (g Guard) RequirePerm(perm string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		uid, ok := UserIDFrom(req.Context())
		if !ok {
			g.writeError(w, &Error{Status: http.StatusUnauthorized, Code: 2, Message: "未登录"})
			return
		}
		if g.HasPerm == nil {
			next(w, req)
			return
		}
		allowed, err := g.HasPerm(req.Context(), uid, perm)
		if err != nil || !allowed {
			g.deny(req.Context(), req, uid, "admin:perm:denied")
			g.writeError(w, &Error{Status: http.StatusForbidden, Code: 3, Message: "权限不足"})
			return
		}
		next(w, req)
	}
}

// withScope 注入 uid 与数据范围（未配置 IsSuper/RegionScope 时只注入 uid）。
func (g Guard) withScope(ctx context.Context, uid int64) context.Context {
	ctx = WithUserID(ctx, uid)
	if g.IsSuper == nil || g.RegionScope == nil {
		return ctx
	}
	super, _ := g.IsSuper(ctx, uid)
	codes, subtree, _ := g.RegionScope(ctx, uid)
	return WithScope(ctx, Scope{Codes: codes, Subtree: subtree, Restricted: !super})
}

func (g Guard) deny(ctx context.Context, req *http.Request, uid int64, action string) {
	if g.OnDenied != nil {
		g.OnDenied(ctx, req, uid, action)
	}
}

func (g Guard) writeError(w http.ResponseWriter, e *Error) {
	if g.WriteError != nil {
		g.WriteError(w, e.Status, e.Code, e.Message)
		return
	}
	b, err := json.Marshal(struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}{e.Code, e.Message})
	if err != nil {
		b = []byte(`{"code":9,"message":"服务错误"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.Status)
	_, _ = w.Write(b)
}
