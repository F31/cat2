// Package app verify 应用服务：实名认证（实时二要素）、状态机执行、Badge 授予、结果回写。
package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/kernel/statemachine"
	idcontract "catcube/internal/modules/identity/contract"
	"catcube/internal/modules/verify/contract"
	"catcube/internal/modules/verify/internal/domain"
	"catcube/internal/modules/verify/internal/infra"
	"catcube/internal/ports"
	"catcube/internal/shared/entityref"
	mediacontract "catcube/internal/shared/media/contract"
	"catcube/pkg/ids"
	"catcube/pkg/mask"
)

// Repo 应用层所需仓储能力（PG 实现见 infra.Store）。
type Repo interface {
	Insert(ctx context.Context, tx db.Tx, c infra.Cert) error
	GetCert(ctx context.Context, id int64) (infra.Cert, error)
	LatestOfType(ctx context.Context, userID int64, certType int16) (infra.Cert, error)
	// LatestCertTypes 每个用户每类认证的最新状态（仅返回已通过的类型）。
	LatestCertTypes(ctx context.Context, userIDs []int64) (map[int64][]int16, error)
	// LatestApprovedCerts 每个用户每类最新一条且已通过的认证记录（带 extra/目标组织）。
	LatestApprovedCerts(ctx context.Context, userIDs []int64) (map[int64][]infra.Cert, error)
	// OrgRelationCertsByTargets 以指定组织为关联组织（target_org_id）的已通过组织关系认证。
	OrgRelationCertsByTargets(ctx context.Context, orgIDs []int64) (map[int64][]infra.Cert, error)
	InsertPending(ctx context.Context, tx db.Tx, c infra.Cert, reviewerType int16, extra []byte) error
	DecideCert(ctx context.Context, tx db.Tx, id, reviewerID int64, status int16, reason string) (bool, error)
	// SetCertExtraKey 往认证 extra 写键（认证通过时快照企业名称）。
	SetCertExtraKey(ctx context.Context, tx db.Tx, id int64, key, value string) error
	PendingCerts(ctx context.Context, reviewerType int16, orgID int64, limit int) ([]infra.Cert, error)
	// PendingOrgCerts 企业管理员视角的待审认证（reviewer_type=2 且目标组织在其管理下）。
	PendingOrgCerts(ctx context.Context, reviewerID int64, limit int) ([]infra.Cert, error)
	AdminCerts(ctx context.Context, certType, status int16, limit int) ([]infra.Cert, error)
	InsertAffiliation(ctx context.Context, tx db.Tx, a infra.Affiliation) error
	GetAffiliation(ctx context.Context, id int64) (infra.Affiliation, error)
	GetAffiliationByUserOrg(ctx context.Context, userID, orgID int64) (infra.Affiliation, error)
	PendingAffiliations(ctx context.Context, orgID int64, limit int) ([]infra.Affiliation, error)
	OverdueAffiliations(ctx context.Context, days, limit int) ([]infra.Affiliation, error)
	PendingAffiliationsForAdmin(ctx context.Context, userID int64, limit int) ([]infra.Affiliation, error)
	PendingAffiliationsAll(ctx context.Context, limit int) ([]infra.Affiliation, error)
	AffiliationsOf(ctx context.Context, userID int64) ([]infra.Affiliation, error)
	AffiliationsOfOrg(ctx context.Context, orgID int64) ([]infra.Affiliation, error)
	InsertVerifiedAffiliation(ctx context.Context, tx db.Tx, a infra.Affiliation, reviewerID int64) error
	RemoveAffiliation(ctx context.Context, orgID, userID, operatorID int64) (bool, error)
	DecideAffiliation(ctx context.Context, tx db.Tx, id, reviewerID int64, status int16, reason string) (bool, error)
	SetPrimary(ctx context.Context, tx db.Tx, userID, id int64) error
	InsertOrgAdmin(ctx context.Context, tx db.Tx, id, orgID, inviterID, inviteeID int64) error
	ConfirmOrgAdmin(ctx context.Context, tx db.Tx, inviteID, userID int64) (bool, error)
	UpsertActiveOrgAdmin(ctx context.Context, tx db.Tx, id, orgID, userID int64) error
	// UpsertVerifiedAffiliation 个人组织认证通过后把归属落成已核验。
	UpsertVerifiedAffiliation(ctx context.Context, tx db.Tx, id, userID, orgID, reviewerID int64, role string) error
	RemoveOrgAdmin(ctx context.Context, tx db.Tx, orgID, userID int64, reason string) error
	OrgAdminsOf(ctx context.Context, orgID int64) ([]infra.OrgAdmin, error)
	ActiveOrgAdmin(ctx context.Context, orgID, userID int64) (bool, error)
	LatestRealname(ctx context.Context, userID int64) (infra.Cert, error)
	LatestApprovedRealname(ctx context.Context, userID int64) (infra.Cert, error)
	LatestApprovedRealnames(ctx context.Context, userIDs []int64) ([]infra.Cert, error)
	CertsOf(ctx context.Context, userID int64) ([]infra.Cert, error)
	// CertsOfType 某账号某类认证记录（全部状态，用于个人组织信息多条）。
	CertsOfType(ctx context.Context, userID int64, certType int16) ([]infra.Cert, error)
	// CertsOfTypeMany 批量取某类认证记录。
	CertsOfTypeMany(ctx context.Context, userIDs []int64, certType int16) (map[int64][]infra.Cert, error)
	// DeleteCert 删除未通过/未认证的个人组织条目（调用方校验状态）。
	DeleteCert(ctx context.Context, tx db.Tx, id int64) error
	GrantBadge(ctx context.Context, tx db.Tx, subjectType string, subjectID int64, code string) error
	RevokeCert(ctx context.Context, tx db.Tx, certID, reviewerID int64, reason string) (bool, error)
	HasOtherApprovedCert(ctx context.Context, userID, excludeID int64, types []int16) (bool, error)
	DeactivateOrgAdmin(ctx context.Context, tx db.Tx, orgID, userID int64) error
	BadgesOf(ctx context.Context, subjectType string, subjectID int64) ([]contract.Badge, error)
	BadgesOfMany(ctx context.Context, refs []entityref.Ref) (map[string][]contract.Badge, error)
	BadgeDefs(ctx context.Context) ([]infra.BadgeDef, error)
	UpsertBadgeDef(ctx context.Context, tx db.Tx, d infra.BadgeDef) error
	SetBadgeGrant(ctx context.Context, tx db.Tx, subjectType string, subjectID int64, code string, grant bool) error
}

