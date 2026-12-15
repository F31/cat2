// Package membership R3 会员模块：等级与权益、报价、开通/续期（trade 履约）、到期回落、子账号。
package membership

import (
	"catcube/internal/kernel/authctx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"catcube/internal/kernel/apperr"
	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/module"
	"catcube/internal/kernel/obs"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/rbac"
	"catcube/internal/kernel/settings"
	idcontract "catcube/internal/modules/identity/contract"
	memcontract "catcube/internal/modules/membership/contract"
	"catcube/internal/modules/membership/internal/app"
	"catcube/internal/modules/membership/internal/domain"
	"catcube/internal/modules/membership/internal/infra"
	tradecontract "catcube/internal/modules/trade/contract"
	verifycontract "catcube/internal/modules/verify/contract"
	"catcube/internal/shared/entityref"
)

// Deps 装配依赖。
type Deps struct {
	Pool     *db.Pool
	Bus      *eventbus.Bus
	Trade    tradecontract.Facade
	Verify   verifycontract.Facade
	Identity idcontract.Facade
	Settings *settings.Registry
	Audit    *audit.Recorder
	Policy   *policy.Engine
	RBAC     *rbac.Store
	// TestModeAllowed 是否允许会员测试模式（免支付开通）；默认关闭，需显式开启。
	TestModeAllowed bool
	// PayEnabled 支付渠道是否已开通（用于前端提示与禁用支付按钮）。
	PayEnabled bool
	// Entities 实体解析注册表（子账号姓名等只读引用，避免跨模块查画像表）
	Entities *entityref.Registry
}

// Module membership 模块。
type Module struct {
	deps Deps
	svc  *app.Service
}

func New(deps Deps) *Module { return &Module{deps: deps} }

func (m *Module) Name() string        { return "membership" }
func (m *Module) Rank() module.Rank   { return module.RankR3 }
func (m *Module) DependsOn() []string { return []string{"trade", "verify", "identity"} }

func (m *Module) Register(r *module.Registry) error {
	m.svc = app.New(app.Options{
		Repo: infra.NewStore(m.deps.Pool), Pool: m.deps.Pool, Bus: m.deps.Bus,
		Trade: m.deps.Trade, Verify: m.deps.Verify, Identity: m.deps.Identity,
		Settings: m.deps.Settings, Policy: m.deps.Policy, Entities: m.deps.Entities,
		TestModeAllowed: m.deps.TestModeAllowed, PayEnabled: m.deps.PayEnabled,
	})
	r.Routes = append(r.Routes,
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/membership/quote", Handler: m.handleQuote},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/membership/orders", Handler: m.auth(m.handleOpen)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/membership/me", Handler: m.auth(m.handleMe)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/membership/sub-accounts", Handler: m.auth(m.handleSubs)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/membership/sub-accounts", Handler: m.auth(m.handleInvite)},
		module.Route{Method: http.MethodDelete, Path: "/api/mp/v1/membership/sub-accounts/{subUserID}", Handler: m.auth(m.handleRemove)},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/members", Handler: m.handleAdminMembers, Admin: true, Perm: "governance:user:read"},
		// 代操作（p4 §4.4；前后值快照入审计；双人复核待 RBAC #13）
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/memberships/{id}/transfer-master", Handler: m.handleTransferMaster, Admin: true, Perm: "membership:member:adjust"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/memberships/sub-accounts/remove", Handler: m.handleForceRemoveSub, Admin: true, Perm: "membership:member:adjust"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/membership/refund-quote", Handler: m.handleRefundQuote, Admin: true, Perm: "trade:refund:approve"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/memberships/{id}/adjust", Handler: m.handleAdjustMember, Admin: true, Perm: "membership:member:adjust"},
	)
	r.AuditPoints = append(r.AuditPoints,
		audit.Point{Action: "membership:master:transfer", Path: "/api/admin/v1/memberships/{id}/transfer-master", Required: true, LogFailed: true, Module: "membership"},
		audit.Point{Action: "membership:sub:remove", Path: "/api/admin/v1/memberships/sub-accounts/remove", Required: true, LogFailed: true, Module: "membership"},
		audit.Point{Action: "membership:member:adjust", Path: "/api/admin/v1/memberships/{id}/adjust", Required: true, LogFailed: true, Module: "membership"},
		audit.Point{Action: "membership:sub:invite", Path: "/api/mp/v1/membership/sub-accounts", Required: true, LogFailed: false, Module: "membership"},
		audit.Point{Action: "membership:price:set", Path: "/api/admin/v1/settings/{key}", Required: true, LogFailed: true, Module: "membership"},
		audit.Point{Action: "membership:enterprise:denied", Path: "/api/mp/v1/membership/orders", Required: true, LogFailed: true, Module: "membership"},
	)
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: tradecontract.EventRefundSucceeded, Handler: func(ctx context.Context, e eventbus.Event) error {
			var p tradecontract.RefundPayload
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				return nil
			}
			return m.svc.RevokeOnRefund(ctx, p.OrderID, p.BuyerID)
		},
	})
	r.Settings = append(r.Settings, app.Schemas...)
	r.StateMachines = append(r.StateMachines, domain.Machine)
	r.CapProviders = append(r.CapProviders, capProvider{m})
	r.Jobs = append(r.Jobs, module.JobDef{Name: "membership.expire", Interval: 30 * time.Minute, Run: m.svc.ExpireDue})
	return nil
}

