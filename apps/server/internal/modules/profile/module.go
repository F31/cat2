// Package profile R1 名片与画像模块：一个账号一张名片（个人/组织）、三层画像、
// 对外展示设置、名片分享；注册 ReviewSubjectProvider 与 EntityResolver 扩展点。
package profile

import (
	"catcube/internal/kernel/authctx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"catcube/internal/kernel/apperr"
	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/module"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/kernel/settings"
	idcontract "catcube/internal/modules/identity/contract"
	"catcube/internal/modules/profile/contract"
	"catcube/internal/modules/profile/internal/app"
	"catcube/internal/modules/profile/internal/domain"
	"catcube/internal/modules/profile/internal/infra"
	"catcube/internal/ports"
	dictcontract "catcube/internal/shared/dict/contract"
	"catcube/internal/shared/entityref"
	mediacontract "catcube/internal/shared/media/contract"
)

// Deps 装配依赖。
type Deps struct {
	Pool           *db.Pool
	Bus            *eventbus.Bus
	Media          mediacontract.Facade
	Dict           dictcontract.Facade
	Identity       idcontract.Facade
	Encryptor      *sensitive.Encryptor
	EntityRegistry *entityref.Registry
	Audit          *audit.Recorder
	RealName       app.RealNameProvider
	// OrgCertified 是否已通过企业/机构认证（决定改名是否需审核）。
	OrgCertified app.OrgCertifiedProvider
	// Settings 运营参数（名片分享链接有效期）
	Settings *settings.Registry
	// OCR 证照识别（入驻审核辅助）
	OCR ports.OCR
}

// Module profile 模块。
type Module struct {
	deps  Deps
	svc   *app.Service
	store *infra.Store
}

func New(deps Deps) *Module { return &Module{deps: deps} }

func (m *Module) Name() string        { return "profile" }
func (m *Module) Rank() module.Rank   { return module.RankR1 }
func (m *Module) DependsOn() []string { return []string{"dict", "media", "identity"} }

