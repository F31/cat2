// Package contract verify 对外契约：认证申请、标识查询、实名能力查询。
package contract

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"catcube/internal/shared/entityref"
)

// FileIDList 文件 ID 列表：JSON 以字符串输出/接受，避免 JS Number 精度丢失（uint64 > 2^53）。
type FileIDList []int64

func (l FileIDList) MarshalJSON() ([]byte, error) {
	out := make([]string, 0, len(l))
	for _, id := range l {
		out = append(out, strconv.FormatInt(id, 10))
	}
	return json.Marshal(out)
}

func (l *FileIDList) UnmarshalJSON(data []byte) error {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return err
	}
	out := make([]int64, 0, len(raws))
	for _, raw := range raws {
		s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		out = append(out, n)
	}
	*l = out
	return nil
}

// 认证类型（PRD 8.4 五类）。
const (
	CertRealname         int16 = 1 // 实名（实时二要素，system 自动核验）
	CertPersonal         int16 = 2 // 个人（资质/专业认证）
	CertPersonEnterprise int16 = 3 // 个人企业身份（选已入驻企业 + 职务 + 任职证明，企业审）
	CertEnterprise       int16 = 4 // 企业（营业执照 + 法人身份证，平台审）
	CertInstitution      int16 = 5 // 机构（证件/批文 + 负责人证明 + 授权书，平台审）
	// CertOrgRelation 组织↔组织关系认证（理事单位/授权合作方/二级分会…）：
	// 主体组织申请人须为其管理员，关联组织必须是入驻组织并由其管理员确认；有效期可选（不填=长期）。
	CertOrgRelation int16 = 6
)

// 核对者类型。
const (
	ReviewerPlatform int16 = 1 // 平台
	ReviewerOrg      int16 = 2 // 企业/组织
)

// 归属核验状态。
const (
	AffPending  int16 = 0
	AffVerified int16 = 1
	AffRejected int16 = 2
	AffRevoked  int16 = 3
)

// 组织管理员状态。
const (
	OrgAdminPending int16 = 0
	OrgAdminActive  int16 = 1
	OrgAdminRemoved int16 = 2
)

// 认证状态。
const (
	CertPending    int16 = 0 // 待审核/核验中
	CertApproved   int16 = 1 // 已通过
	CertRejected   int16 = 2 // 已驳回/核验失败
	CertUnverified int16 = 3 // 暂不认证：仅保存个人组织信息，未向组织提交认证
)

// 标识编码。
const (
	BadgeRealname = "realname" // 实名
	BadgeVerified = "verified" // 已认证（企业/机构）
	BadgeOfficial = "official" // 猫平方官方合作认证
)

// Cert 认证申请。
type Cert struct {
	ID          int64 `json:"id,string"`
	UserID      int64 `json:"user_id,string"`
	CertType    int16 `json:"cert_type"`
	TargetOrgID int64 `json:"target_org_id,string,omitempty"`
	// TargetOrgName 目标/关联/所属组织名称（由名片解析，展示记录用）
	TargetOrgName string `json:"target_org_name,omitempty"`
	// ApplicantName 申请人名片名称（个人姓名或组织名称）
	ApplicantName string `json:"applicant_name,omitempty"`
	// AnchorOrgName 主体组织名称（组织关系认证的 extra.anchor_org_id 解析）
	AnchorOrgName   string            `json:"anchor_org_name,omitempty"`
	Status          int16             `json:"status"`
	RejectReason    string            `json:"reject_reason,omitempty"`
	MaterialFileIDs FileIDList        `json:"material_file_ids,omitempty"`
	Extra           map[string]string `json:"extra,omitempty"`
	SubmittedAt     time.Time         `json:"submitted_at"`
	ReviewedAt      *time.Time        `json:"reviewed_at,omitempty"`
}

