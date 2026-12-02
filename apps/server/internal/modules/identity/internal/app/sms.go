package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"catcube/internal/kernel/obs"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/modules/identity/internal/domain"
	"catcube/internal/ports"
)

// SMSSendTimeout 同步发送超时（OTP 不能拖住登录接口）。
const SMSSendTimeout = 2 * time.Second

// 短信配置键（后台「系统设置 → 短信网关」热配置）。
const (
	keySMSTemplate   = "sms.template.login"
	keySMSParams     = "sms.template.params"
	keySMSDailyPhone = "sms.daily_limit.phone"
	keySMSDailyIP    = "sms.daily_limit.ip"
)

// 默认值（配置缺失时兜底；与 ops 模块 SettingsSchema 保持一致）。
const (
	defaultSMSParams     = "code,ttl"
	defaultSMSDailyPhone = 10
	defaultSMSDailyIP    = 20
)

// TestSMSResult 后台测试发送结果。
type TestSMSResult struct {
	Sent       bool
	ProviderID string
	TemplateID string
	Note       string
}

// SendTestSMS 后台测试短信通道（真实调用供应商，不落库、不生成可用于登录的验证码）。
func (s *Service) SendTestSMS(ctx context.Context, phone string) (TestSMSResult, error) {
	if !domain.ValidPhone(phone) {
		return TestSMSResult{}, domain.ErrPhoneRequired
	}
	if s.sms == nil || s.DevSMSCode != "" {
		return TestSMSResult{Sent: false, Note: "开发态固定验证码模式，未实际调用短信通道"}, nil
	}
	params, err := s.smsParamsFor(s.smsParamKeys(ctx), randomCode())
	if err != nil {
		return TestSMSResult{}, err
	}
	template := s.smsSetting(ctx, keySMSTemplate, "")
	sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	providerID, err := s.sms.SendCode(sendCtx, ports.SMSCode{
		Phone: phone, Params: params, Scene: "admin_test", TemplateID: template,
		SessionContext: "admin_test",
	})
	if err != nil {
		var se *ports.SMSError
		if errors.As(err, &se) {
			return TestSMSResult{}, fmt.Errorf("%s: %s", se.Code, se.Message)
		}
		return TestSMSResult{}, err
	}
	return TestSMSResult{Sent: true, ProviderID: providerID, TemplateID: template}, nil
}

// RequestSMSCode 发送登录验证码（同号 60s 去重、每日限额、先落库再发送）。
func (s *Service) RequestSMSCode(ctx context.Context, phone, ip string) error {
	return s.requestSMSCode(ctx, phone, "login", ip)
}

// requestSMSCode 生成验证码 → 同事务落库（码 + 台账）→ 同步发送 → 失败退避重试。
func (s *Service) requestSMSCode(ctx context.Context, phone, scene, ip string) error {
	if !domain.ValidPhone(phone) {
		return domain.ErrPhoneRequired
	}
	hmac := sensitive.BlindIndex(s.blindKey, phone)

	// 去重：窗口内已发过（含待发/重试中）不再重复发送，避免重复计费与刷接口。
	if _, sent, err := s.repo.RecentSMSSent(ctx, hmac, scene, domain.SMSResendWindow); err != nil {
		return err
	} else if sent {
		return domain.ErrSMSTooFrequent
	}
	// 限频：单号码与单 IP 的当日上限（后台可配）。
	phoneN, ipN, err := s.repo.CountSMSToday(ctx, hmac, ip)
	if err != nil {
		return err
	}
	phoneLimit := s.smsSettingInt(ctx, keySMSDailyPhone, defaultSMSDailyPhone)
	ipLimit := s.smsSettingInt(ctx, keySMSDailyIP, defaultSMSDailyIP)
	if phoneLimit > 0 && phoneN >= phoneLimit {
		return domain.ErrSMSQuotaExceeded
	}
	if ipLimit > 0 && ipN >= ipLimit {
		return domain.ErrSMSQuotaExceeded
	}

	code := s.DevSMSCode
	if code == "" {
		code = randomCode()
	}
	template := s.smsSetting(ctx, keySMSTemplate, "")
	msgID, err := s.repo.CreateSMSCodeAndMessage(ctx, hmac, codeHash(hmac, code), s.encryptPhone(phone),
		SMSCodeTTL, scene, template, ip)
	if err != nil {
		return err
	}
	return s.deliver(ctx, msgID, phone, code, scene, template, s.smsParamKeys(ctx), 0)
}

