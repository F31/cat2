// Package app profile 应用服务：名片读写、画像完成度、对外展示过滤、扩展点实现。
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/kernel/settings"
	idcontract "catcube/internal/modules/identity/contract"
	prfcontract "catcube/internal/modules/profile/contract"
	"catcube/internal/modules/profile/internal/domain"
	"catcube/internal/modules/profile/internal/infra"
	"catcube/internal/ports"
	dictcontract "catcube/internal/shared/dict/contract"
	mediacontract "catcube/internal/shared/media/contract"
	"catcube/pkg/ids"
)

// Repo 应用层所需仓储能力（PG 实现见 infra.Store）。
type Repo interface {
	GetByUserID(ctx context.Context, userID int64) (infra.Card, error)
	GetByUserIDs(ctx context.Context, userIDs []int64) ([]infra.Card, error)
	CreateDefault(ctx context.Context, tx db.Tx, userID int64, identityType int16, name string) error
	Save(ctx context.Context, tx db.Tx, c infra.Card) error
	SetLockedFields(ctx context.Context, userID int64, fields []string) error
	UpsertIdentityChange(ctx context.Context, tx db.Tx, id, userID int64, fromType, toType int16) error
	PendingIdentityChange(ctx context.Context, userID int64) (infra.IdentityChange, error)
	// UpsertOrgNameChange 认证企业改名（待审）；PendingOrgNameChange 读取待审改名。
	UpsertOrgNameChange(ctx context.Context, tx db.Tx, id, userID int64, toName string) error
	// UpsertAvatarChange 已认证主体换 logo（待审）
	UpsertAvatarChange(ctx context.Context, tx db.Tx, id, userID, fileID int64) error
	PendingOrgNameChange(ctx context.Context, userID int64) (infra.IdentityChange, error)
	// 名片分享令牌：CreateShareToken 写入，ShareTokenValid 校验。
	CreateShareToken(ctx context.Context, id, userID int64, token string, expire time.Time) error
	ShareTokenValid(ctx context.Context, userID int64, token string) (bool, error)
	// RevokeShareTokens 撤销该用户全部有效令牌（返回受影响条数）。
	RevokeShareTokens(ctx context.Context, userID int64) (int64, error)
	// 入驻审核。
	SubmitOnboarding(ctx context.Context, o infra.Onboarding) error
	// SubmitApprovedOnboarding 已认证组织直接入驻（状态=1）
	SubmitApprovedOnboarding(ctx context.Context, o infra.Onboarding) error
	LatestOnboarding(ctx context.Context, userID int64) (infra.Onboarding, error)
	OnboardingByID(ctx context.Context, id int64) (infra.Onboarding, error)
	ListOnboardingCardMismatches(ctx context.Context, limit int) ([]infra.Onboarding, error)
	IsOnboarded(ctx context.Context, userID int64) (bool, error)
	ListOnboardings(ctx context.Context, status int16, limit int) ([]infra.Onboarding, error)
	DecideOnboarding(ctx context.Context, id, reviewerID int64, status int16, reason string) (bool, error)
	// RevokeOnboarding 撤销已通过的入驻
	RevokeOnboarding(ctx context.Context, id, reviewerID int64, reason string) (bool, error)
	// SetOnboardingExtra 写入/合并 extra 子键（OCR 结果等）
	SetOnboardingExtra(ctx context.Context, id int64, key string, value any) error
	ListIdentityChanges(ctx context.Context, status int16, limit int) ([]infra.IdentityChange, error)
	ReviewIdentityChange(ctx context.Context, tx db.Tx, id, reviewerID int64, status int16, reason string) (bool, error)
	GetIdentityChange(ctx context.Context, id int64) (infra.IdentityChange, error)
}

// UpdateInput 名片更新入参（PUT 全量覆盖；联系方式为明文，服务端加密）。
type UpdateInput struct {
	SubjectTypeCode      string          `json:"subject_type_code"`
	Name                 string          `json:"name"`
	AvatarFileID         FlexID          `json:"avatar_file_id"`
	RegionCode           string          `json:"region_code"`
	IndustryCodes        []string        `json:"industry_codes"`
	NeedCodes            []string        `json:"need_codes"`
	OfferCodes           []string        `json:"offer_codes"`
	AdvantageField       string          `json:"advantage_field"`
	Background           string          `json:"background"`
	TargetCustomers      string          `json:"target_customers"`
	TargetChannels       string          `json:"target_channels"`
	QualificationFileIDs *FlexIDs        `json:"qualification_file_ids"`
	CoreStrength         string          `json:"core_strength"`
	OrgHonor             string          `json:"org_honor"`
	OrgDelivery          string          `json:"org_delivery"`
	Company              string          `json:"company"`
	JobTitle             string          `json:"job_title"`
	Association          string          `json:"association"`
	IdentityTag          string          `json:"identity_tag"`
	Intro                string          `json:"intro"`
	ContactPhone         string          `json:"contact_phone"`
	Visibility           map[string]bool `json:"visibility_settings"`
}

// FlexID 兼容契约里的字符串 ID（"123"）与数字 ID（123）。
// CardUpdate.avatar_file_id 在 OpenAPI 中声明为 string，而小程序上传后拿到的也是字符串；
// 历史客户端可能传 number，两种都收，避免整包解析失败。
type FlexID int64