// Register 注册路由、事件订阅与扩展点。
func (m *Module) handleIdentityTypeChanged(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID       int64 `json:"user_id,string"`
		IdentityType int16 `json:"identity_type"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 || (p.IdentityType != 1 && p.IdentityType != 2) {
		return nil
	}
	return m.svc.SyncIdentityType(ctx, p.UserID, p.IdentityType)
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

func (m *Module) Register(r *module.Registry) error {
	m.store = infra.NewStore(m.deps.Pool)
	m.svc = app.New(app.Options{
		Repo: m.store, Pool: m.deps.Pool, Bus: m.deps.Bus, Media: m.deps.Media,
		Dict: m.deps.Dict, Identity: m.deps.Identity, Encrypt: m.deps.Encryptor,
		RealName: m.deps.RealName, OrgCertified: m.deps.OrgCertified, Settings: m.deps.Settings, OCR: m.deps.OCR,
	})
	if m.deps.Settings != nil {
		m.deps.Settings.Register(Schemas)
	}
	r.Routes = append(r.Routes,
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/cards/me", Handler: m.auth(m.handleGetMe)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/cards/me/contact", Handler: m.auth(m.handleMyContact)},
		module.Route{Method: http.MethodPut, Path: "/api/mp/v1/cards/me", Handler: m.auth(m.handlePutMe)},
		module.Route{Method: http.MethodPut, Path: "/api/mp/v1/cards/me/avatar", Handler: m.auth(m.handlePutAvatar)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/cards/me/completion", Handler: m.auth(m.handleCompletion)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/cards/me/share", Handler: m.auth(m.handleShare)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/cards/me/share/revoke", Handler: m.auth(m.handleRevokeShare)},
		// 入驻（身份真实性）审核：个人核姓名+头像，组织核营业执照/资质
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/onboarding", Handler: m.auth(m.handleSubmitOnboarding)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/onboarding/me", Handler: m.auth(m.handleMyOnboarding)},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/onboardings", Handler: m.handleAdminOnboardings, Admin: true, Perm: "governance:user:restrict"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/onboardings/{id}/decide", Handler: m.handleAdminDecideOnboarding, Admin: true, Perm: "governance:user:restrict"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/onboardings/{id}/revoke", Handler: m.handleAdminRevokeOnboarding, Admin: true, Perm: "governance:user:restrict"},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/cards/{ref}", Handler: m.handlePublicCard},
		// 后台：画像字段模板（字段池 + 各主体类型渲染结果；p4 §8.1）
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/profile-templates", Handler: m.handleAdminTemplates, Admin: true, Perm: "content:moderation:decide"},
		// 后台：组织名片维护（运营管理 → 组织管理）
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/users/{id}/card", Handler: m.handleAdminCard, Admin: true, Perm: "governance:user:read"},
		module.Route{Method: http.MethodPut, Path: "/api/admin/v1/users/{id}/card", Handler: m.handleAdminPutCard, Admin: true, Perm: "governance:user:restrict"},
		// 后台：个人/组织身份变更审核
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/profile/identity-changes", Handler: m.handleAdminIdentityChanges, Admin: true, Perm: "governance:user:restrict"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/profile/identity-changes/{id}/review", Handler: m.handleAdminReviewIdentityChange, Admin: true, Perm: "governance:user:restrict"},
	)
	r.AuditPoints = append(r.AuditPoints,
		audit.Point{Action: "profile:identity:modify:denied", Path: "/api/mp/v1/cards/me", Required: true, LogFailed: true, Module: "profile"},
		audit.Point{Action: "profile:identity:review", Path: "/api/admin/v1/profile/identity-changes/{id}/review", Required: true, LogFailed: true, Module: "profile"},
		audit.Point{Action: "profile:contact:view", Path: "/api/mp/v1/aggregate/contact", Required: true, LogFailed: false, Module: "profile"},
	)
	// 订阅注册事件：建默认名片（第一层画像）
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: idcontract.EventUserRegistered, Handler: m.svc.HandleUserRegistered,
	})
	// 订阅认证通过（verify R2 事件，topic 字面量，不 import 高阶 contract）：锁定认证主体字段
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: "verify.CertificationApproved.v1", Handler: m.svc.HandleCertificationApproved,
	})
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: "identity.IdentityTypeChanged.v1", Handler: m.handleIdentityTypeChanged,
	})
	// 入驻能力：policy 的 `profile.onboarded`（关注/收藏、入圈、完整名片的前置条件）
	r.CapProviders = append(r.CapProviders, capProvider{m})
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: idcontract.EventUserDeactivated, Handler: m.handleUserDeactivated,
	})
	if m.deps.EntityRegistry != nil {
		m.deps.EntityRegistry.Register("user", m)
		m.deps.EntityRegistry.Register("org", m)
	}
	r.Jobs = append(r.Jobs, module.JobDef{Name: "profile.sync_onboarding_cards", Interval: 10 * time.Minute, Run: func(ctx context.Context) error {
		_, err := m.svc.SyncOnboardingCards(ctx)
		return err
	}})
	return nil
}

func (m *Module) Migrations() string { return migrations }

// Facade 对外契约。
func (m *Module) Facade() contract.Facade { return m }

func (m *Module) AdminCardOf(ctx context.Context, userID int64) (contract.Card, error) {
	return m.svc.AdminCardOf(ctx, userID)
}

func (m *Module) AdminUpdateOrgCard(ctx context.Context, userID int64, in contract.AdminOrgInput) (contract.Card, error) {
	return m.svc.AdminUpdateOrgCard(ctx, userID, in)
}

// ---- contract.Facade 实现 ----

func (m *Module) CardOf(ctx context.Context, userID int64) (contract.Card, error) {
	return m.svc.PublicCard(ctx, userID)
}

// ShareTokenValid 校验名片分享令牌（BFF 判定游客能否看完整公开资料）。
func (m *Module) ShareTokenValid(ctx context.Context, userID int64, token string) (bool, error) {
	return m.svc.ShareTokenValid(ctx, userID, token)
}

// SubmitOnboarding 提交入驻申请。
func (m *Module) SubmitOnboarding(ctx context.Context, userID int64, in contract.OnboardingInput) (contract.Onboarding, error) {
	return m.svc.SubmitOnboarding(ctx, userID, in)
}

// MyOnboarding 最近一次入驻申请。
func (m *Module) MyOnboarding(ctx context.Context, userID int64) (contract.Onboarding, error) {
	return m.svc.MyOnboarding(ctx, userID)
}

// IsOnboarded 是否已通过入驻审核（policy `profile.onboarded` 的数据源）。
func (m *Module) IsOnboarded(ctx context.Context, userID int64) (bool, error) {
	return m.svc.IsOnboarded(ctx, userID)
}

// CardsOfMany 批量取对外名片（BFF 列表补全作者信息）。
func (m *Module) CardsOfMany(ctx context.Context, userIDs []int64) (map[int64]contract.Card, error) {
	return m.svc.PublicCardsOf(ctx, userIDs)
}

// SyncOnboardingCards 修复入驻通过但名片身份未同步的账号（启动补偿）。
func (m *Module) SyncOnboardingCards(ctx context.Context) (int, error) {
	return m.svc.SyncOnboardingCards(ctx)
}

func (m *Module) CompletionOf(ctx context.Context, userID int64) (contract.Completion, error) {
	return m.svc.Completion(ctx, userID)
}

func (m *Module) OrgBrief(ctx context.Context, userID int64) (contract.OrgBrief, error) {
	return m.svc.OrgBrief(ctx, userID)
}

// ContactPhone 返回联系方式明文（会员门槛由 bff 判定）。
func (m *Module) ContactPhone(ctx context.Context, userID int64) (string, error) {
	return m.svc.ContactPhone(ctx, userID)
}

// ---- trust.ReviewSubjectProvider 实现（注册到 trust）----

func (m *Module) SubjectType() string { return m.svc.SubjectType() }
func (m *Module) Extract(ctx context.Context, subjectID int64) (string, []string, error) {
	return m.svc.Extract(ctx, subjectID)
}
func (m *Module) OwnerOf(_ context.Context, subjectID int64) (int64, error) { return subjectID, nil }
func (m *Module) ApplyVerdict(ctx context.Context, subjectID int64, pass bool, reason string) error {
	return m.svc.ApplyVerdict(ctx, subjectID, pass, reason)
}

// ---- entityref.Resolver 实现（user/org）----

func (m *Module) Resolve(ctx context.Context, ref entityref.Ref) (entityref.Info, error) {
	if ref.Type != "user" && ref.Type != "org" {
		return entityref.Info{}, fmt.Errorf("profile: 不支持的引用类型 %q", ref.Type)
	}
	b, err := m.svc.OrgBrief(ctx, ref.ID)
	if err != nil {
		return entityref.Info{}, err
	}
	return entityref.Info{Title: b.Name, Status: "active", Visibility: "platform"}, nil
}

// ---- HTTP 层 ----

// profile 错误码（contracts/errors/README.md 06 段）。
const (
	codeParamInvalid = 1     // 000001
	codeUnauthorized = 2     // 000002
	codeForbidden    = 3     // 000003
	codeInternal     = 9     // 000009
	codeCardNotFound = 60001 // 060001
	codeCardInvalid  = 60002 // 060002
	codeFieldLocked  = 60003 // 060003
	codeTagInvalid   = 60004 // 060004
)

func (m *Module) handleGetMe(w http.ResponseWriter, req *http.Request) {
	card, err := m.svc.GetMyCard(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeCardErr(w, err)
		return
	}
	writeData(w, card)
}

func (m *Module) handlePutMe(w http.ResponseWriter, req *http.Request) {
	var in app.UpdateInput
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		// 记录具体字段/类型，便于定位「参数错误」是哪个 file_id 不匹配
		slog.Warn("profile: 名片参数解析失败", "user_id", userIDFrom(req.Context()), "err", err)
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	card, err := m.svc.UpdateCard(req.Context(), userIDFrom(req.Context()), in)
	if err != nil {
		if errors.Is(err, domain.ErrFieldLocked) && m.deps.Audit != nil {
			_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
				ActorID: userIDFrom(req.Context()), ActorType: audit.ActorUser, Channel: "mp",
				Action: "profile:identity:modify:denied", TargetRef: fmt.Sprintf(`{"type":"user","id":"%d"}`, userIDFrom(req.Context())),
				Detail: map[string]any{"reason": err.Error()}, Result: audit.ResultDenied,
				IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
			})
		}
		writeCardErr(w, err)
		return
	}
	writeData(w, card)
}

func (m *Module) handlePutAvatar(w http.ResponseWriter, req *http.Request) {
	var body struct {
		AvatarFileID string `json:"avatar_file_id"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.AvatarFileID == "" {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	fileID, _ := strconv.ParseInt(body.AvatarFileID, 10, 64)
	if fileID <= 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	card, err := m.svc.SetAvatar(req.Context(), userIDFrom(req.Context()), fileID)
	if err != nil {
		writeCardErr(w, err)
		return
	}
	writeData(w, card)
}

// handleAdminTemplates 后台画像字段模板：主体类型 × 字段模板 + 字段池。
func (m *Module) handleAdminTemplates(w http.ResponseWriter, req *http.Request) {
	types, err := m.deps.Dict.SubjectTypes(req.Context())
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	defs, err := m.deps.Dict.FieldDefs(req.Context())
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	items := make([]map[string]any, 0, len(types))
	for _, t := range types {
		fields, err := m.deps.Dict.FieldTemplate(req.Context(), t.Code)
		if err != nil {
			writeErr(w, codeInternal, "字段模板格式非法："+err.Error())
			return
		}
		items = append(items, map[string]any{"code": t.Code, "name": t.Name, "fields": fields})
	}
	writeData(w, map[string]any{"items": items, "field_pool": defs})
}

// handleAdminCard 后台读取指定用户/组织名片。
func (m *Module) handleAdminCard(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	card, err := m.svc.AdminCardOf(req.Context(), id)
	if err != nil {
		writeCardErr(w, err)
		return
	}
	writeData(w, card)
}

// handleAdminPutCard 后台维护组织名片字段（运营管理员；写审计）。
func (m *Module) handleAdminPutCard(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	var in contract.AdminOrgInput
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	before, _ := m.svc.AdminCardOf(req.Context(), id)
	card, err := m.svc.AdminUpdateOrgCard(req.Context(), id, in)
	if err != nil {
		writeCardErr(w, err)
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
			Action: "profile:admin:org:update", TargetRef: fmt.Sprintf(`{"type":"user","id":"%d"}`, id),
			Detail: map[string]any{"before": before, "after": card}, Result: audit.ResultOK,
			IP: audit.ClientIP(req), UserAgent: req.UserAgent(), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, card)
}

// handleSubmitOnboarding 提交入驻申请（个人：姓名/头像；组织：全称 + 营业执照/资质）。
func (m *Module) handleSubmitOnboarding(w http.ResponseWriter, req *http.Request) {
	var in contract.OnboardingInput
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		// 返回具体字段，便于前端与运营定位（如 avatar_file_id 类型不匹配）
		slog.Error("onboarding decode failed", "err", err)
		writeErr(w, codeParamInvalid, "参数错误："+err.Error())
		return
	}
	out, err := m.svc.SubmitOnboarding(req.Context(), userIDFrom(req.Context()), in)
	if err != nil {
		writeCardErr(w, err)
		return
	}
	writeData(w, out)
}

