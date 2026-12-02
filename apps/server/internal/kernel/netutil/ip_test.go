package netutil

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func newReq(remoteAddr, realIP string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = remoteAddr
	if realIP != "" {
		req.Header.Set("X-Real-IP", realIP)
	}
	return req
}

func TestClientIPRejectsSpoofedHeaderFromUntrustedPeer(t *testing.T) {
	if err := Configure(nil); err != nil {
		t.Fatal(err)
	}
	// 外网直连：即便自带 X-Real-IP 也必须用 RemoteAddr，否则可绕过 IP 白名单/限频
	if got := ClientIP(newReq("203.0.113.9:5555", "127.0.0.1")); got != "203.0.113.9" {
		t.Fatalf("不可信来源应使用 RemoteAddr，实际 %q", got)
	}
}

func TestClientIPTrustsLoopbackAndConfiguredProxy(t *testing.T) {
	if err := Configure(nil); err != nil {
		t.Fatal(err)
	}
	// 回环（本机 Nginx）恒可信
	if got := ClientIP(newReq("127.0.0.1:4444", "198.51.100.7")); got != "198.51.100.7" {
		t.Fatalf("回环代应采信 X-Real-IP，实际 %q", got)
	}
	// 配置 docker bridge 后，容器视角的反代地址可信
	if err := Configure([]string{"172.16.0.0/12"}); err != nil {
		t.Fatal(err)
	}
	if got := ClientIP(newReq("172.18.0.1:4444", "198.51.100.8")); got != "198.51.100.8" {
		t.Fatalf("可信网段应采信 X-Real-IP，实际 %q", got)
	}
	// 网段外仍然不采信
	if got := ClientIP(newReq("203.0.113.9:4444", "198.51.100.9")); got != "203.0.113.9" {
		t.Fatalf("网段外应使用 RemoteAddr，实际 %q", got)
	}
}

func TestClientIPFallsBackOnInvalidHeader(t *testing.T) {
	if err := Configure(nil); err != nil {
		t.Fatal(err)
	}
	// 客户端可通过代传入任意字符串：非法 IP 必须回落，避免污染审计/白名单
	if got := ClientIP(newReq("127.0.0.1:4444", "not-an-ip")); got != "127.0.0.1" {
		t.Fatalf("非法 X-Real-IP 应回落 RemoteAddr，实际 %q", got)
	}
	// IPv6 字面量可解析
	if got := ClientIP(newReq("127.0.0.1:4444", "2001:db8::1")); got != "2001:db8::1" {
		t.Fatalf("IPv6 应保留，实际 %q", got)
	}
}

func TestConfigureRejectsInvalidEntry(t *testing.T) {
	if err := Configure([]string{"10.0.0.0/8"}); err != nil {
		t.Fatal(err)
	}
	if err := Configure([]string{"bad-cidr"}); err == nil {
		t.Fatal("非法网段应报错")
	}
	// 失败时不改变已生效配置
	if got := ClientIP(newReq("10.1.2.3:80", "198.51.100.10")); got != "198.51.100.10" {
		t.Fatalf("上一次成功配置应保持生效，实际 %q", got)
	}
	if err := Configure(nil); err != nil {
		t.Fatal(err)
	}
}