func (f *FlexID) UnmarshalJSON(b []byte) error {
	raw := strings.TrimSpace(string(b))
	if raw == "null" || raw == `""` {
		*f = 0
		return nil
	}
	raw = strings.Trim(raw, `"`)
	if raw == "" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return fmt.Errorf("id 必须为数字或数字字符串: %q", raw)
	}
	*f = FlexID(n)
	return nil
}

// FlexIDs ID 数组（元素同样兼容字符串/数字）。
type FlexIDs []FlexID

func (fs *FlexIDs) UnmarshalJSON(b []byte) error {
	raw := strings.TrimSpace(string(b))
	if raw == "null" {
		*fs = nil
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(b, &items); err != nil {
		return err
	}
	out := make([]FlexID, 0, len(items))
	for _, item := range items {
		var id FlexID
		if err := id.UnmarshalJSON(item); err != nil {
			return err
		}
		out = append(out, id)
	}
	*fs = out
	return nil
}

// Int64s 转成 int64 切片（供仓储层使用）。
func (fs FlexIDs) Int64s() []int64 {
	if len(fs) == 0 {
		return nil
	}
	out := make([]int64, 0, len(fs))
	for _, id := range fs {
		out = append(out, int64(id))
	}
	return out
}

// Options 构造参数。
type Options struct {
	Repo     Repo
	Pool     *db.Pool
	Bus      *eventbus.Bus
	Media    mediacontract.Facade
	Dict     dictcontract.Facade
	Identity idcontract.Facade
	Encrypt  *sensitive.Encryptor
	RealName RealNameProvider
	// OrgCertified 是否已通过企业/机构认证（决定改名是否需要审核）。
	OrgCertified OrgCertifiedProvider
	// Settings 运营参数（名片分享链接有效期）
	Settings *settings.Registry
	// OCR 证照识别（入驻审核辅助；未配置时静默跳过）
	OCR ports.OCR
}

// RealNameProvider 已实名姓名查询（verify 提供；用于判断改名是否与证件一致）。
type RealNameProvider interface {
	CurrentRealName(ctx context.Context, userID int64) (string, error)
}

// OrgCertifiedProvider 是否已通过企业/机构认证（verify 提供；用于判断改名是否需审核）。
type OrgCertifiedProvider interface {
	IsOrgCertified(ctx context.Context, userID int64) (bool, error)
}

// Service 名片应用服务。
type Service struct {
	repo         Repo
	pool         *db.Pool
	bus          *eventbus.Bus
	media        mediacontract.Facade
	dict         dictcontract.Facade
	identity     idcontract.Facade
	enc          *sensitive.Encryptor
	realname     RealNameProvider
	orgCertified OrgCertifiedProvider
	settings     *settings.Registry
	ocr          ports.OCR
}

func New(o Options) *Service {
	return &Service{repo: o.Repo, pool: o.Pool, bus: o.Bus, media: o.Media,
		dict: o.Dict, identity: o.Identity, enc: o.Encrypt, realname: o.RealName,
		orgCertified: o.OrgCertified, settings: o.Settings, ocr: o.OCR}
}

// IssueShareToken 生成名片分享令牌（7 天有效）：只有带令牌打开分享链接的游客才能看到
// 完整公开资料；无令牌的游客仅见姓名与简介。
func (s *Service) IssueShareToken(ctx context.Context, userID int64) (string, time.Time, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(buf)
	days := 7
	if s.settings != nil {
		if v, err := s.settings.Int(ctx, 1, "card.share_ttl_days"); err == nil && v > 0 && v <= 365 {
			days = int(v)
		}
	}
	expire := time.Now().UTC().AddDate(0, 0, days)
	if err := s.repo.CreateShareToken(ctx, int64(ids.New()), userID, token, expire); err != nil {
		return "", time.Time{}, err
	}
	return token, expire, nil
}

// ShareTokenValid 校验分享令牌（BFF 用它判定游客能否看完整公开资料）。
func (s *Service) ShareTokenValid(ctx context.Context, userID int64, token string) (bool, error) {
	return s.repo.ShareTokenValid(ctx, userID, token)
}

// RevokeShareTokens 撤销该用户全部未过期的分享令牌（旧链接立即失效）。
func (s *Service) RevokeShareTokens(ctx context.Context, userID int64) (int64, error) {
	return s.repo.RevokeShareTokens(ctx, userID)
}

// EnsureCard 确保名片存在（注册/首次访问时懒建，返回账号摘要）。
func (s *Service) EnsureCard(ctx context.Context, userID int64) (idcontract.UserBrief, error) {
	brief, err := s.identity.UserBrief(ctx, userID)
	if err != nil {
		return idcontract.UserBrief{}, err
	}
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.CreateDefault(ctx, tx, userID, brief.IdentityType, brief.Nickname)
	})
	return brief, err
}

// GetMyCard 本人名片（不做展示过滤）。
func (s *Service) GetMyCard(ctx context.Context, userID int64) (prfcontract.Card, error) {
	c, err := s.repo.GetByUserID(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		if _, e := s.EnsureCard(ctx, userID); e != nil {
			return prfcontract.Card{}, e
		}
		c, err = s.repo.GetByUserID(ctx, userID)
	}
	if err != nil {
		return prfcontract.Card{}, err
	}
	return s.withPending(ctx, c), nil
}

