package sms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"catcube/internal/ports"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) (*Tencent, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c, err := NewTencent(TencentConfig{
		SecretID: "AKIDtest", SecretKey: "secret", SdkAppID: "1400000000",
		SignName: "猫平方", TemplateID: "1234567", Endpoint: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewTencent: %v", err)
	}
	fixed := time.Unix(1700000000, 0)
	return c.WithClock(func() time.Time { return fixed }), srv
}

func TestSendCodeSuccess(t *testing.T) {
	var (
		mu     sync.Mutex
		header http.Header
		body   map[string]any
	)
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		header = r.Header.Clone()
		_ = json.Unmarshal(raw, &body)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"Response":{"SendStatusSet":[{"SerialNo":"5000:abc","PhoneNumber":"+8613800138000","Fee":1,"Code":"Ok","Message":"send success"}],"RequestId":"req-1"}}`))
	})

	id, err := c.SendCode(context.Background(), ports.SMSCode{
		Phone: "13800138000", Params: []string{"123456", "5"}, Scene: "login", SessionContext: "login:42",
	})
	if err != nil {
		t.Fatalf("SendCode: %v", err)
	}
	if id != "5000:abc" {
		t.Fatalf("provider id = %q", id)
	}

	mu.Lock()
	defer mu.Unlock()
	if got := header.Get("X-TC-Action"); got != "SendSms" {
		t.Fatalf("X-TC-Action = %q", got)
	}
	if got := header.Get("X-TC-Version"); got != "2021-01-11" {
		t.Fatalf("X-TC-Version = %q", got)
	}
	if got := header.Get("X-TC-Timestamp"); got != "1700000000" {
		t.Fatalf("X-TC-Timestamp = %q", got)
	}
	if got := header.Get("X-TC-Region"); got != "ap-guangzhou" {
		t.Fatalf("X-TC-Region = %q", got)
	}
	auth := header.Get("Authorization")
	if !strings.HasPrefix(auth, "TC3-HMAC-SHA256 Credential=AKIDtest/2023-11-14/sms/tc3_request") {
		t.Fatalf("Authorization = %q", auth)
	}
	if !strings.Contains(auth, "SignedHeaders=content-type;host") {
		t.Fatalf("Authorization 缺少 SignedHeaders: %q", auth)
	}
	if len(auth) < 64 {
		t.Fatalf("Authorization 过短: %q", auth)
	}

	if got := body["SmsSdkAppId"]; got != "1400000000" {
		t.Fatalf("SmsSdkAppId = %v", got)
	}
	if got := body["TemplateId"]; got != "1234567" {
		t.Fatalf("TemplateId = %v", got)
	}
	if got := body["SessionContext"]; got != "login:42" {
		t.Fatalf("SessionContext = %v", got)
	}
	phones, _ := body["PhoneNumberSet"].([]any)
	if len(phones) != 1 || phones[0] != "+8613800138000" {
		t.Fatalf("PhoneNumberSet = %v", body["PhoneNumberSet"])
	}
	params, _ := body["TemplateParamSet"].([]any)
	if len(params) != 2 || params[0] != "123456" || params[1] != "5" {
		t.Fatalf("TemplateParamSet = %v", body["TemplateParamSet"])
	}
}

func TestSendCodeSignatureStable(t *testing.T) {
	var sigs []string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		sigs = append(sigs, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"Response":{"SendStatusSet":[{"SerialNo":"1","Code":"Ok"}],"RequestId":"r"}}`))
	})
	for i := 0; i < 2; i++ {
		if _, err := c.SendCode(context.Background(), ports.SMSCode{Phone: "13800138000", Params: []string{"123456", "5"}}); err != nil {
			t.Fatalf("SendCode: %v", err)
		}
	}
	if len(sigs) != 2 || sigs[0] != sigs[1] {
		t.Fatalf("同一输入签名应稳定: %v", sigs)
	}
	if !strings.Contains(sigs[0], "Signature=") {
		t.Fatalf("缺少签名: %q", sigs[0])
	}
}

func TestSendCodeBusinessErrorNotRetryable(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Response":{"Error":{"Code":"FailedOperation.TemplateParamSetNotMatchApprovedTemplate","Message":"request content does not match the template content"},"RequestId":"req-2"}}`))
	})
	_, err := c.SendCode(context.Background(), ports.SMSCode{Phone: "13800138000", Params: []string{"123456", "5"}})
	var se *ports.SMSError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v, 期望 *ports.SMSError", err)
	}
	if se.Retryable {
		t.Fatalf("模板参数错误不应重试: %+v", se)
	}
	if se.Code != "FailedOperation.TemplateParamSetNotMatchApprovedTemplate" {
		t.Fatalf("code = %q", se.Code)
	}
}

func TestSendCodeSystemErrorRetryable(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"Response":{"Error":{"Code":"InternalError.SystemError","Message":"system busy"},"RequestId":"req-3"}}`))
	})
	_, err := c.SendCode(context.Background(), ports.SMSCode{Phone: "13800138000", Params: []string{"123456", "5"}})
	var se *ports.SMSError
	if !errors.As(err, &se) || !se.Retryable {
		t.Fatalf("系统错误应可重试: %v", err)
	}
}

func TestSendCodeNetworkErrorRetryable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close() // 立即关闭，制造连接失败
	c, err := NewTencent(TencentConfig{
		SecretID: "AKIDtest", SecretKey: "secret", SdkAppID: "1400000000",
		SignName: "猫平方", TemplateID: "1234567", Endpoint: srv.URL,
		HTTP: &http.Client{Timeout: time.Second},
	})
	if err != nil {
		t.Fatalf("NewTencent: %v", err)
	}
	_, err = c.SendCode(context.Background(), ports.SMSCode{Phone: "13800138000", Params: []string{"123456", "5"}})
	var se *ports.SMSError
	if !errors.As(err, &se) || !se.Retryable {
		t.Fatalf("网络错误应可重试: %v", err)
	}
}

func TestNormalizePhone(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"13800138000", "+8613800138000", true},
		{"+8613800138000", "+8613800138000", true},
		{"008613800138000", "+8613800138000", true},
		{"8613800138000", "+8613800138000", true},
		{"138 0013 8000", "+8613800138000", true},
		{"12345", "", false},
		{"23800138000", "", false},
	}
	for _, c := range cases {
		got, err := normalizePhone(c.in)
		if c.ok && (err != nil || got != c.want) {
			t.Fatalf("normalizePhone(%q) = %q, %v", c.in, got, err)
		}
		if !c.ok && err == nil {
			t.Fatalf("normalizePhone(%q) 应失败", c.in)
		}
	}
}

func TestNewTencentRequiresConfig(t *testing.T) {
	if _, err := NewTencent(TencentConfig{}); err == nil {
		t.Fatal("缺少配置应返回错误")
	}
}
