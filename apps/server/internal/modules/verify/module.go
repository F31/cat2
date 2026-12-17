// Package verify R2 认证模块：一期落地实名（第三方二要素实时核验、状态机 #1、Badge）。
// 个人/企业/机构认证与身份核验（affiliation）在后续增量补；本阶段注册扩展点开口。
package verify

import (
	"catcube/internal/kernel/authctx"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"catcube/internal/kernel/apperr"
	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/module"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/rbac"
	"catcube/internal/kernel/sensitive"
	idcontract "catcube/internal/modules/identity/contract"
	"catcube/internal/modules/verify/contract"
	"catcube/internal/modules/verify/internal/app"
	"catcube/internal/modules/verify/internal/domain"
	"catcube/internal/modules/verify/internal/infra"
	"catcube/internal/ports"
	"catcube/internal/shared/entityref"
	mediacontract "catcube/internal/shared/media/contract"
	"catcube/pkg/ids"
)

// Deps 装配依赖。
type Deps struct {
	Pool         *db.Pool
	Bus          *eventbus.Bus
	Verify       ports.RealnameVerify
	Identity     idcontract.Facade
	Encryptor    *sensitive.Encryptor
	Audit        *audit.Recorder
	ManualReview bool
	Media        mediacontract.Facade
	OCR          ports.OCR
	OCRReject    bool
	// Entities 实体解析注册表（归属记录的用户/组织名称，避免直读画像表）
	Entities *entityref.Registry
	// MaxMaterials 每类认证/核验材料上限（0=默认 3，由 CATCUBE_VERIFY_MAX_MATERIALS 配置）
	MaxMaterials int
	// Policy 能力判定（组织关系认证要求"审核组织是入驻用户"）
	Policy *policy.Engine
}

// Module verify 模块。
type Module struct {
	deps  Deps
	svc   *app.Service
	store *infra.Store
}

func New(deps Deps) *Module { return &Module{deps: deps} }

func (m *Module) Name() string        { return "verify" }
func (m *Module) Rank() module.Rank   { return module.RankR2 }
func (m *Module) DependsOn() []string { return []string{"identity"} }

