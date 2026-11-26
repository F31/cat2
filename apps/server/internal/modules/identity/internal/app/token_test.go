package app

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"
	"time"
)

func testKeyPEM(t *testing.T) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

func TestAccessTokenRoundTrip(t *testing.T) {
	ts, err := NewTokenService(testKeyPEM(t))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := ts.IssueAccess(1001, 2002, 3)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ts.Verify(tok)
	if err != nil {
		t.Fatalf("验签失败: %v", err)
	}
	if c.Sub != 1001 || c.Sid != 2002 || c.AuthzVer != 3 {
		t.Fatalf("claims 不符: %+v", c)
	}
	if c.Iss != "catcube" {
		t.Fatalf("issuer 不符: %q", c.Iss)
	}
}

// 多副本/重启场景：同一密钥在两个实例间互相验签，不同密钥必须失败。
func TestTokenServiceSharedKeyAcrossInstances(t *testing.T) {
	pemBytes := testKeyPEM(t)
	a, err := NewTokenService(pemBytes)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewTokenService(pemBytes)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := a.IssueAccess(7, 8, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Verify(tok); err != nil {
		t.Fatalf("同一密钥的另一个实例应验签通过: %v", err)
	}

	other, err := NewTokenService(testKeyPEM(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Verify(tok); err == nil {
		t.Fatal("不同密钥的实例不应验签通过")
	}
}

func TestTokenServiceEphemeralWhenNoKey(t *testing.T) {
	ts, err := NewTokenService(nil)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := ts.IssueAccess(1, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Verify(tok); err != nil {
		t.Fatalf("临时密钥模式应可用: %v", err)
	}
}

func TestTokenServiceInvalidPEM(t *testing.T) {
	if _, err := NewTokenService([]byte("not-a-pem")); err == nil {
		t.Fatal("非法 PEM 应返回错误")
	}
}

func TestAccessTokenTampered(t *testing.T) {
	ts, err := NewTokenService(testKeyPEM(t))
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := ts.IssueAccess(1, 2, 1)

	// 明确篡改签名字节（避免 base64 尾字符非规范编码导致的偶发通过）
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("token 结构异常: %q", tok)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("解析签名失败: %v", err)
	}
	sig[0] ^= 0xff
	tampered := parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(sig)

	if _, err := ts.Verify(tampered); err == nil {
		t.Fatal("篡改签名应验签失败")
	}
	if _, err := ts.Verify("not-a-jwt"); err == nil {
		t.Fatal("非法格式应失败")
	}
}

func TestAccessTokenExpired(t *testing.T) {
	ts, err := NewTokenService(testKeyPEM(t))
	if err != nil {
		t.Fatal(err)
	}
	ts.accessTTL = -time.Minute // 签发即过期
	tok, _ := ts.IssueAccess(1, 2, 1)
	if _, err := ts.Verify(tok); err == nil {
		t.Fatal("过期令牌应失败")
	}
}

func TestNewRefreshTokenUnique(t *testing.T) {
	p1, h1, err := NewRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	p2, h2, err := NewRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	if p1 == p2 {
		t.Fatal("refresh token 不应重复")
	}
	if len(h1) != 32 || len(h2) != 32 {
		t.Fatalf("refresh 哈希长度应为 32: %d %d", len(h1), len(h2))
	}
	if string(h1) == string(h2) {
		t.Fatal("哈希不应相同")
	}
}
