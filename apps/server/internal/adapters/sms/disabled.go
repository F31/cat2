package sms

import (
	"context"

	"catcube/internal/ports"
)

// Disabled 短信通道未开通（生产显式配置 disabled 时使用）：
// 发送始终失败且不可重试，调用方应提示改用微信手机号登录。
type Disabled struct{}

// SendCode 实现 ports.SMS。
func (Disabled) SendCode(context.Context, ports.SMSCode) (string, error) {
	return "", &ports.SMSError{Code: "sms_disabled", Message: "短信通道未开通"}
}
