package verify

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"catcube/internal/kernel/audit"
	"catcube/internal/modules/verify/contract"
)

// ---- 认证审核（企业/平台）----

func (m *Module) handleOrgReviewCert(w http.ResponseWriter, req *http.Request) {
	m.reviewCert(w, req, contract.ReviewerOrg)
}

func (m *Module) handlePlatformReviewCert(w http.ResponseWriter, req *http.Request) {
	m.reviewCert(w, req, contract.ReviewerPlatform)
}

// handleAdminRevokeCert 撤销已通过的认证（回到未认证），必须填写原因。
func (m *Module) handleAdminRevokeCert(w http.ResponseWriter, req *http.Request) {
	certID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		Reason string `json:"reason"`
	}
	if certID == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.RevokeCert(req.Context(), certID, userIDFrom(req.Context()), body.Reason); err != nil {
		writeVerifyErr(w, err)
		return
	}
	writeData(w, map[string]any{"revoked": true})
}

func (m *Module) reviewCert(w http.ResponseWriter, req *http.Request, reviewerType int16) {
	certID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		Pass   bool   `json:"pass"`
		Reason string `json:"reason"`
	}
	if certID == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.ReviewCert(req.Context(), certID, userIDFrom(req.Context()), reviewerType, body.Pass, body.Reason); err != nil {
		logErr("cert review", err)
		m.auditVerify(req, reviewerType, "verify:cert:review", fmt.Sprintf(`{"type":"cert","id":"%d"}`, certID),
			map[string]any{"pass": body.Pass, "reviewer_type": reviewerType, "err": err.Error()}, audit.ResultDenied)
		writeVerifyErrExt(w, err)
		return
	}
	m.auditVerify(req, reviewerType, "verify:cert:review", fmt.Sprintf(`{"type":"cert","id":"%d"}`, certID),
		map[string]any{"pass": body.Pass, "reviewer_type": reviewerType, "reason": body.Reason}, audit.ResultOK)
	writeData(w, map[string]any{"reviewed": true})
}

func (m *Module) handleAdminCerts(w http.ResponseWriter, req *http.Request) {
	typ, _ := strconv.Atoi(req.URL.Query().Get("type"))
	status := -1
	if s := req.URL.Query().Get("status"); s != "" {
		status, _ = strconv.Atoi(s)
	}
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.AdminCerts(req.Context(), int16(typ), int16(status), limit)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handlePendingCerts(w http.ResponseWriter, req *http.Request) {
	rt, _ := strconv.Atoi(req.URL.Query().Get("reviewer_type"))
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.PendingCerts(req.Context(), int16(rt), 0, limit)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

// handlePendingOrgCerts 企业管理员视角的待审认证（个人组织认证 cert_type=3）。
func (m *Module) handlePendingOrgCerts(w http.ResponseWriter, req *http.Request) {
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.PendingOrgCerts(req.Context(), userIDFrom(req.Context()), limit)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items, "total": len(items)})
}

// ---- 一人多单位（归属核验）----