// Register 注册路由与能力提供者。
func (m *Module) Register(r *module.Registry) error {
	m.store = infra.NewStore(m.deps.Pool)
	m.svc = app.New(app.Options{
		Repo: m.store, Pool: m.deps.Pool, Bus: m.deps.Bus, Verify: m.deps.Verify,
		Identity: m.deps.Identity, Encrypt: m.deps.Encryptor, ManualReview: m.deps.ManualReview,
		Media: m.deps.Media, OCR: m.deps.OCR, OCRReject: m.deps.OCRReject, Entities: m.deps.Entities,
		MaxMaterials: m.deps.MaxMaterials, Policy: m.deps.Policy,
	})
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: "identity.UserDeactivated.v1", Handler: m.handleUserDeactivated,
	})
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: "identity.IdentityTypeChanged.v1", Handler: m.handleIdentityTypeChanged,
	})
	r.Routes = append(r.Routes,
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/certs", Handler: m.auth(m.handleCertify)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/certs/mine", Handler: m.auth(m.handleCertsOf)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/certs/realname", Handler: m.auth(m.handleMyRealname)},
		// 个人组织信息（可多条，含认证状态与排序；名片编辑只排序）
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/personal-orgs", Handler: m.auth(m.handlePersonalOrgs)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/personal-orgs", Handler: m.auth(m.handleSavePersonalOrgs)},
		module.Route{Method: http.MethodPut, Path: "/api/mp/v1/personal-orgs/order", Handler: m.auth(m.handleOrderPersonalOrgs)},
		// 企业/组织审核（个人企业身份由企业管理员审）
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/certs/{id}/review", Handler: m.auth(m.handleOrgReviewCert)},
		// 企业管理员视角的待审认证（个人组织认证；红点与审核入口的数据源）
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/certs/pending", Handler: m.auth(m.handlePendingOrgCerts)},
		// 平台审核认证（全类型）
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/certs/{id}/review", Handler: m.handlePlatformReviewCert, Admin: true, Perm: rbac.PermCertReview},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/certs/{id}/revoke", Handler: m.handleAdminRevokeCert, Admin: true, Perm: rbac.PermCertReview},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/certs/pending", Handler: m.handlePendingCerts, Admin: true, Perm: rbac.PermCertReview},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/certs", Handler: m.handleAdminCerts, Admin: true, Perm: rbac.PermCertReview},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/certs/{id}/realname", Handler: m.handleAdminRealnameDetail, Admin: true, Perm: rbac.PermCertReview},
		// 一人多单位（归属核验）
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/affiliations", Handler: m.auth(m.handleApplyAffiliation)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/affiliations/mine", Handler: m.auth(m.handleMyAffiliations)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/affiliations/pending", Handler: m.auth(m.handlePendingAffiliations)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/affiliations/managed", Handler: m.auth(m.handleManagedAffiliations)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/affiliations/{id}/verify", Handler: m.auth(m.handleVerifyAffiliation)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/affiliations/{id}/primary", Handler: m.auth(m.handleSetPrimary)},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/affiliations/{id}/resolve", Handler: m.handleResolveAffiliation, Admin: true, Perm: "governance:org:manage"},
		// 认证标识配置（后台：新增类型=加配置，不改接口）
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/badges", Handler: m.handleBadgeDefs, Admin: true, Perm: "verify:badge:set"},
		module.Route{Method: http.MethodPut, Path: "/api/admin/v1/badges/{code}", Handler: m.handleUpsertBadge, Admin: true, Perm: "verify:badge:set"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/badges/grant", Handler: m.handleGrantBadge, Admin: true, Perm: "verify:badge:set"},
		// 平台代处理：超期未核验归属（p4 §4.4）
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/affiliations/overdue", Handler: m.handleOverdueAffiliations, Admin: true, Perm: "verify:cert:review"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/affiliations/pending", Handler: m.handleAdminPendingAffiliations, Admin: true, Perm: "governance:org:manage"},
		// 组织管理（运营）：认证提交、成员辅助加入/移除、管理员查看
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/orgs/{id}/certifications", Handler: m.handleAdminSubmitOrgCert, Admin: true, Perm: rbac.PermOrgManage},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/orgs/{id}/members", Handler: m.handleAdminOrgMembers, Admin: true, Perm: rbac.PermOrgManage},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/orgs/{id}/members", Handler: m.handleAdminAddOrgMember, Admin: true, Perm: rbac.PermOrgManage},
		module.Route{Method: http.MethodDelete, Path: "/api/admin/v1/orgs/{id}/members/{uid}", Handler: m.handleAdminRemoveOrgMember, Admin: true, Perm: rbac.PermOrgManage},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/orgs/{id}/admins", Handler: m.handleAdminOrgAdmins, Admin: true, Perm: rbac.PermOrgManage},
		// 组织管理员机制
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/orgs/{id}/admins", Handler: m.auth(m.handleInviteOrgAdmin)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/orgs/{id}/admins", Handler: m.auth(m.handleOrgAdmins)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/org-admin-invites/{id}/confirm", Handler: m.auth(m.handleConfirmOrgAdmin)},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/orgs/{id}/admins/reset", Handler: m.handleResetOrgAdmin, Admin: true, Perm: "governance:org:manage"},
	)
	r.AuditPoints = append(r.AuditPoints,
		audit.Point{Action: "verify:cert:review", Path: "/api/admin/v1/certs/{id}/review", Required: true, LogFailed: true, Module: "verify"},
		audit.Point{Action: "verify:cert:realname:view", Path: "/api/admin/v1/certs/{id}/realname", Required: true, LogFailed: true, Module: "verify"},
		audit.Point{Action: "verify:affiliation:resolve", Path: "/api/admin/v1/affiliations/{id}/resolve", Required: true, LogFailed: true, Module: "verify"},
		audit.Point{Action: "verify:org_admin:reset", Path: "/api/admin/v1/orgs/{id}/admins/reset", Required: true, LogFailed: true, Module: "verify"},
		audit.Point{Action: "verify:org:cert:submit", Path: "/api/admin/v1/orgs/{id}/certifications", Required: true, LogFailed: true, Module: "verify"},
		audit.Point{Action: "verify:org:member:add", Path: "/api/admin/v1/orgs/{id}/members", Required: true, LogFailed: true, Module: "verify"},
		audit.Point{Action: "verify:org:member:remove", Path: "/api/admin/v1/orgs/{id}/members/{uid}", Required: true, LogFailed: true, Module: "verify"},
		audit.Point{Action: "verify:badge:config", Path: "/api/admin/v1/badges/{code}", Required: true, LogFailed: true, Module: "verify"},
		audit.Point{Action: "verify:badge:grant", Path: "/api/admin/v1/badges/grant", Required: true, LogFailed: true, Module: "verify"},
		audit.Point{Action: "verify:cert:review", Path: "/api/mp/v1/certs/{id}/review", Required: true, LogFailed: true, Module: "verify"},
	)
	r.Settings = append(r.Settings, Schemas...)
	r.StateMachines = append(r.StateMachines, domain.RealnameMachine, domain.MachineCert, domain.MachineAffiliation)
	r.CapProviders = append(r.CapProviders, capProvider{m})
	return nil
}