// withPending 附加身份变更审核状态（不改变当前生效身份）。
func (s *Service) withPending(ctx context.Context, c infra.Card) prfcontract.Card {
	out := toContract(c)
	if ch, err := s.repo.PendingIdentityChange(ctx, c.UserID); err == nil {
		out.PendingIdentityType = ch.ToType
		out.PendingIdentityStatus = 1
		out.PendingIdentityReason = ch.Reason
	}
	if ch, err := s.repo.PendingOrgNameChange(ctx, c.UserID); err == nil {
		out.PendingName = ch.ToName
		out.PendingNameStatus = 1
	}
	return out
}

func identityTypeOf(subjectType string) int16 {
	switch subjectType {
	case "person":
		return 1
	case "organ":
		return 2
	default:
		return 0
	}
}

// ListIdentityChanges 后台身份变更申请列表。
func (s *Service) ListIdentityChanges(ctx context.Context, status int16, limit int) ([]prfcontract.IdentityChange, error) {
	rows, err := s.repo.ListIdentityChanges(ctx, status, limit)
	if err != nil {
		return nil, err
	}
	out := make([]prfcontract.IdentityChange, 0, len(rows))
	for _, c := range rows {
		out = append(out, prfcontract.IdentityChange{
			ID: c.ID, UserID: c.UserID, UserName: c.UserName, FromType: c.FromType,
			ToType: c.ToType, Status: c.Status, Reason: c.Reason, Kind: c.Kind, ToName: c.ToName,
			CreatedAt: c.CreatedAt,
		})
	}
	return out, nil
}

// ResolveIdentityChange 后台审核个人/组织身份切换。
func (s *Service) ResolveIdentityChange(ctx context.Context, id, reviewerID int64, pass bool, reason string) error {
	ch, err := s.repo.GetIdentityChange(ctx, id)
	if err != nil {
		return err
	}
	if ch.Status != 0 {
		return domain.ErrFieldLocked
	}
	if !pass {
		return s.pool.InTx(ctx, func(tx db.Tx) error {
			ok, err := s.repo.ReviewIdentityChange(ctx, tx, id, reviewerID, 2, reason)
			if err != nil {
				return err
			}
			if !ok {
				return domain.ErrFieldLocked
			}
			return nil
		})
	}

	// 已认证主体换 logo：审核通过才替换头像；驳回只更新申请状态。
	if ch.Kind == "avatar" {
		if !pass {
			return s.pool.InTx(ctx, func(tx db.Tx) error {
				ok, err := s.repo.ReviewIdentityChange(ctx, tx, id, reviewerID, 2, reason)
				if err != nil {
					return err
				}
				if !ok {
					return domain.ErrFieldLocked
				}
				return nil
			})
		}
		fileID, _ := strconv.ParseInt(strings.TrimSpace(ch.ToName), 10, 64)
		if fileID == 0 {
			return domain.ErrFieldLocked
		}
		card, err := s.repo.GetByUserID(ctx, ch.UserID)
		if err != nil {
			return err
		}
		card.AvatarFileID = fileID
		card.SearchDocVersion++
		return s.pool.InTx(ctx, func(tx db.Tx) error {
			if err := s.repo.Save(ctx, tx, card); err != nil {
				return err
			}
			if s.bus != nil {
				if err := s.bus.Publish(ctx, tx, buildEvent(card)); err != nil {
					return err
				}
			}
			ok, err := s.repo.ReviewIdentityChange(ctx, tx, id, reviewerID, 1, "")
			if err != nil {
				return err
			}
			if !ok {
				return domain.ErrFieldLocked
			}
			return nil
		})
	}

	// 认证企业改名：审核通过才写入新名称；驳回只更新申请状态。
	if ch.Kind == "org_name" {
		if !pass {
			return s.pool.InTx(ctx, func(tx db.Tx) error {
				ok, err := s.repo.ReviewIdentityChange(ctx, tx, id, reviewerID, 2, reason)
				if err != nil {
					return err
				}
				if !ok {
					return domain.ErrFieldLocked
				}
				return nil
			})
		}
		toName := strings.TrimSpace(ch.ToName)
		if toName == "" {
			return domain.ErrFieldLocked
		}
		return s.pool.InTx(ctx, func(tx db.Tx) error {
			card, err := s.repo.GetByUserID(ctx, ch.UserID)
			if err != nil {
				return err
			}
			card.Name = toName
			card.SearchDocVersion++
			if err := s.repo.Save(ctx, tx, card); err != nil {
				return err
			}
			if s.bus != nil {
				if err := s.bus.Publish(ctx, tx, buildEvent(card)); err != nil {
					return err
				}
			}
			ok, err := s.repo.ReviewIdentityChange(ctx, tx, id, reviewerID, 1, reason)
			if err != nil {
				return err
			}
			if !ok {
				return domain.ErrFieldLocked
			}
			return nil
		})
	}

	// 先落身份事实源，再更新名片投影；失败时申请仍保持待审核。
	if s.identity != nil {
		if err := s.identity.SetIdentityType(ctx, ch.UserID, ch.ToType); err != nil {
			return err
		}
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		card, err := s.repo.GetByUserID(ctx, ch.UserID)
		if err != nil {
			return err
		}
		card.IdentityType = ch.ToType
		if ch.ToType == 2 {
			card.SubjectTypeCode = "organ"
		} else {
			card.SubjectTypeCode = "person"
		}
		card.SearchDocVersion++
		if err := s.repo.Save(ctx, tx, card); err != nil {
			return err
		}
		if s.bus != nil {
			if err := s.bus.Publish(ctx, tx, buildEvent(card)); err != nil {
				return err
			}
		}
		ok, err := s.repo.ReviewIdentityChange(ctx, tx, id, reviewerID, 1, reason)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrFieldLocked
		}
		return nil
	})
}

