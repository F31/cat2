// Package pagination 统一分页 limit 的默认值、上限与请求参数收敛。
package pagination

import (
	"net/http"
	"strconv"
)

const (
	// DefaultLimit 小程序列表默认条数。
	DefaultLimit = 20
	// DefaultAdminLimit 后台列表默认条数。
	DefaultAdminLimit = 50
	// MaxLimit 单次请求允许的最大条数（可由装配层传入覆盖）。
	MaxLimit = 200
)

// Clamp 将 limit 收敛到 [1, max]；limit<=0 时返回 def。
func Clamp(limit, def, max int) int {
	if max <= 0 {
		max = MaxLimit
	}
	if limit <= 0 {
		limit = def
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > max {
		return max
	}
	return limit
}

// Middleware 在进入业务处理前收敛 limit，避免各 handler 重复写上限判断。
// 只处理显式传入且超过上限的 limit；非法/缺省值保持原样，由各接口使用自己的默认值。
func Middleware(max int, next http.Handler) http.Handler {
	if max <= 0 {
		max = MaxLimit
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		raw := q.Get("limit")
		if raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > max {
				q.Set("limit", strconv.Itoa(max))
				r.URL.RawQuery = q.Encode()
			}
		}
		next.ServeHTTP(w, r)
	})
}
