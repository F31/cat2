// Package content R2 内容模块：四类内容（ContentKind 插件）、信封表 + 类型子表、状态机 #2、
// 发布门槛与会员可见字段；注册 EntityResolver 与 ReviewSubjectProvider。
package content

import (
	"catcube/internal/kernel/authctx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"catcube/internal/kernel/adminauth"
	"catcube/internal/kernel/apperr"
	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/module"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/kernel/settings"
	contentcontract "catcube/internal/modules/content/contract"
	"catcube/internal/modules/content/internal/app"
	"catcube/internal/modules/content/internal/domain"
	"catcube/internal/modules/content/internal/infra"
	"catcube/internal/modules/content/internal/kind"
	idcontract "catcube/internal/modules/identity/contract"
	trustcontract "catcube/internal/modules/trust/contract"
	dictcontract "catcube/internal/shared/dict/contract"
	"catcube/internal/shared/entityref"
	mediacontract "catcube/internal/shared/media/contract"
)

// Deps 装配依赖。
type Deps struct {
	Pool           *db.Pool
	Bus            *eventbus.Bus
	Dict           dictcontract.Facade
	Trust          trustcontract.Facade
	Media          mediacontract.Facade
	Identity       idcontract.Facade
	Policy         *policy.Engine
	Encryptor      *sensitive.Encryptor
	EntityRegistry *entityref.Registry
	Audit          *audit.Recorder
	// Settings 配额配置（V2.6 平台发布日配额）
	Settings *settings.Registry
}

// Module content 模块。
type Module struct {
	deps  Deps
	kinds *kind.Registry
	svc   *app.Service
}

func New(deps Deps) *Module { return &Module{deps: deps, kinds: kind.DefaultRegistry()} }

func (m *Module) Name() string        { return "content" }
func (m *Module) Rank() module.Rank   { return module.RankR2 }
func (m *Module) DependsOn() []string { return []string{"dict", "trust", "media", "identity"} }

// Register 注册路由与扩展点。
func (m *Module) Register(r *module.Registry) error {
	m.svc = app.New(app.Options{
		Repo: infra.NewStore(m.deps.Pool), Pool: m.deps.Pool, Bus: m.deps.Bus, Kinds: m.kinds,
		Dict: m.deps.Dict, Trust: m.deps.Trust, Media: m.deps.Media, Policy: m.deps.Policy, Settings: m.deps.Settings,
		Encrypt: m.deps.Encryptor, Identity: m.deps.Identity,
	})
	r.Routes = append(r.Routes,
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/contents", Handler: m.auth(m.handlePublish)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/contents/mine", Handler: m.auth(m.handleMine)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/contents/mine/signups", Handler: m.auth(m.handleMySignups)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/contents/{id}/signups", Handler: m.auth(m.handleSignupUsers)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/contents/{id}/signup", Handler: m.auth(m.handleSignup)},
		module.Route{Method: http.MethodDelete, Path: "/api/mp/v1/contents/{id}/signup", Handler: m.auth(m.handleCancelSignup)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/contents/{id}/signup", Handler: m.auth(m.handleSignupState)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/contents/{id}/submit", Handler: m.auth(m.handleSubmit)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/content-kinds", Handler: m.handleKinds},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/contents/{id}", Handler: m.handleGet},
		module.Route{Method: http.MethodPut, Path: "/api/mp/v1/contents/{id}", Handler: m.auth(m.handleUpdate)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/contents/{id}/close", Handler: m.auth(m.handleClose)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/contents/{id}/restore", Handler: m.auth(m.handleRestore)},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/contents", Handler: m.handleAdminList, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/products", Handler: m.handleAdminCreateProduct, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/contents/batch", Handler: m.handleAdminBatch, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/contents/{id}", Handler: m.handleAdminGet, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/contents/{id}/previous", Handler: m.handleAdminPrevious, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/contents/{id}/signups", Handler: m.handleAdminSignups, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/contents/{id}/review", Handler: m.handleAdminReview, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/contents/{id}/takedown", Handler: m.handleAdminTakedown, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/contents/{id}/restore", Handler: m.handleAdminRestore, Admin: true, Perm: "content:restore:decide"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/contents/{id}/restore/request", Handler: m.handleAdminRequestRestore, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/contents/{id}/restore/reject", Handler: m.handleAdminRejectRestore, Admin: true, Perm: "content:restore:decide"},
		module.Route{Method: http.MethodDelete, Path: "/api/admin/v1/contents/{id}", Handler: m.handleAdminDelete, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodDelete, Path: "/api/admin/v1/contents/{id}/purge", Handler: m.handleAdminPurge, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/contents/{id}/undelete", Handler: m.handleAdminUndelete, Admin: true, Perm: "content:moderation:decide"},
	)
	if m.deps.EntityRegistry != nil {
		for _, k := range []string{contentcontract.KindProject, contentcontract.KindProduct, contentcontract.KindMeeting, contentcontract.KindEvent} {
			m.deps.EntityRegistry.Register("content."+k, m)
		}
	}
	// 订阅 trust 举报核实结论：下架内容（trust 不直接改 cnt_item.status）
	r.StateMachines = append(r.StateMachines, domain.Machine)
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: trustcontract.EventReportConfirmed, Handler: m.svc.HandleReportConfirmed,
	})
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: "identity.UserDeactivated.v1", Handler: m.handleUserDeactivated,
	})
	r.AuditPoints = append(r.AuditPoints,
		audit.Point{Action: "content:takedown", Path: "/api/admin/v1/contents/{id}/takedown", Required: true, LogFailed: true, Module: "content"},
		audit.Point{Action: "content:restore", Path: "/api/admin/v1/contents/{id}/restore", Required: true, LogFailed: true, Module: "content"},
		audit.Point{Action: "content:restore:request", Path: "/api/admin/v1/contents/{id}/restore/request", Required: true, LogFailed: true, Module: "content"},
		audit.Point{Action: "content:restore:reject", Path: "/api/admin/v1/contents/{id}/restore/reject", Required: true, LogFailed: true, Module: "content"},
		audit.Point{Action: "content:batch", Path: "/api/admin/v1/contents/batch", Required: true, LogFailed: true, Module: "content"},
	)
	return nil
}

