package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/obs"
	"catcube/internal/modules/verify/contract"
	"catcube/internal/modules/verify/internal/domain"
	"catcube/internal/modules/verify/internal/infra"
	"catcube/internal/shared/entityref"
	"catcube/pkg/ids"
)

// 扩展领域错误（映射到 10xxxx）。
var (
	ErrMaterialsRequired  = errors.New("verify: 该认证类型需上传材料（每类最多 3 项）")
	ErrIDCardMismatch     = errors.New("verify: 姓名/证件号与身份证照片识别结果不一致，请核对后重新提交")
	ErrNoPermission       = errors.New("verify: 无审核权限")
	ErrCertReasonRequired = errors.New("verify: 请填写撤销原因")
	ErrCertNotPending     = errors.New("verify: 认证不在待审核状态")
	ErrAffNotFound        = errors.New("verify: 归属记录不存在或已处理")
	ErrAffNotVerified     = errors.New("verify: 仅已核验的归属可设为主单位")
	ErrOrgAdminExists     = errors.New("verify: 该成员已是组织管理员")
	ErrInviteNotFound     = errors.New("verify: 邀请不存在或已确认")
	ErrOrgIDRequired      = errors.New("verify: 缺少目标组织")
	ErrRealnameRequired   = errors.New("verify: 请先完成实名认证")
	ErrOrgNotReady        = errors.New("verify: 组织不存在、已停用或尚未完成入驻")
	// ErrOnboardRequired 实名认证的前置：先完成身份核验（入驻）。
	ErrOnboardRequired = errors.New("verify: 请先完成身份核验（入驻）后再实名认证")
	// ErrRelationInvalid 组织关系认证入参不合法（主体组织/关联组织/关系描述/有效期）。
	ErrRelationInvalid  = errors.New("verify: 请选择关联组织，并填写关系名称（最多40字，有效期格式为 YYYY-MM-DD）")
	ErrAffAlreadyExists = errors.New("verify: 该用户已是组织成员")
	ErrCertPending      = errors.New("verify: 认证审核中，请勿重复提交")
	ErrIDCardMaterials  = errors.New("verify: 请上传身份证正反面两张图片")
	// ErrIdentityTypeNotAllowed 当前入驻身份不能申请该认证类型（个人/组织的申请范围不同）。
	ErrIdentityTypeNotAllowed = errors.New("当前入驻身份不可申请该认证")
)

// maxMaterialsDefault 每类认证/核验最多材料数（PRD 8.4）默认值；
// 可用 CATCUBE_VERIFY_MAX_MATERIALS 覆盖（见 Service.maxMaterials）。
const maxMaterialsDefault = 3

// maxMaterials 取生效的材料上限：Options.MaxMaterials>0 时以配置为准。
func (s *Service) maxMaterials() int {
	if s.maxMaterialsVal > 0 {
		return s.maxMaterialsVal
	}
	return maxMaterialsDefault
}

// CertifyFor 提交非实名类认证（2~5）：材料必填、进入平台/企业待审。
func (s *Service) CertifyFor(ctx context.Context, userID int64, in contract.CertifyInput) (contract.Cert, error) {
	// 身份与可申请认证类型必须匹配：个人只能申请个人认证/个人组织认证，组织只能申请组织关系认证。
	switch in.CertType {
	case contract.CertPersonal, contract.CertPersonEnterprise:
		if !s.identityTypeIs(ctx, userID, false) {
			return contract.Cert{}, ErrIdentityTypeNotAllowed
		}
	case contract.CertOrgRelation:
		if !s.identityTypeIs(ctx, userID, true) {
			return contract.Cert{}, ErrIdentityTypeNotAllowed
		}
	}
	return s.certify(ctx, userID, in, true)
}

// identityTypeIs 按名片当前身份判断（与小程序认证中心展示口径一致）。
func (s *Service) identityTypeIs(ctx context.Context, userID int64, org bool) bool {
	if s.policy == nil {
		return true // 测试/未装配时不阻断
	}
	capability := "profile.identity.personal"
	if org {
		capability = "profile.identity.org"
	}
	ok, err := s.policy.Has(ctx, s.policy.NewActor(userID, 1), capability)
	return err == nil && ok
}

// CertifyForAdmin 后台代组织提交认证：管理员已做主体核验，不再要求组织账号个人实名。
func (s *Service) CertifyForAdmin(ctx context.Context, userID int64, in contract.CertifyInput) (contract.Cert, error) {
	return s.certify(ctx, userID, in, false)
}