// capProvider 能力提供者：会员生效中 / 企业版生效中。
type capProvider struct{ m *Module }

func (p capProvider) Name() string { return "membership" }

func (p capProvider) Has(ctx context.Context, userID int64, capability string) (bool, error) {
	switch capability {
	case "member.active":
		_, active, err := p.m.svc.LevelOf(ctx, userID)
		return active, err
	case "member.enterprise":
		level, active, err := p.m.svc.LevelOf(ctx, userID)
		return active && level >= memcontract.LevelSVIP, err
	case "member.svip":
		// 2 级及以上（SVIP/企业版）：猫立方等权益按等级扩展
		level, active, err := p.m.svc.LevelOf(ctx, userID)
		return active && level >= memcontract.LevelSVIP, err
	default:
		return false, nil
	}
}

func (m *Module) Migrations() string { return migrations }

// Facade 对外契约。
func (m *Module) Facade() memcontract.Facade { return m }

// ExpireDue 手动触发到期回落（运维入口；定时由 membership.expire Job 调用同一实现）。
func (m *Module) ExpireDue(ctx context.Context) error { return m.svc.ExpireDue(ctx) }

func (m *Module) Quote(ctx context.Context, level int16, years int) (memcontract.Quote, error) {
	return m.svc.Quote(ctx, level, years)
}
func (m *Module) Open(ctx context.Context, userID int64, level int16, years int) (memcontract.OrderResult, error) {
	return m.svc.Open(ctx, userID, level, years)
}
func (m *Module) Me(ctx context.Context, userID int64) (memcontract.Member, bool, error) {
	return m.svc.Me(ctx, userID)
}
func (m *Module) LevelOf(ctx context.Context, userID int64) (int16, bool, error) {
	return m.svc.LevelOf(ctx, userID)
}
func (m *Module) UserIDsByLevel(ctx context.Context, level int16, limit int) ([]int64, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	return infra.NewStore(m.deps.Pool).ActiveUserIDs(ctx, level, limit)
}

// ExpiringMembers 窗口内到期的生效会员（通知模块调用，避免其直查 mbr_member）。
func (m *Module) ExpiringMembers(ctx context.Context, within time.Duration, limit int) ([]memcontract.ExpiringMember, error) {
	return m.svc.ExpiringMembers(ctx, within, limit)
}