// handleMyOnboarding 我的入驻状态（无记录时 status 为 0 且 id 为空）。
func (m *Module) handleMyOnboarding(w http.ResponseWriter, req *http.Request) {
	out, err := m.svc.MyOnboarding(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	writeData(w, out)
}

// handleAdminOnboardings 后台入驻审核列表（status<0 全部）。
func (m *Module) handleAdminOnboardings(w http.ResponseWriter, req *http.Request) {
	status := int16(0)
	if v := req.URL.Query().Get("status"); v != "" {
		n, _ := strconv.Atoi(v)
		status = int16(n)
	}
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.ListOnboardings(req.Context(), status, limit)
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	writeData(w, map[string]any{"items": items})
}

// handleAdminDecideOnboarding 审核入驻（通过/驳回，驳回必须写原因）。
func (m *Module) handleAdminRevokeOnboarding(w http.ResponseWriter, req *http.Request) {
	id, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		Reason string `json:"reason"`
	}
	if id == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.RevokeOnboarding(req.Context(), id, userIDFrom(req.Context()), body.Reason); err != nil {
		writeCardErr(w, err)
		return
	}
	writeData(w, map[string]any{"revoked": true})
}

func (m *Module) handleAdminDecideOnboarding(w http.ResponseWriter, req *http.Request) {
	id, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		Pass   bool   `json:"pass"`
		Reason string `json:"reason"`
	}
	if id == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.DecideOnboarding(req.Context(), id, userIDFrom(req.Context()), body.Pass, body.Reason); err != nil {
		writeCardErr(w, err)
		return
	}
	writeData(w, map[string]any{"reviewed": true})
}

