package ocr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"catcube/internal/ports"
)

// 用官方文档示例构造响应，验证营业执照字段映射与可选参数透传。
func TestRecognizeLicense(t *testing.T) {
	var gotAction, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAction = r.Header.Get("X-TC-Action")
		buf := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(buf)
		gotBody = string(buf)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Response": map[string]any{
				"RegNum":                "110000012345678",
				"Name":                  "杭州市魔乐计算机有限公司",
				"Capital":               "人民币柒仟万",
				"Person":                "毛华",
				"Address":               "深圳市南山区",
				"Business":              "计算机软硬件",
				"Type":                  "有限责任公司",
				"Period":                "1998年11月至长期",
				"SetDate":               "1998年11月",
				"RegistrationDate":      "1998年11月13日",
				"RegistrationAuthority": "广东省工商行政管理局",
				"IsDuplication":         1,
				"Angle":                 0.5,
				"Seal":                  true,
				"QRCode":                true,
				"NationalEmblem":        true,
				"Electronic":            false,
				"RecognizeWarnCode":     []int{-9102},
				"RecognizeWarnMsg":      []string{"WARN_COPY_CARD"},
				"RequestId":             "req-1",
			},
		})
	}))
	defer srv.Close()

	c, err := NewTencent(TencentConfig{
		SecretID: "id", SecretKey: "key", Endpoint: srv.URL,
		License: LicenseOptions{CopyWarn: true, PeriodComplete: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Recognize(context.Background(), ports.OCRRequest{ImageURL: "https://x/license.jpg", Purpose: "license"})
	if err != nil {
		t.Fatalf("recognize: %v", err)
	}
	if gotAction != "BizLicenseOCR" {
		t.Fatalf("action=%s", gotAction)
	}
	if !strings.Contains(gotBody, "ImageUrl") || strings.Contains(gotBody, "ImageBase64") {
		t.Fatalf("应优先使用 ImageUrl: %s", gotBody)
	}
	if !strings.Contains(gotBody, "EnableCopyWarn") {
		t.Fatalf("应透传 EnableCopyWarn: %s", gotBody)
	}

	want := map[string]string{
		"org_name":               "杭州市魔乐计算机有限公司",
		"credit_code":            "110000012345678",
		"legal_person":           "毛华",
		"capital":                "人民币柒仟万",
		"org_type":               "有限责任公司",
		"period":                 "1998年11月至长期",
		"registration_authority": "广东省工商行政管理局",
		"is_duplication":         "1",
		"quality":                "warn",
		"warn_codes":             "-9102",
	}
	for k, v := range want {
		if out.Fields[k] != v {
			t.Errorf("field %s=%q want %q", k, out.Fields[k], v)
		}
	}
	if out.Text != want["org_name"] {
		t.Errorf("text=%q", out.Text)
	}
}

func TestRecognizeLicenseError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Response": map[string]any{
				"Error": map[string]any{"Code": "FailedOperation", "Message": "图片不清晰"},
			},
		})
	}))
	defer srv.Close()
	c, err := NewTencent(TencentConfig{SecretID: "id", SecretKey: "key", Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Recognize(context.Background(), ports.OCRRequest{ImageBase64: "abc", Purpose: "license"}); err == nil {
		t.Fatal("应返回错误")
	}
}