// Options 构造参数。
type Options struct {
	Repo         Repo
	Pool         *db.Pool
	Bus          *eventbus.Bus
	Verify       ports.RealnameVerify
	Identity     idcontract.Facade
	Encrypt      *sensitive.Encryptor
	ManualReview bool
	Media        mediacontract.Facade
	OCR          ports.OCR
	OCRReject    bool
	Entities     *entityref.Registry
	// Policy 能力判定（组织关系认证要求"审核组织是入驻用户"）
	Policy *policy.Engine
	// MaxMaterials 每类认证/核验材料上限（0=用默认 3，可由 CATCUBE_VERIFY_MAX_MATERIALS 配置）
	MaxMaterials int
}

// Service 认证应用服务。
type Service struct {
	repo         Repo
	pool         *db.Pool
	bus          *eventbus.Bus
	verify       ports.RealnameVerify
	identity     idcontract.Facade
	enc          *sensitive.Encryptor
	engine       *statemachine.Engine
	manualReview bool
	media        mediacontract.Facade
	ocr          ports.OCR
	ocrReject    bool
	entities     *entityref.Registry
	policy       *policy.Engine
	// maxMaterialsVal 每类认证/核验材料上限（0=默认），来自配置。
	maxMaterialsVal int
}

func New(o Options) *Service {
	return &Service{repo: o.Repo, pool: o.Pool, bus: o.Bus, verify: o.Verify,
		identity: o.Identity, enc: o.Encrypt, engine: statemachine.NewEngine(nil),
		manualReview: o.ManualReview, media: o.Media, ocr: o.OCR, ocrReject: o.OCRReject,
		entities: o.Entities, policy: o.Policy, maxMaterialsVal: o.MaxMaterials}
}

// fillAffNames 给归属记录补用户/组织名称（entityref：user / org），不再跨模块查画像表。
// 同一次调用内按 ID 缓存，列表里同一用户/组织只解析一次。
func (s *Service) fillAffNames(ctx context.Context, list []infra.Affiliation) {
	if s.entities == nil || len(list) == 0 {
		return
	}
	cache := make(map[string]string, len(list)*2)
	title := func(typ string, id int64) string {
		key := typ + ":" + strconv.FormatInt(id, 10)
		if v, ok := cache[key]; ok {
			return v
		}
		info, err := s.entities.Resolve(ctx, entityref.Ref{Type: typ, ID: id})
		if err != nil {
			cache[key] = ""
		} else {
			cache[key] = info.Title
		}
		return cache[key]
	}
	for i := range list {
		list[i].UserName = title("user", list[i].UserID)
		list[i].OrgName = title("org", list[i].OrgID)
	}
}