func (m *Module) Migrations() string { return migrations }

// Facade 对外契约。
func (m *Module) Facade() contentcontract.Facade { return m }

func (m *Module) Publish(ctx context.Context, userID int64, in contentcontract.PublishInput) (contentcontract.Item, error) {
	return m.svc.Publish(ctx, userID, in)
}

func (m *Module) Update(ctx context.Context, userID, itemID int64, in contentcontract.PublishInput) (contentcontract.Item, error) {
	return m.svc.Update(ctx, userID, itemID, in)
}
func (m *Module) Submit(ctx context.Context, userID, itemID int64) (contentcontract.Item, error) {
	return m.svc.Submit(ctx, userID, itemID)
}
func (m *Module) Get(ctx context.Context, viewerID, itemID int64) (contentcontract.Item, error) {
	return m.svc.Get(ctx, viewerID, itemID)
}

// ContactPhone 揭示内容配置的合作联系电话（BFF 会员校验后调用，需审计）。
func (m *Module) ContactPhone(ctx context.Context, itemID int64) (string, error) {
	return m.svc.ContactPhone(ctx, itemID)
}

// CardMetasOf 批量取列表卡片投影（BFF 首屏/搜索聚合，避免逐条 Get）。
func (m *Module) CardMetasOf(ctx context.Context, itemIDs []int64) (map[int64]contentcontract.CardMeta, error) {
	return m.svc.CardMetasOf(ctx, itemIDs)
}

// SessionsStartingSoon 即将开始的会议/活动的报名人（通知模块调用，避免其直查 cnt_ 表）。
func (m *Module) SessionsStartingSoon(ctx context.Context, within time.Duration, limit int) ([]contentcontract.SessionAttendee, error) {
	return m.svc.SessionsStartingSoon(ctx, within, limit)
}

// Briefs 批量内容摘要（其他模块列表展示；避免直查 cnt_item）。
func (m *Module) Briefs(ctx context.Context, ids []int64) (map[int64]contentcontract.Brief, error) {
	return m.svc.Briefs(ctx, ids)
}
func (m *Module) ListByOwner(ctx context.Context, ownerID int64, kindName string) ([]contentcontract.Item, error) {
	return m.svc.ListByOwner(ctx, ownerID, kindName)
}

// CreateFromCube 由猫立方创建平台草稿。
func (m *Module) CreateFromCube(ctx context.Context, ownerID int64, title, body string) (int64, error) {
	return m.svc.CreateFromCube(ctx, ownerID, title, body)
}