// AdminCardOf 后台读取完整名片（不做对外展示过滤）。
// SetAvatar 仅更新头像，不清空名片其他字段（首次登录选择微信头像使用）。
func (s *Service) SetAvatar(ctx context.Context, userID, fileID int64) (prfcontract.Card, error) {
	cur, err := s.repo.GetByUserID(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		if _, e := s.EnsureCard(ctx, userID); e != nil {
			return prfcontract.Card{}, e
		}
		cur, err = s.repo.GetByUserID(ctx, userID)
	}
	if err != nil {
		return prfcontract.Card{}, err
	}
	// 已认证主体（企业/机构）更换 logo 走后台审核：审核通过前继续用旧头像。
	if s.orgCertified != nil && cur.AvatarFileID != fileID {
		if ok, cerr := s.orgCertified.IsOrgCertified(ctx, userID); cerr == nil && ok {
			if err := s.pool.InTx(ctx, func(tx db.Tx) error {
				return s.repo.UpsertAvatarChange(ctx, tx, int64(ids.New()), userID, fileID)
			}); err != nil {
				return prfcontract.Card{}, err
			}
			return toContract(cur), nil
		}
	}
	cur.AvatarFileID = fileID
	cur.SearchDocVersion++
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.Save(ctx, tx, cur); err != nil {
			return err
		}
		if s.bus != nil {
			return s.bus.Publish(ctx, tx, buildEvent(cur))
		}
		return nil
	}); err != nil {
		return prfcontract.Card{}, err
	}
	return toContract(cur), nil
}

func (s *Service) AdminCardOf(ctx context.Context, userID int64) (prfcontract.Card, error) {
	return s.GetMyCard(ctx, userID)
}

// AdminUpdateOrgCard 后台维护组织名片字段：跳过认证锁定，保留联系方式/资质材料。
func (s *Service) AdminUpdateOrgCard(ctx context.Context, userID int64, in prfcontract.AdminOrgInput) (prfcontract.Card, error) {
	cur, err := s.repo.GetByUserID(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		if _, e := s.EnsureCard(ctx, userID); e != nil {
			return prfcontract.Card{}, e
		}
		cur, err = s.repo.GetByUserID(ctx, userID)
	}
	if err != nil {
		return prfcontract.Card{}, err
	}
	next := cur
	if name := strings.TrimSpace(in.Name); name != "" {
		next.Name = name
	}
	if in.OrgTypeCode != "" {
		next.OrgTypeCode = in.OrgTypeCode
	}
	next.RegionCode = in.RegionCode
	next.IndustryCodes = in.IndustryCodes
	next.NeedCodes = in.NeedCodes
	next.OfferCodes = in.OfferCodes
	next.CoreStrength = in.CoreStrength
	next.OrgHonor = in.OrgHonor
	next.OrgDelivery = in.OrgDelivery
	next.Company = in.Company
	next.JobTitle = in.JobTitle
	next.Association = in.Association
	next.IdentityTag = in.IdentityTag
	next.Intro = in.Intro
	if err := domain.Validate(toDomain(next)); err != nil {
		return prfcontract.Card{}, err
	}
	if s.dict != nil {
		if err := s.dict.ValidateTagSet(ctx, dictcontract.TagSet{
			Industry: in.IndustryCodes, Region: in.RegionCode, Need: in.NeedCodes, Offer: in.OfferCodes,
		}); err != nil {
			return prfcontract.Card{}, fmt.Errorf("%w: %v", domain.ErrInvalidTag, err)
		}
	}
	_, _, tier := domain.Completion(toDomain(next))
	next.ProfileTier = tier
	next.SearchDocVersion = cur.SearchDocVersion + 1
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.Save(ctx, tx, next); err != nil {
			return err
		}
		if s.bus == nil {
			return nil
		}
		return s.bus.Publish(ctx, tx, buildEvent(next))
	}); err != nil {
		return prfcontract.Card{}, err
	}
	return toContract(next), nil
}