func (m *Module) handleApplyAffiliation(w http.ResponseWriter, req *http.Request) {
	var body struct {
		OrgID        string  `json:"org_id"`
		Role         string  `json:"role"`
		ProofFileIDs []int64 `json:"proof_file_ids"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	orgID, err := strconv.ParseInt(normalizeOrgID(body.OrgID), 10, 64)
	if err != nil || orgID <= 0 {
		writeErr(w, codeParamInvalid, "请填写有效的组织账号 ID（数字）")
		return
	}
	aff, err := m.svc.ApplyAffiliation(req.Context(), userIDFrom(req.Context()), orgID, body.Role, body.ProofFileIDs)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, aff)
}

// normalizeOrgID 去除空白并兼容全角数字，避免复制来的组织 ID 解析失败。
func normalizeOrgID(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '0' && r <= '9':
			return r
		case r >= '０' && r <= '９':
			return r - 0xfee0
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\u3000':
			return -1
		default:
			return r
		}
	}, s)
}

func (m *Module) handleMyAffiliations(w http.ResponseWriter, req *http.Request) {
	items, err := m.svc.AffiliationsOf(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handlePendingAffiliations(w http.ResponseWriter, req *http.Request) {
	orgID, _ := strconv.ParseInt(req.URL.Query().Get("org_id"), 10, 64)
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.PendingAffiliations(req.Context(), orgID, userIDFrom(req.Context()), limit)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

// handleManagedAffiliations 企业端：当前账号作为组织管理员可审核的全部待核验归属。
func (m *Module) handleManagedAffiliations(w http.ResponseWriter, req *http.Request) {
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.PendingAffiliationsForAdmin(req.Context(), userIDFrom(req.Context()), limit)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

// handleAdminPendingAffiliations 平台后台：全部待核验归属。
func (m *Module) handleAdminPendingAffiliations(w http.ResponseWriter, req *http.Request) {
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.PendingAffiliationsAll(req.Context(), limit)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleVerifyAffiliation(w http.ResponseWriter, req *http.Request) {
	affID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		Pass   bool   `json:"pass"`
		Reason string `json:"reason"`
	}
	if affID == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.VerifyAffiliation(req.Context(), affID, userIDFrom(req.Context()), body.Pass, body.Reason); err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"verified": true})
}

func (m *Module) handleSetPrimary(w http.ResponseWriter, req *http.Request) {
	affID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err := m.svc.SetPrimaryAffiliation(req.Context(), userIDFrom(req.Context()), affID); err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"primary": true})
}

func (m *Module) handleResolveAffiliation(w http.ResponseWriter, req *http.Request) {
	affID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		Pass   bool   `json:"pass"`
		Reason string `json:"reason"`
	}
	if affID == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.ResolveAffiliation(req.Context(), affID, userIDFrom(req.Context()), body.Pass, body.Reason); err != nil {
		m.auditVerify(req, contract.ReviewerPlatform, "verify:affiliation:resolve", fmt.Sprintf(`{"type":"affiliation","id":"%d"}`, affID),
			map[string]any{"pass": body.Pass, "err": err.Error()}, audit.ResultFailed)
		writeVerifyErrExt(w, err)
		return
	}
	m.auditVerify(req, contract.ReviewerPlatform, "verify:affiliation:resolve", fmt.Sprintf(`{"type":"affiliation","id":"%d"}`, affID),
		map[string]any{"pass": body.Pass, "reason": body.Reason}, audit.ResultOK)
	writeData(w, map[string]any{"resolved": true})
}

// ---- 组织管理员机制 ----

func (m *Module) handleInviteOrgAdmin(w http.ResponseWriter, req *http.Request) {
	orgID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		UserID string `json:"user_id"`
	}
	if orgID == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	invitee, _ := strconv.ParseInt(body.UserID, 10, 64)
	if err := m.svc.InviteOrgAdmin(req.Context(), orgID, userIDFrom(req.Context()), invitee); err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"invited": true})
}

func (m *Module) handleOrgAdmins(w http.ResponseWriter, req *http.Request) {
	orgID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	items, err := m.svc.OrgAdminsOf(req.Context(), orgID)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleConfirmOrgAdmin(w http.ResponseWriter, req *http.Request) {
	inviteID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if inviteID == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.ConfirmOrgAdmin(req.Context(), inviteID, userIDFrom(req.Context())); err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"confirmed": true})
}

func (m *Module) handleResetOrgAdmin(w http.ResponseWriter, req *http.Request) {
	orgID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		UserID string `json:"user_id"`
		Remove bool   `json:"remove"`
	}
	if orgID == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	uid, _ := strconv.ParseInt(body.UserID, 10, 64)
	if err := m.svc.ResetOrgAdmin(req.Context(), orgID, userIDFrom(req.Context()), uid, body.Remove); err != nil {
		m.auditVerify(req, contract.ReviewerPlatform, "verify:org_admin:reset", fmt.Sprintf(`{"type":"org","id":"%d"}`, orgID),
			map[string]any{"user_id": strconv.FormatInt(uid, 10), "remove": body.Remove, "err": err.Error()}, audit.ResultFailed)
		writeVerifyErrExt(w, err)
		return
	}
	m.auditVerify(req, contract.ReviewerPlatform, "verify:org_admin:reset", fmt.Sprintf(`{"type":"org","id":"%d"}`, orgID),
		map[string]any{"user_id": strconv.FormatInt(uid, 10), "remove": body.Remove}, audit.ResultOK)
	writeData(w, map[string]any{"reset": true})
}

func (m *Module) handleAdminRealnameDetail(w http.ResponseWriter, req *http.Request) {
	certID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if certID == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	detail, err := m.svc.RealnameDetail(req.Context(), certID)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	m.auditVerify(req, contract.ReviewerPlatform, "verify:cert:realname:view",
		fmt.Sprintf(`{"type":"cert","id":"%d"}`, certID),
		map[string]any{"user_id": strconv.FormatInt(detail.UserID, 10)}, audit.ResultOK)
	writeData(w, detail)
}

// ---- 组织管理（运营后台）----

func (m *Module) handleAdminSubmitOrgCert(w http.ResponseWriter, req *http.Request) {
	orgID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		CertType        int16               `json:"cert_type"`
		Agreed          bool                `json:"agreed"`
		MaterialFileIDs contract.FileIDList `json:"material_file_ids"`
		Extra           map[string]string   `json:"extra"`
	}
	if orgID == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if body.CertType != contract.CertEnterprise && body.CertType != contract.CertInstitution {
		writeErr(w, codeCertUnsupported, "仅支持企业认证或机构认证")
		return
	}
	cert, err := m.svc.CertifyForAdmin(req.Context(), orgID, contract.CertifyInput{
		CertType: body.CertType, Agreed: body.Agreed, MaterialFileIDs: body.MaterialFileIDs, Extra: body.Extra,
	})
	if err != nil {
		m.auditVerify(req, contract.ReviewerPlatform, "verify:org:cert:submit",
			fmt.Sprintf(`{"type":"org","id":"%d"}`, orgID), map[string]any{"cert_type": body.CertType, "err": err.Error()}, audit.ResultFailed)
		writeVerifyErrExt(w, err)
		return
	}
	m.auditVerify(req, contract.ReviewerPlatform, "verify:org:cert:submit",
		fmt.Sprintf(`{"type":"cert","id":"%d"}`, cert.ID), map[string]any{"org_id": strconv.FormatInt(orgID, 10), "cert_type": body.CertType}, audit.ResultOK)
	writeData(w, cert)
}

func (m *Module) handleAdminOrgMembers(w http.ResponseWriter, req *http.Request) {
	orgID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if orgID == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	items, err := m.svc.AffiliationsOfOrg(req.Context(), orgID)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleAdminAddOrgMember(w http.ResponseWriter, req *http.Request) {
	orgID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		UserID       string  `json:"user_id"`
		Role         string  `json:"role"`
		ProofFileIDs []int64 `json:"proof_file_ids"`
	}
	if orgID == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	userID, _ := strconv.ParseInt(body.UserID, 10, 64)
	aff, err := m.svc.AssistAffiliation(req.Context(), orgID, userID, body.Role, body.ProofFileIDs, userIDFrom(req.Context()))
	if err != nil {
		m.auditVerify(req, contract.ReviewerPlatform, "verify:org:member:add",
			fmt.Sprintf(`{"type":"org","id":"%d"}`, orgID), map[string]any{"user_id": body.UserID, "err": err.Error()}, audit.ResultFailed)
		writeVerifyErrExt(w, err)
		return
	}
	m.auditVerify(req, contract.ReviewerPlatform, "verify:org:member:add",
		fmt.Sprintf(`{"type":"org","id":"%d"}`, orgID), map[string]any{"user_id": body.UserID, "role": body.Role}, audit.ResultOK)
	writeData(w, aff)
}

func (m *Module) handleAdminRemoveOrgMember(w http.ResponseWriter, req *http.Request) {
	orgID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	userID, _ := strconv.ParseInt(req.PathValue("uid"), 10, 64)
	if orgID == 0 || userID == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.RemoveAffiliation(req.Context(), orgID, userID, userIDFrom(req.Context())); err != nil {
		m.auditVerify(req, contract.ReviewerPlatform, "verify:org:member:remove",
			fmt.Sprintf(`{"type":"org","id":"%d"}`, orgID), map[string]any{"user_id": strconv.FormatInt(userID, 10), "err": err.Error()}, audit.ResultFailed)
		writeVerifyErrExt(w, err)
		return
	}
	m.auditVerify(req, contract.ReviewerPlatform, "verify:org:member:remove",
		fmt.Sprintf(`{"type":"org","id":"%d"}`, orgID), map[string]any{"user_id": strconv.FormatInt(userID, 10)}, audit.ResultOK)
	writeData(w, map[string]any{"removed": true})
}

func (m *Module) handleAdminOrgAdmins(w http.ResponseWriter, req *http.Request) {
	orgID, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if orgID == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	items, err := m.svc.OrgAdminsOf(req.Context(), orgID)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

// auditVerify 认证/标识类操作审计（平台=admin，企业审核=mp 用户）。
func (m *Module) auditVerify(req *http.Request, reviewerType int16, action, targetRef string, detail map[string]any, result audit.Result) {
	if m.deps.Audit == nil {
		return
	}
	actorType, channel := audit.ActorAdmin, "admin"
	if reviewerType == contract.ReviewerOrg {
		actorType, channel = audit.ActorUser, "mp"
	}
	_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: userIDFrom(req.Context()), ActorType: actorType, Channel: channel, Action: action,
		TargetRef: targetRef, Detail: detail, Result: result,
		IP: audit.ClientIP(req), UserAgent: req.UserAgent(), RequestID: audit.RequestIDOf(req.Context()),
	})
}

var _ = fmt.Sprintf

// ---- 认证标识配置（p4 §6.7）----

func (m *Module) handleBadgeDefs(w http.ResponseWriter, req *http.Request) {
	defs, err := m.svc.BadgeDefs(req.Context())
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	// 转成对外 DTO：infra 结构没有 json tag，直接返回会变成 Code/Label/Level，
	// 前端按 code/label/level 读取就会显示为空。
	items := make([]contract.BadgeDef, 0, len(defs))
	for _, d := range defs {
		items = append(items, contract.BadgeDef{Code: d.Code, Label: d.Label, Level: d.Level})
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleUpsertBadge(w http.ResponseWriter, req *http.Request) {
	code := req.PathValue("code")
	var body struct {
		Label string          `json:"label"`
		Level int16           `json:"level"`
		Style json.RawMessage `json:"style"`
	}
	if code == "" || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.UpsertBadgeDef(req.Context(), code, body.Label, body.Level, body.Style); err != nil {
		m.auditVerify(req, contract.ReviewerPlatform, "verify:badge:config", `{"type":"badge","id":"`+code+`"}`,
			map[string]any{"label": body.Label, "level": body.Level, "err": err.Error()}, audit.ResultFailed)
		writeVerifyErrExt(w, err)
		return
	}
	m.auditVerify(req, contract.ReviewerPlatform, "verify:badge:config", `{"type":"badge","id":"`+code+`"}`,
		map[string]any{"label": body.Label, "level": body.Level}, audit.ResultOK)
	writeData(w, map[string]any{"saved": true})
}

func (m *Module) handleGrantBadge(w http.ResponseWriter, req *http.Request) {
	var body struct {
		SubjectType string `json:"subject_type"`
		SubjectID   string `json:"subject_id"`
		Code        string `json:"code"`
		Grant       bool   `json:"grant"`
	}
	if json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	sid, _ := strconv.ParseInt(body.SubjectID, 10, 64)
	if err := m.svc.SetBadgeGrant(req.Context(), body.SubjectType, sid, body.Code, body.Grant); err != nil {
		m.auditVerify(req, contract.ReviewerPlatform, "verify:badge:grant", fmt.Sprintf(`{"type":"%s","id":"%d"}`, body.SubjectType, sid),
			map[string]any{"code": body.Code, "grant": body.Grant, "err": err.Error()}, audit.ResultFailed)
		writeVerifyErrExt(w, err)
		return
	}
	m.auditVerify(req, contract.ReviewerPlatform, "verify:badge:grant", fmt.Sprintf(`{"type":"%s","id":"%d"}`, body.SubjectType, sid),
		map[string]any{"code": body.Code, "grant": body.Grant}, audit.ResultOK)
	writeData(w, map[string]any{"ok": true})
}

func (m *Module) handleOverdueAffiliations(w http.ResponseWriter, req *http.Request) {
	days, _ := strconv.Atoi(req.URL.Query().Get("days"))
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.OverdueAffiliations(req.Context(), days, limit)
	if err != nil {
		writeVerifyErrExt(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}