func (m *Module) Close(ctx context.Context, userID, itemID int64) (contentcontract.Item, error) {
	return m.svc.Close(ctx, userID, itemID)
}
func (m *Module) Signup(ctx context.Context, userID, itemID int64) (contentcontract.SignupState, error) {
	return m.svc.Signup(ctx, userID, itemID)
}
func (m *Module) CancelSignup(ctx context.Context, userID, itemID int64) (contentcontract.SignupState, error) {
	return m.svc.CancelSignup(ctx, userID, itemID)
}
func (m *Module) SignupState(ctx context.Context, userID, itemID int64) (contentcontract.SignupState, error) {
	return m.svc.SignupState(ctx, userID, itemID)
}
func (m *Module) ListSignups(ctx context.Context, userID int64) ([]contentcontract.SignupItem, error) {
	return m.svc.ListSignups(ctx, userID)
}
func (m *Module) ListSignupUsers(ctx context.Context, ownerID, itemID int64) ([]contentcontract.SignupUser, error) {
	return m.svc.ListSignupUsers(ctx, ownerID, itemID)
}

// ---- entityref.Resolver（content.<kind>）----

func (m *Module) Resolve(ctx context.Context, ref entityref.Ref) (entityref.Info, error) {
	if !strings.HasPrefix(ref.Type, "content.") {
		return entityref.Info{}, fmt.Errorf("content: 不支持的引用类型 %q", ref.Type)
	}
	it, err := m.svc.Get(ctx, 0, ref.ID)
	if err != nil {
		return entityref.Info{}, err
	}
	return entityref.Info{Title: it.Title, Status: statusWord(it.Status), Visibility: "platform"}, nil
}

// ProviderFor 返回某 kind 的 trust.ReviewSubjectProvider（wire 注册进 trust）。
func (m *Module) ProviderFor(kindName string) trustcontract.ReviewSubjectProvider {
	return reviewProvider{kind: kindName, m: m}
}

type reviewProvider struct {
	kind string
	m    *Module
}

func (p reviewProvider) SubjectType() string { return "content." + p.kind }
func (p reviewProvider) Extract(ctx context.Context, subjectID int64) (string, []string, error) {
	return p.m.svc.ReviewText(ctx, subjectID)
}
func (p reviewProvider) OwnerOf(ctx context.Context, subjectID int64) (int64, error) {
	return p.m.svc.OwnerOf(ctx, subjectID)
}
func (p reviewProvider) ApplyVerdict(ctx context.Context, subjectID int64, pass bool, reason string) error {
	return p.m.svc.ApplyVerdict(ctx, subjectID, pass, reason)
}

func statusWord(s int16) string {
	switch s {
	case contentcontract.StatusPublished:
		return "published"
	case contentcontract.StatusTakenDown:
		return "taken_down"
	default:
		return "reviewing"
	}
}

// ---- HTTP 层 ----

// content 错误码（contracts/errors/README.md 11 段）。
const (
	codeParamInvalid      = 1      // 000001
	codeUnauthorized      = 2      // 000002
	codeForbidden         = 3      // 000003
	codeNotFound          = 4      // 000004
	codeInternal          = 9      // 000009
	codeQuotaLimited      = 50009  // 050009 今日发布超限
	codeContentRejected   = 50011  // 050011 内容未通过机检
	codeNotOnboard        = 50010  // 050010 需先入驻
	codeItemNotFound      = 110001 // 110001 内容不存在
	codeNoPermission      = 110002 // 110002 无权操作
	codeFieldInvalid      = 110003 // 110003 字段校验失败
	codeRealnameNeeded    = 110004 // 110004 发布需实名
	codeRestricted        = 110006 // 110006 账号处于限制期，禁止发布
	codeKindUnknown       = 110005 // 110005 未知内容类型
	codeSignupFull        = 110007 // 110007 报名人数已满
	codeSignupUnsupported = 110008 // 110008 该内容不支持报名
	codeSignupClosed      = 110009 // 110009 报名已截止
	codeInvalidState      = 110010 // 110010 当前状态不可操作
)

func (m *Module) handlePublish(w http.ResponseWriter, req *http.Request) {
	var in contentcontract.PublishInput
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	item, err := m.svc.Publish(req.Context(), userIDFrom(req.Context()), in)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, item)
}

// handleUpdate 本人修改内容；已展示内容会回到审核中（需后台重新审核）。
func (m *Module) handleUpdate(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	var in contentcontract.PublishInput
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	item, err := m.svc.Update(req.Context(), userIDFrom(req.Context()), id, in)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, item)
}