// UpdateCard 更新名片（校验 → 锁定检查 → 标签校验 → 加密 → 保存 → 同事务发事件）。
func (s *Service) UpdateCard(ctx context.Context, userID int64, in UpdateInput) (prfcontract.Card, error) {
	cur, err := s.repo.GetByUserID(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		if _, e := s.EnsureCard(ctx, userID); e != nil {
			return prfcontract.Card{}, e
		}
		cur, err = s.repo.GetByUserID(ctx, userID)
	}
	if err != nil {
		return prfcontract.Card{}, err
	}

	next := cur
	targetIdentity := identityTypeOf(in.SubjectTypeCode)
	// 未选择身份（0）时首次填写直接确定身份；已有身份后切换需后台审核。
	identityChange := targetIdentity != 0 && cur.IdentityType != 0 && targetIdentity != cur.IdentityType
	if identityChange {
		// 身份切换不立即生效：保留当前个人/组织身份，提交后台审核。
		next.SubjectTypeCode = cur.SubjectTypeCode
		next.IdentityType = cur.IdentityType
	} else {
		next.SubjectTypeCode = in.SubjectTypeCode
		if cur.IdentityType == 0 && targetIdentity != 0 {
			next.IdentityType = targetIdentity
		}
	}
	next.Name = strings.TrimSpace(in.Name)
	next.AvatarFileID = int64(in.AvatarFileID)
	// 已认证主体换 logo 走审核：保持旧头像，另记待审文件
	avatarPending := int64(0)
	if next.AvatarFileID != 0 && next.AvatarFileID != cur.AvatarFileID && s.orgCertified != nil {
		if ok, cerr := s.orgCertified.IsOrgCertified(ctx, userID); cerr == nil && ok {
			avatarPending = next.AvatarFileID
			next.AvatarFileID = cur.AvatarFileID
		}
	}
	next.RegionCode = in.RegionCode
	next.IndustryCodes = in.IndustryCodes
	next.NeedCodes = in.NeedCodes
	next.OfferCodes = in.OfferCodes
	next.AdvantageField = in.AdvantageField
	next.Background = in.Background
	next.TargetCustomers = in.TargetCustomers
	next.TargetChannels = in.TargetChannels
	next.CoreStrength = in.CoreStrength
	next.OrgHonor = in.OrgHonor
	next.OrgDelivery = in.OrgDelivery
	next.Company = in.Company
	next.JobTitle = in.JobTitle
	next.Association = in.Association
	next.IdentityTag = in.IdentityTag
	next.Intro = in.Intro
	if in.Visibility != nil {
		next.Visibility = domain.Visibility(in.Visibility)
	}

	dc := toDomain(next)
	if err := domain.Validate(dc); err != nil {
		return prfcontract.Card{}, err
	}
	// 认证主体信息锁定（locked_fields 由 verify 认证通过后写入）。
	// 改名与证件姓名一致：直接保存，保持实名与姓名锁；
	// 不一致：保存新姓名、解除姓名锁并重置实名，进入重新认证。
	realnameRequired := false
	restoreRealname := false
	if locked := domain.LockedChange(toDomain(cur), dc, cur.LockedFields); locked != "" {
		if locked != "name" {
			return prfcontract.Card{}, fmt.Errorf("%w: %s", domain.ErrFieldLocked, locked)
		}
		remaining := removeLocked(cur.LockedFields, "name")
		if other := domain.LockedChange(toDomain(cur), dc, remaining); other != "" {
			return prfcontract.Card{}, fmt.Errorf("%w: %s", domain.ErrFieldLocked, other)
		}
		same := false
		if s.realname != nil {
			if verified, verr := s.realname.CurrentRealName(ctx, userID); verr == nil && verified != "" {
				same = normalizeCardName(verified) == normalizeCardName(next.Name)
			}
		}
		if !same {
			next.LockedFields = remaining
			realnameRequired = true
		} else {
			restoreRealname = true
		}
	}
	// 认证企业改名：不直接生效，写待审记录，审核期间名片继续用旧名。
	orgNamePending := ""
	if cur.IdentityType == 2 && normalizeCardName(next.Name) != normalizeCardName(cur.Name) {
		certified := true
		if s.orgCertified != nil {
			if ok, cerr := s.orgCertified.IsOrgCertified(ctx, userID); cerr == nil {
				certified = ok
			}
		}
		if certified {
			orgNamePending = next.Name
			next.Name = cur.Name
		}
	}
	// 标签合法性（行业/区域/需求/供给统一校验）
	if s.dict != nil {
		if err := s.dict.ValidateTagSet(ctx, dictcontract.TagSet{
			Industry: in.IndustryCodes, Region: in.RegionCode, Need: in.NeedCodes, Offer: in.OfferCodes,
		}); err != nil {
			return prfcontract.Card{}, fmt.Errorf("%w: %v", domain.ErrInvalidTag, err)
		}
	}
	// 联系方式：非空才更新（明文加密存储，永不回传）
	if strings.TrimSpace(in.ContactPhone) != "" {
		if s.enc == nil {
			next.ContactPhoneEnc = []byte(in.ContactPhone)
		} else {
			enc, e := s.enc.Encrypt([]byte(in.ContactPhone))
			if e != nil {
				return prfcontract.Card{}, e
			}
			next.ContactPhoneEnc = enc
		}
	}
	// 完成度与层级
	_, _, tier := domain.Completion(dc)
	next.ProfileTier = tier
	next.SearchDocVersion = cur.SearchDocVersion + 1

	// 资质图片：字段缺失（未传）视为「不改动」，显式传数组（含空数组）才覆盖，
	// 避免小程序名片页没有资质上传入口时把已有材料清空。
	if in.QualificationFileIDs != nil {
		ids := in.QualificationFileIDs.Int64s()
		next.QualificationIDs = ids
		// 资质图片引用计数（新增绑定 / 移除解绑），接 media.Bind
		if s.media != nil {
			added, removed := diffIDs(cur.QualificationIDs, ids)
			owner := fmt.Sprintf("user:%d", userID)
			for _, id := range added {
				_ = s.media.Bind(ctx, id, owner)
			}
			for _, id := range removed {
				_ = s.media.Unbind(ctx, id, owner)
			}
		}
	}

	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.Save(ctx, tx, next); err != nil {
			return err
		}
		if identityChange {
			if err := s.repo.UpsertIdentityChange(ctx, tx, int64(ids.New()), userID, cur.IdentityType, targetIdentity); err != nil {
				return err
			}
		}
		if orgNamePending != "" {
			if err := s.repo.UpsertOrgNameChange(ctx, tx, int64(ids.New()), userID, orgNamePending); err != nil {
				return err
			}
		}
		if avatarPending != 0 {
			if err := s.repo.UpsertAvatarChange(ctx, tx, int64(ids.New()), userID, avatarPending); err != nil {
				return err
			}
		}
		if s.bus == nil {
			return nil
		}
		return s.bus.Publish(ctx, tx, buildEvent(next))
	}); err != nil {
		return prfcontract.Card{}, err
	}
	if realnameRequired {
		if err := s.identity.MarkRealname(ctx, userID, 0); err != nil {
			return prfcontract.Card{}, err
		}
	}
	if restoreRealname {
		// 姓名与已通过认证的证件姓名一致：恢复实名状态（例如先改成昵称被重置后改回）。
		if err := s.identity.MarkRealname(ctx, userID, 1); err != nil {
			return prfcontract.Card{}, err
		}
	}
	if cur.IdentityType == 0 && next.IdentityType != 0 && s.identity != nil {
		// 兼容旧客户端直接编辑名片：同步身份事实源，不递增授权版本
		if err := s.identity.AssignIdentityType(ctx, userID, next.IdentityType); err != nil {
			return prfcontract.Card{}, err
		}
	}
	res := s.withPending(ctx, next)
	res.RealnameRequired = realnameRequired
	return res, nil
}

