package sms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"catcube/internal/ports"
)

// fakeSource 后台配置来源（map 模拟 settings.Registry）。
type fakeSource map[string]string

func (f fakeSource) Get(_ context.Context, _ int16, key string) (string, error) {
	if v, ok := f[key]; ok {
		return v, nil
	}
	return "", errors.New("settings: 未登记")
}

func TestRouterDefaultsToDisabled(t *testing.T) {
	r := NewRouter(fakeSource{})
	_, err := r.SendCode(context.Background(), ports.SMSCode{Phone: "13800138000"})
	var se *ports.SMSError
	if !errors.As(err, &se) || se.Code != "sms_disabled" {
		t.Fatalf("默认应关闭通道: %v", err)
	}
}

func TestRouterDevMode(t *testing.T) {
	r := NewRouter(fakeSource{"sms.provider": "dev"})
	id, err := r.SendCode(context.Background(), ports.SMSCode{Phone: "13800138000"})
	if err != nil || id != "dev" {
		t.Fatalf("dev 模式应返回成功标记: %q %v", id, err)
	}
}

func TestRouterUnsupportedProvider(t *testing.T) {
	r := NewRouter(fakeSource{"sms.provider": "aliyun"})
	_, err := r.SendCode(context.Background(), ports.SMSCode{Phone: "13800138000"})
	var se *ports.SMSError
	if !errors.As(err, &se) || se.Code != "sms_provider_unsupported" {
		t.Fatalf("未知供应商应明确报错: %v", err)
	}
}

func TestRouterTencentFromSettings(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"Response":{"SendStatusSet":[{"SerialNo":"5000:ok","Code":"Ok"}],"RequestId":"req"}}`))
	}))
	defer srv.Close()

	src := fakeSource{
		"sms.provider":           "tencent",
		"sms.tencent.secret_id":  "AKIDtest",
		"sms.tencent.secret_key": "secret",
		"sms.tencent.sdk_app_id": "1400000000",
		"sms.sign":               "猫平方",
		"sms.template.login":     "2755965",
		"sms.tencent.region":     "ap-guangzhou",
		"sms.tencent.endpoint":   srv.URL,
	}
	r := NewRouter(src)
	id, err := r.SendCode(context.Background(), ports.SMSCode{
		Phone: "13800138000", Params: []string{"123456", "5"},
	})
	if err != nil || id != "5000:ok" {
		t.Fatalf("腾讯云发送失败: %q %v", id, err)
	}
	if got := gotBody["SmsSdkAppId"]; got != "1400000000" {
		t.Fatalf("SmsSdkAppId = %v", got)
	}
	if got := gotBody["SignName"]; got != "猫平方" {
		t.Fatalf("SignName 应取自 sms.sign: %v", got)
	}
	if got := gotBody["TemplateId"]; got != "2755965" {
		t.Fatalf("TemplateId 应取自配置: %v", got)
	}
	params, _ := gotBody["TemplateParamSet"].([]any)
	if len(params) != 2 || params[0] != "123456" || params[1] != "5" {
		t.Fatalf("TemplateParamSet = %v", gotBody["TemplateParamSet"])
	}
}

func TestRouterTencentMissingConfig(t *testing.T) {
	r := NewRouter(fakeSource{
		"sms.provider":           "tencent",
		"sms.tencent.secret_id":  "AKIDtest",
		"sms.tencent.secret_key": "", // 缺密钥
	})
	_, err := r.SendCode(context.Background(), ports.SMSCode{Phone: "13800138000"})
	var se *ports.SMSError
	if !errors.As(err, &se) || se.Code != "sms_config_invalid" {
		t.Fatalf("配置缺失应报 sms_config_invalid: %v", err)
	}
}

func TestRouterHotSwitch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Response":{"SendStatusSet":[{"SerialNo":"5000:1","Code":"Ok"}],"RequestId":"r"}}`))
	}))
	defer srv.Close()

	src := fakeSource{"sms.provider": "dev"}
	r := NewRouter(src)
	if _, err := r.SendCode(context.Background(), ports.SMSCode{Phone: "13800138000"}); err != nil {
		t.Fatalf("dev 发送失败: %v", err)
	}

	// 后台改为 tencent 后立即生效（无需重启）
	src["sms.provider"] = "tencent"
	src["sms.tencent.secret_id"] = "AKIDtest"
	src["sms.tencent.secret_key"] = "secret"
	src["sms.tencent.sdk_app_id"] = "1400000000"
	src["sms.sign"] = "猫平方"
	src["sms.template.login"] = "2755965"
	src["sms.tencent.endpoint"] = srv.URL

	if _, err := r.SendCode(context.Background(), ports.SMSCode{
		Phone: "13800138000", Params: []string{"123456", "5"},
	}); err != nil {
		t.Fatalf("热切换后应走腾讯云: %v", err)
	}
}
