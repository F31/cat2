// Package ocr 腾讯云身份证 OCR 适配器（TC3-HMAC-SHA256，不依赖官方 SDK）。
package ocr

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
	"strconv"
	"strings"
	"time"

	"catcube/internal/ports"
)

// TencentConfig 腾讯云 OCR 配置。
// LicenseOptions 营业执照识别的可选参数（官方 BizLicenseOCR 入参）。
type LicenseOptions struct {
	CopyWarn            bool // EnableCopyWarn
	PeriodComplete      bool // EnablePeriodComplete
	BusinessCertificate bool // EnableBusinessCertificate
}

type TencentConfig struct {
	SecretID  string
	SecretKey string
	Region    string
	Endpoint  string
	HTTP      *http.Client
	License   LicenseOptions
}

type Tencent struct {
	cfg  TencentConfig
	http *http.Client
	now  func() time.Time
}

func NewTencent(cfg TencentConfig) (*Tencent, error) {
	cfg.SecretID = strings.TrimSpace(cfg.SecretID)
	cfg.SecretKey = strings.TrimSpace(cfg.SecretKey)
	cfg.Region = strings.TrimSpace(cfg.Region)
	if cfg.SecretID == "" || cfg.SecretKey == "" {
		return nil, fmt.Errorf("ocr tencent: 缺少 SecretID/SecretKey")
	}
	if cfg.Region == "" {
		cfg.Region = "ap-beijing"
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://ocr.tencentcloudapi.com"
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 4 * time.Second}
	}
	return &Tencent{cfg: cfg, http: cfg.HTTP, now: time.Now}, nil
}

type idCardRequest struct {
	ImageBase64 string `json:"ImageBase64"`
	CardSide    string `json:"CardSide,omitempty"`
}

type idCardResponse struct {
	Response struct {
		Name         string `json:"Name"`
		Sex          string `json:"Sex"`
		Nation       string `json:"Nation"`
		Birth        string `json:"Birth"`
		Address      string `json:"Address"`
		IDNum        string `json:"IdNum"`
		Authority    string `json:"Authority"`
		ValidDate    string `json:"ValidDate"`
		AdvancedInfo string `json:"AdvancedInfo"`
		RequestID    string `json:"RequestId"`
		Error        *struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		} `json:"Error"`
	} `json:"Response"`
}

// Recognize 实现 ports.OCR；仅支持身份证正面（CardSide=FRONT）。
func (t *Tencent) Recognize(ctx context.Context, req ports.OCRRequest) (ports.OCRResult, error) {
	// V2.6：Purpose=license 支持 ImageUrl 或 Base64，需在身份证校验之前分发
	if strings.EqualFold(strings.TrimSpace(req.Purpose), "license") {
		if strings.TrimSpace(req.ImageBase64) == "" && strings.TrimSpace(req.ImageURL) == "" {
			return ports.OCRResult{}, fmt.Errorf("ocr tencent: 缺少图片内容")
		}
		return t.recognizeLicense(ctx, req)
	}
	if strings.TrimSpace(req.ImageBase64) == "" {
		return ports.OCRResult{}, fmt.Errorf("ocr tencent: 缺少图片内容")
	}

	side := strings.ToUpper(strings.TrimSpace(req.CardSide))
	if side == "" {
		side = "FRONT"
	}
	payload, err := json.Marshal(idCardRequest{ImageBase64: req.ImageBase64, CardSide: side})
	if err != nil {
		return ports.OCRResult{}, err
	}
	u, err := url.Parse(t.cfg.Endpoint)
	if err != nil {
		return ports.OCRResult{}, fmt.Errorf("ocr tencent: 非法 Endpoint: %w", err)
	}
	ts := t.now().Unix()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.cfg.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return ports.OCRResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("Host", u.Host)
	httpReq.Header.Set("X-TC-Action", "IDCardOCR")
	httpReq.Header.Set("X-TC-Version", "2018-11-19")
	httpReq.Header.Set("X-TC-Timestamp", fmt.Sprintf("%d", ts))
	httpReq.Header.Set("X-TC-Region", t.cfg.Region)
	httpReq.Header.Set("Authorization", t.authorization(payload, ts, u.Host))

	resp, err := t.http.Do(httpReq)
	if err != nil {
		return ports.OCRResult{}, fmt.Errorf("ocr tencent: 网络错误: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	if err != nil {
		return ports.OCRResult{}, err
	}
	var out idCardResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return ports.OCRResult{}, fmt.Errorf("ocr tencent: 响应解析失败: %w", err)
	}
	if out.Response.Error != nil {
		return ports.OCRResult{}, fmt.Errorf("ocr tencent: %s %s", out.Response.Error.Code, out.Response.Error.Message)
	}
	fields := map[string]string{
		"name":       strings.TrimSpace(out.Response.Name),
		"id_card_no": strings.ToUpper(strings.TrimSpace(out.Response.IDNum)),
	}
	if out.Response.Address != "" {
		fields["address"] = out.Response.Address
	}
	if out.Response.ValidDate != "" {
		fields["valid_date"] = out.Response.ValidDate
	}
	quality := "pass"
	if warns := parseWarnings(out.Response.AdvancedInfo); len(warns) > 0 {
		quality = "warn"
		fields["warnings"] = strings.Join(warns, ";")
	}
	fields["quality"] = quality
	return ports.OCRResult{Text: out.Response.Address, Fields: fields}, nil
}