func removeLocked(fields []string, target string) []string {
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f != target {
			out = append(out, f)
		}
	}
	return out
}

func normalizeCardName(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), " ", "")
}

// buildEvent 构造 ProfileUpdated / OrgCardUpdated。
func buildEvent(c infra.Card) eventbus.Event {
	payload := prfcontract.ProfileUpdatedPayload{
		UserID:           c.UserID,
		SubjectTypeCode:  c.SubjectTypeCode,
		Name:             c.Name,
		Intro:            c.Intro,
		ProfileTier:      c.ProfileTier,
		SearchDocVersion: c.SearchDocVersion,
		Match: prfcontract.MatchProfile{
			Region: c.RegionCode, Industry: c.IndustryCodes, Need: c.NeedCodes, Offer: c.OfferCodes,
		},
	}
	if c.IdentityType == 2 {
		return prfcontract.NewOrgCardUpdated(ids.New().String(), payload)
	}
	return prfcontract.NewProfileUpdated(ids.New().String(), payload)
}

// Completion 画像完成度。
func (s *Service) Completion(ctx context.Context, userID int64) (prfcontract.Completion, error) {
	c, err := s.repo.GetByUserID(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		return prfcontract.Completion{Complete: false, Missing: []string{"region", "industry", "need", "offer", "intro"}, Tier: 1}, nil
	}
	if err != nil {
		return prfcontract.Completion{}, err
	}
	missing, complete, tier := domain.Completion(toDomain(c))
	return prfcontract.Completion{Complete: complete, Missing: missing, Tier: tier}, nil
}

// PublicCard 他人名片：按对外展示设置过滤（敏感字段默认不输出）。
func (s *Service) PublicCard(ctx context.Context, userID int64) (prfcontract.Card, error) {
	c, err := s.repo.GetByUserID(ctx, userID)
	if err != nil {
		return prfcontract.Card{}, err
	}
	return s.publicFrom(c), nil
}

// PublicCardsOf 批量取他人名片（BFF 列表补全作者信息，一次查询代替逐条 CardOf）。
func (s *Service) PublicCardsOf(ctx context.Context, userIDs []int64) (map[int64]prfcontract.Card, error) {
	cards, err := s.repo.GetByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]prfcontract.Card, len(cards))
	for _, c := range cards {
		out[c.UserID] = s.publicFrom(c)
	}
	return out, nil
}

