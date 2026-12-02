// Package netutil 统一可信客户端 IP 解析。
package netutil

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
)

// trustedProxies 可信反向代理网段（启动时配置一次，运行期只读）。
// 未配置时仅信任回环地址（本机 Nginx / 探针），其余请求一律用 RemoteAddr，
// 避免客户端自带 X-Real-IP 绕过 IP 白名单、登录限频与审计。
var trustedProxies atomic.Pointer[[]netip.Prefix]

// Configure 设置可信反向代理网段（CIDR 或单个 IP，逗号分隔由调用方切分）。
// 回环地址始终可信，无需重复配置。返回错误时不会改变已生效的配置。
func Configure(entries []string) error {
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, raw := range entries {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if !strings.Contains(item, "/") {
			addr, err := netip.ParseAddr(item)
			if err != nil {
				return fmt.Errorf("netutil: 非法可信代理 %q: %w", item, err)
			}
			addr = addr.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			return fmt.Errorf("netutil: 非法可信代理网段 %q: %w", item, err)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	trustedProxies.Store(&prefixes)
	return nil
}

// TrustedProxies 当前生效的可信代理网段（日志/诊断用）。
func TrustedProxies() []string {
	p := trustedProxies.Load()
	if p == nil {
		return nil
	}
	out := make([]string, 0, len(*p))
	for _, prefix := range *p {
		out = append(out, prefix.String())
	}
	return out
}

// ClientIP 解析客户端 IP。
// 规则：仅当请求来自「回环或已配置的可信代理」时才采信 X-Real-IP（由反代覆盖写入），
// 否则一律使用 RemoteAddr；X-Real-IP 非法时同样回落到 RemoteAddr。
// 不读取 X-Forwarded-For，避免客户端伪造首段。
func ClientIP(req *http.Request) string {
	peer := peerIP(req.RemoteAddr)
	if !isTrusted(peer) {
		return peer
	}
	if v := strings.TrimSpace(req.Header.Get("X-Real-IP")); v != "" {
		if addr, err := netip.ParseAddr(v); err == nil {
			return addr.Unmap().String()
		}
	}
	return peer
}

// peerIP 从 RemoteAddr 取主机部分（IPv6 带端口时也能正确解析）。
func peerIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	return addr.Unmap().String()
}

// isTrusted 回环恒可信；其余按配置网段判定。
func isTrusted(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return true
	}
	p := trustedProxies.Load()
	if p == nil {
		return false
	}
	for _, prefix := range *p {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