func (s *Service) certify(ctx context.Context, userID int64, in contract.CertifyInput, requireRealname bool) (contract.Cert, error) {
	switch in.CertType {
	case contract.CertPersonal, contract.CertPersonEnterprise, contract.CertEnterprise, contract.CertInstitution:
	case contract.CertOrgRelation:
		return s.certifyOrgRelation(ctx, userID, in, requireRealname)
	default:
		return contract.Cert{}, domain.ErrUnsupportedCertType
	}
	if !in.Agreed {
		return contract.Cert{}, domain.ErrAgreementRequired
	}
	if len(in.MaterialFileIDs) == 0 || len(in.MaterialFileIDs) > s.maxMaterials() {
		return contract.Cert{}, ErrMaterialsRequired
	}
	// 所有非实名认证均以通过实名认证为前提；后台代组织提交由管理员核验主体。
	if requireRealname {
		if ok, err := s.IsRealname(ctx, userID); err != nil || !ok {
			return contract.Cert{}, ErrRealnameRequired
		}
	}
	reviewerType := contract.ReviewerPlatform
	if in.CertType == contract.CertPersonEnterprise {
		if in.TargetOrgID == 0 {
			return contract.Cert{}, ErrOrgIDRequired
		}
		if err := s.requireOrgReady(ctx, in.TargetOrgID); err != nil {
			return contract.Cert{}, err
		}
		// 审核组织必须是入驻用户（个人组织身份认证与组织关系认证同一口径）
		if !s.onboarded(ctx, in.TargetOrgID) {
			return contract.Cert{}, ErrOrgNotReady
		}
		reviewerType = contract.ReviewerOrg
	}
	var extra []byte
	if len(in.Extra) > 0 {
		raw, _ := jsonMarshal(in.Extra)
		extra = raw
	}
	// 状态机 #3：仅「已驳回」记录重提时才走 rejected→pending 转移（首次提交无需转移）；
	// 已有待审记录则直接拒绝，避免同一类型堆多条 pending（线上曾出现同用户 4 条待审）。
	if latest, err := s.repo.LatestOfType(ctx, userID, in.CertType); err == nil {
		switch latest.Status {
		case contract.CertPending:
			return contract.Cert{}, ErrCertPending
		case contract.CertRejected:
			if _, err := s.engine.Apply(ctx, domain.MachineCert, latest.ID, domain.CertStateRejected, domain.CertEventSubmit, "user"); err != nil {
				return contract.Cert{}, err
			}
		}
	}
	rec := infra.Cert{ID: int64(ids.New()), UserID: userID, CertType: in.CertType,
		TargetOrgID: in.TargetOrgID, MaterialIDs: in.MaterialFileIDs, Status: contract.CertPending}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.InsertPending(ctx, tx, rec, reviewerType, extra); err != nil {
			return err
		}
		// 提交即通知审核方：此前只发了 Approved/Rejected，导致企业管理员收不到任何提醒，
		// 待审记录只能靠人工翻列表。
		if s.bus == nil {
			return nil
		}
		return s.bus.Publish(ctx, tx, contract.NewCertificationSubmitted(ids.New().String(),
			contract.CertificationPayload{
				UserID: userID, CertType: in.CertType, OrgID: in.TargetOrgID, ReviewerType: reviewerType,
			}))
	}); err != nil {
		return contract.Cert{}, err
	}
	if s.media != nil {
		for _, id := range in.MaterialFileIDs {
			_ = s.media.Own(ctx, id, fmt.Sprintf("user:%d", userID))
		}
	}
	return s.certDTO(ctx, rec), nil
}

// onboarded 是否已通过入驻审核（组织关系认证要求"审核组织必须是入驻用户"）。
func (s *Service) onboarded(ctx context.Context, userID int64) bool {
	if s.policy == nil {
		return true // 测试/未装配时不阻断
	}
	ok, err := s.policy.Has(ctx, s.policy.NewActor(userID, 1), "profile.onboarded")
	return err == nil && ok
}