func (m *Module) Migrations() string { return migrations }

// Facade 对外契约。
func (m *Module) Facade() contract.Facade { return m }

func (m *Module) Certify(ctx context.Context, userID int64, in contract.CertifyInput) (contract.Cert, error) {
	if in.CertType != contract.CertRealname {
		return m.svc.CertifyFor(ctx, userID, in)
	}
	return m.svc.Certify(ctx, userID, in)
}
func (m *Module) CertsOf(ctx context.Context, userID int64) ([]contract.Cert, error) {
	return m.svc.CertsOf(ctx, userID)
}
func (m *Module) RealnameInfos(ctx context.Context, userIDs []int64) ([]contract.RealnameInfo, error) {
	return m.svc.RealnameInfos(ctx, userIDs)
}
func (m *Module) RealnameDetail(ctx context.Context, certID int64) (contract.RealnameDetail, error) {
	return m.svc.RealnameDetail(ctx, certID)
}
func (m *Module) BadgeDefs(ctx context.Context) ([]contract.BadgeDef, error) {
	defs, err := m.svc.BadgeDefs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]contract.BadgeDef, 0, len(defs))
	for _, d := range defs {
		var style any
		if len(d.Style) > 0 {
			_ = json.Unmarshal(d.Style, &style)
		}
		out = append(out, contract.BadgeDef{Code: d.Code, Label: d.Label, Level: d.Level, Style: style})
	}
	return out, nil
}

func (m *Module) UpsertBadgeDef(ctx context.Context, code, label string, level int16, style []byte) error {
	return m.svc.UpsertBadgeDef(ctx, code, label, level, style)
}

func (m *Module) SetBadgeGrant(ctx context.Context, subjectType string, subjectID int64, code string, grant bool) error {
	return m.svc.SetBadgeGrant(ctx, subjectType, subjectID, code, grant)
}

func (m *Module) ReviewCert(ctx context.Context, certID, reviewerID int64, reviewerType int16, pass bool, reason string) error {
	return m.svc.ReviewCert(ctx, certID, reviewerID, reviewerType, pass, reason)
}
func (m *Module) PendingCerts(ctx context.Context, reviewerType int16, orgID int64, limit int) ([]contract.Cert, error) {
	return m.svc.PendingCerts(ctx, reviewerType, orgID, limit)
}

