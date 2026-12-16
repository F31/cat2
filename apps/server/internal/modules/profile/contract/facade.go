// Package contract profile 对外契约：名片、画像完成度、组织摘要。
package contract

import (
	"context"
	"time"
)

// Card 名片对外只读 DTO（不含证件号；联系方式仅公开名片分享所需的手机号）。
type Card struct {
	UserID           int64    `json:"user_id,string"`
	SubjectTypeCode  string   `json:"subject_type_code,omitempty"`
	OrgTypeCode      string   `json:"org_type_code,omitempty"`
	IdentityType     int16    `json:"identity_type"` // 1个人/2组织
	Name             string   `json:"name"`
	AvatarFileID     int64    `json:"avatar_file_id,string,omitempty"`
	RegionCode       string   `json:"region_code,omitempty"`
	IndustryCodes    []string `json:"industry_codes,omitempty"`
	NeedCodes        []string `json:"need_codes,omitempty"`
	OfferCodes       []string `json:"offer_codes,omitempty"`
	AdvantageField   string   `json:"advantage_field,omitempty"`
	Background       string   `json:"background,omitempty"`
	TargetCustomers  string   `json:"target_customers,omitempty"`
	TargetChannels   string   `json:"target_channels,omitempty"`
	CoreStrength     string   `json:"core_strength,omitempty"`
	OrgHonor         string   `json:"org_honor,omitempty"`
	OrgDelivery      string   `json:"org_delivery,omitempty"`
	Company          string   `json:"company,omitempty"`
	JobTitle         string   `json:"job_title,omitempty"`
	Association      string   `json:"association,omitempty"`
	IdentityTag      string   `json:"identity_tag,omitempty"`
	Intro            string   `json:"intro,omitempty"`
	ProfileTier      int16    `json:"profile_tier"`
	ContactPhone     string   `json:"contact_phone,omitempty"`     // 名片分享展示用；仅 PublicCard 填充
	HasContact       bool     `json:"has_contact"`                 // 是否已配置联系方式（明文永不下发）
	RealnameRequired bool     `json:"realname_required,omitempty"` // 姓名变更后需重新实名
	// 身份变更审核状态（个人/组织切换需后台审核）
	PendingIdentityType   int16  `json:"pending_identity_type,omitempty"`
	PendingIdentityStatus int16  `json:"pending_identity_status,omitempty"`
	PendingIdentityReason string `json:"pending_identity_reason,omitempty"`
	// 认证企业改名审核状态（审核期间名片继续用旧名）
	PendingNameStatus int16  `json:"pending_name_status,omitempty"`
	PendingName       string `json:"pending_name,omitempty"`
	// VisibilitySettings 字段级对外展示开关（编辑页读取 + BFF/广场展示权限）
	VisibilitySettings map[string]bool `json:"visibility_settings,omitempty"`
}

// IdentityChange 个人/组织身份变更申请。
type IdentityChange struct {
	ID       int64  `json:"id,string"`
	UserID   int64  `json:"user_id,string"`
	UserName string `json:"user_name,omitempty"`
	FromType int16  `json:"from_type"`
	ToType   int16  `json:"to_type"`
	Status   int16  `json:"status"`
	Reason   string `json:"reason,omitempty"`
	// Kind identity=身份切换；org_name=认证企业改名
	Kind      string    `json:"kind,omitempty"`
	ToName    string    `json:"to_name,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Onboarding 入驻申请/审核结果。
// 个人：name 必填、avatar 建议但不强制；组织：org_name + 营业执照/资质文件必填。
type Onboarding struct {
	ID             int64      `json:"id,string,omitempty"`
	UserID         int64      `json:"user_id,string"`
	IdentityType   Int16      `json:"identity_type"`
	Name           string     `json:"name,omitempty"`
	AvatarFileID   int64      `json:"avatar_file_id,string,omitempty"`
	OrgName        string     `json:"org_name,omitempty"`
	LicenseFileIDs FileIDList `json:"license_file_ids,omitempty"`
	// V2.6 类型差异化字段
	RegionCode    string   `json:"region_code,omitempty"`
	IndustryCodes []string `json:"industry_codes,omitempty"`
	NeedCodes     []string `json:"need_codes,omitempty"`
	OfferCodes    []string `json:"offer_codes,omitempty"`
	IdentityTag   string   `json:"identity_tag,omitempty"`
	OrgTypeCode   string   `json:"org_type_code,omitempty"`
	MainDelivery  string   `json:"main_delivery,omitempty"`
	Intro         string   `json:"intro,omitempty"`
	// OCR 营业执照识别结果（审核辅助，不自动通过）
	OCR map[string]string `json:"ocr,omitempty"`
	// CreditCode 用户填写的统一社会信用代码（与 OCR 结果比对）
	CreditCode   string     `json:"credit_code,omitempty"`
	Status       int16      `json:"status"` // 0待审/1通过/2驳回
	RejectReason string     `json:"reject_reason,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	ReviewedAt   *time.Time `json:"reviewed_at,omitempty"`
}