// certifyOrgRelation 组织↔组织关系认证（理事单位/授权合作方/二级分会…）。
// 规则：主体组织固定为当前组织账号，不再由用户填写账号 ID；关联组织与主体组织都必须入驻；
// 审核人 = 关联组织管理员（对方确认）；有效期可选（不填=长期）。
func (s *Service) certifyOrgRelation(ctx context.Context, userID int64, in contract.CertifyInput, requireRealname bool) (contract.Cert, error) {
	if !in.Agreed {
		return contract.Cert{}, domain.ErrAgreementRequired
	}
	if len(in.MaterialFileIDs) == 0 || len(in.MaterialFileIDs) > s.maxMaterials() {
		return contract.Cert{}, ErrMaterialsRequired
	}
	// 主体组织就是当前组织账号，避免用户填写自己也不知道的账号 ID。
	anchorID := userID
	label := strings.TrimSpace(in.Extra["relation_label"])
	validUntil := strings.TrimSpace(in.Extra["valid_until"])
	if anchorID == 0 || in.TargetOrgID == 0 || anchorID == in.TargetOrgID || label == "" || len([]rune(label)) > 40 {
		return contract.Cert{}, ErrRelationInvalid
	}
	if validUntil != "" {
		if _, err := time.Parse("2006-01-02", validUntil); err != nil {
			return contract.Cert{}, ErrRelationInvalid
		}
	}
	if requireRealname {
		if ok, err := s.IsRealname(ctx, userID); err != nil || !ok {
			return contract.Cert{}, ErrRealnameRequired
		}
	}
	// 当前组织账号须仍是组织管理员（主体组织即本人组织）。
	// 历史入驻账号可能缺少 vfy_org_admin 记录，按当前组织账号自愈补一条管理员记录。
	if ok, err := s.repo.ActiveOrgAdmin(ctx, anchorID, userID); err != nil || !ok {
		if e := s.pool.InTx(ctx, func(tx db.Tx) error {
			return s.repo.UpsertActiveOrgAdmin(ctx, tx, int64(ids.New()), anchorID, userID)
		}); e != nil {
			return contract.Cert{}, ErrNoPermission
		}
	}
	// 两个组织都必须是入驻用户（关联组织即审核方）
	if !s.onboarded(ctx, anchorID) || !s.onboarded(ctx, in.TargetOrgID) {
		return contract.Cert{}, ErrOrgNotReady
	}
	// 同类型已有待审则不允许重复提交
	if latest, err := s.repo.LatestOfType(ctx, userID, contract.CertOrgRelation); err == nil && latest.Status == contract.CertPending {
		return contract.Cert{}, ErrCertPending
	}
	extra := map[string]string{
		"anchor_org_id":  strconv.FormatInt(anchorID, 10),
		"relation_label": label,
	}
	if validUntil != "" {
		extra["valid_until"] = validUntil
	}
	raw, _ := jsonMarshal(extra)
	rec := infra.Cert{
		ID: int64(ids.New()), UserID: userID, CertType: contract.CertOrgRelation,
		TargetOrgID: in.TargetOrgID, MaterialIDs: in.MaterialFileIDs, Status: contract.CertPending,
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.InsertPending(ctx, tx, rec, contract.ReviewerOrg, raw); err != nil {
			return err
		}
		if s.bus == nil {
			return nil
		}
		// 提交即通知审核方（关联组织管理员）
		return s.bus.Publish(ctx, tx, contract.NewCertificationSubmitted(ids.New().String(),
			contract.CertificationPayload{
				UserID: userID, CertType: contract.CertOrgRelation, OrgID: in.TargetOrgID,
				ReviewerType: contract.ReviewerOrg,
			}))
	}); err != nil {
		return contract.Cert{}, err
	}
	for _, id := range in.MaterialFileIDs {
		if s.media != nil {
			_ = s.media.Own(ctx, id, fmt.Sprintf("user:%d", userID))
		}
	}
	return s.certDTO(ctx, rec), nil
}