func (m *Module) handleAdminIdentityChanges(w http.ResponseWriter, req *http.Request) {
	status := int16(0)
	if v := req.URL.Query().Get("status"); v != "" {
		n, _ := strconv.Atoi(v)
		status = int16(n)
	}
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.ListIdentityChanges(req.Context(), status, limit)
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleAdminReviewIdentityChange(w http.ResponseWriter, req *http.Request) {
	id, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
	var body struct {
		Pass   bool   `json:"pass"`
		Reason string `json:"reason"`
	}
	if id == 0 || json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	err := m.svc.ResolveIdentityChange(req.Context(), id, userIDFrom(req.Context()), body.Pass, strings.TrimSpace(body.Reason))
	if err != nil {
		// 已被处理 ≠ 系统故障：分别给出可操作的提示，避免统一报"处理失败"。
		if errors.Is(err, domain.ErrFieldLocked) {
			writeErr(w, codeFieldLocked, "该申请已被处理或不可再处理，请刷新列表")
			return
		}
		if m.deps.Audit != nil {
			_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
				ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
				Action: "profile:identity:review", TargetRef: fmt.Sprintf(`{"type":"identity_change","id":"%d"}`, id),
				Detail: map[string]any{"pass": body.Pass, "reason": body.Reason, "err": err.Error()}, Result: audit.ResultFailed,
				IP: audit.ClientIP(req), UserAgent: req.UserAgent(), RequestID: audit.RequestIDOf(req.Context()),
			})
		}
		writeErr(w, codeInternal, "处理失败，可能已被处理")
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
			Action: "profile:identity:review", TargetRef: fmt.Sprintf(`{"type":"identity_change","id":"%d"}`, id),
			Detail: map[string]any{"pass": body.Pass, "reason": body.Reason}, Result: audit.ResultOK,
			IP: audit.ClientIP(req), UserAgent: req.UserAgent(), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, map[string]any{"reviewed": true})
}