// PendingOrgCerts 企业管理员视角的待审认证（个人组织认证）。
func (m *Module) PendingOrgCerts(ctx context.Context, reviewerID int64, limit int) ([]contract.Cert, error) {
	return m.svc.PendingOrgCerts(ctx, reviewerID, limit)
}
func (m *Module) ApplyAffiliation(ctx context.Context, userID, orgID int64, role string, proofFileIDs []int64) (contract.Affiliation, error) {
	return m.svc.ApplyAffiliation(ctx, userID, orgID, role, proofFileIDs)
}
func (m *Module) AffiliationsOf(ctx context.Context, userID int64) ([]contract.Affiliation, error) {
	return m.svc.AffiliationsOf(ctx, userID)
}
func (m *Module) AffiliationsOfOrg(ctx context.Context, orgID int64) ([]contract.Affiliation, error) {
	return m.svc.AffiliationsOfOrg(ctx, orgID)
}
func (m *Module) AssistAffiliation(ctx context.Context, orgID, userID int64, role string, proofFileIDs []int64, operatorID int64) (contract.Affiliation, error) {
	return m.svc.AssistAffiliation(ctx, orgID, userID, role, proofFileIDs, operatorID)
}
func (m *Module) RemoveAffiliation(ctx context.Context, orgID, userID, operatorID int64) error {
	return m.svc.RemoveAffiliation(ctx, orgID, userID, operatorID)
}
func (m *Module) PendingAffiliations(ctx context.Context, orgID, reviewerID int64, limit int) ([]contract.Affiliation, error) {
	return m.svc.PendingAffiliations(ctx, orgID, reviewerID, limit)
}
func (m *Module) VerifyAffiliation(ctx context.Context, affID, reviewerID int64, pass bool, reason string) error {
	return m.svc.VerifyAffiliation(ctx, affID, reviewerID, pass, reason)
}
func (m *Module) SetPrimaryAffiliation(ctx context.Context, userID, affID int64) error {
	return m.svc.SetPrimaryAffiliation(ctx, userID, affID)
}
func (m *Module) ResolveAffiliation(ctx context.Context, affID, operatorID int64, pass bool, reason string) error {
	return m.svc.ResolveAffiliation(ctx, affID, operatorID, pass, reason)
}
func (m *Module) InviteOrgAdmin(ctx context.Context, orgID, inviterID, inviteeID int64) error {
	return m.svc.InviteOrgAdmin(ctx, orgID, inviterID, inviteeID)
}
func (m *Module) ConfirmOrgAdmin(ctx context.Context, inviteID, userID int64) error {
	return m.svc.ConfirmOrgAdmin(ctx, inviteID, userID)
}
func (m *Module) OrgAdminsOf(ctx context.Context, orgID int64) ([]contract.OrgAdmin, error) {
	return m.svc.OrgAdminsOf(ctx, orgID)
}
func (m *Module) OverdueAffiliations(ctx context.Context, days, limit int) ([]contract.Affiliation, error) {
	return m.svc.OverdueAffiliations(ctx, days, limit)
}

func (m *Module) ResetOrgAdmin(ctx context.Context, orgID, operatorID, userID int64, remove bool) error {
	return m.svc.ResetOrgAdmin(ctx, orgID, operatorID, userID, remove)
}
func (m *Module) IsOrgAdmin(ctx context.Context, orgID, userID int64) (bool, error) {
	return m.svc.IsOrgAdmin(ctx, orgID, userID)
}

func (m *Module) BadgesOf(ctx context.Context, ref entityref.Ref) ([]contract.Badge, error) {
	return m.svc.BadgesOf(ctx, ref)
}
func (m *Module) BadgesOfMany(ctx context.Context, refs []entityref.Ref) (map[string][]contract.Badge, error) {
	return m.svc.BadgesOfMany(ctx, refs)
}

// CertLabelsOf 已通过认证的展示标签。
func (m *Module) CertLabelsOf(ctx context.Context, userID int64) ([]string, error) {
	return m.svc.CertLabelsOf(ctx, userID)
}

// CertLabelsOfMany 批量取已通过认证的展示标签。
func (m *Module) CertLabelsOfMany(ctx context.Context, userIDs []int64) (map[int64][]string, error) {
	return m.svc.CertLabelsOfMany(ctx, userIDs)
}

// CertMarksOf 已通过认证的展示内容。
func (m *Module) CertMarksOf(ctx context.Context, userID int64) ([]contract.CertMark, error) {
	return m.svc.CertMarksOf(ctx, userID)
}

// CertMarksOfMany 批量取已通过认证的展示内容。
func (m *Module) CertMarksOfMany(ctx context.Context, userIDs []int64) (map[int64][]contract.CertMark, error) {
	return m.svc.CertMarksOfMany(ctx, userIDs)
}

// PersonalOrgsOf 个人组织信息条目（含认证状态与排序）。
func (m *Module) PersonalOrgsOf(ctx context.Context, userID int64) ([]contract.PersonalOrgEntry, error) {
	return m.svc.PersonalOrgsOf(ctx, userID)
}

// PersonalOrgsOfMany 批量取个人组织信息条目。
func (m *Module) PersonalOrgsOfMany(ctx context.Context, userIDs []int64) (map[int64][]contract.PersonalOrgEntry, error) {
	return m.svc.PersonalOrgsOfMany(ctx, userIDs)
}

// SavePersonalOrgs 保存个人组织信息。
func (m *Module) SavePersonalOrgs(ctx context.Context, userID int64, in contract.SavePersonalOrgsInput) ([]contract.PersonalOrgEntry, error) {
	return m.svc.SavePersonalOrgs(ctx, userID, in)
}

// SetPersonalOrgOrder 调整个人组织信息展示顺序。
func (m *Module) SetPersonalOrgOrder(ctx context.Context, userID int64, ids []int64) error {
	return m.svc.SetPersonalOrgOrder(ctx, userID, ids)
}