// Certify 提交认证（一期仅实名）：状态机校验 → 二要素实时核验 → 落库/授标/发事件 → 回写 identity。
func (s *Service) Certify(ctx context.Context, userID int64, in contract.CertifyInput) (contract.Cert, error) {
	// 身份核验（入驻）是实名认证的前置环节
	if s.policy != nil && in.CertType == contract.CertRealname {
		if ok, err := s.policy.Has(ctx, s.policy.NewActor(userID, 1), "profile.onboarded"); err == nil && !ok {
			return contract.Cert{}, ErrOnboardRequired
		}
	}
	if s.manualReview && in.CertType == contract.CertRealname {
		return s.certifyManual(ctx, userID, in)
	}
	if in.CertType != contract.CertRealname {
		return contract.Cert{}, domain.ErrUnsupportedCertType
	}
	if !in.Agreed {
		return contract.Cert{}, domain.ErrAgreementRequired
	}
	if !domain.ValidName(in.RealName) {
		return contract.Cert{}, domain.ErrNameRequired
	}
	if !domain.ValidIDCard(in.IDCardNo) {
		return contract.Cert{}, domain.ErrInvalidIDCard
	}

	latest, err := s.repo.LatestRealname(ctx, userID)
	has := err == nil
	if err != nil && !errors.Is(err, infra.ErrNotFound) {
		return contract.Cert{}, err
	}
	cur := domain.StateOf(latest.Status, has)
	if cur == domain.StateVerified {
		return contract.Cert{}, domain.ErrAlreadyVerified
	}

	// 进入「核验中」（未实名 submit / 失败后 retry）
	enterEvent := domain.EventSubmit
	if cur == domain.StateFailed {
		enterEvent = domain.EventRetry
	}
	if _, err := s.engine.Apply(ctx, domain.RealnameMachine, userID, cur, enterEvent, "user"); err != nil {
		return contract.Cert{}, err
	}

	matched, verr := s.verify.Verify(ctx, in.RealName, in.IDCardNo)
	if verr != nil {
		return contract.Cert{}, fmt.Errorf("%w: %v", domain.ErrUpstream, verr)
	}

	// 结束「核验中」→ 已实名 / 核验失败
	status := contract.CertRejected
	reason := domain.RejectReason
	exitEvent := domain.EventFail
	if matched {
		status = contract.CertApproved
		reason = ""
		exitEvent = domain.EventPass
	}
	if _, err := s.engine.Apply(ctx, domain.RealnameMachine, userID, domain.StateReviewing, exitEvent, "system"); err != nil {
		return contract.Cert{}, err
	}

	var nameEnc, idEnc []byte
	if s.enc != nil {
		nameEnc, _ = s.enc.Encrypt([]byte(in.RealName))
		idEnc, _ = s.enc.Encrypt([]byte(in.IDCardNo))
	}
	rec := infra.Cert{
		ID: int64(ids.New()), UserID: userID, CertType: in.CertType,
		RealNameEnc: nameEnc, IDNoEnc: idEnc, Status: status, RejectReason: reason,
	}

	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.Insert(ctx, tx, rec); err != nil {
			return err
		}
		if status == contract.CertApproved {
			if err := s.repo.GrantBadge(ctx, tx, "user", userID, contract.BadgeRealname); err != nil {
				return err
			}
		}
		if s.bus == nil {
			return nil
		}
		payload := contract.CertificationPayload{UserID: userID, CertType: in.CertType}
		if status == contract.CertApproved {
			payload.BadgeCode = contract.BadgeRealname
			return s.bus.Publish(ctx, tx, contract.NewCertificationApproved(ids.New().String(), payload))
		}
		payload.Reason = reason
		return s.bus.Publish(ctx, tx, contract.NewCertificationRejected(ids.New().String(), payload))
	}); err != nil {
		return contract.Cert{}, err
	}

	// 回写 identity（经 contract，不读 idn_user）
	rs := int16(2)
	if status == contract.CertApproved {
		rs = 1
	}
	if err := s.identity.MarkRealname(ctx, userID, rs); err != nil {
		return contract.Cert{}, err
	}
	return s.certDTO(ctx, rec), nil
}