// publicFrom 名片对外展示过滤（PublicCard / PublicCardsOf 共用，保证口径一致）。
func (s *Service) publicFrom(c infra.Card) prfcontract.Card {
	d := domain.Public(toDomain(c), c.Visibility)
	c.Name = d.Name
	c.RegionCode = d.RegionCode
	c.IndustryCodes = d.IndustryCodes
	c.NeedCodes = d.NeedCodes
	c.OfferCodes = d.OfferCodes
	c.AdvantageField = d.AdvantageField
	c.Background = d.Background
	c.TargetCustomers = d.TargetCustomers
	c.TargetChannels = d.TargetChannels
	c.CoreStrength = d.CoreStrength
	c.Intro = d.Intro
	// 联系方式只经会员揭示接口下发，不在公开名片中返回明文。
	hasContact := len(c.ContactPhoneEnc) > 0
	c.ContactPhoneEnc = nil
	// 公司/职务/协会/社会身份/身份标签改为由个人认证/个人组织认证统一展示，
	// 不再公开名片手填值，避免与认证信息冲突。
	c.Company = ""
	c.JobTitle = ""
	c.Association = ""
	c.IdentityTag = ""
	if c.IdentityType == 2 {
		// 组织名片不展示个人字段（个人背景/个人优势/个人客户与渠道）。
		// 这些字段只在个人名片编辑页维护，避免企业/商协会名片与个人名片混用。
		c.Background = ""
		c.AdvantageField = ""
		c.TargetCustomers = ""
		c.TargetChannels = ""
	}
	out := toContract(c)
	out.ContactPhone = ""
	out.HasContact = hasContact
	return out
}

// OrgBrief 摘要。
func (s *Service) OrgBrief(ctx context.Context, userID int64) (prfcontract.OrgBrief, error) {
	c, err := s.repo.GetByUserID(ctx, userID)
	if err != nil {
		return prfcontract.OrgBrief{}, err
	}
	return prfcontract.OrgBrief{UserID: c.UserID, Name: c.Name, AvatarID: c.AvatarFileID, Region: c.RegionCode}, nil
}

// ContactPhone 取联系方式明文（未配置返回空串）。会员门槛由 bff 判定后调用。
func (s *Service) ContactPhone(ctx context.Context, userID int64) (string, error) {
	c, err := s.repo.GetByUserID(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if len(c.ContactPhoneEnc) == 0 {
		return "", nil
	}
	if s.enc == nil {
		return string(c.ContactPhoneEnc), nil // 未配置密钥（开发）：明文占位
	}
	plain, err := s.enc.Decrypt(c.ContactPhoneEnc)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// Extract 实现 trust.ReviewSubjectProvider：取名片审核文本与图片。
func (s *Service) Extract(ctx context.Context, userID int64) (string, []string, error) {
	c, err := s.repo.GetByUserID(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	text := strings.Join([]string{c.Name, c.Intro, c.CoreStrength}, "\n")
	var images []string
	if c.AvatarFileID != 0 {
		images = append(images, fmt.Sprintf("%d", c.AvatarFileID))
	}
	for _, id := range c.QualificationIDs {
		images = append(images, fmt.Sprintf("%d", id))
	}
	return text, images, nil
}

// ApplyVerdict 实现 trust.ReviewSubjectProvider：名片当前不因审核结论落库（无审核态字段），
// 保留开口供后续「审核中/驳回」名片态扩展。
func (s *Service) ApplyVerdict(_ context.Context, _ int64, _ bool, _ string) error { return nil }

// SubjectType 实现 trust.ReviewSubjectProvider。
func (s *Service) SubjectType() string { return "profile" }

// HandleCertificationApproved 订阅 verify.CertificationApproved：锁定认证主体字段
// （实名锁定 name；企业认证锁定 name/subject_type_code/region_code），此后不可自改。
// 企业/机构认证通过即视为完成「组织入驻」，避免认证已通过但小程序仍显示未入驻。
func (s *Service) HandleCertificationApproved(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID   int64  `json:"user_id,string"`
		CertType int16  `json:"cert_type"`
		OrgName  string `json:"org_name"`
		OrgType  string `json:"org_type"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return err
	}
	if p.UserID == 0 {
		return nil
	}
	if fields := lockedFieldsFor(p.CertType); len(fields) > 0 {
		if err := s.repo.SetLockedFields(ctx, p.UserID, fields); err != nil {
			return err
		}
	}
	if p.CertType != 4 && p.CertType != 5 {
		return nil
	}
	// 已有通过的入驻记录则无需处理
	if cur, err := s.repo.LatestOnboarding(ctx, p.UserID); err == nil && cur.Status == 1 {
		return nil
	} else if err != nil && !errors.Is(err, infra.ErrNotFound) {
		return err
	}
	orgName := strings.TrimSpace(p.OrgName)
	if orgName == "" {
		if card, err := s.GetMyCard(ctx, p.UserID); err == nil {
			orgName = strings.TrimSpace(card.Name)
		}
	}
	if orgName == "" {
		return nil
	}
	orgType := strings.TrimSpace(p.OrgType)
	if orgType == "" {
		orgType = "企业"
		if p.CertType == 5 {
			orgType = "机构"
		}
	}
	rec := infra.Onboarding{
		ID: int64(ids.New()), UserID: p.UserID, IdentityType: 2, Name: orgName, OrgName: orgName,
		Extra: map[string]any{
			"org_type_code": orgType, "region_code": "", "industry_codes": []string{},
			"need_codes": []string{}, "intro": "",
		},
	}
	if err := s.repo.SubmitApprovedOnboarding(ctx, rec); err != nil {
		return err
	}
	return s.applyOnboardingToCard(ctx, rec)
}

// lockedFieldsFor 认证类型 → 锁定字段集合（一期实名 cert_type=1）。
func lockedFieldsFor(certType int16) []string {
	switch certType {
	case 1: // 实名：锁定真实姓名对应字段
		return []string{"name"}
	case 4: // 企业认证：锁定主体信息
		return []string{"name", "subject_type_code", "region_code"}
	}
	return nil
}

// HandleUserRegistered identity.UserRegistered 订阅：建默认名片（第一层）。
func (s *Service) HandleUserRegistered(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return err
	}
	if p.UserID == 0 {
		return nil
	}
	_, err := s.EnsureCard(ctx, p.UserID)
	return err
}

// AnonymizeUser 账号注销后清除名片中的身份与联系方式，保留行以维持历史引用。
func (s *Service) AnonymizeUser(ctx context.Context, userID int64) error {
	var avatar int64
	var qualsRaw []byte
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(avatar_file_id,0),COALESCE(qualification_file_ids,'[]'::jsonb)
		FROM prf_card WHERE user_id=$1`, userID).Scan(&avatar, &qualsRaw)
	var quals []int64
	_ = json.Unmarshal(qualsRaw, &quals)
	if _, err := s.pool.Exec(ctx, `
		UPDATE prf_card SET name='已注销用户', avatar_file_id=NULL, contact_phone_enc=NULL,
			region_code=NULL, industry_codes='', need_codes='', offer_codes='',
			advantage_field='', background='', target_customers='', target_channels='',
			core_strength='', org_honor='', org_delivery='', company='', job_title='',
			association='', identity_tag='', intro='', qualification_file_ids='[]'::jsonb,
			locked_fields='[]'::jsonb, visibility_settings='{}'::jsonb,
			identity_type=1, subject_type_code='', version=version+1,
			search_doc_version=search_doc_version+1, updated_at=now()
		WHERE user_id=$1`, userID); err != nil {
		return err
	}
	if s.media != nil {
		owner := fmt.Sprintf("user:%d", userID)
		for _, id := range append([]int64{avatar}, quals...) {
			if id == 0 {
				continue
			}
			_ = s.media.Unbind(ctx, id, owner)
			_ = s.media.PurgeUnreferenced(ctx, id)
		}
	}
	return nil
}

// SyncIdentityType 身份类型变化后回写名片并重发投影事件，保证 idn_user 是唯一事实源。
func (s *Service) SyncIdentityType(ctx context.Context, userID int64, identityType int16) error {
	cur, err := s.repo.GetByUserID(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		return nil
	}
	if err != nil || cur.IdentityType == identityType {
		return err
	}
	cur.IdentityType = identityType
	if identityType == 2 {
		cur.SubjectTypeCode = "organ"
	} else {
		cur.SubjectTypeCode = "person"
	}
	cur.SearchDocVersion++
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.Save(ctx, tx, cur); err != nil {
			return err
		}
		if s.bus == nil {
			return nil
		}
		return s.bus.Publish(ctx, tx, buildEvent(cur))
	})
}

