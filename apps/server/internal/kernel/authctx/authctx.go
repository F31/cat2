// Package authctx 鉴权上下文的唯一来源：Bearer 提取 + 登录用户 ID 存取。
//
// 背景（D-3）：此前 16 个模块 + bff 各自复制了 ctxUserID/userIDFrom/bearer 三件套，
// 任何一处改动（比如新增一次身份校验）都要同步 17 份，极易分叉。
// 现在这些机械部分收敛到本包；各模块只保留自己的验签/状态/权限校验逻辑。
package authctx

import (
	"context"
	"net/http"
	"strings"

	"catcube/internal/kernel/adminauth"
)

type userIDKey struct{}

// Bearer 取 Authorization: Bearer <token> 中的令牌（缺失返回空串）。
func Bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
}

// WithUserID 注入登录用户 ID。
func WithUserID(ctx context.Context, uid int64) context.Context {
	return context.WithValue(ctx, userIDKey{}, uid)
}

// UserID 取当前登录用户 ID：优先前台会话，其次后台管理员身份（模块内两者共用同一取值为既有行为）。
func UserID(ctx context.Context) int64 {
	if v, ok := ctx.Value(userIDKey{}).(int64); ok && v > 0 {
		return v
	}
	if v, ok := adminauth.UserIDFrom(ctx); ok {
		return v
	}
	return 0
}