// deliver 调用短信通道并回写台账；可重试错误进入退避队列，业务错误直接死信。
func (s *Service) deliver(ctx context.Context, msgID int64, phone, code, scene, templateID string,
	paramKeys []string, attempts int) error {
	// 开发态固定验证码：不发送，台账置已受理避免反复补偿。
	if s.sms == nil || s.DevSMSCode != "" {
		slog.Info("sms 未启用在途发送（开发态）", "msg", msgID, "scene", scene)
		s.markResult(ctx, msgID, domain.SMSStatusAccepted, "", "", time.Time{})
		return nil
	}
	params, err := s.smsParamsFor(paramKeys, code)
	if err != nil {
		s.markResult(ctx, msgID, domain.SMSStatusDead, "", "template_params_invalid", time.Time{})
		obs.Default().Inc("catcube_sms_dead_total")
		return fmt.Errorf("%w: %v", domain.ErrSMSUpstream, err)
	}
	sendCtx, cancel := context.WithTimeout(ctx, SMSSendTimeout)
	defer cancel()
	providerID, err := s.sms.SendCode(sendCtx, ports.SMSCode{
		Phone: phone, Params: params, Scene: scene, TemplateID: templateID,
		SessionContext: fmt.Sprintf("%s:%d", scene, msgID),
	})
	if err == nil {
		obs.Default().Inc("catcube_sms_sent_total")
		return s.repo.MarkSMSResult(ctx, msgID, domain.SMSStatusAccepted, providerID, "", time.Time{})
	}

	obs.Default().Inc("catcube_sms_failed_total")
	code2, retryable := smsErrorCode(err)
	switch {
	case smsConfigError(code2):
		// 通道未开通/配置不全：属配置问题，不告警、不重试，避免后台反复刷死信告警
		s.markResult(ctx, msgID, domain.SMSStatusDead, "", code2, time.Time{})
		slog.Warn("sms 通道未就绪，验证码未发送", "msg", msgID, "code", code2)
	case retryable && attempts < domain.SMSRetryMax:
		obs.Default().Inc("catcube_sms_retry_total")
		next := time.Now().Add(domain.SMSRetryDelay(attempts + 1))
		s.markResult(ctx, msgID, domain.SMSStatusRetrying, "", code2, next)
	default:
		s.markResult(ctx, msgID, domain.SMSStatusDead, "", code2, time.Time{})
		obs.Default().Inc("catcube_sms_dead_total")
		obs.Default().Alert("sms_send_dead", fmt.Sprintf("短信发送失败进死信: scene=%s code=%s", scene, code2))
	}
	return fmt.Errorf("%w: %v", domain.ErrSMSUpstream, err)
}

// smsConfigError 通道未开通/配置错误（非业务发送失败，不应告警）。
func smsConfigError(code string) bool {
	switch code {
	case "sms_disabled", "sms_config_invalid", "sms_provider_unsupported":
		return true
	}
	return false
}