// ---- 映射辅助 ----

func toDomain(c infra.Card) domain.Card {
	return domain.Card{
		IdentityType: c.IdentityType, SubjectTypeCode: c.SubjectTypeCode, Name: c.Name,
		RegionCode: c.RegionCode, IndustryCodes: c.IndustryCodes, NeedCodes: c.NeedCodes,
		OfferCodes: c.OfferCodes, AdvantageField: c.AdvantageField, Background: c.Background,
		TargetCustomers: c.TargetCustomers, TargetChannels: c.TargetChannels,
		CoreStrength: c.CoreStrength, OrgDelivery: c.OrgDelivery, Intro: c.Intro, HasContact: len(c.ContactPhoneEnc) > 0,
	}
}

func toContract(c infra.Card) prfcontract.Card {
	return prfcontract.Card{
		UserID: c.UserID, SubjectTypeCode: c.SubjectTypeCode, OrgTypeCode: c.OrgTypeCode, IdentityType: c.IdentityType,
		Name: c.Name, AvatarFileID: c.AvatarFileID, RegionCode: c.RegionCode,
		IndustryCodes: c.IndustryCodes, NeedCodes: c.NeedCodes, OfferCodes: c.OfferCodes,
		AdvantageField: c.AdvantageField, Background: c.Background,
		TargetCustomers: c.TargetCustomers, TargetChannels: c.TargetChannels,
		CoreStrength: c.CoreStrength, OrgHonor: c.OrgHonor, OrgDelivery: c.OrgDelivery,
		Company: c.Company, JobTitle: c.JobTitle, Association: c.Association, IdentityTag: c.IdentityTag,
		Intro: c.Intro, ProfileTier: c.ProfileTier,
		HasContact:         len(c.ContactPhoneEnc) > 0,
		VisibilitySettings: map[string]bool(c.Visibility),
	}
}

func diffIDs(oldIDs, newIDs []int64) (added, removed []int64) {
	oldSet := map[int64]bool{}
	for _, id := range oldIDs {
		oldSet[id] = true
	}
	newSet := map[int64]bool{}
	for _, id := range newIDs {
		newSet[id] = true
		if !oldSet[id] {
			added = append(added, id)
		}
	}
	for _, id := range oldIDs {
		if !newSet[id] {
			removed = append(removed, id)
		}
	}
	return added, removed
}