// RealnameDetail 审核详情：仅认证审核权限可读，包含待核对的姓名/证件号。
type RealnameDetail struct {
	CertID          int64             `json:"cert_id,string"`
	UserID          int64             `json:"user_id,string"`
	RealName        string            `json:"real_name"`
	IDCardNo        string            `json:"id_card_no"`
	MaterialFileIDs FileIDList        `json:"material_file_ids,omitempty"`
	Status          int16             `json:"status"`
	SubmittedAt     time.Time         `json:"submitted_at"`
	Extra           map[string]string `json:"extra,omitempty"`
}

// RealnameInfo 后台展示用实名摘要：仅取已通过记录，证件号必须先脱敏。
type RealnameInfo struct {
	UserID       int64     `json:"user_id,string"`
	RealName     string    `json:"real_name"`
	IDCardMasked string    `json:"id_card_masked"`
	Status       int16     `json:"status"`
	SubmittedAt  time.Time `json:"submitted_at"`
}

// CertifyInput 认证申请入参（一期实名：姓名 + 身份证号 + 协议勾选）。
type CertifyInput struct {
	CertType        int16             `json:"cert_type"`
	RealName        string            `json:"real_name"`
	IDCardNo        string            `json:"id_card_no"`
	Agreed          bool              `json:"agreed"`
	TargetOrgID     int64             `json:"target_org_id,string"`
	MaterialFileIDs FileIDList        `json:"material_file_ids"`
	Extra           map[string]string `json:"extra"`
}

// Badge 标识（红框=已核验/置灰=未核验）。
type Badge struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Level int16  `json:"level"`
}

// Affiliation 个人-组织归属（一人多单位）。
type Affiliation struct {
	ID           int64      `json:"id,string"`
	UserID       int64      `json:"user_id,string"`
	UserName     string     `json:"user_name,omitempty"`
	OrgID        int64      `json:"org_id,string"`
	OrgName      string     `json:"org_name,omitempty"`
	Role         string     `json:"role,omitempty"`
	IsPrimary    bool       `json:"is_primary"`
	Status       int16      `json:"status"`
	RejectReason string     `json:"reject_reason,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	ProofFileIDs FileIDList `json:"proof_file_ids,omitempty"`
}

// OrgAdmin 组织管理员。
type OrgAdmin struct {
	OrgID       int64 `json:"org_id,string"`
	UserID      int64 `json:"user_id,string"`
	Status      int16 `json:"status"`
	ConfirmedAt int64 `json:"confirmed_at,omitempty"`
}

// BadgeDef 标识定义（后台可配：新增类型=加配置+前端样式，不改接口）。
type BadgeDef struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Level int16  `json:"level"`
	Style any    `json:"style,omitempty"`
}

// CertMark 已通过认证的展示项（标签 + 明细内容）。
type CertMark struct {
	CertType int16  `json:"cert_type"`
	Label    string `json:"label"`
	Detail   string `json:"detail,omitempty"`
}

// PersonalOrgEntry 个人组织信息条目（个人组织认证：可多条，已认证/未认证）。
// 统一由「我的认证·个人组织认证」采集，名片编辑只调整 sort_order，不改文字。
type PersonalOrgEntry struct {
	ID              int64      `json:"id,string"`
	OrgID           int64      `json:"org_id,string,omitempty"`
	OrgName         string     `json:"org_name"`
	Position        string     `json:"position"`
	Status          int16      `json:"status"` // 0待审核/1已认证/2未通过/3未认证
	RejectReason    string     `json:"reject_reason,omitempty"`
	MaterialFileIDs FileIDList `json:"material_file_ids,omitempty"`
	SortOrder       int        `json:"sort_order"`
	SubmittedAt     time.Time  `json:"submitted_at,omitempty"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
}

// PersonalOrgInput 个人组织信息保存入参。
type PersonalOrgInput struct {
	ID              int64      `json:"id,string,omitempty"`
	OrgID           int64      `json:"org_id,string,omitempty"`
	OrgName         string     `json:"org_name,omitempty"`
	Position        string     `json:"position"`
	MaterialFileIDs FileIDList `json:"material_file_ids,omitempty"`
}

