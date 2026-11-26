// Package sms 短信通道适配器（腾讯云 SendSms 2021-01-11）。
package sms

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"catcube/internal/ports"
)

// TencentConfig 腾讯云短信配置（控制台：短信/SdkAppId/签名/模板）。
type TencentConfig struct {
	SecretID   string
	SecretKey  string
	SdkAppID   string
	SignName   string
	TemplateID string
	Region     string // 例如 ap-guangzhou
	Endpoint   string // 默认 https://sms.tencentcloudapi.com（测试可指向 httptest）
	HTTP       *http.Client
}

// Tencent 腾讯云短信客户端（TC3-HMAC-SHA256 签名，不依赖官方 SDK）。
type Tencent struct {
	cfg  TencentConfig
	http *http.Client
	now  func() time.Time
}

// NewTencent 校验必填项并构造客户端。
func NewTencent(cfg TencentConfig) (*Tencent, error) {
	cfg.SecretID = strings.TrimSpace(cfg.SecretID)
	cfg.SecretKey = strings.TrimSpace(cfg.SecretKey)
	cfg.SdkAppID = strings.TrimSpace(cfg.SdkAppID)
	cfg.SignName = strings.TrimSpace(cfg.SignName)
	cfg.TemplateID = strings.TrimSpace(cfg.TemplateID)
	switch {
	case cfg.SecretID == "":
		return nil, fmt.Errorf("sms tencent: 缺少 SecretID")
	case cfg.SecretKey == "":
		return nil, fmt.Errorf("sms tencent: 缺少 SecretKey")
	case cfg.SdkAppID == "":
		return nil, fmt.Errorf("sms tencent: 缺少 SdkAppId")
	case cfg.SignName == "":
		return nil, fmt.Errorf("sms tencent: 缺少签名")
	case cfg.TemplateID == "":
		return nil, fmt.Errorf("sms tencent: 缺少验证码模板 ID")
	}
	if cfg.Region == "" {
		cfg.Region = "ap-guangzhou"
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://sms.tencentcloudapi.com"
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 3 * time.Second}
	}
	return &Tencent{cfg: cfg, http: cfg.HTTP, now: time.Now}, nil
}

// WithClock 注入时钟（测试固定时间戳）。
func (t *Tencent) WithClock(now func() time.Time) *Tencent {
	t.now = now
	return t
}

type sendSMSRequest struct {
	PhoneNumberSet   []string `json:"PhoneNumberSet"`
	SmsSdkAppId      string   `json:"SmsSdkAppId"`
	SignName         string   `json:"SignName"`
	TemplateId       string   `json:"TemplateId"`
	TemplateParamSet []string `json:"TemplateParamSet,omitempty"`
	SessionContext   string   `json:"SessionContext,omitempty"`
}

type sendSMSResponse struct {
	Response struct {
		SendStatusSet []struct {
			SerialNo       string `json:"SerialNo"`
			PhoneNumber    string `json:"PhoneNumber"`
			Fee            int    `json:"Fee"`
			SessionContext string `json:"SessionContext"`
			Code           string `json:"Code"`
			Message        string `json:"Message"`
			IsoCode        string `json:"IsoCode"`
		} `json:"SendStatusSet"`
		RequestID string `json:"RequestId"`
		Error     *struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		} `json:"Error"`
	} `json:"Response"`
}