func parseWarnings(advanced string) []string {
	if strings.TrimSpace(advanced) == "" {
		return nil
	}
	var v struct {
		WarnInfos []struct {
			Code string `json:"Code"`
			Msg  string `json:"Msg"`
		} `json:"WarnInfos"`
	}
	if json.Unmarshal([]byte(advanced), &v) != nil {
		return nil
	}
	out := make([]string, 0, len(v.WarnInfos))
	for _, w := range v.WarnInfos {
		if w.Msg != "" {
			out = append(out, w.Msg)
		} else if w.Code != "" {
			out = append(out, w.Code)
		}
	}
	return out
}

func (t *Tencent) authorization(payload []byte, ts int64, host string) string {
	const (
		service         = "ocr"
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

// bizLicenseRequest 腾讯云营业执照识别请求（BizLicenseOCR，Version 2018-11-19）。
type bizLicenseRequest struct {
	ImageBase64               string `json:"ImageBase64,omitempty"`
	ImageURL                  string `json:"ImageUrl,omitempty"`
	EnableCopyWarn            bool   `json:"EnableCopyWarn,omitempty"`
	EnablePeriodComplete      bool   `json:"EnablePeriodComplete,omitempty"`
	EnableBusinessCertificate bool   `json:"EnableBusinessCertificate,omitempty"`
}

// bizLicenseResponse 输出字段按官方文档（2018-11-19）。
type bizLicenseResponse struct {
	Response struct {
		RegNum                string   `json:"RegNum"`
		Name                  string   `json:"Name"`
		Capital               string   `json:"Capital"`
		Person                string   `json:"Person"`
		Address               string   `json:"Address"`
		Business              string   `json:"Business"`
		Type                  string   `json:"Type"`
		Period                string   `json:"Period"`
		ComposingForm         string   `json:"ComposingForm"`
		SetDate               string   `json:"SetDate"`
		RegistrationDate      string   `json:"RegistrationDate"`
		RegistrationAuthority string   `json:"RegistrationAuthority"`
		Title                 string   `json:"Title"`
		SerialNumber          string   `json:"SerialNumber"`
		Important             string   `json:"Important"`
		IsDuplication         int      `json:"IsDuplication"`
		Angle                 float64  `json:"Angle"`
		Seal                  bool     `json:"Seal"`
		QRCode                bool     `json:"QRCode"`
		NationalEmblem        bool     `json:"NationalEmblem"`
		Electronic            bool     `json:"Electronic"`
		RecognizeWarnCode     []int    `json:"RecognizeWarnCode"`
		RecognizeWarnMsg      []string `json:"RecognizeWarnMsg"`
		RequestID             string   `json:"RequestId"`
		Error                 *struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		} `json:"Error"`
	} `json:"Response"`
}

// recognizeLicense 营业执照识别：统一返回驼峰之外的稳定字段名，供审核页展示与人工比对。
func (t *Tencent) recognizeLicense(ctx context.Context, req ports.OCRRequest) (ports.OCRResult, error) {
	payload, err := json.Marshal(bizLicenseRequest{
		ImageBase64: func() string {
			if strings.TrimSpace(req.ImageURL) != "" {
				return ""
			}
			return req.ImageBase64
		}(),
		ImageURL:                  strings.TrimSpace(req.ImageURL),
		EnableCopyWarn:            t.cfg.License.CopyWarn,
		EnablePeriodComplete:      t.cfg.License.PeriodComplete,
		EnableBusinessCertificate: t.cfg.License.BusinessCertificate,
	})
	if err != nil {
		return ports.OCRResult{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.cfg.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return ports.OCRResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("X-TC-Action", "BizLicenseOCR")
	httpReq.Header.Set("X-TC-Version", "2018-11-19")
	httpReq.Header.Set("X-TC-Region", t.cfg.Region)
	ts := t.now().Unix()
	httpReq.Header.Set("Authorization", t.authorization(payload, ts, httpReq.URL.Host))
	httpReq.Header.Set("X-TC-Timestamp", strconv.FormatInt(ts, 10))
	resp, err := t.http.Do(httpReq)
	if err != nil {
		return ports.OCRResult{}, fmt.Errorf("ocr tencent: 请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out bizLicenseResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return ports.OCRResult{}, fmt.Errorf("ocr tencent: 响应解析失败")
	}
	r := out.Response
	if r.Error != nil && r.Error.Code != "" {
		return ports.OCRResult{}, fmt.Errorf("ocr tencent: %s", r.Error.Message)
	}
	fields := map[string]string{
		"org_name":     strings.TrimSpace(r.Name),
		"credit_code":  strings.ToUpper(strings.TrimSpace(r.RegNum)),
		"legal_person": strings.TrimSpace(r.Person),
	}
	add := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			fields[k] = strings.TrimSpace(v)
		}
	}
	add("capital", r.Capital)
	add("address", r.Address)
	add("business", r.Business)
	add("org_type", r.Type)
	add("period", r.Period)
	add("composing_form", r.ComposingForm)
	add("set_date", r.SetDate)
	add("registration_date", r.RegistrationDate)
	add("registration_authority", r.RegistrationAuthority)
	add("title", r.Title)
	add("serial_number", r.SerialNumber)
	add("important", r.Important)
	if r.IsDuplication == 1 {
		fields["is_duplication"] = "1"
	}
	if r.Angle != 0 {
		fields["angle"] = fmt.Sprintf("%.2f", r.Angle)
	}
	for k, v := range map[string]bool{
		"seal": r.Seal, "qrcode": r.QRCode, "national_emblem": r.NationalEmblem, "electronic": r.Electronic,
	} {
		if v {
			fields[k] = "true"
		}
	}
	if len(r.RecognizeWarnCode) > 0 {
		codes := make([]string, 0, len(r.RecognizeWarnCode))
		for _, c := range r.RecognizeWarnCode {
			codes = append(codes, strconv.Itoa(c))
		}
		fields["warn_codes"] = strings.Join(codes, ",")
		fields["quality"] = "warn"
	} else {
		fields["quality"] = "pass"
	}
	if len(r.RecognizeWarnMsg) > 0 {
		fields["warnings"] = strings.Join(r.RecognizeWarnMsg, ";")
	}
	return ports.OCRResult{Text: strings.TrimSpace(r.Name), Fields: fields}, nil
}