// SavePersonalOrgsInput 保存个人组织信息：Certify=true 表示「去认证」，false 表示「暂不认证」。
type SavePersonalOrgsInput struct {
	Certify bool               `json:"certify"`
	Entries []PersonalOrgInput `json:"entries"`
}

// PersonalIdentity 个人身份展示信息（来自已通过的个人认证/个人组织认证）。
type PersonalIdentity struct {
	// IdentityLabel 个人认证 extra.identity_label（个人身份 / 标签）
	IdentityLabel string `json:"identity_label,omitempty"`
	// OrgName 个人组织认证所属组织名称
	OrgName string `json:"org_name,omitempty"`
	// Position 个人组织认证 extra.position（企业内职务）
	Position string `json:"position,omitempty"`
}

type Facade interface {
	// Certify 提交认证（一期实名：第三方二要素实时核验；通过即授予 Badge）。
	Certify(ctx context.Context, userID int64, in CertifyInput) (Cert, error)
	// CertsOf 某账号的认证记录。
	CertsOf(ctx context.Context, userID int64) ([]Cert, error)
	// RealnameInfos 批量查询最近一条已通过实名记录的后台摘要（证件号已脱敏）。
	RealnameInfos(ctx context.Context, userIDs []int64) ([]RealnameInfo, error)
	// RealnameDetail 实名审核详情（姓名/证件号/正反面材料；调用方必须做权限与审计）。
	RealnameDetail(ctx context.Context, certID int64) (RealnameDetail, error)
	// BadgeDefs 标识定义列表。
	BadgeDefs(ctx context.Context) ([]BadgeDef, error)
	// UpsertBadgeDef 新增/更新标识定义。
	UpsertBadgeDef(ctx context.Context, code, label string, level int16, style []byte) error
	// SetBadgeGrant 授予/撤销标识（subjectType=user/org）。
	SetBadgeGrant(ctx context.Context, subjectType string, subjectID int64, code string, grant bool) error
	// BadgesOf 某实体的标识（user/org）。
	BadgesOf(ctx context.Context, ref entityref.Ref) ([]Badge, error)
	// BadgesOfMany 批量取标识（列表页避免 N+1）；key 为 "type:id"。
	BadgesOfMany(ctx context.Context, refs []entityref.Ref) (map[string][]Badge, error)
	// CertLabelsOf 已通过认证的展示标签（实名认证/个人认证/个人组织认证/企业认证/机构认证/组织关系认证）。
	CertLabelsOf(ctx context.Context, userID int64) ([]string, error)
	// CertLabelsOfMany 批量取已通过认证标签（列表页避免 N+1）。
	CertLabelsOfMany(ctx context.Context, userIDs []int64) (map[int64][]string, error)
	// CertMarksOf 已通过认证的展示内容（名称 + 明细内容），用于名片/广场展示。
	CertMarksOf(ctx context.Context, userID int64) ([]CertMark, error)
	// CertMarksOfMany 批量取已通过认证展示内容。
	CertMarksOfMany(ctx context.Context, userIDs []int64) (map[int64][]CertMark, error)
	// PersonalIdentityOf 个人身份展示信息（个人认证 + 个人组织认证）。
	PersonalIdentityOf(ctx context.Context, userID int64) (PersonalIdentity, error)
	// PersonalIdentitiesOfMany 批量取个人身份展示信息。
	PersonalIdentitiesOfMany(ctx context.Context, userIDs []int64) (map[int64]PersonalIdentity, error)
	// PersonalOrgsOf 个人组织信息条目（含认证状态与排序，全部状态，供本人页面）。
	PersonalOrgsOf(ctx context.Context, userID int64) ([]PersonalOrgEntry, error)
	// PersonalOrgsOfMany 批量取个人组织信息条目（含全部状态，调用方按公开口径过滤）。
	PersonalOrgsOfMany(ctx context.Context, userIDs []int64) (map[int64][]PersonalOrgEntry, error)
	// SavePersonalOrgs 保存个人组织信息（最多10条；暂不认证可直接保存，去认证需组织+材料）。
	SavePersonalOrgs(ctx context.Context, userID int64, in SavePersonalOrgsInput) ([]PersonalOrgEntry, error)
	// SetPersonalOrgOrder 调整个人组织信息展示顺序（名片编辑页只排序）。
	SetPersonalOrgOrder(ctx context.Context, userID int64, ids []int64) error
	// IsRealname 是否已实名（能力查询）。
	IsRealname(ctx context.Context, userID int64) (bool, error)
	// IsOrgCertified 是否已通过企业/机构认证（决定企业改名是否需审核）。
	IsOrgCertified(ctx context.Context, userID int64) (bool, error)
	// CurrentRealName 最近一条已通过实名的真实姓名（无则返回空串）。
	CurrentRealName(ctx context.Context, userID int64) (string, error)

	// ReviewCert 审核认证（平台或组织管理员；通过授 Badge，企业类认证通过时申请人成为组织管理员）。
	ReviewCert(ctx context.Context, certID, reviewerID int64, reviewerType int16, pass bool, reason string) error
	// PendingCerts 待审认证（平台视角 / 组织视角）。
	PendingCerts(ctx context.Context, reviewerType int16, orgID int64, limit int) ([]Cert, error)
	// PendingOrgCerts 企业管理员视角的待审认证（个人组织认证，reviewer_type=2）。
	PendingOrgCerts(ctx context.Context, reviewerID int64, limit int) ([]Cert, error)

	// ApplyAffiliation 申请加入组织（一人多单位，需组织管理员核验）。
	ApplyAffiliation(ctx context.Context, userID, orgID int64, role string, proofFileIDs []int64) (Affiliation, error)
	// AffiliationsOf 某账号的归属（含置灰/红框标识所需状态）。
	AffiliationsOf(ctx context.Context, userID int64) ([]Affiliation, error)
	// AffiliationsOfOrg 某组织的成员归属列表（后台组织管理）。
	AffiliationsOfOrg(ctx context.Context, orgID int64) ([]Affiliation, error)
	// AssistAffiliation 管理端辅助加入组织（直接核验通过；要求成员已实名）。
	AssistAffiliation(ctx context.Context, orgID, userID int64, role string, proofFileIDs []int64, operatorID int64) (Affiliation, error)
	// RemoveAffiliation 管理端移除组织成员。
	RemoveAffiliation(ctx context.Context, orgID, userID, operatorID int64) error
	// VerifyAffiliation 核验归属（组织管理员；先到先处理）。
	VerifyAffiliation(ctx context.Context, affID, reviewerID int64, pass bool, reason string) error
	// SetPrimaryAffiliation 设为主单位（唯一）。
	SetPrimaryAffiliation(ctx context.Context, userID, affID int64) error
	// PendingAffiliations 某组织待核验归属（组织管理员视角；红点数据）。
	PendingAffiliations(ctx context.Context, orgID, reviewerID int64, limit int) ([]Affiliation, error)
	// ResolveAffiliation 平台代处理（组织管理员超 7 天未处理）。
	ResolveAffiliation(ctx context.Context, affID, operatorID int64, pass bool, reason string) error

	// InviteOrgAdmin 邀请组织管理员（需对方确认）。
	InviteOrgAdmin(ctx context.Context, orgID, inviterID, inviteeID int64) error
	// ConfirmOrgAdmin 被邀请人确认成为管理员。
	ConfirmOrgAdmin(ctx context.Context, inviteID, userID int64) error
	// OrgAdminsOf 组织管理员列表。
	OrgAdminsOf(ctx context.Context, orgID int64) ([]OrgAdmin, error)
	// ResetOrgAdmin 平台重置组织管理员（失联代处理）。
	ResetOrgAdmin(ctx context.Context, orgID, operatorID, userID int64, remove bool) error
	// IsOrgAdmin 是否在任组织管理员（核验权限判定）。
	IsOrgAdmin(ctx context.Context, orgID, userID int64) (bool, error)
}