func (m *Module) SubAccounts(ctx context.Context, masterID int64) ([]memcontract.SubAccount, error) {
	return m.svc.SubAccounts(ctx, masterID)
}
func (m *Module) InviteSub(ctx context.Context, masterID, subUserID int64) error {
	return m.svc.InviteSub(ctx, masterID, subUserID)
}
func (m *Module) RemoveSub(ctx context.Context, masterID, subUserID int64) error {
	return m.svc.RemoveSub(ctx, masterID, subUserID)
}
func (m *Module) RefundQuote(ctx context.Context, orderID int64) (int64, error) {
	return m.svc.RefundQuote(ctx, orderID)
}

// ---- trade.OrderFulfiller 实现 ----

func (m *Module) BizType() string { return "member" }
func (m *Module) Fulfill(ctx context.Context, order tradecontract.Order) error {
	if err := m.svc.Fulfill(ctx, order); err != nil {
		return err
	}
	obs.Default().Inc("catcube_member_opened_total")
	return nil
}

// OnOrderRefunded 会员订单退款成功后收回权益（trade.OrderRefundHook）。
func (m *Module) OnOrderRefunded(ctx context.Context, order tradecontract.Order) error {
	return m.svc.RevokeOnRefund(ctx, order.ID, order.BuyerID)
}

// ---- HTTP 层 ----

// membership 错误码（contracts/errors/README.md 12 段）。
const (
	codeParamInvalid   = 1      // 000001
	codeUnauthorized   = 2      // 000002
	codeForbidden      = 3      // 000003
	codeConflict       = 5      // 000005
	codeInternal       = 9      // 000009
	codeLevelUnknown   = 120001 // 120001
	codeYearsInvalid   = 120002 // 120002
	codeEnterpriseCert = 120003 // 120003
	codeNotEnterprise  = 120004 // 120004
	codeSubLimit       = 120005 // 120005
	codeSubNotRealname = 120006 // 120006
)

func (m *Module) handleQuote(w http.ResponseWriter, req *http.Request) {
	level, _ := strconv.Atoi(req.URL.Query().Get("level"))
	years, _ := strconv.Atoi(req.URL.Query().Get("years"))
	if years == 0 {
		years = 1
	}
	q, err := m.svc.Quote(req.Context(), int16(level), years)
	if err != nil {
		writeMemErr(w, err)
		return
	}
	writeData(w, q)
}

func (m *Module) handleOpen(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Level int16 `json:"level"`
		Years int   `json:"years"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if body.Years == 0 {
		body.Years = 1
	}
	res, err := m.svc.Open(req.Context(), userIDFrom(req.Context()), body.Level, body.Years)
	if err != nil {
		// 企业版门槛拒绝 → 安全审计（p2 §8.6：denied 记审计）
		if errors.Is(err, domain.ErrEnterpriseCert) && m.deps.Audit != nil {
			_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
				ActorID: userIDFrom(req.Context()), ActorType: audit.ActorUser, Channel: "mp",
				Action: "membership:enterprise:denied", Result: audit.ResultDenied,
				Detail: audit.Change{
					Before: map[string]any{"level": body.Level},
					After:  map[string]any{},
				}.Snapshot("企业版门槛：须 identity_type=2 且通过企业认证"),
				IP: audit.ClientIP(req),
			})
		}
		writeMemErr(w, err)
		return
	}
	writeData(w, res)
}

func (m *Module) handleMe(w http.ResponseWriter, req *http.Request) {
	mem, active, err := m.svc.Me(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeMemErr(w, err)
		return
	}
	writeData(w, map[string]any{"member": mem, "active": active})
}

// handleRefundQuote 会员退款金额试算：剩余完整年数×年费×订单折扣（取订单快照）。
func (m *Module) handleRefundQuote(w http.ResponseWriter, req *http.Request) {
	orderID, _ := strconv.ParseInt(req.URL.Query().Get("order_id"), 10, 64)
	if orderID == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	amount, err := m.svc.RefundQuote(req.Context(), orderID)
	if err != nil {
		writeMemErr(w, err)
		return
	}
	writeData(w, map[string]any{"amount_fen": amount})
}

func (m *Module) handleSubs(w http.ResponseWriter, req *http.Request) {
	subs, err := m.svc.SubAccounts(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeMemErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": subs})
}

func (m *Module) handleInvite(w http.ResponseWriter, req *http.Request) {
	var body struct {
		SubUserID int64 `json:"sub_user_id,string"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.SubUserID == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	owner := userIDFrom(req.Context())
	if err := m.svc.InviteSub(req.Context(), owner, body.SubUserID); err != nil {
		writeMemErr(w, err)
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: owner, ActorType: audit.ActorUser, Channel: "mp", Action: "membership:sub:invite",
			TargetRef: fmt.Sprintf(`{"type":"membership","id":"%d"}`, owner),
			Detail:    map[string]any{"sub_user_id": strconv.FormatInt(body.SubUserID, 10)},
			Result:    audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, map[string]any{"invited": true})
}