func (m *Module) handleCompletion(w http.ResponseWriter, req *http.Request) {
	c, err := m.svc.Completion(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeCardErr(w, err)
		return
	}
	writeData(w, c)
}

func (m *Module) handleShare(w http.ResponseWriter, req *http.Request) {
	uid := userIDFrom(req.Context())
	card, err := m.svc.GetMyCard(req.Context(), uid)
	if err != nil {
		writeCardErr(w, err)
		return
	}
	// 分享链接携带一次性令牌：只有拿到该链接的人，才会看到完整公开资料
	token, expire, err := m.svc.IssueShareToken(req.Context(), uid)
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	writeData(w, map[string]any{
		"share_path":  fmt.Sprintf("/pages/card/index?ref=user:%d&share=%s", uid, token),
		"share_token": token,
		"expire_at":   expire,
		"title":       card.Name,
	})
}

// handleRevokeShare 撤销全部分享令牌（旧链接立即失效）。
func (m *Module) handleRevokeShare(w http.ResponseWriter, req *http.Request) {
	n, err := m.svc.RevokeShareTokens(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	writeData(w, map[string]any{"revoked": n})
}

// handleMyContact 本人联系方式（仅本人可见；用于名片预览/分享页展示自己的手机号）。
func (m *Module) handleMyContact(w http.ResponseWriter, req *http.Request) {
	uid := userIDFrom(req.Context())
	phone, err := m.svc.ContactPhone(req.Context(), uid)
	if err != nil {
		writeCardErr(w, err)
		return
	}
	writeData(w, map[string]any{"phone": phone})
}

// handlePublicCard 他人名片（游客可访问；按对外展示设置过滤）。
func (m *Module) handlePublicCard(w http.ResponseWriter, req *http.Request) {
	refType, id, err := parseRef(req.PathValue("ref"))
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if refType != "user" && refType != "org" {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	card, err := m.svc.PublicCard(req.Context(), id)
	if err != nil {
		writeCardErr(w, err)
		return
	}
	// 游客仅返回名称与简介；其余资料需登录。
	viewerID := int64(0)
	if token := authctx.Bearer(req); token != "" {
		if uid, ver, aerr := m.deps.Identity.Authenticate(req.Context(), token); aerr == nil {
			if brief, berr := m.deps.Identity.UserBrief(req.Context(), uid); berr == nil &&
				brief.AuthzVer == ver && (brief.Status == 0 || brief.Status == 1) {
				viewerID = uid
			}
		}
	}
	if viewerID == 0 {
		card = contract.Card{
			UserID: card.UserID, IdentityType: card.IdentityType,
			Name: card.Name, Intro: card.Intro,
		}
	}
	writeData(w, card)
}

// auth 鉴权中间件：identity Facade 验签 + authz_ver 陈旧窗口比对 + 账号状态。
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
			writeErr(w, codeForbidden, "账号不可用")
			return
		}
		next(w, req.WithContext(authctx.WithUserID(req.Context(), uid)))
	}
}