// DispatchDueSMS 补偿任务：重发待发/待重试短信（验证码在重发时轮换，避免明文落库）。
func (s *Service) DispatchDueSMS(ctx context.Context) error {
	if s.sms == nil || s.DevSMSCode != "" {
		return nil
	}
	msgs, err := s.repo.ListDueSMS(ctx, 50)
	if err != nil {
		return err
	}
	for _, m := range msgs {
		if m.Attempts > domain.SMSRetryMax {
			s.markResult(ctx, m.ID, domain.SMSStatusDead, "", "retry_exhausted", time.Time{})
			obs.Default().Inc("catcube_sms_dead_total")
			continue
		}
		phone, err := s.decryptPhone(m.PhoneEnc)
		if err != nil || phone == "" {
			s.markResult(ctx, m.ID, domain.SMSStatusDead, "", "phone_unavailable", time.Time{})
			obs.Default().Inc("catcube_sms_dead_total")
			continue
		}
		code := randomCode()
		if err := s.repo.RefreshSMSCode(ctx, m.PhoneHMAC, codeHash(m.PhoneHMAC, code), m.Scene, SMSCodeTTL); err != nil {
			s.markResult(ctx, m.ID, domain.SMSStatusRetrying, "", "refresh_code_failed",
				time.Now().Add(domain.SMSRetryDelay(m.Attempts)))
			continue
		}
		template := m.TemplateID
		if strings.TrimSpace(template) == "" {
			template = s.smsSetting(ctx, keySMSTemplate, "")
		}
		_ = s.deliver(ctx, m.ID, phone, code, m.Scene, template, s.smsParamKeys(ctx), m.Attempts)
	}
	return nil
}

// markResult 回写台账并记录错误（失败不再静默，便于定位发送状态卡住的问题）。
func (s *Service) markResult(ctx context.Context, msgID int64, status int16, providerMsg, errCode string, nextRetry time.Time) {
	if err := s.repo.MarkSMSResult(ctx, msgID, status, providerMsg, errCode, nextRetry); err != nil {
		slog.Error("sms 台账回写失败", "msg", msgID, "status", status, "err", err)
	}
}

// smsParamKeys 模板块变量顺序（默认 code,ttl）。
func (s *Service) smsParamKeys(ctx context.Context) []string {
	raw := s.smsSetting(ctx, keySMSParams, defaultSMSParams)
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return []string{"code", "ttl"}
	}
	return out
}

// smsParamsFor 按模板变量顺序组装参数值（code=验证码，ttl=有效期分钟）。
func (s *Service) smsParamsFor(keys []string, code string) ([]string, error) {
	if len(keys) == 0 {
		keys = []string{"code"}
	}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		switch k {
		case "code":
			out = append(out, code)
		case "ttl":
			out = append(out, strconv.Itoa(int(SMSCodeTTL.Minutes())))
		default:
			return nil, fmt.Errorf("identity: 未知短信模板变量 %q（仅支持 code/ttl）", k)
		}
	}
	return out, nil
}

// smsSetting 读取短信配置（空/缺失回退默认值；热生效）。
func (s *Service) smsSetting(ctx context.Context, key, def string) string {
	if s.settings == nil {
		return def
	}
	v, err := s.settings.Get(ctx, 1, key)
	if err != nil {
		return def
	}
	if strings.TrimSpace(v) == "" {
		return def
	}
	return strings.TrimSpace(v)
}

// smsSettingInt 读取整数配置（缺失/非法/负数回退默认值）。
func (s *Service) smsSettingInt(ctx context.Context, key string, def int) int {
	if s.settings == nil {
		return def
	}
	v, err := s.settings.Int(ctx, 1, key)
	if err != nil || v < 0 {
		return def
	}
	return int(v)
}

// smsErrorCode 提取供应商错误码与可重试标记。
func smsErrorCode(err error) (string, bool) {
	var se *ports.SMSError
	if errors.As(err, &se) {
		return se.Code, se.Retryable
	}
	return "sms_unknown", false
}

// encryptPhone 保存补偿重发所需的手机号密文（开发态无密钥时退化为明文，仅限本地）。
func (s *Service) encryptPhone(phone string) []byte {
	if s.enc == nil {
		return []byte(phone)
	}
	enc, err := s.enc.Encrypt([]byte(phone))
	if err != nil {
		return nil
	}
	return enc
}

// decryptPhone 解密台账中的手机号密文。
func (s *Service) decryptPhone(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("identity: 手机号密文为空")
	}
	if s.enc == nil {
		return string(raw), nil
	}
	plain, err := s.enc.Decrypt(raw)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