// RevokeCert 撤销已通过的认证：回到「已驳回/未认证」，并撤下对应标识与组织管理员关系。
func (s *Service) RevokeCert(ctx context.Context, certID, reviewerID int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ErrCertReasonRequired
	}
	c, err := s.repo.GetCert(ctx, certID)
	if err != nil {
		return err
	}
	if c.Status != contract.CertApproved {
		return ErrCertNotPending
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := s.repo.RevokeCert(ctx, tx, certID, reviewerID, reason); err != nil {
			return err
		}
		// 标识：实名 → realname；2~5 → verified（仅当该用户没有其它已通过认证时撤下）
		if c.CertType == contract.CertRealname {
			others, err := s.repo.HasOtherApprovedCert(ctx, c.UserID, certID, []int16{contract.CertRealname})
			if err != nil {
				return err
			}
			if !others {
				if err := s.repo.SetBadgeGrant(ctx, tx, "user", c.UserID, contract.BadgeRealname, false); err != nil {
					return err
				}
			}
		} else {
			subject := "user"
			if c.CertType == contract.CertEnterprise || c.CertType == contract.CertInstitution {
				subject = "org"
			}
			others, err := s.repo.HasOtherApprovedCert(ctx, c.UserID, certID,
				[]int16{2, 3, 4, 5})
			if err != nil {
				return err
			}
			if !others {
				if err := s.repo.SetBadgeGrant(ctx, tx, subject, c.UserID, contract.BadgeVerified, false); err != nil {
					return err
				}
			}
		}
		// 企业/机构认证撤销：解除该账号的组织管理员在任状态（realname.org 随之为 false）
		if c.CertType == contract.CertEnterprise || c.CertType == contract.CertInstitution {
			if err := s.repo.DeactivateOrgAdmin(ctx, tx, c.UserID, c.UserID); err != nil {
				return err
			}
		}
		if s.bus == nil {
			return nil
		}
		payload := contract.CertificationPayload{UserID: c.UserID, CertType: c.CertType, Reason: reason}
		return s.bus.Publish(ctx, tx, contract.NewCertificationRejected(ids.New().String(), payload))
	}); err != nil {
		return err
	}
	return nil
}

// ReviewCert 审核认证：平台（1~5 类）或组织管理员（个人企业身份）。
func (s *Service) ReviewCert(ctx context.Context, certID, reviewerID int64, reviewerType int16, pass bool, reason string) error {
	c, err := s.repo.GetCert(ctx, certID)
	if err != nil {
		return err
	}
	if c.Status != contract.CertPending {
		return ErrCertNotPending
	}
	if reviewerType == contract.ReviewerOrg {
		if c.ReviewerType != contract.ReviewerOrg && c.CertType != contract.CertPersonEnterprise {
			return ErrNoPermission
		}
		ok, err := s.repo.ActiveOrgAdmin(ctx, c.TargetOrgID, reviewerID)
		if err != nil || !ok {
			return ErrNoPermission
		}
	}
	status := contract.CertRejected
	event := domain.CertEventReject
	if pass {
		status = contract.CertApproved
		event = domain.CertEventApprove
		reason = ""
	}
	// 状态机 #3：待审核 → 已通过/已驳回
	if _, err := s.engine.Apply(ctx, domain.MachineCert, certID, domain.CertStatePending, event, "reviewer"); err != nil {
		return err
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := s.repo.DecideCert(ctx, tx, certID, reviewerID, status, reason); err != nil {
			return err
		}
		if !pass {
			if s.bus == nil {
				return nil
			}
			payload := contract.CertificationPayload{UserID: c.UserID, CertType: c.CertType, Reason: reason}
			return s.bus.Publish(ctx, tx, contract.NewCertificationRejected(ids.New().String(), payload))
		}
		// 通过：授 Badge（实名→realname；2~5→verified）
		badge := contract.BadgeVerified
		if c.CertType == contract.CertRealname {
			badge = contract.BadgeRealname
		}
		subject := "user"
		subjectID := c.UserID
		if c.CertType == contract.CertEnterprise || c.CertType == contract.CertInstitution {
			// 企业/机构认证：标识打在组织实体上（以申请人账号为组织主体存储，一期一致）
			subject = "org"
			subjectID = c.UserID
		}
		if err := s.repo.GrantBadge(ctx, tx, subject, subjectID, badge); err != nil {
			return err
		}
		// 企业/机构认证通过：申请人成为组织管理员（首任）
		if c.CertType == contract.CertEnterprise || c.CertType == contract.CertInstitution {
			if err := s.repo.UpsertActiveOrgAdmin(ctx, tx, int64(ids.New()), c.UserID, c.UserID); err != nil {
				return err
			}
		}
		// 个人组织认证通过：归属直接落"已核验"，名片单位与认证结果保持一致
		if c.CertType == contract.CertPersonEnterprise && c.TargetOrgID > 0 {
			role := ""
			if c.Extra != nil {
				if v, ok := c.Extra["role"]; ok && v != "" {
					role = v
				} else if v, ok := c.Extra["job_title"]; ok {
					role = v
				}
			}
			if err := s.repo.UpsertVerifiedAffiliation(ctx, tx, int64(ids.New()), c.UserID, c.TargetOrgID, reviewerID, role); err != nil {
				return err
			}
		}
		// 企业/机构认证通过：把当时的企业名称快照进 extra.org_name，
		// 以后改名即可与快照比对，发现"认证主体与显示名称不一致"。
		if c.CertType == contract.CertEnterprise || c.CertType == contract.CertInstitution {
			if name := s.displayName(ctx, c.UserID); name != "" {
				if err := s.repo.SetCertExtraKey(ctx, tx, certID, "org_name", name); err != nil {
					return err
				}
			}
		}
		if s.bus == nil {
			return nil
		}
		payload := contract.CertificationPayload{UserID: c.UserID, CertType: c.CertType, BadgeCode: badge}
		if c.CertType == contract.CertEnterprise || c.CertType == contract.CertInstitution {
			payload.OrgName = s.displayName(ctx, c.UserID)
			payload.OrgType = "企业"
			if c.CertType == contract.CertInstitution {
				payload.OrgType = "机构"
			}
		}
		return s.bus.Publish(ctx, tx, contract.NewCertificationApproved(ids.New().String(), payload))
	}); err != nil {
		return err
	}
	if c.CertType == contract.CertRealname {
		rs := int16(2)
		if pass {
			rs = 1
		}
		if err := s.identity.MarkRealname(ctx, c.UserID, rs); err != nil {
			return err
		}
	}
	obs.Default().Inc("catcube_cert_reviewed_total")
	return nil
}

