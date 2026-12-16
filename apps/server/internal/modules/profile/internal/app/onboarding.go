package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	prfcontract "catcube/internal/modules/profile/contract"
	"catcube/internal/modules/profile/internal/domain"
	"catcube/internal/modules/profile/internal/infra"
	"catcube/internal/ports"
	"catcube/pkg/ids"
)

// SubmitOnboarding 提交入驻申请。
// 个人：只校验姓名（头像建议但不强制）——本质是判定"身份选择是否真实"；
// 组织：必须提供企业全称 + 营业执照/资质文件，由后台核验。
// 驳回后用户退回"注册用户"权限，可修改后重新提交。
func (s *Service) SubmitOnboarding(ctx context.Context, userID int64, in prfcontract.OnboardingInput) (prfcontract.Onboarding, error) {
	if in.IdentityType != 1 && in.IdentityType != 2 {
		return prfcontract.Onboarding{}, domain.ErrInvalidInput
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return prfcontract.Onboarding{}, domain.ErrNameRequired
	}
	// 审核中不允许重复提交（前端已隐藏表单，这里兜底）
	if latest, err := s.repo.LatestOnboarding(ctx, userID); err == nil && latest.Status == 0 {
		return prfcontract.Onboarding{}, domain.ErrOnboardingPending
	}
	orgName := strings.TrimSpace(in.OrgName)
	lic := make([]int64, 0, len(in.LicenseFileIDs))
	for _, id := range in.LicenseFileIDs {
		lic = append(lic, id)
	}
	// 组织入驻复用企业/机构认证结果：已认证主体直接视为入驻，不再重复上传执照。
	certified := false
	if in.IdentityType == 2 && s.orgCertified != nil {
		if ok, err := s.orgCertified.IsOrgCertified(ctx, userID); err == nil && ok {
			certified = true
		}
	}
	if in.IdentityType == 2 && !certified {
		if orgName == "" || len(lic) == 0 {
			return prfcontract.Onboarding{}, domain.ErrInvalidInput
		}
		if len(lic) > 3 {
			lic = lic[:3]
		}
	}
	if certified && orgName == "" {
		orgName = name
	}
	// V2.6 必填：个人 6 项（名字/区域/行业/身份标签/合作需求/简介）；
	// 组织 8 项（组织名称/区域/行业/主要交付/合作需求/组织类型/资质证明/组织简介）
	if in.RegionCode == "" || len(in.IndustryCodes) == 0 || len(in.NeedCodes) == 0 || strings.TrimSpace(in.Intro) == "" {
		return prfcontract.Onboarding{}, domain.ErrInvalidInput
	}
	if in.IdentityType == 1 && strings.TrimSpace(in.IdentityTag) == "" {
		return prfcontract.Onboarding{}, domain.ErrInvalidInput
	}
	if in.IdentityType == 2 && (strings.TrimSpace(in.OrgTypeCode) == "" || strings.TrimSpace(in.MainDelivery) == "") {
		return prfcontract.Onboarding{}, domain.ErrInvalidInput
	}
	introLimit := 500
	if in.IdentityType == 2 {
		introLimit = 5000
	}
	if utf8.RuneCountInString(strings.TrimSpace(in.Intro)) > introLimit {
		return prfcontract.Onboarding{}, domain.ErrInvalidInput
	}
	extra := map[string]any{
		"region_code":    in.RegionCode,
		"industry_codes": in.IndustryCodes,
		"need_codes":     in.NeedCodes,
		"offer_codes":    in.OfferCodes,
		"intro":          strings.TrimSpace(in.Intro),
	}
	if in.IdentityType == 1 {
		extra["identity_tag"] = strings.TrimSpace(in.IdentityTag)
	} else {
		extra["org_type_code"] = strings.TrimSpace(in.OrgTypeCode)
		extra["credit_code"] = strings.ToUpper(strings.TrimSpace(in.CreditCode))
		extra["main_delivery"] = strings.TrimSpace(in.MainDelivery)
	}
	rec := infra.Onboarding{
		ID: int64(ids.New()), UserID: userID, IdentityType: int16(in.IdentityType),
		Name: name, AvatarFileID: int64(in.AvatarFileID), OrgName: orgName, LicenseFileIDs: lic, Extra: extra,
	}
	if certified {
		if err := s.repo.SubmitApprovedOnboarding(ctx, rec); err != nil {
			return prfcontract.Onboarding{}, err
		}
		rec.Status = 1
	} else if err := s.repo.SubmitOnboarding(ctx, rec); err != nil {
		return prfcontract.Onboarding{}, err
	}
	rec.CreatedAt = time.Now().UTC()
	// V2.6：营业执照 OCR 仅作审核辅助，失败静默跳过（不阻断提交、不改变审核结果）
	// OCR 异步执行：不阻塞提交响应（腾讯云超时/限流不影响用户）
	if in.IdentityType == 2 && s.ocr != nil && s.media != nil && len(lic) > 0 {
		onboardingID, fileID := rec.ID, lic[0]
		go func() {
			bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			s.recognizeLicense(bg, onboardingID, fileID)
		}()
	}
	return toOnboarding(rec), nil
}

