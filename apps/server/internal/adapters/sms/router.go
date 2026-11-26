package sms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"

	"catcube/internal/ports"
)

// SettingsSource 配置来源（kernel/settings.Registry 满足）：后台「系统设置 → 短信网关」。
type SettingsSource interface {
	Get(ctx context.Context, spaceID int16, key string) (string, error)
}

// Router 按后台配置动态选择短信通道：每次发送读取配置，支持热切换与新增供应商。
// 目前支持：disabled（默认）/ dev（本地模拟不发送）/ tencent（腾讯云 SendSms）。
type Router struct {
	src SettingsSource

	mu          sync.Mutex
	tencent     *Tencent
	fingerprint string
}

// NewRouter 构造动态路由；src 为空时等价于 disabled。
func NewRouter(src SettingsSource) *Router { return &Router{src: src} }

// SendCode 实现 ports.SMS。
func (r *Router) SendCode(ctx context.Context, msg ports.SMSCode) (string, error) {
	provider := strings.ToLower(r.value(ctx, "sms.provider", "disabled"))
	switch provider {
	case "tencent":
		cfg := TencentConfig{
			SecretID:   r.value(ctx, "sms.tencent.secret_id", ""),
			SecretKey:  r.value(ctx, "sms.tencent.secret_key", ""),
			SdkAppID:   r.value(ctx, "sms.tencent.sdk_app_id", ""),
			SignName:   r.value(ctx, "sms.sign", ""),
			TemplateID: r.value(ctx, "sms.template.login", ""),
			Region:     r.value(ctx, "sms.tencent.region", "ap-guangzhou"),
			Endpoint:   r.value(ctx, "sms.tencent.endpoint", "https://sms.tencentcloudapi.com"),
		}
		client, err := r.tencentClient(cfg)
		if err != nil {
			return "", &ports.SMSError{Code: "sms_config_invalid", Message: err.Error()}
		}
		if strings.TrimSpace(msg.TemplateID) == "" {
			msg.TemplateID = cfg.TemplateID
		}
		return client.SendCode(ctx, msg)
	case "dev":
		// 本地联调：不真实发送（调用方会把台账标记为已受理）
		return "dev", nil
	case "", "disabled":
		return "", &ports.SMSError{Code: "sms_disabled", Message: "短信通道未开通"}
	default:
		return "", &ports.SMSError{Code: "sms_provider_unsupported", Message: "不支持的短信供应商: " + provider}
	}
}

// tencentClient 按配置指纹复用客户端；配置变更时重建（热生效）。
func (r *Router) tencentClient(cfg TencentConfig) (*Tencent, error) {
	fp := fingerprint(cfg)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tencent != nil && r.fingerprint == fp {
		return r.tencent, nil
	}
	client, err := NewTencent(cfg)
	if err != nil {
		return nil, err
	}
	r.tencent = client
	r.fingerprint = fp
	return client, nil
}

// value 读取配置（空/缺失回退默认值）。
func (r *Router) value(ctx context.Context, key, def string) string {
	if r.src == nil {
		return def
	}
	v, err := r.src.Get(ctx, 1, key)
	if err != nil {
		return def
	}
	if strings.TrimSpace(v) == "" {
		return def
	}
	return strings.TrimSpace(v)
}

func fingerprint(cfg TencentConfig) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		cfg.SecretID, cfg.SecretKey, cfg.SdkAppID, cfg.SignName,
		cfg.TemplateID, cfg.Region, cfg.Endpoint,
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

var _ ports.SMS = (*Router)(nil)
