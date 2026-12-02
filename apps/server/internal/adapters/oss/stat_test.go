package oss

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestStatObject 直传兜底校验依赖 HEAD 返回的真实大小与类型。
func TestStatObject(t *testing.T) {
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.Header.Get("Authorization") == "" {
			t.Error("缺少 OSS 签名头")
		}
		w.Header().Set("Content-Length", "2048")
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "bucket", "", "ak", "sk")
	info, err := c.StatObject(context.Background(), "bucket", "purpose/1.png")
	if err != nil {
		t.Fatalf("StatObject: %v", err)
	}
	if gotMethod != http.MethodHead {
		t.Fatalf("应使用 HEAD，实际 %s", gotMethod)
	}
	if info.Size != 2048 {
		t.Fatalf("Size = %d", info.Size)
	}
	if info.ContentType != "image/png" {
		t.Fatalf("ContentType = %q", info.ContentType)
	}
}

// TestStatObjectNotFound 远端 404 应返回错误（调用方据此跳过校验）。
func TestStatObjectNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("NoSuchKey"))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "bucket", "", "ak", "sk")
	if _, err := c.StatObject(context.Background(), "bucket", "missing.png"); err == nil {
		t.Fatal("404 应返回错误")
	}
}

// TestStatObjectNoEndpoint 未配置 endpoint 时不应发起请求，直接报错。
func TestStatObjectNoEndpoint(t *testing.T) {
	c := NewClient("", "bucket", "", "ak", "sk")
	if _, err := c.StatObject(context.Background(), "bucket", "x.png"); err == nil {
		t.Fatal("未配置 endpoint 应报错")
	}
}