// displayName 账号当前的展示名称（名片名称，经 entityref 解析，不直读画像表）。
func (s *Service) displayName(ctx context.Context, userID int64) string {
	if s.entities == nil || userID == 0 {
		return ""
	}
	info, err := s.entities.Resolve(ctx, entityref.Ref{Type: "user", ID: userID})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(info.Title)
}

// AdminCerts 后台认证列表（按类型/状态），实名类解密姓名。
func (s *Service) AdminCerts(ctx context.Context, certType, status int16, limit int) ([]contract.Cert, error) {
	rows, err := s.repo.AdminCerts(ctx, certType, status, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Cert, 0, len(rows))
	for _, c := range rows {
		item := s.certDTO(ctx, c)
		if c.CertType == 1 && len(c.RealNameEnc) > 0 && s.enc != nil {
			if raw, derr := s.enc.Decrypt(c.RealNameEnc); derr == nil {
				if item.Extra == nil {
					item.Extra = map[string]string{}
				}
				item.Extra["real_name"] = string(raw)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// PendingCerts 待审列表（平台/组织视角）。
func (s *Service) PendingCerts(ctx context.Context, reviewerType int16, orgID int64, limit int) ([]contract.Cert, error) {
	rows, err := s.repo.PendingCerts(ctx, reviewerType, orgID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Cert, 0, len(rows))
	for _, c := range rows {
		item := s.certDTO(ctx, c)
		// 实名类认证：列表直接展示姓名（解密后写入 extra.real_name，仅认证审核权限可见）。
		if c.CertType == 1 && len(c.RealNameEnc) > 0 && s.enc != nil {
			if raw, derr := s.enc.Decrypt(c.RealNameEnc); derr == nil {
				if item.Extra == nil {
					item.Extra = map[string]string{}
				}
				item.Extra["real_name"] = string(raw)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// PendingOrgCerts 企业管理员视角的待审认证（个人组织认证 cert_type=3）。
// 与 PendingAffiliations 的区别：那个查"归属关系"，这个查"认证申请"。
func (s *Service) PendingOrgCerts(ctx context.Context, reviewerID int64, limit int) ([]contract.Cert, error) {
	rows, err := s.repo.PendingOrgCerts(ctx, reviewerID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Cert, 0, len(rows))
	for _, c := range rows {
		out = append(out, s.certDTO(ctx, c))
	}
	return out, nil
}

// ApplyAffiliation 申请加入组织（一人多单位）。
func (s *Service) ApplyAffiliation(ctx context.Context, userID, orgID int64, role string, proofFileIDs []int64) (contract.Affiliation, error) {
	if orgID == 0 {
		return contract.Affiliation{}, ErrOrgIDRequired
	}
	if len(proofFileIDs) > s.maxMaterials() {
		return contract.Affiliation{}, ErrMaterialsRequired
	}
	if ok, err := s.IsRealname(ctx, userID); err != nil || !ok {
		return contract.Affiliation{}, ErrRealnameRequired
	}
	if err := s.requireOrgReady(ctx, orgID); err != nil {
		return contract.Affiliation{}, err
	}
	// 状态机 #4：仅已驳回的归属重新申请时才走 rejected→pending 转移
	if prev, err := s.repo.GetAffiliationByUserOrg(ctx, userID, orgID); err == nil && prev.Status == contract.AffRejected {
		if _, err := s.engine.Apply(ctx, domain.MachineAffiliation, prev.ID, domain.AffStateRejected, domain.AffEventApply, "user"); err != nil {
			return contract.Affiliation{}, err
		}
	}
	a := infra.Affiliation{ID: int64(ids.New()), UserID: userID, OrgID: orgID, Role: role, ProofIDs: proofFileIDs}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.InsertAffiliation(ctx, tx, a); err != nil {
			return err
		}
		if s.bus == nil {
			return nil
		}
		return s.bus.Publish(ctx, tx, contract.NewOrgAdminChanged(ids.New().String(),
			contract.OrgAdminPayload{OrgID: orgID, UserID: userID, Action: "affiliation_applied"}))
	}); err != nil {
		return contract.Affiliation{}, err
	}
	return toAffiliation(a), nil
}

// AffiliationsOfOrg 组织成员列表（后台组织管理）。
func (s *Service) AffiliationsOfOrg(ctx context.Context, orgID int64) ([]contract.Affiliation, error) {
	rows, err := s.repo.AffiliationsOfOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	s.fillAffNames(ctx, rows)
	out := make([]contract.Affiliation, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAffiliation(a))
	}
	return out, nil
}

// AssistAffiliation 管理端辅助加入组织：成员须已实名；运营方直接核验通过。
func (s *Service) AssistAffiliation(ctx context.Context, orgID, userID int64, role string, proofFileIDs []int64, operatorID int64) (contract.Affiliation, error) {
	if orgID == 0 || userID == 0 {
		return contract.Affiliation{}, ErrOrgIDRequired
	}
	if len(proofFileIDs) > s.maxMaterials() {
		return contract.Affiliation{}, ErrMaterialsRequired
	}
	if ok, err := s.IsRealname(ctx, userID); err != nil || !ok {
		return contract.Affiliation{}, ErrRealnameRequired
	}
	b, err := s.identity.UserBrief(ctx, orgID)
	if err != nil || b.Status != 0 {
		return contract.Affiliation{}, ErrOrgNotReady
	}
	a := infra.Affiliation{ID: int64(ids.New()), UserID: userID, OrgID: orgID, Role: role, ProofIDs: proofFileIDs, Status: contract.AffVerified}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.InsertVerifiedAffiliation(ctx, tx, a, operatorID); err != nil {
			return err
		}
		if s.bus == nil {
			return nil
		}
		payload := contract.AffiliationPayload{AffiliationID: a.ID, UserID: userID, OrgID: orgID, Status: contract.AffVerified}
		return s.bus.Publish(ctx, tx, contract.NewAffiliationVerified(ids.New().String(), payload))
	}); err != nil {
		return contract.Affiliation{}, err
	}
	return toAffiliation(a), nil
}

// RemoveAffiliation 管理端移除组织成员。
func (s *Service) RemoveAffiliation(ctx context.Context, orgID, userID, operatorID int64) error {
	ok, err := s.repo.RemoveAffiliation(ctx, orgID, userID, operatorID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrAffNotFound
	}
	return nil
}

// requireOrgReady 组织必须正常且已完成入驻（企业/机构认证入口已下线，不再作为前提）。
func (s *Service) requireOrgReady(ctx context.Context, orgID int64) error {
	b, err := s.identity.UserBrief(ctx, orgID)
	if err != nil || b.Status != 0 {
		return ErrOrgNotReady
	}
	if !s.onboarded(ctx, orgID) {
		return ErrOrgNotReady
	}
	return nil
}

// AffiliationsOf 归属列表（一人多单位：置灰/红框由 status 驱动）。
func (s *Service) AffiliationsOf(ctx context.Context, userID int64) ([]contract.Affiliation, error) {
	rows, err := s.repo.AffiliationsOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	s.fillAffNames(ctx, rows)
	out := make([]contract.Affiliation, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAffiliation(a))
	}
	return out, nil
}

// VerifyAffiliation 核验归属（组织管理员；先到先处理——首个处理者生效，其余因状态已变更被拒）。
func (s *Service) VerifyAffiliation(ctx context.Context, affID, reviewerID int64, pass bool, reason string) error {
	a, err := s.repo.GetAffiliation(ctx, affID)
	if err != nil {
		return ErrAffNotFound
	}
	ok, err := s.repo.ActiveOrgAdmin(ctx, a.OrgID, reviewerID)
	if err != nil || !ok {
		if !s.canReviewAsCertifiedOrg(ctx, a.OrgID, reviewerID) {
			return ErrNoPermission
		}
	}
	status := contract.AffRejected
	event := domain.AffEventReject
	if pass {
		status = contract.AffVerified
		event = domain.AffEventVerify
		reason = ""
	}
	// 状态机 #4：待核验 → 已核验/已驳回
	if _, err := s.engine.Apply(ctx, domain.MachineAffiliation, affID, domain.AffStatePending, event, "org_admin"); err != nil {
		return err
	}
	var decided bool
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		var err error
		decided, err = s.repo.DecideAffiliation(ctx, tx, affID, reviewerID, status, reason)
		if err != nil || !decided {
			return err
		}
		if s.bus == nil {
			return nil
		}
		payload := contract.AffiliationPayload{AffiliationID: affID, UserID: a.UserID, OrgID: a.OrgID, Status: status}
		return s.bus.Publish(ctx, tx, contract.NewAffiliationVerified(ids.New().String(), payload))
	}); err != nil {
		return err
	}
	if !decided {
		return ErrAffNotFound // 已被他人处理（先到先处理）
	}
	return nil
}