// SendCode 实现 ports.SMS。
func (t *Tencent) SendCode(ctx context.Context, msg ports.SMSCode) (string, error) {
	phone, err := normalizePhone(msg.Phone)
	if err != nil {
		return "", &ports.SMSError{Code: "sms_invalid_phone", Message: err.Error()}
	}
	template := strings.TrimSpace(msg.TemplateID)
	if template == "" {
		template = t.cfg.TemplateID
	}
	payload, err := json.Marshal(sendSMSRequest{
		PhoneNumberSet:   []string{phone},
		SmsSdkAppId:      t.cfg.SdkAppID,
		SignName:         t.cfg.SignName,
		TemplateId:       template,
		TemplateParamSet: msg.Params,
		SessionContext:   msg.SessionContext,
	})
	if err != nil {
		return "", err
	}
	u, err := url.Parse(t.cfg.Endpoint)
	if err != nil {
		return "", fmt.Errorf("sms tencent: 非法 Endpoint: %w", err)
	}
	ts := t.now().Unix()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.cfg.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("X-TC-Action", "SendSms")
	req.Header.Set("X-TC-Version", "2021-01-11")
	req.Header.Set("X-TC-Timestamp", fmt.Sprintf("%d", ts))
	req.Header.Set("X-TC-Region", t.cfg.Region)
	req.Header.Set("Authorization", t.authorization(payload, ts, u.Host))

	resp, err := t.http.Do(req)
	if err != nil {
		return "", &ports.SMSError{Code: "sms_network", Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", &ports.SMSError{Code: "sms_read_body", Message: err.Error(), Retryable: true}
	}
	var out sendSMSResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		// 非 JSON 响应通常来自网关/限流层，按可重试处理并保留原始片段便于排障
		return "", &ports.SMSError{
			Code:      "sms_bad_response",
			Message:   fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncate(string(raw), 200)),
			Retryable: resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests,
		}
	}
	if out.Response.Error != nil {
		return "", classify(out.Response.Error.Code, out.Response.Error.Message, resp.StatusCode)
	}
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return "", &ports.SMSError{Code: fmt.Sprintf("sms_http_%d", resp.StatusCode), Retryable: true}
	}
	if len(out.Response.SendStatusSet) == 0 {
		return "", &ports.SMSError{Code: "sms_empty_status", Message: "响应缺少 SendStatusSet", Retryable: true}
	}
	st := out.Response.SendStatusSet[0]
	if st.Code != "Ok" {
		return "", classify(st.Code, st.Message, resp.StatusCode)
	}
	id := st.SerialNo
	if id == "" {
		id = out.Response.RequestID
	}
	return id, nil
}

// authorization 计算 TC3-HMAC-SHA256（签名头固定 content-type;host，与官方示例一致）。
func (t *Tencent) authorization(payload []byte, ts int64, host string) string {
	const (
		service         = "sms"
		contentType     = "application/json; charset=utf-8"
		signedHeaders   = "content-type;host"
		canonicalURI    = "/"
		canonicalQuery  = ""
		canonicalMethod = "POST"
	)
	canonicalHeaders := "content-type:" + contentType + "\nhost:" + host + "\n"
	canonicalRequest := canonicalMethod + "\n" + canonicalURI + "\n" + canonicalQuery + "\n" +
		canonicalHeaders + "\n" + signedHeaders + "\n" + sha256Hex(payload)

	date := time.Unix(ts, 0).UTC().Format("2006-01-02")
	scope := date + "/" + service + "/tc3_request"
	stringToSign := "TC3-HMAC-SHA256\n" + fmt.Sprintf("%d", ts) + "\n" + scope + "\n" +
		sha256Hex([]byte(canonicalRequest))

	secretDate := hmacSHA256([]byte("TC3"+t.cfg.SecretKey), date)
	secretService := hmacSHA256(secretDate, service)
	secretSigning := hmacSHA256(secretService, "tc3_request")
	signature := hex.EncodeToString(hmacSHA256(secretSigning, stringToSign))

	return "TC3-HMAC-SHA256 Credential=" + t.cfg.SecretID + "/" + scope +
		", SignedHeaders=" + signedHeaders + ", Signature=" + signature
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, msg string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(msg))
	return h.Sum(nil)
}

// classify 供应商错误 → 是否可重试（业务错误不重试，避免无效重发与费用）。
func classify(code, message string, status int) *ports.SMSError {
	e := &ports.SMSError{Code: code, Message: message}
	if status >= 500 || status == http.StatusTooManyRequests {
		e.Retryable = true
		return e
	}
	switch {
	case strings.HasPrefix(code, "InternalError"),
		strings.HasPrefix(code, "RequestLimitExceeded"),
		code == "FailedOperation.SystemError",
		code == "FailedOperation.RequestTimeout",
		code == "FailedOperation.ServiceUnavailable":
		e.Retryable = true
	}
	return e
}

// normalizePhone 归一化为 E.164（国内号码补 +86）。
func normalizePhone(raw string) (string, error) {
	p := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(raw))
	switch {
	case strings.HasPrefix(p, "+"):
		if len(p) < 8 {
			return "", fmt.Errorf("手机号非法: %s", raw)
		}
		return p, nil
	case strings.HasPrefix(p, "0086"):
		return "+86" + p[4:], nil
	case strings.HasPrefix(p, "86") && len(p) == 13:
		return "+" + p, nil
	case len(p) == 11 && strings.HasPrefix(p, "1"):
		return "+86" + p, nil
	}
	return "", fmt.Errorf("手机号非法: %s", raw)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