func userIDFrom(ctx context.Context) int64 { return authctx.UserID(ctx) }

func parseRef(ref string) (string, int64, error) {
	i := strings.LastIndex(ref, ":")
	if i <= 0 {
		return "", 0, fmt.Errorf("profile: ref 格式应为 type:id")
	}
	id, err := strconv.ParseInt(ref[i+1:], 10, 64)
	if err != nil {
		return "", 0, err
	}
	return ref[:i], id, nil
}

func writeCardErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound) || errors.Is(err, infra.ErrNotFound):
		writeErr(w, codeCardNotFound, "名片不存在")
	case errors.Is(err, domain.ErrNameRequired), errors.Is(err, domain.ErrIntroTooLong),
		errors.Is(err, domain.ErrStrengthTooLong):
		writeErr(w, codeCardInvalid, err.Error())
	case errors.Is(err, domain.ErrOnboardingPending):
		writeErr(w, codeCardInvalid, err.Error())
	case errors.Is(err, domain.ErrNotRevocable):
		writeErr(w, codeCardInvalid, err.Error())
	case errors.Is(err, domain.ErrInvalidInput):
		writeErr(w, codeCardInvalid, "请完整填写必填资料")
	case errors.Is(err, domain.ErrInvalidTag):
		writeErr(w, codeTagInvalid, "标签非法")
	case errors.Is(err, domain.ErrFieldLocked):
		writeErr(w, codeFieldLocked, "姓名等实名信息需与身份证一致；修改请先重新实名认证")
	default:
		writeErr(w, codeInternal, "服务错误")
	}
}

func writeData(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": data})
}

func httpStatus(code int) int {
	switch code {
	case codeUnauthorized:
		return http.StatusUnauthorized
	case codeForbidden, codeFieldLocked:
		return http.StatusForbidden
	case codeCardNotFound:
		return http.StatusNotFound
	case codeParamInvalid, codeCardInvalid, codeTagInvalid:
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func writeErr(w http.ResponseWriter, code int, message string) {
	apperr.Write(w, apperr.New(httpStatus(code), code, message))
}

var (
	_ contract.Facade    = (*Module)(nil)
	_ entityref.Resolver = (*Module)(nil)
	_ module.Module      = (*Module)(nil)
)

// capProvider 提供 `profile.onboarded`（是否已通过入驻审核）。
type capProvider struct{ m *Module }

func (capProvider) Name() string { return "profile" }

func (p capProvider) Has(ctx context.Context, userID int64, capability string) (bool, error) {
	switch capability {
	case "profile.onboarded":
		return p.m.svc.IsOnboarded(ctx, userID)
	case "profile.identity.personal", "profile.identity.org":
		identity := int16(0)
		if card, err := p.m.svc.PublicCard(ctx, userID); err == nil {
			identity = card.IdentityType
		}
		// 名片尚未生成时（如刚通过入驻审核、异步建名片前）以已通过的入驻身份为准
		if identity != 1 && identity != 2 {
			if o, err := p.m.svc.MyOnboarding(ctx, userID); err == nil && o.Status == 1 &&
				(o.IdentityType == 1 || o.IdentityType == 2) {
				identity = int16(o.IdentityType)
			}
		}
		want := int16(1)
		if capability == "profile.identity.org" {
			want = 2
		}
		return identity == want, nil
	}
	return false, nil
}
