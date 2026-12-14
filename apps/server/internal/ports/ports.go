// Package ports 能力端口（仅接口）。业务代码只依赖端口，不依赖适配器实现。
// 每个端口带契约测试套件（suite），同一套测试跑在每个适配器上。
package ports

import (
	"context"
	"errors"
	"io"
	"time"
)

// Cache 缓存端口（S0 进程内，S1 Redis）。
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

// Queue 任务队列端口（一期 PG 任务表，二期可换 NATS/RabbitMQ）。
type Queue interface {
	Enqueue(ctx context.Context, topic string, payload []byte) error
	Dequeue(ctx context.Context, topic string, limit int) ([][]byte, error)
}

// Search 检索端口（一期 PG pg_trgm，可换 Meilisearch/ES）。
type Search interface {
	Index(ctx context.Context, docType string, id string, doc map[string]any) error
	Delete(ctx context.Context, docType string, id string) error
	Query(ctx context.Context, docType string, q string, limit int) ([]string, error)
}

// Storage 对象存储端口。
type Storage interface {
	// PresignUpload 生成直传预签名 URL。
	PresignUpload(ctx context.Context, bucket, objectKey, mime string, ttl time.Duration) (string, error)
	// URL 访问地址（可带规格，如缩略图）。
	URL(ctx context.Context, bucket, objectKey, spec string) (string, error)
	Put(ctx context.Context, bucket, objectKey string, r io.Reader) error
	// Open 读取对象（本地回退/导出下载兜底；远端实现可返回错误并改用 URL）。
	Open(ctx context.Context, bucket, objectKey string) (io.ReadCloser, error)
	Delete(ctx context.Context, bucket, objectKey string) error
}

// ObjectInfo 对象元信息（直传后的尺寸/类型兜底校验）。
type ObjectInfo struct {
	Size        int64
	ContentType string
}

// ObjectStatter 可选能力：读取对象元信息。
// 预签名 PUT 无法在签名里约束 Content-Length，所以直传完成后要再核一次尺寸与类型；
// 实现方按能力提供（本地目录/OSS/COS），调用方用类型断言，拿不到就跳过校验。
type ObjectStatter interface {
	StatObject(ctx context.Context, bucket, objectKey string) (ObjectInfo, error)
}

// PostPolicy 表单直传凭证（POST Object）：字段随 multipart 表单一起提交。
// 与预签名 PUT 的区别是 policy 里可用 content-length-range 约束大小，从存储层拦截超大对象。
type PostPolicy struct {
	URL    string
	Fields map[string]string
}

// PostPolicyProvider 可选能力：生成受限的表单直传凭证（OSS/COS 支持）。
// 不支持该能力的存储（如本地目录）应让调用方回落到服务端上传，而不是发无约束的 PUT 地址。
type PostPolicyProvider interface {
	PostPolicy(ctx context.Context, bucket, objectKey, mime string, maxSize int64, ttl time.Duration) (PostPolicy, error)
}

// StorageStatus 存储连接与配置摘要（后台监控用，不含密钥）。
type StorageStatus struct {
	Provider   string    `json:"provider"` // local/oss/cos
	Bucket     string    `json:"bucket,omitempty"`
	Region     string    `json:"region,omitempty"`
	Root       string    `json:"root,omitempty"`
	Connected  bool      `json:"connected"`
	Configured bool      `json:"configured"`
	Message    string    `json:"message,omitempty"`
	LatencyMS  int64     `json:"latency_ms"`
	CheckedAt  time.Time `json:"checked_at"`
}

// StorageMonitor 可选能力：后台测试连接与读取当前存储状态。
type StorageMonitor interface {
	Status(ctx context.Context) StorageStatus
	Test(ctx context.Context) StorageStatus
	// IsLocal 当前是否本地目录存储（媒体访问走本站签名路由）。
	IsLocal(ctx context.Context) bool
}

// PayRequest 支付下单参数。
type PayRequest struct {
	OutTradeNo string
	AmountFen  int64
	Subject    string
	OpenID     string
}

// PayPrepay 预支付结果：prepay_id 用于服务端记录；其余字段供小程序 requestPayment 直接调起。
type PayPrepay struct {
	PrepayID  string
	TimeStamp string
	NonceStr  string
	Package   string
	SignType  string
	PaySign   string
}

// 退款结果状态（供应商无关）。
const (
	RefundStatusProcessing = "PROCESSING"
	RefundStatusSuccess    = "SUCCESS"
	RefundStatusFailed     = "FAILED"
)

// BillRecord 渠道交易账单中的一笔记录（金额单位：分；仅保留成功交易）。
type BillRecord struct {
	OutTradeNo     string
	TransactionID  string
	TradeState     string
	OrderAmountFen int64
	RefundFen      int64
}

