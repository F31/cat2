// Package netutil 统一可信客户端 IP 解析。
package netutil

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP 只信任由反向代理覆盖写入的 X-Real-IP；其余情况取 RemoteAddr。
// 不再读取 X-Forwarded-For 首段，避免客户端伪造首段绕过限流/IP 白名单。
func ClientIP(req *http.Request) string {
	if v := strings.TrimSpace(req.Header.Get("X-Real-IP")); v != "" {
		return v
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(req.RemoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(req.RemoteAddr)
}