// recognizeLicense 调 OCR 识别营业执照并把字段写入 extra["ocr"]（尽力而为）。
func (s *Service) recognizeLicense(ctx context.Context, onboardingID, fileID int64) {
	url, err := s.media.URL(ctx, fileID, "orig")
	if err != nil || url == "" {
		return
	}
	res, err := s.ocr.Recognize(ctx, ports.OCRRequest{ImageURL: url, Purpose: "license"})
	if err != nil || len(res.Fields) == 0 {
		return
	}
	_ = s.repo.SetOnboardingExtra(ctx, onboardingID, "ocr", res.Fields)
}

// MyOnboarding 最近一次入驻申请（无记录返回空结构，不报错）。
func (s *Service) MyOnboarding(ctx context.Context, userID int64) (prfcontract.Onboarding, error) {
	o, err := s.repo.LatestOnboarding(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		return prfcontract.Onboarding{}, nil
	}
	if err != nil {
		return prfcontract.Onboarding{}, err
	}
	return toOnboarding(o), nil
}

// IsOnboarded 是否已通过入驻审核（供 policy `profile.onboarded` 与门槛校验使用）。
func (s *Service) IsOnboarded(ctx context.Context, userID int64) (bool, error) {
	return s.repo.IsOnboarded(ctx, userID)
}

// RevokeOnboarding 撤销已通过的入驻：账号回到「未入驻」，需重新提交审核。
func (s *Service) RevokeOnboarding(ctx context.Context, id, reviewerID int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return domain.ErrInvalidInput
	}
	ok, err := s.repo.RevokeOnboarding(ctx, id, reviewerID, reason)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotRevocable
	}
	return nil
}

// ListOnboardings 后台入驻审核列表。
func (s *Service) ListOnboardings(ctx context.Context, status int16, limit int) ([]prfcontract.Onboarding, error) {
	rows, err := s.repo.ListOnboardings(ctx, status, limit)
	if err != nil {
		return nil, err
	}
	out := make([]prfcontract.Onboarding, 0, len(rows))
	for _, o := range rows {
		out = append(out, toOnboarding(o))
	}
	return out, nil
}

// DecideOnboarding 后台审核入驻：status 1=通过 / 2=驳回（驳回必须写原因）。
func (s *Service) DecideOnboarding(ctx context.Context, id, reviewerID int64, pass bool, reason string) error {
	reason = strings.TrimSpace(reason)
	if !pass && reason == "" {
		return domain.ErrInvalidInput
	}
	status := int16(1)
	if !pass {
		status = 2
	}
	ok, err := s.repo.DecideOnboarding(ctx, id, reviewerID, status, reason)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrFieldLocked
	}
	if pass {
		if o, oerr := s.repo.OnboardingByID(ctx, id); oerr == nil {
			if aerr := s.applyOnboardingToCard(ctx, o); aerr != nil {
				return aerr
			}
		}
	}
	return nil
}

