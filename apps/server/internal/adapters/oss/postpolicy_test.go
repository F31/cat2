package oss

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestBuildPostPolicyConstrainsSize policy 必须包含 content-length-range 与 key 精确匹配，
// 这是 PUT 预签名做不到、也是 S-11 的核心诉求。
func TestBuildPostPolicyConstrainsSize(t *testing.T) {
	expiry := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	policyB64, sig, err := buildPostPolicy("secret", "catcube", "user/123", "image/png", 5*1024*1024, expiry)
	if err != nil {
		t.Fatalf("buildPostPolicy: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(policyB64)
	if err != nil {
		t.Fatalf("policy 不是合法 base64: %v", err)
	}
	var doc struct {
		Expiration string `json:"expiration"`
		Conditions []any  `json:"conditions"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("policy 不是合法 JSON: %v", err)
	}
	if doc.Expiration != "2026-12-02T12:00:00.000Z" {
		t.Fatalf("expiration = %q", doc.Expiration)
	}
	body := string(raw)
	for _, want := range []string{
		`"bucket":"catcube"`,
		`"content-length-range",1,5242880`,
		`"eq","$key","user/123"`,
		`"eq","$Content-Type","image/png"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("policy 缺少约束 %s：%s", want, body)
		}
	}
	// 签名 = base64(HMAC-SHA1(secret, policyBase64))
	mac := hmac.New(sha1.New, []byte("secret"))
	_, _ = mac.Write([]byte(policyB64))
	if want := base64.StdEncoding.EncodeToString(mac.Sum(nil)); sig != want {
		t.Fatalf("签名不匹配: %q != %q", sig, want)
	}
}

func TestBuildPostPolicyValidation(t *testing.T) {
	if _, _, err := buildPostPolicy("s", "", "k", "image/png", 1, time.Now()); err == nil {
		t.Fatal("bucket 为空应报错")
	}
	if _, _, err := buildPostPolicy("s", "b", "", "image/png", 1, time.Now()); err == nil {
		t.Fatal("key 为空应报错")
	}
	if _, _, err := buildPostPolicy("s", "b", "k", "image/png", 0, time.Now()); err == nil {
		t.Fatal("maxSize<=0 应报错")
	}
}

// TestPostPolicyFields 表单字段齐全，且 URL 指向 bucket 根路径。
func TestPostPolicyFields(t *testing.T) {
	c := NewClient("https://oss.example.com", "catcube", "", "ak", "sk")
	c.now = func() time.Time { return time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC) }
	p, err := c.PostPolicy(context.Background(), "catcube", "user/1", "image/jpeg", 1024, time.Minute)
	if err != nil {
		t.Fatalf("PostPolicy: %v", err)
	}
	if !strings.HasSuffix(p.URL, "/catcube/") {
		t.Fatalf("URL 应为 bucket 根路径: %q", p.URL)
	}
	for _, k := range []string{"key", "policy", "OSSAccessKeyId", "Signature", "Content-Type"} {
		if p.Fields[k] == "" {
			t.Fatalf("缺少表单字段 %s: %v", k, p.Fields)
		}
	}
	if p.Fields["key"] != "user/1" {
		t.Fatalf("key 字段 = %q", p.Fields["key"])
	}
}

func TestPostPolicyDisabled(t *testing.T) {
	if _, err := NewDisabledClient().PostPolicy(context.Background(), "b", "k", "image/png", 1, time.Minute); err == nil {
		t.Fatal("disabled 客户端应报错")
	}
	if _, err := NewClient("", "b", "", "ak", "sk").PostPolicy(context.Background(), "b", "k", "image/png", 1, time.Minute); err == nil {
		t.Fatal("未配置 endpoint 应报错")
	}
}