func (m *Module) handleSubmit(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	item, err := m.svc.Submit(req.Context(), userIDFrom(req.Context()), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, item)
}

func (m *Module) handleClose(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	item, err := m.svc.Close(req.Context(), userIDFrom(req.Context()), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, item)
}

func (m *Module) handleRestore(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	item, err := m.svc.RestoreRevision(req.Context(), userIDFrom(req.Context()), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, item)
}

// ---- 后台管理（RBAC 细化在 p4）----

type batchItemResult struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// handleAdminBatch 批量审核/下架/移入回收站：逐项返回结果，单条失败不影响其他条目。
func (m *Module) handleAdminBatch(w http.ResponseWriter, req *http.Request) {
	var body struct {
		IDs     []string `json:"ids"`
		Action  string   `json:"action"`
		Approve bool     `json:"approve"`
		Reason  string   `json:"reason"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 100 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if body.Action != "review" && body.Action != "takedown" && body.Action != "trash" {
		writeErr(w, codeParamInvalid, "不支持的操作")
		return
	}
	if body.Action == "takedown" && strings.TrimSpace(body.Reason) == "" {
		writeErr(w, codeParamInvalid, "下架必须填写原因")
		return
	}
	results := make([]batchItemResult, 0, len(body.IDs))
	for _, raw := range body.IDs {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			results = append(results, batchItemResult{ID: raw, Error: "ID 无效"})
			continue
		}
		switch body.Action {
		case "review":
			_, err = m.svc.AdminReview(req.Context(), id, body.Approve, body.Reason)
		case "takedown":
			_, err = m.svc.AdminTakedown(req.Context(), id, body.Reason)
		case "trash":
			err = m.svc.AdminTrash(req.Context(), id)
		}
		if err != nil {
			results = append(results, batchItemResult{ID: raw, Error: err.Error()})
			continue
		}
		action := "content:batch:" + body.Action
		if body.Action == "review" && body.Approve {
			action = "content:batch:approve"
		}
		m.auditAdmin(req, action, fmt.Sprintf(`{"id":"%s"}`, raw), "批量操作")
		results = append(results, batchItemResult{ID: raw, OK: true})
	}
	succeeded := 0
	for _, r := range results {
		if r.OK {
			succeeded++
		}
	}
	writeData(w, map[string]any{"items": results, "succeeded": succeeded, "failed": len(results) - succeeded})
}

func (m *Module) handleAdminList(w http.ResponseWriter, req *http.Request) {
	status := int16(-1)
	if s := req.URL.Query().Get("status"); s != "" {
		if v, err := strconv.Atoi(s); err == nil {
			status = int16(v)
		}
	}
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset, _ := strconv.Atoi(req.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	items, total, err := m.svc.AdminList(req.Context(), req.URL.Query().Get("kind"), status, limit, offset)
	if req.URL.Query().Get("trashed") == "1" {
		items, err = m.svc.AdminTrashList(req.Context(), req.URL.Query().Get("kind"), limit)
		total = len(items)
	}
	if err != nil {
		writeContentErr(w, err)
		return
	}
	if scope, ok := adminauth.ScopeFrom(req.Context()); ok && scope.Restricted {
		filtered := items[:0]
		for _, it := range items {
			if scope.Allowed(it.RegionCode) {
				filtered = append(filtered, it)
			}
		}
		items = filtered
		total = len(items)
	}
	writeData(w, map[string]any{"items": items, "total": total})
}

func (m *Module) handleAdminCreateProduct(w http.ResponseWriter, req *http.Request) {
	var body struct {
		OwnerID       int64          `json:"owner_id,string"`
		Title         string         `json:"title"`
		RegionCode    string         `json:"region_code"`
		IndustryCodes []string       `json:"industry_codes"`
		NeedCodes     []string       `json:"need_codes"`
		OfferCodes    []string       `json:"offer_codes"`
		Fields        map[string]any `json:"fields"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	item, err := m.svc.AdminCreateProduct(req.Context(), body.OwnerID, contentcontract.PublishInput{
		Kind: contentcontract.KindProduct, Title: body.Title, RegionCode: body.RegionCode,
		TagSet: dictcontract.TagSet{Industry: body.IndustryCodes, Need: body.NeedCodes, Offer: body.OfferCodes},
		Fields: body.Fields,
	})
	if err != nil {
		writeContentErr(w, err)
		return
	}
	m.auditAdmin(req, "content:product:create", fmt.Sprintf(`{"type":"content.product","id":"%d"}`, item.ID), "")
	writeData(w, item)
}

func (m *Module) handleAdminGet(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	item, err := m.svc.AdminGet(req.Context(), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, item)
}

func (m *Module) handleAdminRequestRestore(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	item, err := m.svc.AdminRequestRestore(req.Context(), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, item)
}

func (m *Module) handleAdminRejectRestore(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	item, err := m.svc.AdminRejectRestore(req.Context(), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	m.auditAdmin(req, "content:restore:reject", fmt.Sprintf(`{"id":"%d"}`, id), "驳回恢复")
	writeData(w, item)
}

func (m *Module) handleAdminDelete(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.AdminTrash(req.Context(), id); err != nil {
		writeContentErr(w, err)
		return
	}
	m.auditAdmin(req, "content:trash", fmt.Sprintf(`{"id":"%d"}`, id), "移入回收站")
	writeData(w, map[string]any{"id": strconv.FormatInt(id, 10)})
}

func (m *Module) handleAdminPurge(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.AdminDelete(req.Context(), id); err != nil {
		writeContentErr(w, err)
		return
	}
	m.auditAdmin(req, "content:delete", fmt.Sprintf(`{"id":"%d"}`, id), "彻底删除")
	writeData(w, map[string]any{"id": strconv.FormatInt(id, 10)})
}

func (m *Module) handleAdminUndelete(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.AdminUndelete(req.Context(), id); err != nil {
		writeContentErr(w, err)
		return
	}
	m.auditAdmin(req, "content:undelete", fmt.Sprintf(`{"id":"%d"}`, id), "恢复回收站")
	writeData(w, map[string]any{"id": strconv.FormatInt(id, 10)})
}

func (m *Module) handleAdminSignups(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	items, err := m.svc.AdminSignupUsers(req.Context(), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleAdminPrevious(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	prev, err := m.svc.AdminPrevious(req.Context(), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, prev)
}

func (m *Module) handleAdminReview(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	var body struct {
		Approve bool   `json:"approve"`
		Reason  string `json:"reason"`
	}
	_ = json.NewDecoder(req.Body).Decode(&body)
	item, err := m.svc.AdminReview(req.Context(), id, body.Approve, body.Reason)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	action := "content:review:reject"
	if body.Approve {
		action = "content:review:approve"
	}
	m.auditAdmin(req, action, fmt.Sprintf(`{"type":"content.%s","id":"%d"}`, item.Kind, item.ID), body.Reason)
	writeData(w, item)
}

func (m *Module) handleAdminRestore(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(req.Body).Decode(&body)
	item, err := m.svc.AdminRestore(req.Context(), id, body.Reason)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	m.auditAdmin(req, "content:restore", fmt.Sprintf(`{"type":"content.%s","id":"%d"}`, item.Kind, item.ID), body.Reason)
	writeData(w, item)
}

func (m *Module) handleUserDeactivated(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	return m.svc.TakedownOwned(ctx, p.UserID)
}

func (m *Module) handleAdminTakedown(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(req.Body).Decode(&body)
	item, err := m.svc.AdminTakedown(req.Context(), id, body.Reason)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	m.auditAdmin(req, "content:takedown", fmt.Sprintf(`{"type":"content.%s","id":"%d"}`, item.Kind, item.ID), body.Reason)
	writeData(w, item)
}

// auditAdmin 后台操作审计（下架等）。
func (m *Module) auditAdmin(req *http.Request, action, targetRef, reason string) {
	if m.deps.Audit == nil {
		return
	}
	ip := req.RemoteAddr
	if i := strings.LastIndex(ip, ":"); i > 0 {
		ip = ip[:i]
	}
	_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
		Action: action, TargetRef: targetRef, Detail: map[string]any{"reason": reason},
		Result: audit.ResultOK, IP: ip, UserAgent: req.UserAgent(),
	})
}

func (m *Module) handleSignup(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	state, err := m.svc.Signup(req.Context(), userIDFrom(req.Context()), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, state)
}

func (m *Module) handleCancelSignup(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	state, err := m.svc.CancelSignup(req.Context(), userIDFrom(req.Context()), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, state)
}

func (m *Module) handleSignupState(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	state, err := m.svc.SignupState(req.Context(), userIDFrom(req.Context()), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, state)
}

func (m *Module) handleSignupUsers(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	items, err := m.svc.ListSignupUsers(req.Context(), userIDFrom(req.Context()), id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleMySignups(w http.ResponseWriter, req *http.Request) {
	items, err := m.svc.ListSignups(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleKinds(w http.ResponseWriter, req *http.Request) {
	items := make([]map[string]any, 0, 4)
	for _, k := range m.kinds.All() {
		fields := make([]map[string]any, 0, len(k.Fields()))
		for _, f := range k.Fields() {
			fields = append(fields, map[string]any{
				"key": f.Key, "label": f.Label, "type": string(f.Type), "required": f.Required,
				"max_len": f.MaxLen, "max_items": f.MaxItems, "member": f.Member, "options": f.Options,
			})
		}
		items = append(items, map[string]any{
			"kind": k.Name(), "label": k.Label(), "fields": fields,
			"card_fields": k.CardFields(), "detail_fields": k.DetailFields(), "member_fields": k.MemberFields(),
		})
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleGet(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	viewer := int64(0)
	if token := authctx.Bearer(req); token != "" {
		if uid, ver, err := m.deps.Identity.Authenticate(req.Context(), token); err == nil {
			if b, err := m.deps.Identity.UserBrief(req.Context(), uid); err == nil && b.AuthzVer == ver {
				viewer = uid
			}
		}
	}
	item, err := m.svc.Get(req.Context(), viewer, id)
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, item)
}

func (m *Module) handleMine(w http.ResponseWriter, req *http.Request) {
	items, err := m.svc.ListByOwner(req.Context(), userIDFrom(req.Context()), req.URL.Query().Get("kind"))
	if err != nil {
		writeContentErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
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

func pathID(req *http.Request) (int64, error) {
	return strconv.ParseInt(req.PathValue("id"), 10, 64)
}

func writeContentErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound) || errors.Is(err, infra.ErrNotFound):
		writeErr(w, codeItemNotFound, "内容不存在")
	case errors.Is(err, domain.ErrForbidden):
		writeErr(w, codeNoPermission, "无权操作该内容")
	case errors.Is(err, domain.ErrContentRejected):
		writeErr(w, codeContentRejected, err.Error())
	case errors.Is(err, domain.ErrNotOnboarded):
		writeErr(w, codeNotOnboard, err.Error())
	case errors.Is(err, domain.ErrPublishQuota):
		writeErr(w, codeQuotaLimited, err.Error())
	case errors.Is(err, domain.ErrNotRealname):
		writeErr(w, codeRealnameNeeded, "发布需先完成实名认证")
	case errors.Is(err, domain.ErrTitleRequired), errors.Is(err, domain.ErrTitleTooLong),
		errors.Is(err, domain.ErrInvalidTime), errors.Is(err, domain.ErrInvalidCount),
		errors.Is(err, domain.ErrInvalidAmount), errors.Is(err, domain.ErrInvalidBudget),
		errors.Is(err, domain.ErrInvalidPhone):
		writeErr(w, codeFieldInvalid, err.Error())
	case errors.Is(err, domain.ErrKindUnknown):
		writeErr(w, codeKindUnknown, "未知内容类型")
	case errors.Is(err, domain.ErrNotSignupable):
		writeErr(w, codeSignupUnsupported, "该内容不支持报名")
	case errors.Is(err, domain.ErrSignupFull):
		writeErr(w, codeSignupFull, "报名人数已满")
	case errors.Is(err, domain.ErrSignupClosed):
		writeErr(w, codeSignupClosed, "报名已截止")
	case errors.Is(err, domain.ErrInvalidState):
		writeErr(w, codeInvalidState, "当前状态不可操作")
	default:
		var fe *kind.FieldError
		if errors.As(err, &fe) {
			writeErr(w, codeFieldInvalid, err.Error())
			return
		}
		writeErr(w, codeInternal, "服务错误")
	}
}

func httpStatus(code int) int {
	switch code {
	case codeUnauthorized:
		return http.StatusUnauthorized
	case codeForbidden, codeRealnameNeeded, codeNoPermission:
		return http.StatusForbidden
	case codeRestricted:
		return http.StatusTooManyRequests
	case codeItemNotFound:
		return http.StatusNotFound
	case codeSignupFull, codeInvalidState:
		return http.StatusConflict
	case codeParamInvalid, codeFieldInvalid, codeKindUnknown, codeSignupUnsupported, codeSignupClosed:
		return http.StatusBadRequest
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

var (
	_ contentcontract.Facade = (*Module)(nil)
	_ entityref.Resolver     = (*Module)(nil)
	_ module.Module          = (*Module)(nil)
)