// certifyManual 实名人工审核：本地严格校验 + 身份证正反面材料，进入平台待审。
func (s *Service) certifyManual(ctx context.Context, userID int64, in contract.CertifyInput) (contract.Cert, error) {
	if in.CertType != contract.CertRealname {
		return contract.Cert{}, domain.ErrUnsupportedCertType
	}
	if !in.Agreed {
		return contract.Cert{}, domain.ErrAgreementRequired
	}
	if !domain.ValidName(in.RealName) {
		return contract.Cert{}, domain.ErrNameRequired
	}
	if !domain.ValidIDCardStrict(in.IDCardNo) {
		return contract.Cert{}, domain.ErrInvalidIDCard
	}
	if len(in.MaterialFileIDs) != 2 {
		return contract.Cert{}, ErrIDCardMaterials
	}
	// 已通过实名后仍允许"修改认证信息"：提交一条新的待审记录，当前认证在审核期间继续有效，
	// 审核通过后以最新记录为准。仅当提交内容与当前认证完全一致时按幂等处理（ErrAlreadyVerified）。
	// 姓名变更仍会由 profile 重置实名状态（0），那条路径照样可用。
	realnameReset := false
	if brief, berr := s.identity.UserBrief(ctx, userID); berr == nil {
		realnameReset = brief.RealnameStatus != 1
	}
	if latest, err := s.repo.LatestRealname(ctx, userID); err == nil {
		switch latest.Status {
		case contract.CertApproved:
			if !realnameReset && s.sameAsCert(latest, in.RealName, in.IDCardNo) {
				return contract.Cert{}, domain.ErrAlreadyVerified
			}
		case contract.CertPending:
			return contract.Cert{}, ErrCertPending
		}
	} else if !errors.Is(err, infra.ErrNotFound) {
		return contract.Cert{}, err
	}
	if s.enc == nil {
		return contract.Cert{}, errors.New("verify: 加密未配置")
	}
	nameEnc, err := s.enc.Encrypt([]byte(strings.TrimSpace(in.RealName)))
	if err != nil {
		return contract.Cert{}, err
	}
	idEnc, err := s.enc.Encrypt([]byte(strings.TrimSpace(in.IDCardNo)))
	if err != nil {
		return contract.Cert{}, err
	}
	rec := infra.Cert{
		ID: int64(ids.New()), UserID: userID, CertType: in.CertType,
		RealNameEnc: nameEnc, IDNoEnc: idEnc, MaterialIDs: in.MaterialFileIDs,
		Status: contract.CertPending,
	}
	extra := map[string]string{}
	for k, v := range in.Extra {
		extra[k] = v
	}
	if s.ocr != nil && s.media != nil && len(in.MaterialFileIDs) > 0 {
		ocrExtra, mismatch := s.precheckIDCard(ctx, in.MaterialFileIDs[0], in.RealName, in.IDCardNo)
		for k, v := range ocrExtra {
			extra[k] = v
		}
		if mismatch && s.ocrReject {
			return contract.Cert{}, ErrIDCardMismatch
		}
	}
	if len(extra) > 0 {
		rec.Extra = extra
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.Insert(ctx, tx, rec)
	}); err != nil {
		return contract.Cert{}, err
	}
	// 身份证/资质材料属于用户私有文件：记录归属，公开媒体接口不能越权读取。
	if s.media != nil {
		for _, id := range in.MaterialFileIDs {
			_ = s.media.Own(ctx, id, fmt.Sprintf("user:%d", userID))
		}
	}
	// 审核中：identity 先回到未实名（不授予权益），审核通过后再置为已实名。
	if err := s.identity.MarkRealname(ctx, userID, 0); err != nil {
		return contract.Cert{}, err
	}
	return s.certDTO(ctx, rec), nil
}