// PersonalIdentityOf 个人身份展示信息（个人认证 + 个人组织认证）。
func (m *Module) PersonalIdentityOf(ctx context.Context, userID int64) (contract.PersonalIdentity, error) {
	return m.svc.PersonalIdentityOf(ctx, userID)
}

// PersonalIdentitiesOfMany 批量取个人身份展示信息。
func (m *Module) PersonalIdentitiesOfMany(ctx context.Context, userIDs []int64) (map[int64]contract.PersonalIdentity, error) {
	return m.svc.PersonalIdentitiesOfMany(ctx, userIDs)
}
func (m *Module) IsRealname(ctx context.Context, userID int64) (bool, error) {
	return m.svc.IsRealname(ctx, userID)
}

// IsOrgCertified 是否已通过企业/机构认证（企业改名需审核的判定依据）。
func (m *Module) IsOrgCertified(ctx context.Context, userID int64) (bool, error) {
	return m.svc.IsOrgCertified(ctx, userID)
}

// CurrentRealName 最近一条已通过实名的真实姓名（用于姓名变更时判断是否与证件一致）。
func (m *Module) CurrentRealName(ctx context.Context, userID int64) (string, error) {
	return m.svc.CurrentRealName(ctx, userID)
}

// ---- trust.ReviewSubjectProvider 实现（认证材料；一期实名无材料）----

func (m *Module) SubjectType() string { return m.svc.SubjectType() }
func (m *Module) Extract(ctx context.Context, subjectID int64) (string, []string, error) {
	return m.svc.Extract(ctx, subjectID)
}
func (m *Module) OwnerOf(_ context.Context, subjectID int64) (int64, error) { return subjectID, nil }
func (m *Module) ApplyVerdict(ctx context.Context, subjectID int64, pass bool, reason string) error {
	return m.svc.ApplyVerdict(ctx, subjectID, pass, reason)
}

// ---- HTTP 层 ----

// verify 错误码（contracts/errors/README.md 10 段）。
const (
	codeParamInvalid    = 1      // 000001
	codeUnauthorized    = 2      // 000002
	codeInternal        = 9      // 000009
	codeUpstream        = 8      // 000008
	codeCertInvalid     = 100001 // 100001 姓名/证件号格式或协议校验失败
	codeOCRMIssmatch    = 100012 // 100012 身份证照片 OCR 与填写信息不一致
	codeNotMatched      = 100002 // 100002 实名核验未通过
	codeAlreadyRealname = 100004 // 100004 已完成实名
	codeCertUnsupported = 100005 // 100005 暂不支持的认证类型
	codeNotFoundVerify  = 100006 // 100006 记录不存在或已处理
	codeOnboardRequired = 100014 // 010014 需先入驻
	codeNoPermVerify    = 100007 // 100007 无审核权限
	codeRealnameNeeded  = 100008 // 100008 需先实名
	codeOrgNotReady     = 100009 // 100009 组织未就绪/未认证
	codeCertPending     = 100010 // 100010 实名认证审核中
	codeOrgIDRequired   = 100011 // 100011 目标企业/组织账号 ID 必填
)

func (m *Module) handleCertify(w http.ResponseWriter, req *http.Request) {
	var in contract.CertifyInput
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	uid := userIDFrom(req.Context())
	if in.CertType != contract.CertRealname {
		cert, err := m.svc.CertifyFor(req.Context(), uid, in)
		if err != nil {
			writeVerifyErr(w, err)
			return
		}
		writeData(w, cert)
		return
	}
	cert, err := m.svc.Certify(req.Context(), uid, in)
	if err != nil {
		writeVerifyErr(w, err)
		return
	}
	writeData(w, cert)
}

