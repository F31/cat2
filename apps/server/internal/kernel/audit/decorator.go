package audit

import (
	"context"
	"net/http"

	"catcube/internal/kernel/netutil"
	"catcube/internal/kernel/obs"
)

// RequestIDOf 取 request_id（obs 中间件注入）。
func RequestIDOf(ctx context.Context) string { return obs.RequestID(ctx) }

// ClientIP 出口 IP（仅信任反代覆盖的 X-Real-IP，避免伪造 XFF）。
func ClientIP(req *http.Request) string {
	return netutil.ClientIP(req)
}