// SetPrimaryAffiliation 设为主单位（唯一）。
func (s *Service) SetPrimaryAffiliation(ctx context.Context, userID, affID int64) error {
	a, err := s.repo.GetAffiliation(ctx, affID)
	if err != nil || a.UserID != userID {
		return ErrAffNotFound
	}
	if a.Status != contract.AffVerified {
		return ErrAffNotVerified
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error { return s.repo.SetPrimary(ctx, tx, userID, affID) })
}

// PendingAffiliations 待核验列表（仅组织管理员可见）。
func (s *Service) PendingAffiliations(ctx context.Context, orgID, reviewerID int64, limit int) ([]contract.Affiliation, error) {
	ok, err := s.repo.ActiveOrgAdmin(ctx, orgID, reviewerID)
	if err != nil || !ok {
		if !s.canReviewAsCertifiedOrg(ctx, orgID, reviewerID) {
			return nil, ErrNoPermission
		}
	}
	rows, err := s.repo.PendingAffiliations(ctx, orgID, limit)
	if err != nil {
		return nil, err
	}
	s.fillAffNames(ctx, rows)
	out := make([]contract.Affiliation, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAffiliation(a))
	}
	return out, nil
}

// PendingAffiliationsForAdmin 当前登录用户作为组织管理员可审核的待核验列表（小程序企业端）。
func (s *Service) PendingAffiliationsForAdmin(ctx context.Context, userID int64, limit int) ([]contract.Affiliation, error) {
	rows, err := s.repo.PendingAffiliationsForAdmin(ctx, userID, limit)
	if err != nil {
		return nil, err
	}
	s.fillAffNames(ctx, rows)
	out := make([]contract.Affiliation, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAffiliation(a))
	}
	return out, nil
}