func (m *Module) handleMyRealname(w http.ResponseWriter, req *http.Request) {
	detail, err := m.svc.MyRealname(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	writeData(w, detail)
}

func (m *Module) handleCertsOf(w http.ResponseWriter, req *http.Request) {
	certs, err := m.svc.CertsOf(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeVerifyErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": certs})
}

func (m *Module) handlePersonalOrgs(w http.ResponseWriter, req *http.Request) {
	items, err := m.svc.PersonalOrgsOf(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeVerifyErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleSavePersonalOrgs(w http.ResponseWriter, req *http.Request) {
	var in contract.SavePersonalOrgsInput
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	items, err := m.svc.SavePersonalOrgs(req.Context(), userIDFrom(req.Context()), in)
	if err != nil {
		writeVerifyErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleOrderPersonalOrgs(w http.ResponseWriter, req *http.Request) {
	var body struct {
		IDs contract.FileIDList `json:"ids"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.SetPersonalOrgOrder(req.Context(), userIDFrom(req.Context()), []int64(body.IDs)); err != nil {
		writeVerifyErr(w, err)
		return
	}
	writeData(w, map[string]any{"ok": true})
}

func (m *Module) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		token := authctx.Bearer(req)
		if token == "" {
			writeErr(w, codeUnauthorized, "未登录")
			return
		}
		uid, ver, err := m.deps.Identity.Authenticate(req.Context(), token)
		if err != nil {
			writeErr(w, codeUnauthorized, "登录已失效")
			return
		}
		brief, err := m.deps.Identity.UserBrief(req.Context(), uid)
		if err != nil {
			writeErr(w, codeUnauthorized, "登录已失效")
			return
		}
		if brief.AuthzVer != ver {
			writeErr(w, codeUnauthorized, "权限已变更，请重新登录")
			return
		}
		if brief.Status != 0 && brief.Status != 1 {
			writeErr(w, codeUnauthorized, "账号不可用")
			return
		}
		next(w, req.WithContext(authctx.WithUserID(req.Context(), uid)))
	}
}

func userIDFrom(ctx context.Context) int64 { return authctx.UserID(ctx) }

func writeVerifyErrExt(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, app.ErrMaterialsRequired):
		writeErr(w, codeParamInvalid, err.Error())
	case errors.Is(err, app.ErrOrgIDRequired):
		writeErr(w, codeOrgIDRequired, "请填写目标企业/组织账号 ID")
	case errors.Is(err, app.ErrIDCardMismatch):
		writeErr(w, codeOCRMIssmatch, err.Error())
	case errors.Is(err, app.ErrIDCardMaterials):
		writeErr(w, codeCertInvalid, err.Error())
	case errors.Is(err, app.ErrCertPending):
		writeErr(w, codeCertPending, err.Error())
	case errors.Is(err, app.ErrNoPermission):
		writeErr(w, codeNoPermVerify, err.Error())
	case errors.Is(err, app.ErrCertNotPending), errors.Is(err, app.ErrInviteNotFound), errors.Is(err, app.ErrAffNotFound):
		writeErr(w, codeNotFoundVerify, err.Error())
	case errors.Is(err, app.ErrAffNotVerified):
		writeErr(w, codeCertInvalid, err.Error())
	default:
		logErr("writeVerifyErr default", err)
		writeVerifyErr(w, err)
	}
}

func writeVerifyErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrAgreementRequired), errors.Is(err, domain.ErrInvalidIDCard),
		errors.Is(err, domain.ErrNameRequired):
		writeErr(w, codeCertInvalid, err.Error())
	case errors.Is(err, domain.ErrNotMatched):
		writeErr(w, codeNotMatched, err.Error())
	case errors.Is(err, app.ErrMaterialsRequired), errors.Is(err, app.ErrIDCardMaterials):
		writeErr(w, codeCertInvalid, err.Error())
	case errors.Is(err, app.ErrOrgIDRequired):
		writeErr(w, codeOrgIDRequired, "请填写目标企业/组织账号 ID")
	case errors.Is(err, app.ErrCertPending):
		writeErr(w, codeCertPending, err.Error())
	case errors.Is(err, app.ErrNoPermission), errors.Is(err, app.ErrOrgAdminExists):
		writeErr(w, codeNoPermVerify, err.Error())
	case errors.Is(err, app.ErrCertNotPending), errors.Is(err, app.ErrInviteNotFound), errors.Is(err, app.ErrAffNotFound):
		writeErr(w, codeNotFoundVerify, err.Error())
	case errors.Is(err, app.ErrAffNotVerified):
		writeErr(w, codeCertInvalid, err.Error())
	case errors.Is(err, app.ErrRealnameRequired):
		writeErr(w, codeRealnameNeeded, err.Error())
	case errors.Is(err, app.ErrOrgNotReady):
		writeErr(w, codeOrgNotReady, err.Error())
	case errors.Is(err, app.ErrCertNotPending), errors.Is(err, app.ErrCertReasonRequired):
		writeErr(w, codeCertInvalid, err.Error())
	case errors.Is(err, app.ErrOnboardRequired):
		writeErr(w, codeOnboardRequired, err.Error())
	case errors.Is(err, app.ErrRelationInvalid):
		writeErr(w, codeCertInvalid, err.Error())
	case errors.Is(err, app.ErrIdentityTypeNotAllowed):
		writeErr(w, codeCertInvalid, err.Error())
	case errors.Is(err, app.ErrPersonalOrgLimit), errors.Is(err, app.ErrPersonalOrgInvalid),
		errors.Is(err, app.ErrPersonalOrgCertify), errors.Is(err, app.ErrPersonalOrgMissing):
		writeErr(w, codeCertInvalid, err.Error())
	case errors.Is(err, domain.ErrAlreadyVerified):
		writeErr(w, codeAlreadyRealname, err.Error())
	case errors.Is(err, domain.ErrUnsupportedCertType):
		writeErr(w, codeCertUnsupported, err.Error())
	case errors.Is(err, domain.ErrUpstream):
		writeErr(w, codeUpstream, "核验服务异常，请稍后重试")
	default:
		writeErr(w, codeInternal, "服务错误")
	}
}

func httpStatus(code int) int {
	switch code {
	case codeUnauthorized:
		return http.StatusUnauthorized
	case codeParamInvalid, codeCertInvalid, codeNotMatched, codeCertUnsupported, codeRealnameNeeded, codeOrgNotReady, codeOrgIDRequired:
		return http.StatusBadRequest
	case codeAlreadyRealname, codeCertPending:
		return http.StatusConflict
	case codeNotFoundVerify:
		return http.StatusNotFound
	case codeNoPermVerify:
		return http.StatusForbidden
	case codeUpstream:
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

func writeData(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": data})
}

func writeErr(w http.ResponseWriter, code int, message string) {
	apperr.Write(w, apperr.New(httpStatus(code), code, message))
}

// capProvider 能力提供者：已实名 / 已认证（一期恒否）/ 组织管理员（一期恒否）。
type capProvider struct{ m *Module }

func (p capProvider) Name() string { return "verify" }

func (p capProvider) Has(ctx context.Context, userID int64, capability string) (bool, error) {
	switch capability {
	case "realname":
		return p.m.svc.IsRealname(ctx, userID)
	case "realname.org":
		// 组织实名 = 该组织存在"在任且已实名"的管理员（设计口径：组织实名由管理员身份证完成）
		admins, err := p.m.svc.OrgAdminsOf(ctx, userID)
		if err != nil {
			return false, err
		}
		for _, a := range admins {
			active, err := p.m.IsOrgAdmin(ctx, userID, a.UserID)
			if err != nil || !active {
				continue
			}
			if ok, err := p.m.svc.IsRealname(ctx, a.UserID); err == nil && ok {
				return true, nil
			}
		}
		return false, nil
	case "verified":
		// 企业/机构认证通过的账号（徽标打在 org 主体；一期 org 主体 id 即申请人 userID，故两主体都查）
		for _, ref := range []entityref.Ref{
			{Type: "user", ID: userID},
			{Type: "org", ID: userID},
		} {
			badges, err := p.m.svc.BadgesOf(ctx, ref)
			if err != nil {
				return false, err
			}
			for _, b := range badges {
				if b.Code == contract.BadgeVerified || b.Code == contract.BadgeOfficial {
					return true, nil
				}
			}
		}
		return false, nil
	case "org_admin":
		ok, err := p.m.svc.IsOrgAdmin(ctx, userID, userID)
		return ok, err
	default:
		return false, nil
	}
}

// 入驻身份切换为组织后，自动把当前组织账号登记为管理员（历史账号缺失记录由补偿/提交时自愈）。
func (m *Module) handleIdentityTypeChanged(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID       int64 `json:"user_id,string"`
		IdentityType int16 `json:"identity_type"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 || p.IdentityType != 2 {
		return nil
	}
	return m.deps.Pool.InTx(ctx, func(tx db.Tx) error {
		return m.store.UpsertActiveOrgAdmin(ctx, tx, int64(ids.New()), p.UserID, p.UserID)
	})
}

func (m *Module) handleUserDeactivated(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	return m.svc.AnonymizeUser(ctx, p.UserID)
}

var (
	_ contract.Facade = (*Module)(nil)
	_ module.Module   = (*Module)(nil)
)