// applyOnboardingToCard 入驻通过后把身份/资料同步到名片，并通知检索层：
// 组织入驻 → 名片切换为企业/机构（名称=组织全称）；个人入驻 → 个人名片。
func (s *Service) applyOnboardingToCard(ctx context.Context, o infra.Onboarding) error {
	if o.UserID == 0 {
		return nil
	}
	// 入驻通过后写回身份事实源（不递增授权版本，避免刚入驻就被强制重新登录）。
	if s.identity != nil {
		if brief, err := s.identity.UserBrief(ctx, o.UserID); err == nil && brief.IdentityType != o.IdentityType {
			if err := s.identity.AssignIdentityType(ctx, o.UserID, o.IdentityType); err != nil {
				return err
			}
		}
	}
	cur, err := s.repo.GetByUserID(ctx, o.UserID)
	if errors.Is(err, infra.ErrNotFound) {
		if _, e := s.EnsureCard(ctx, o.UserID); e != nil {
			return e
		}
		cur, err = s.repo.GetByUserID(ctx, o.UserID)
	}
	if err != nil {
		return err
	}
	extra := o.Extra
	region, _ := extra["region_code"].(string)
	orgType, _ := extra["org_type_code"].(string)
	intro, _ := extra["intro"].(string)
	industry := toStrings(extra["industry_codes"])
	need := toStrings(extra["need_codes"])
	offer := toStrings(extra["offer_codes"])
	cur.IdentityType = o.IdentityType
	if o.IdentityType == 2 {
		cur.SubjectTypeCode = "organ"
		if strings.TrimSpace(o.OrgName) != "" {
			cur.Name = strings.TrimSpace(o.OrgName)
		}
		if orgType != "" {
			cur.OrgTypeCode = orgType
		}
	} else {
		cur.SubjectTypeCode = "person"
		if strings.TrimSpace(o.Name) != "" {
			cur.Name = strings.TrimSpace(o.Name)
		}
	}
	if region != "" {
		cur.RegionCode = region
	}
	if len(industry) > 0 {
		cur.IndustryCodes = industry
	}
	if len(need) > 0 {
		cur.NeedCodes = need
	}
	if len(offer) > 0 {
		cur.OfferCodes = offer
	}
	if delivery, _ := extra["main_delivery"].(string); strings.TrimSpace(delivery) != "" {
		cur.OrgDelivery = strings.TrimSpace(delivery)
	}
	if intro != "" {
		cur.Intro = intro
	}
	if o.AvatarFileID > 0 {
		cur.AvatarFileID = o.AvatarFileID
	}
	cur.SearchDocVersion++
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.Save(ctx, tx, cur); err != nil {
			return err
		}
		if s.bus == nil {
			return nil
		}
		if err := s.bus.Publish(ctx, tx, buildEvent(cur)); err != nil {
			return err
		}
		// 通知检索层：旧身份文档（user:/org:）下线
		payload, _ := json.Marshal(map[string]any{
			"user_id": strconv.FormatInt(o.UserID, 10), "identity_type": o.IdentityType,
		})
		ev := eventbus.Event{
			ID: ids.New().String(), Topic: "identity.IdentityTypeChanged.v1",
			OccurredAt: time.Now().UTC(), SpaceID: 1, Payload: payload,
		}
		return s.bus.Publish(ctx, tx, ev)
	})
}

// SyncOnboardingCards 补偿同步：已通过入驻但名片身份类型不一致的账号（幂等）。
func (s *Service) SyncOnboardingCards(ctx context.Context) (int, error) {
	list, err := s.repo.ListOnboardingCardMismatches(ctx, 200)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, o := range list {
		if err := s.applyOnboardingToCard(ctx, o); err != nil {
			continue
		}
		n++
	}
	return n, nil
}

func toStrings(v any) []string {
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return t
	}
	return nil
}

func toOnboarding(o infra.Onboarding) prfcontract.Onboarding {
	ocrFields, _ := o.Extra["ocr"].(map[string]any)
	ocrOut := map[string]string{}
	for k, v := range ocrFields {
		if s, ok := v.(string); ok {
			ocrOut[k] = s
		}
	}
	creditCode, _ := o.Extra["credit_code"].(string)
	region, _ := o.Extra["region_code"].(string)
	tag, _ := o.Extra["identity_tag"].(string)
	orgType, _ := o.Extra["org_type_code"].(string)
	delivery, _ := o.Extra["main_delivery"].(string)
	intro, _ := o.Extra["intro"].(string)
	industry := toStrings(o.Extra["industry_codes"])
	need := toStrings(o.Extra["need_codes"])
	offer := toStrings(o.Extra["offer_codes"])
	return prfcontract.Onboarding{
		ID: o.ID, UserID: o.UserID, IdentityType: prfcontract.Int16(o.IdentityType), Name: o.Name,
		AvatarFileID: o.AvatarFileID, OrgName: o.OrgName, LicenseFileIDs: prfcontract.FileIDList(o.LicenseFileIDs),
		Status: o.Status, RejectReason: o.RejectReason, CreatedAt: o.CreatedAt, ReviewedAt: o.ReviewedAt,
		RegionCode: region, IndustryCodes: industry, NeedCodes: need, OfferCodes: offer, OCR: ocrOut, CreditCode: creditCode,
		IdentityTag: tag, OrgTypeCode: orgType, MainDelivery: delivery, Intro: intro,
	}
}
