package verify

import "catcube/internal/kernel/settings"

// Schemas 实名 OCR 接入配置（后台「系统设置 → OCR 接入」）。
var Schemas = []settings.Schema{
	{Key: "ocr.enabled", Type: settings.TypeBool, Default: "false", Description: "启用身份证 OCR 预检"},
	{Key: "ocr.provider", Type: settings.TypeString, Default: "tencent", Description: "OCR 供应商（当前支持 tencent）"},
	{Key: "ocr.console_url", Type: settings.TypeString, Default: "", Description: "腾讯云子账号快捷登录 URL（仅展示）"},
	{Key: "ocr.account", Type: settings.TypeString, Default: "", Description: "腾讯云子账号（仅展示）"},
	{Key: "ocr.secret_id", Type: settings.TypeString, Default: "", Description: "腾讯云 SecretId", Sensitive: true},
	{Key: "ocr.secret_key", Type: settings.TypeString, Default: "", Description: "腾讯云 SecretKey", Sensitive: true},
	{Key: "ocr.license.copy_warn", Type: settings.TypeBool, Default: "true", Description: "营业执照识别：返回复印件/翻拍告警码"},
	{Key: "ocr.license.period_complete", Type: settings.TypeBool, Default: "true", Description: "营业执照识别：自动拼接营业期限"},
	{Key: "ocr.license.business_certificate", Type: settings.TypeBool, Default: "false", Description: "营业执照识别：兼容非营业执照的营业类证件"},
	{Key: "ocr.biz_license_enabled", Type: settings.TypeBool, Default: "false", Description: "启用营业执照 OCR 识别（入驻审核辅助，不自动通过）"},
	{Key: "ocr.region", Type: settings.TypeString, Default: "ap-beijing", Description: "OCR 地域（ap-beijing/ap-guangzhou/ap-shanghai）"},
	{Key: "ocr.endpoint", Type: settings.TypeString, Default: "https://ocr.tencentcloudapi.com", Description: "OCR API Endpoint"},
}