func (m *Module) handleRemove(w http.ResponseWriter, req *http.Request) {
	subID, err := strconv.ParseInt(req.PathValue("subUserID"), 10, 64)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.RemoveSub(req.Context(), userIDFrom(req.Context()), subID); err != nil {
		writeMemErr(w, err)
		return
	}
	writeData(w, map[string]any{"removed": true})
}

// ---- 后台管理（RBAC 细化在 p4）----

func (m *Module) handleAdminMembers(w http.ResponseWriter, req *http.Request) {
	level := int16(-1)
	status := int16(-1)
	if s := req.URL.Query().Get("level"); s != "" {
		if v, err := strconv.Atoi(s); err == nil {
			level = int16(v)
		}
	}
	if s := req.URL.Query().Get("status"); s != "" {
		if v, err := strconv.Atoi(s); err == nil {
			status = int16(v)
		}
	}
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := m.svc.AdminList(req.Context(), level, status, limit)
	if err != nil {
		writeMemErr(w, err)
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		items = append(items, map[string]any{
			"user_id":       strconv.FormatInt(r.UserID, 10),
			"level":         r.Level,
			"status":        r.Status,
			"started_at":    r.StartedAt,
			"expires_at":    r.ExpiresAt,
			"last_order_id": strconv.FormatInt(r.LastOrderID, 10),
		})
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
		if err != nil || brief.AuthzVer != ver || (brief.Status != 0 && brief.Status != 1) {
			writeErr(w, codeUnauthorized, "登录已失效")
			return
		}
		next(w, req.WithContext(authctx.WithUserID(req.Context(), uid)))
	}
}

func userIDFrom(ctx context.Context) int64 { return authctx.UserID(ctx) }

func writeMemErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrLevelUnknown):
		writeErr(w, codeLevelUnknown, err.Error())
	case errors.Is(err, domain.ErrYearsInvalid):
		writeErr(w, codeYearsInvalid, err.Error())
	case errors.Is(err, domain.ErrEnterpriseCert):
		writeErr(w, codeForbidden, err.Error())
	case errors.Is(err, domain.ErrNotOnboarded), errors.Is(err, domain.ErrNotRealname):
		writeErr(w, codeForbidden, err.Error())
		writeErr(w, codeEnterpriseCert, err.Error())
	case errors.Is(err, domain.ErrNotSVIP):
		writeErr(w, codeNotEnterprise, err.Error())
	case errors.Is(err, domain.ErrSubLimit):
		writeErr(w, codeSubLimit, err.Error())
	case errors.Is(err, domain.ErrSubNotRealname):
		writeErr(w, codeSubNotRealname, err.Error())
	default:
		writeErr(w, codeInternal, "服务错误")
	}
}

func httpStatus(code int) int {
	switch code {
	case codeUnauthorized:
		return http.StatusUnauthorized
	case codeForbidden:
		return http.StatusForbidden
	case codeEnterpriseCert, codeNotEnterprise:
		return http.StatusForbidden
	case codeSubLimit, codeConflict:
		return http.StatusConflict
	case codeParamInvalid, codeLevelUnknown, codeYearsInvalid, codeSubNotRealname:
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
	_ memcontract.Facade           = (*Module)(nil)
	_ tradecontract.OrderFulfiller = (*Module)(nil)
)
