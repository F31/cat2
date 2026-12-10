package ocr

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"catcube/internal/kernel/settings"
	"catcube/internal/ports"
)

// Dynamic 从后台配置读取 OCR 凭据，热生效；未启用时返回 ports.ErrOCRDisabled。
type Dynamic struct {
	reg  *settings.Registry
	base TencentConfig

	mu       sync.Mutex
	cachedAt time.Time
	client   *Tencent
	key      string
}

func NewDynamic(reg *settings.Registry, fallback TencentConfig) *Dynamic {
	return &Dynamic{reg: reg, base: fallback}
}

func (d *Dynamic) Recognize(ctx context.Context, req ports.OCRRequest) (ports.OCRResult, error) {
	cfg, err := d.load(ctx)
	if err != nil {
		return ports.OCRResult{}, err
	}
	if !cfg.enabled {
		return ports.OCRResult{}, ports.ErrOCRDisabled
	}
	// 营业执照识别有独立开关（与身份证预检分开控制）
	if strings.EqualFold(strings.TrimSpace(req.Purpose), "license") && !cfg.bizLicenseEnabled {
		return ports.OCRResult{}, ports.ErrOCRDisabled
	}
	if cfg.secretID == "" || cfg.secretKey == "" {
		return ports.OCRResult{}, fmt.Errorf("ocr: 未配置 SecretId/SecretKey")
	}
	d.mu.Lock()
	key := cfg.secretID + "|" + cfg.secretKey + "|" + cfg.region + "|" + cfg.endpoint + "|" + strconv.FormatBool(cfg.copyWarn) + strconv.FormatBool(cfg.periodComplete) + strconv.FormatBool(cfg.businessCertificate)
	if d.client == nil || d.key != key {
		c, cerr := NewTencent(TencentConfig{
			SecretID: cfg.secretID, SecretKey: cfg.secretKey,
			Region: cfg.region, Endpoint: cfg.endpoint,
			License: LicenseOptions{CopyWarn: cfg.copyWarn, PeriodComplete: cfg.periodComplete, BusinessCertificate: cfg.businessCertificate},
		})
		if cerr != nil {
			d.mu.Unlock()
			return ports.OCRResult{}, cerr
		}
		d.client, d.key = c, key
	}
	client := d.client
	d.mu.Unlock()
	return client.Recognize(ctx, req)
}

type ocrConfig struct {
	enabled             bool
	secretID, secretKey string
	region, endpoint    string
	copyWarn            bool
	periodComplete      bool
	businessCertificate bool
	bizLicenseEnabled   bool
}

func (d *Dynamic) load(ctx context.Context) (ocrConfig, error) {
	cfg := ocrConfig{
		secretID: d.base.SecretID, secretKey: d.base.SecretKey,
		region: d.base.Region, endpoint: d.base.Endpoint,
	}
	if d.reg == nil {
		cfg.enabled = cfg.secretID != "" && cfg.secretKey != ""
		return cfg, nil
	}
	get := func(key, fallback string) string {
		if v, err := d.reg.Get(ctx, 1, key); err == nil && v != "" {
			return v
		}
		return fallback
	}
	cfg.enabled = get("ocr.enabled", "false") == "true"
	cfg.bizLicenseEnabled = get("ocr.biz_license_enabled", "false") == "true"
	cfg.copyWarn = get("ocr.license.copy_warn", "true") == "true"
	cfg.periodComplete = get("ocr.license.period_complete", "true") == "true"
	cfg.businessCertificate = get("ocr.license.business_certificate", "false") == "true"
	cfg.secretID = get("ocr.secret_id", d.base.SecretID)
	cfg.secretKey = get("ocr.secret_key", d.base.SecretKey)
	cfg.region = get("ocr.region", d.base.Region)
	cfg.endpoint = get("ocr.endpoint", d.base.Endpoint)
	if cfg.region == "" {
		cfg.region = "ap-beijing"
	}
	if cfg.endpoint == "" {
		cfg.endpoint = "https://ocr.tencentcloudapi.com"
	}
	return cfg, nil
}