// PendingAffiliationsAll 平台后台待核验列表。
func (s *Service) PendingAffiliationsAll(ctx context.Context, limit int) ([]contract.Affiliation, error) {
	rows, err := s.repo.PendingAffiliationsAll(ctx, limit)
	if err != nil {
		return nil, err
	}
	s.fillAffNames(ctx, rows)
	out := make([]contract.Affiliation, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAffiliation(a))
	}
	return out, nil
}

// canReviewAsCertifiedOrg 已通过企业/机构认证的组织账号，或已通过个人企业身份认证的成员，可核验该组织归属。
func (s *Service) canReviewAsCertifiedOrg(ctx context.Context, orgID, reviewerID int64) bool {
	if reviewerID == orgID {
		for _, t := range []int16{contract.CertEnterprise, contract.CertInstitution} {
			if c, err := s.repo.LatestOfType(ctx, reviewerID, t); err == nil && c.Status == contract.CertApproved {
				return true
			}
		}
	}
	if c, err := s.repo.LatestOfType(ctx, reviewerID, contract.CertPersonEnterprise); err == nil &&
		c.Status == contract.CertApproved && c.TargetOrgID == orgID {
		return true
	}
	return false
}

// OverdueAffiliations 超期未核验归属（平台代处理队列；默认 >7 天）。
func (s *Service) OverdueAffiliations(ctx context.Context, days, limit int) ([]contract.Affiliation, error) {
	if days <= 0 {
		days = 7
	}
	rows, err := s.repo.OverdueAffiliations(ctx, days, limit)
	if err != nil {
		return nil, err
	}
	s.fillAffNames(ctx, rows)
	out := make([]contract.Affiliation, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAffiliation(a))
	}
	return out, nil
}