// precheckIDCard 对身份证正面做 OCR 预检：姓名/证件号一致性 + 质量警告。
// 只写比对结果与质量标记，不落 OCR 姓名/证件号明文。
func (s *Service) precheckIDCard(ctx context.Context, fileID int64, realName, idNo string) (map[string]string, bool) {
	extra := map[string]string{"ocr_status": "error"}
	_, data, err := s.media.Raw(ctx, fileID)
	if err != nil || len(data) == 0 {
		slog.Warn("verify OCR: 读取身份证图片失败", "err", err)
		return extra, false
	}
	res, err := s.ocr.Recognize(ctx, ports.OCRRequest{
		ImageBase64: base64.StdEncoding.EncodeToString(data),
		CardSide:    "FRONT",
		Purpose:     "cert",
	})
	if err != nil {
		if errors.Is(err, ports.ErrOCRDisabled) {
			return nil, false
		}
		slog.Warn("verify OCR: 识别失败", "err", err)
		return extra, false
	}
	ocrName := normalizeName(res.Fields["name"])
	ocrID := strings.ToUpper(strings.TrimSpace(res.Fields["id_card_no"]))
	if ocrName == "" || ocrID == "" {
		slog.Warn("verify OCR: 未识别到姓名/证件号")
		return extra, false
	}
	nameMatch := ocrName == normalizeName(realName)
	idMatch := ocrID == strings.ToUpper(strings.TrimSpace(idNo))
	status := "match"
	if !nameMatch || !idMatch {
		status = "mismatch"
	}
	extra["ocr_status"] = status
	extra["ocr_name_match"] = boolText(nameMatch)
	extra["ocr_id_match"] = boolText(idMatch)
	if q := res.Fields["quality"]; q != "" {
		extra["ocr_quality"] = q
	}
	if w := res.Fields["warnings"]; w != "" {
		extra["ocr_warnings"] = w
	}
	slog.Info("verify OCR 预检完成", "status", status, "name_match", nameMatch, "id_match", idMatch,
		"quality", extra["ocr_quality"])
	return extra, !nameMatch || !idMatch
}

func normalizeName(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), " ", "")
}

func boolText(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// CertsOf 认证记录。
func (s *Service) CertsOf(ctx context.Context, userID int64) ([]contract.Cert, error) {
	rows, err := s.repo.CertsOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Cert, 0, len(rows))
	for _, r := range rows {
		// 个人组织信息的「暂不认证」条目不是认证记录，仅在个人组织信息接口返回
		if r.CertType == contract.CertPersonEnterprise && r.Status == contract.CertUnverified {
			continue
		}
		out = append(out, s.certDTO(ctx, r))
	}
	return out, nil
}

