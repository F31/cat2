// Package httpx HTTP 层通用安全与资源限制中间件。
package httpx

import (
	"net/http"
	"strings"
)

// maxJSONBody 非 multipart 请求体上限，避免超大 JSON 占用内存。
const maxJSONBody = 1 << 20 // 1MB

// Secure 设置通用安全响应头，并限制非 multipart 请求体大小。
// multipart 上传由 media 模块按后台配置单独限制。
func Secure(production bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		if production {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if r.Body != nil && !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
			r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
		}
		next.ServeHTTP(w, r)
	})
}
