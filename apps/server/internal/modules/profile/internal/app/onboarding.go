package app

import (
	"context"
	"errors"
	"strings"
	"time"

	prfcontract "catcube/internal/modules/profile/contract"
	"catcube/internal/modules/profile/internal/domain"
	"catcube/internal/modules/profile/internal/infra"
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
	orgName := strings.TrimSpace(in.OrgName)
	lic := in.LicenseFileIDs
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
	rec := infra.Onboarding{
		ID: int64(ids.New()), UserID: userID, IdentityType: in.IdentityType,
		Name: name, AvatarFileID: in.AvatarFileID, OrgName: orgName, LicenseFileIDs: lic,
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
	return toOnboarding(rec), nil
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
	return nil
}

func toOnboarding(o infra.Onboarding) prfcontract.Onboarding {
	return prfcontract.Onboarding{
		ID: o.ID, UserID: o.UserID, IdentityType: o.IdentityType, Name: o.Name,
		AvatarFileID: o.AvatarFileID, OrgName: o.OrgName, LicenseFileIDs: o.LicenseFileIDs,
		Status: o.Status, RejectReason: o.RejectReason, CreatedAt: o.CreatedAt, ReviewedAt: o.ReviewedAt,
	}
}