// Pay 支付端口（微信）。
type Pay interface {
	Prepay(ctx context.Context, req PayRequest) (PayPrepay, error)
	// VerifyNotify 回调验签；返回 out_trade_no 与支付金额。
	VerifyNotify(ctx context.Context, headers map[string]string, body []byte) (outTradeNo string, amountFen int64, err error)
	// Refund 申请退款；返回供应商退款单号（受理成功不等于到账，需 QueryRefund 确认）。
	Refund(ctx context.Context, outTradeNo, refundNo string, amountFen, totalFen int64) (providerRefundID string, err error)
	// QueryRefund 查询退款最终状态（PROCESSING/SUCCESS/FAILED）。
	QueryRefund(ctx context.Context, refundNo string) (status string, providerRefundID string, err error)
	// TradeBill 下载指定日期（北京时间 YYYY-MM-DD）的交易账单用于对账。
	// 未接入真实支付通道的实现返回错误。
	TradeBill(ctx context.Context, billDate string) ([]BillRecord, error)
}

// ModerationRequest 内容检测请求。
type ModerationRequest struct {
	SubjectType string // content / image / audio / video
	Text        string
	ImageIDs    []string
	MediaURL    string // 图片/音视频公网可访问地址（media_check_async 使用）
}

// ModerationResult 检测结果。
type ModerationResult struct {
	Pass    bool
	Labels  []string
	Async   bool   // 异步检测（回调前内容保持「审核中」）
	TraceID string // 异步检测任务号（media_check_async）
}

// Moderation 内容安全端口（谁都不直接调微信接口）。
type Moderation interface {
	CheckText(ctx context.Context, req ModerationRequest) (ModerationResult, error)
	CheckMedia(ctx context.Context, req ModerationRequest) (ModerationResult, error)
}

// Notify 触达端口（订阅消息/短信）。
type Notify interface {
	SendSubscribeMessage(ctx context.Context, openID, templateID string, data map[string]string) error
	SendSMS(ctx context.Context, phone, templateID string, data map[string]string) error
}

// SMSCode 验证码短信（场景：login/rebind/notice）。
type SMSCode struct {
	Phone          string   // 国内 11 位或 E.164
	Params         []string // 模板变量，按模板占位符顺序（如 {1}=验证码、{2}=有效期分钟）
	Scene          string
	TemplateID     string
	SessionContext string // 透传追踪（供应商原样返回）
}

// SMSError 短信供应商错误；Retryable 决定是否进入重试队列。
type SMSError struct {
	Code      string
	Message   string
	Retryable bool
}

func (e *SMSError) Error() string {
	if e.Message != "" {
		return "sms: " + e.Code + " " + e.Message
	}
	return "sms: " + e.Code
}

// SMS 短信发送端口（验证码/通知；供应商协议由适配器实现）。
type SMS interface {
	// SendCode 发送验证码短信，返回供应商流水号（用于对账/排障）。
	// 业务失败返回 *SMSError；网络/上游瞬时错误应标记 Retryable。
	SendCode(ctx context.Context, msg SMSCode) (providerID string, err error)
}

// Realtime 实时推送端口（二期 WebSocket；一期 Noop）。
type Realtime interface {
	Push(ctx context.Context, userID int64, event string, payload []byte) error
}

// WeChatAuth 微信登录端口。
type WeChatAuth interface {
	// Code2Session code 换 openid 与 session_key（session_key 只在服务端短期使用，不下发不入日志）。
	Code2Session(ctx context.Context, code string) (openID, sessionKey string, err error)
	// GetPhoneNumber 解密手机号。
	GetPhoneNumber(ctx context.Context, sessionKey, encryptedData, iv string) (string, error)
}

// MiniProgramCoder 微信小程序码生成端口（scene 建议≤32字符）。
type MiniProgramCoder interface {
	MiniProgramCode(ctx context.Context, page, scene string) ([]byte, error)
}

// RealnameVerify 实名二要素核验端口（真实姓名 + 身份证号，接第三方接口；
// 不上传证件照；人脸核身高风险时触发，由实现方在内部编排）。
type RealnameVerify interface {
	// Verify 返回二要素是否一致。err 表示调用失败（区别于「不一致」）。
	Verify(ctx context.Context, name, idCardNo string) (matched bool, err error)
}

// LLM 大模型端口（p5 实现，接口先行）。
type LLM interface {
	Complete(ctx context.Context, prompt string, schema map[string]any) ([]byte, error)
	Embed(ctx context.Context, text string) ([]float32, error)
}

// OCRRequest 文字识别请求。
type OCRRequest struct {
	ImageURL    string // 图片地址（可选；与 ImageBase64 二选一）
	ImageBase64 string // 图片 Base64（不落日志）
	CardSide    string // FRONT/BACK（身份证）
	Purpose     string // 用途：cert/qualification/invoice
}

// OCRResult 识别结果。
type OCRResult struct {
	Text   string            `json:"text"`
	Fields map[string]string `json:"fields,omitempty"` // 结构化字段（如姓名/证件号/企业名）
}

// OCR 文字识别端口（p5 §1.2；一期可不用，接口先行）。
type OCR interface {
	Recognize(ctx context.Context, req OCRRequest) (OCRResult, error)
}

// ErrOCRDisabled OCR 未启用（调用方应静默跳过预检）。
var ErrOCRDisabled = errors.New("ocr: 未启用")

// ASRRequest 语音识别请求。
type ASRRequest struct {
	VoiceURL string // 语音地址（预签名 URL）
	Format   string // mp3/wav/...
}

// ASR 语音识别端口（一句话入驻的语音输入）。
type ASR interface {
	Transcribe(ctx context.Context, req ASRRequest) (string, error)
}