// OnboardingInput 入驻申请入参。
type OnboardingInput struct {
	IdentityType   Int16      `json:"identity_type"`
	Name           string     `json:"name"`
	AvatarFileID   FileID     `json:"avatar_file_id"`
	OrgName        string     `json:"org_name"`
	LicenseFileIDs FileIDList `json:"license_file_ids"`
	// V2.6 类型差异化字段
	RegionCode    string   `json:"region_code"`
	IndustryCodes []string `json:"industry_codes"`
	NeedCodes     []string `json:"need_codes"`
	OfferCodes    []string `json:"offer_codes"`
	IdentityTag   string   `json:"identity_tag"`
	OrgTypeCode   string   `json:"org_type_code"`
	MainDelivery  string   `json:"main_delivery"`
	Intro         string   `json:"intro"`
	CreditCode    string   `json:"credit_code"`
}

// AdminOrgInput 后台维护组织名片字段（不触碰联系方式/资质材料，避免误清空）。
type AdminOrgInput struct {
	OrgTypeCode   string   `json:"org_type_code"`
	Name          string   `json:"name"`
	RegionCode    string   `json:"region_code"`
	IndustryCodes []string `json:"industry_codes"`
	NeedCodes     []string `json:"need_codes"`
	OfferCodes    []string `json:"offer_codes"`
	CoreStrength  string   `json:"core_strength"`
	OrgHonor      string   `json:"org_honor"`
	OrgDelivery   string   `json:"org_delivery"`
	Company       string   `json:"company"`
	JobTitle      string   `json:"job_title"`
	Association   string   `json:"association"`
	IdentityTag   string   `json:"identity_tag"`
	Intro         string   `json:"intro"`
	CreditCode    string   `json:"credit_code"`
}

// Completion 画像完成度（第二层五项任一为空即未完成）。
type Completion struct {
	Complete bool     `json:"complete"`
	Missing  []string `json:"missing"`
	Tier     int16    `json:"tier"` // 1第一层 / 2第二层完整 / 3含增值画像
}

// OrgBrief 组织/个人摘要（供引用解析与展示）。
type OrgBrief struct {
	UserID   int64  `json:"user_id,string"`
	Name     string `json:"name"`
	AvatarID int64  `json:"avatar_file_id,string,omitempty"`
	Region   string `json:"region_code,omitempty"`
}

// Facade profile 对外接口。
type Facade interface {
	// CardOf 取名片（对外只读视图，敏感字段已过滤）。
	CardOf(ctx context.Context, userID int64) (Card, error)
	// ShareTokenValid 校验名片分享令牌：仅令牌有效时，游客才可看完整公开资料。
	ShareTokenValid(ctx context.Context, userID int64, token string) (bool, error)
	// SubmitOnboarding 提交入驻申请；MyOnboarding 查看最近一次申请；IsOnboarded 是否已通过。
	SubmitOnboarding(ctx context.Context, userID int64, in OnboardingInput) (Onboarding, error)
	MyOnboarding(ctx context.Context, userID int64) (Onboarding, error)
	IsOnboarded(ctx context.Context, userID int64) (bool, error)
	// CardsOfMany 批量取名片（对外只读视图），列表聚合用，避免逐条 CardOf。
	// 不存在的用户不会出现在结果中。
	CardsOfMany(ctx context.Context, userIDs []int64) (map[int64]Card, error)
	// AdminCardOf 后台取完整名片视图（不做展示过滤；仍不含联系方式/证件号明文）。
	AdminCardOf(ctx context.Context, userID int64) (Card, error)
	// AdminUpdateOrgCard 后台维护组织名片字段（跳过认证锁定，保留联系方式和资质材料）。
	AdminUpdateOrgCard(ctx context.Context, userID int64, in AdminOrgInput) (Card, error)
	// CompletionOf 取画像完成度。
	CompletionOf(ctx context.Context, userID int64) (Completion, error)
	// OrgBrief 取摘要（引用解析/展示用）。
	OrgBrief(ctx context.Context, userID int64) (OrgBrief, error)
	// ContactPhone 取联系方式明文（未配置返回空串）；会员门槛由调用方（bff）判定，本方法不自带鉴权。
	ContactPhone(ctx context.Context, userID int64) (string, error)
}