// RealnameInfos 批量查询最近一条已通过实名记录的后台摘要（证件号脱敏）。
func (s *Service) RealnameInfos(ctx context.Context, userIDs []int64) ([]contract.RealnameInfo, error) {
	certs, err := s.repo.LatestApprovedRealnames(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	out := make([]contract.RealnameInfo, 0, len(certs))
	for _, c := range certs {
		info := contract.RealnameInfo{UserID: c.UserID, Status: c.Status, SubmittedAt: c.SubmitterAt}
		if s.enc != nil {
			if raw, derr := s.enc.Decrypt(c.RealNameEnc); derr == nil {
				info.RealName = string(raw)
			}
			if raw, derr := s.enc.Decrypt(c.IDNoEnc); derr == nil {
				info.IDCardMasked = mask.IDCard(string(raw))
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// RealnameDetail 实名审核详情：解密姓名/证件号并返回正反面材料。
// MyRealname 本人最近一次实名认证信息（编辑/重新提交时回填姓名、证件号与正反面材料）。
func (s *Service) MyRealname(ctx context.Context, userID int64) (contract.RealnameDetail, error) {
	c, err := s.repo.LatestRealname(ctx, userID)
	if err != nil {
		if errors.Is(err, infra.ErrNotFound) {
			return contract.RealnameDetail{}, nil
		}
		return contract.RealnameDetail{}, err
	}
	out := contract.RealnameDetail{
		CertID: c.ID, UserID: c.UserID, MaterialFileIDs: c.MaterialIDs,
		Status: c.Status, SubmittedAt: c.SubmitterAt, Extra: c.Extra,
	}
	if s.enc != nil {
		if raw, derr := s.enc.Decrypt(c.RealNameEnc); derr == nil {
			out.RealName = string(raw)
		}
		if raw, derr := s.enc.Decrypt(c.IDNoEnc); derr == nil {
			out.IDCardNo = string(raw)
		}
	}
	return out, nil
}

func (s *Service) RealnameDetail(ctx context.Context, certID int64) (contract.RealnameDetail, error) {
	c, err := s.repo.GetCert(ctx, certID)
	if err != nil {
		return contract.RealnameDetail{}, err
	}
	if c.CertType != contract.CertRealname {
		return contract.RealnameDetail{}, domain.ErrUnsupportedCertType
	}
	out := contract.RealnameDetail{
		CertID: c.ID, UserID: c.UserID, MaterialFileIDs: c.MaterialIDs,
		Status: c.Status, SubmittedAt: c.SubmitterAt, Extra: c.Extra,
	}
	if s.enc != nil {
		if raw, derr := s.enc.Decrypt(c.RealNameEnc); derr == nil {
			out.RealName = string(raw)
		}
		if raw, derr := s.enc.Decrypt(c.IDNoEnc); derr == nil {
			out.IDCardNo = string(raw)
		}
	}
	return out, nil
}

// BadgesOf 某实体标识。
func (s *Service) BadgesOf(ctx context.Context, ref entityref.Ref) ([]contract.Badge, error) {
	return s.repo.BadgesOf(ctx, ref.Type, ref.ID)
}
func (s *Service) BadgesOfMany(ctx context.Context, refs []entityref.Ref) (map[string][]contract.Badge, error) {
	return s.repo.BadgesOfMany(ctx, refs)
}

// CertLabelsOf 某账号已通过的认证展示标签（按类型升序）。
func (s *Service) CertLabelsOf(ctx context.Context, userID int64) ([]string, error) {
	m, err := s.CertLabelsOfMany(ctx, []int64{userID})
	if err != nil {
		return nil, err
	}
	return m[userID], nil
}

// CertLabelsOfMany 批量取认证展示标签（列表页避免 N+1）。
func (s *Service) CertLabelsOfMany(ctx context.Context, userIDs []int64) (map[int64][]string, error) {
	m, err := s.repo.LatestCertTypes(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]string, len(m))
	for uid, types := range m {
		labels := make([]string, 0, len(types))
		for _, t := range types {
			if l := certLabel(t); l != "" {
				labels = append(labels, l)
			}
		}
		if len(labels) > 0 {
			out[uid] = labels
		}
	}
	// 组织关系认证：关联组织（target_org_id）同样展示「组织关系认证」标签。
	targetRelations, err := s.repo.OrgRelationCertsByTargets(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	relationLabel := certLabel(contract.CertOrgRelation)
	for uid, certs := range targetRelations {
		if len(certs) == 0 {
			continue
		}
		labels := out[uid]
		found := false
		for _, l := range labels {
			if l == relationLabel {
				found = true
				break
			}
		}
		if !found {
			out[uid] = append(labels, relationLabel)
		}
	}
	return out, nil
}

// certDetail 按认证展示定义拼接明细（字段来自 cert.extra；组织名称来自实体解析）。
// 展示哪些字段完全由 certDisplay 决定，不在页面/接口里针对具体账号写死。
func (s *Service) certDetail(ctx context.Context, c infra.Cert) string {
	def, ok := certDisplay[c.CertType]
	if !ok {
		return ""
	}
	orgName := func(src certOrgSource) string {
		if s.entities == nil || src == certOrgNone {
			return ""
		}
		var orgID int64
		switch src {
		case certOrgTarget:
			orgID = c.TargetOrgID
		case certOrgSelf:
			orgID = c.UserID
		case certOrgAnchor:
			if v := strings.TrimSpace(c.Extra["anchor_org_id"]); v != "" {
				orgID, _ = strconv.ParseInt(v, 10, 64)
			}
		}
		if orgID == 0 {
			return ""
		}
		info, err := s.entities.Resolve(ctx, entityref.Ref{Type: "org", ID: orgID})
		if err != nil {
			return ""
		}
		return strings.TrimSpace(info.Title)
	}
	parts := make([]string, 0, len(def.fields))
	for _, f := range def.fields {
		v := ""
		if f.key != "" {
			v = strings.TrimSpace(c.Extra[f.key])
		}
		if v == "" && f.org != certOrgNone {
			v = orgName(f.org)
		}
		if v == "" {
			continue
		}
		if f.label == "" {
			parts = append(parts, v)
		} else {
			parts = append(parts, f.label+"："+v)
		}
	}
	return strings.Join(parts, " · ")
}

// CertMarksOf 某账号已通过认证的展示内容（名称 + 明细）。
func (s *Service) CertMarksOf(ctx context.Context, userID int64) ([]contract.CertMark, error) {
	m, err := s.CertMarksOfMany(ctx, []int64{userID})
	if err != nil {
		return nil, err
	}
	return m[userID], nil
}

// CertMarksOfMany 批量取已通过认证的展示内容。
func (s *Service) CertMarksOfMany(ctx context.Context, userIDs []int64) (map[int64][]contract.CertMark, error) {
	m, err := s.repo.LatestApprovedCerts(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]contract.CertMark, len(m))
	for uid, certs := range m {
		marks := s.buildCertMarks(ctx, certs)
		if len(marks) > 0 {
			out[uid] = marks
		}
	}
	// 组织关系认证也展示在关联组织（target_org_id）的名片上。
	targetRelations, err := s.repo.OrgRelationCertsByTargets(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	for uid, certs := range targetRelations {
		if len(certs) == 0 {
			continue
		}
		marks := s.buildCertMarks(ctx, certs)
		if len(marks) == 0 {
			continue
		}
		existing := make(map[string]bool, len(out[uid]))
		for _, mk := range out[uid] {
			existing[mk.Label+"\x00"+mk.Detail] = true
		}
		for _, mk := range marks {
			key := mk.Label + "\x00" + mk.Detail
			if existing[key] {
				continue
			}
			existing[key] = true
			out[uid] = append(out[uid], mk)
		}
	}
	return out, nil
}

// PersonalIdentityOf 个人身份展示信息（个人认证 identity_label + 个人组织认证所属组织/职务）。
func (s *Service) PersonalIdentityOf(ctx context.Context, userID int64) (contract.PersonalIdentity, error) {
	m, err := s.repo.LatestApprovedCerts(ctx, []int64{userID})
	if err != nil {
		return contract.PersonalIdentity{}, err
	}
	return s.buildPersonalIdentity(ctx, m[userID]), nil
}

// PersonalIdentitiesOfMany 批量取个人身份展示信息。
func (s *Service) PersonalIdentitiesOfMany(ctx context.Context, userIDs []int64) (map[int64]contract.PersonalIdentity, error) {
	m, err := s.repo.LatestApprovedCerts(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]contract.PersonalIdentity, len(m))
	for uid, certs := range m {
		out[uid] = s.buildPersonalIdentity(ctx, certs)
	}
	return out, nil
}

func (s *Service) buildPersonalIdentity(ctx context.Context, certs []infra.Cert) contract.PersonalIdentity {
	var out contract.PersonalIdentity
	var orgID int64
	for _, c := range certs {
		switch c.CertType {
		case contract.CertPersonal:
			if v := strings.TrimSpace(c.Extra["identity_label"]); v != "" {
				out.IdentityLabel = v
			}
		case contract.CertPersonEnterprise:
			if v := strings.TrimSpace(c.Extra["position"]); v != "" {
				out.Position = v
			}
			if c.TargetOrgID > 0 {
				orgID = c.TargetOrgID
			}
		}
	}
	if orgID > 0 && s.entities != nil {
		if info, err := s.entities.Resolve(ctx, entityref.Ref{Type: "org", ID: orgID}); err == nil {
			out.OrgName = strings.TrimSpace(info.Title)
		}
	}
	return out
}

func (s *Service) buildCertMarks(ctx context.Context, certs []infra.Cert) []contract.CertMark {
	out := make([]contract.CertMark, 0, len(certs))
	for _, c := range certs {
		label := certLabel(c.CertType)
		if label == "" {
			continue
		}
		out = append(out, contract.CertMark{CertType: c.CertType, Label: label, Detail: s.certDetail(ctx, c)})
	}
	return out
}

// BadgeDefs 标识定义列表（后台配置）。
func (s *Service) BadgeDefs(ctx context.Context) ([]infra.BadgeDef, error) {
	return s.repo.BadgeDefs(ctx)
}

// UpsertBadgeDef 新增/更新标识定义。
func (s *Service) UpsertBadgeDef(ctx context.Context, code, label string, level int16, style []byte) error {
	if code == "" || label == "" {
		return domain.ErrUnsupportedCertType
	}
	if level < 1 {
		level = 1
	}
	if level > 3 {
		level = 3
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.UpsertBadgeDef(ctx, tx, infra.BadgeDef{Code: code, Label: label, Level: level, Style: style})
	})
}

// SetBadgeGrant 授予/撤销标识（后台代操作）。
func (s *Service) SetBadgeGrant(ctx context.Context, subjectType string, subjectID int64, code string, grant bool) error {
	if subjectType != "user" && subjectType != "org" {
		return domain.ErrUnsupportedCertType
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.SetBadgeGrant(ctx, tx, subjectType, subjectID, code, grant)
	})
}

// IsOrgCertified 是否已通过企业/机构认证（type 4/5 且已通过）。
func (s *Service) IsOrgCertified(ctx context.Context, userID int64) (bool, error) {
	for _, t := range []int16{contract.CertEnterprise, contract.CertInstitution} {
		c, err := s.repo.LatestOfType(ctx, userID, t)
		if errors.Is(err, infra.ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		if c.Status == contract.CertApproved {
			return true, nil
		}
	}
	return false, nil
}

// IsRealname 是否已实名。
func (s *Service) IsRealname(ctx context.Context, userID int64) (bool, error) {
	c, err := s.repo.LatestRealname(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return c.Status == contract.CertApproved, nil
}

// sameAsCert 判断提交的实名信息是否与当前已通过的认证完全一致（一致则按幂等处理，不新建待审记录）。
func (s *Service) sameAsCert(c infra.Cert, realName, idCardNo string) bool {
	if s.enc == nil {
		return false
	}
	name, err := s.enc.Decrypt(c.RealNameEnc)
	if err != nil || strings.TrimSpace(string(name)) != strings.TrimSpace(realName) {
		return false
	}
	idNo, err := s.enc.Decrypt(c.IDNoEnc)
	if err != nil || strings.TrimSpace(string(idNo)) != strings.TrimSpace(idCardNo) {
		return false
	}
	return true
}

// CurrentRealName 最近一条已通过实名的真实姓名；无记录或未通过返回空串。
func (s *Service) CurrentRealName(ctx context.Context, userID int64) (string, error) {
	c, err := s.repo.LatestApprovedRealname(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		return "", nil
	}
	if err != nil || s.enc == nil {
		return "", nil
	}
	raw, err := s.enc.Decrypt(c.RealNameEnc)
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(string(raw)), nil
}

// Extract 实现 trust.ReviewSubjectProvider（认证材料，一期实名无材料）。
func (s *Service) Extract(ctx context.Context, userID int64) (string, []string, error) {
	c, err := s.repo.LatestRealname(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	var images []string
	for _, id := range c.MaterialIDs {
		images = append(images, fmt.Sprintf("%d", id))
	}
	return "", images, nil
}

// ApplyVerdict 实现 trust.ReviewSubjectProvider（平台认证审核结论落回，一期实名实时核验不涉及）。
func (s *Service) ApplyVerdict(_ context.Context, _ int64, _ bool, _ string) error { return nil }

// SubjectType 实现 trust.ReviewSubjectProvider。
func (s *Service) SubjectType() string { return "verify" }

// AnonymizeUser 账号注销：删除认证材料、归属与组织管理员关系、徽章授予。
func (s *Service) AnonymizeUser(ctx context.Context, userID int64) error {
	for _, q := range []string{
		`DELETE FROM vfy_certification WHERE user_id=$1`,
		`DELETE FROM vfy_affiliation WHERE user_id=$1`,
		`DELETE FROM vfy_org_admin WHERE user_id=$1`,
		`DELETE FROM vfy_badge_grant WHERE user_id=$1`,
	} {
		if _, err := s.pool.Exec(ctx, q, userID); err != nil {
			return err
		}
	}
	return nil
}

// certDTO 输出认证记录时补充展示所需的名称（申请人/目标组织/主体组织）。
func (s *Service) certDTO(ctx context.Context, c infra.Cert) contract.Cert {
	item := toContract(c)
	if s.entities == nil {
		return item
	}
	nameOf := func(typ string, id int64) string {
		if id == 0 {
			return ""
		}
		info, err := s.entities.Resolve(ctx, entityref.Ref{Type: typ, ID: id})
		if err != nil {
			return ""
		}
		return strings.TrimSpace(info.Title)
	}
	if c.TargetOrgID > 0 {
		item.TargetOrgName = nameOf("org", c.TargetOrgID)
	}
	if c.UserID > 0 {
		item.ApplicantName = nameOf("user", c.UserID)
		if item.ApplicantName == "" {
			item.ApplicantName = nameOf("org", c.UserID)
		}
		if item.ApplicantName == "" {
			item.ApplicantName = strings.TrimSpace(c.Extra["real_name"])
		}
	}
	if c.CertType == contract.CertOrgRelation {
		if v := strings.TrimSpace(c.Extra["anchor_org_id"]); v != "" {
			if id, err := strconv.ParseInt(v, 10, 64); err == nil {
				item.AnchorOrgName = nameOf("org", id)
			}
		}
	}
	return item
}

func toContract(c infra.Cert) contract.Cert {
	out := contract.Cert{
		ID: c.ID, UserID: c.UserID, CertType: c.CertType, TargetOrgID: c.TargetOrgID,
		Status: c.Status, RejectReason: c.RejectReason, MaterialFileIDs: c.MaterialIDs,
		Extra: c.Extra, SubmittedAt: c.SubmitterAt, ReviewedAt: c.ReviewedAt,
	}
	return out
}