// ResolveAffiliation 平台代处理（组织管理员超 7 天未处理）。
func (s *Service) ResolveAffiliation(ctx context.Context, affID, operatorID int64, pass bool, reason string) error {
	status := contract.AffRejected
	event := domain.AffEventReject
	if pass {
		status = contract.AffVerified
		event = domain.AffEventVerify
		reason = "平台代处理"
	}
	if _, err := s.engine.Apply(ctx, domain.MachineAffiliation, affID, domain.AffStatePending, event, "platform"); err != nil {
		return err
	}
	var decided bool
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		var err error
		decided, err = s.repo.DecideAffiliation(ctx, tx, affID, operatorID, status, reason)
		return err
	}); err != nil {
		return err
	}
	if !decided {
		return ErrAffNotFound
	}
	obs.Default().Inc("catcube_affiliation_resolved_total")
	return nil
}

// InviteOrgAdmin 邀请组织管理员（需对方确认）。
func (s *Service) InviteOrgAdmin(ctx context.Context, orgID, inviterID, inviteeID int64) error {
	ok, err := s.repo.ActiveOrgAdmin(ctx, orgID, inviterID)
	if err != nil || !ok {
		return ErrNoPermission
	}
	if inviteeID == 0 {
		return ErrOrgIDRequired
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.InsertOrgAdmin(ctx, tx, int64(ids.New()), orgID, inviterID, inviteeID)
	})
}

// ConfirmOrgAdmin 被邀请人确认。
func (s *Service) ConfirmOrgAdmin(ctx context.Context, inviteID, userID int64) error {
	var ok bool
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		var err error
		ok, err = s.repo.ConfirmOrgAdmin(ctx, tx, inviteID, userID)
		return err
	}); err != nil {
		return err
	}
	if !ok {
		return ErrInviteNotFound
	}
	return nil
}

// OrgAdminsOf 管理员列表。
func (s *Service) OrgAdminsOf(ctx context.Context, orgID int64) ([]contract.OrgAdmin, error) {
	rows, err := s.repo.OrgAdminsOf(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.OrgAdmin, 0, len(rows))
	for _, a := range rows {
		out = append(out, contract.OrgAdmin{OrgID: a.OrgID, UserID: a.UserID, Status: a.Status})
	}
	return out, nil
}

// ResetOrgAdmin 平台重置（移除失联管理员/直接指派）。
func (s *Service) ResetOrgAdmin(ctx context.Context, orgID, operatorID, userID int64, remove bool) error {
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if remove {
			return s.repo.RemoveOrgAdmin(ctx, tx, orgID, userID, fmt.Sprintf("平台重置（操作者 %d）", operatorID))
		}
		return s.repo.UpsertActiveOrgAdmin(ctx, tx, int64(ids.New()), orgID, userID)
	})
}

// IsOrgAdmin 是否在任组织管理员。
func (s *Service) IsOrgAdmin(ctx context.Context, orgID, userID int64) (bool, error) {
	return s.repo.ActiveOrgAdmin(ctx, orgID, userID)
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func toAffiliation(a infra.Affiliation) contract.Affiliation {
	return contract.Affiliation{ID: a.ID, UserID: a.UserID, UserName: a.UserName, OrgID: a.OrgID, OrgName: a.OrgName, Role: a.Role,
		IsPrimary: a.IsPrimary, Status: a.Status, RejectReason: a.RejectReason, CreatedAt: a.CreatedAt, ProofFileIDs: a.ProofIDs}
}
