// Package trade R1 交易模块：只管钱——订单、支付（回调验签/幂等）、退款（幂等）、每日对账、
// 履约注册表。不认识「会员/订阅」，权益由各业务模块 OrderFulfiller 履约。
package trade

import (
	"catcube/internal/kernel/authctx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"catcube/internal/kernel/adminauth"
	"catcube/internal/kernel/apperr"
	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/deactguard"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/module"
	"catcube/internal/kernel/netutil"
	"catcube/internal/kernel/obs"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/rbac"
	idcontract "catcube/internal/modules/identity/contract"
	"catcube/internal/modules/trade/contract"
	"catcube/internal/modules/trade/internal/app"
	"catcube/internal/modules/trade/internal/domain"
	"catcube/internal/modules/trade/internal/infra"
	"catcube/internal/ports"
)

// Deps 装配依赖。
type Deps struct {
	Pool     *db.Pool
	Bus      *eventbus.Bus
	Pay      ports.Pay
	Identity idcontract.Facade
	Audit    *audit.Recorder
	Policy   *policy.Engine
	RBAC     *rbac.Store
	// AlertRetryThreshold 履约重试告警阈值（0=不告警）
	AlertRetryThreshold int
}

// Module trade 模块。
type Module struct {
	deps Deps
	svc  *app.Service
}

func New(deps Deps) *Module { return &Module{deps: deps} }

func (m *Module) threshold() int {
	if m.deps.AlertRetryThreshold > 0 {
		return m.deps.AlertRetryThreshold
	}
	return 8
}

func (m *Module) Name() string        { return "trade" }
func (m *Module) Rank() module.Rank   { return module.RankR1 }
func (m *Module) DependsOn() []string { return []string{"identity"} }

func (m *Module) Register(r *module.Registry) error {
	var openID func(ctx context.Context, userID int64) (string, error)
	if m.deps.Identity != nil {
		openID = m.deps.Identity.OpenID
	}
	m.svc = app.New(app.Options{
		Repo: infra.NewStore(m.deps.Pool), Pool: m.deps.Pool, Bus: m.deps.Bus, Pay: m.deps.Pay,
		OpenID: openID, Identity: m.deps.Identity,
	})
	r.Routes = append(r.Routes,
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/orders", Handler: m.auth(m.handleCreate)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/orders/{id}/pay", Handler: m.auth(m.handlePay)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/orders/{id}", Handler: m.auth(m.handleGet)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/pay/notify", Handler: m.handleNotify},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/refunds", Handler: m.handleRefund, Admin: true, Perm: "trade:refund:approve"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/fulfillments/{orderID}/retry", Handler: m.handleRetryFulfill, Admin: true, Perm: "ops:job:run"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/orders", Handler: m.handleAdminOrders, Admin: true, Perm: "trade:order:read"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/orders/batch-delete", Handler: m.handleAdminBatchDeleteOrders, Admin: true, Perm: "trade:order:read"},
		module.Route{Method: http.MethodDelete, Path: "/api/admin/v1/orders/{id}", Handler: m.handleAdminDeleteOrder, Admin: true, Perm: "trade:order:read"},
	)
	r.StateMachines = append(r.StateMachines, domain.Machine)
	r.Jobs = append(r.Jobs,
		module.JobDef{Name: "trade.close_expired", Interval: time.Minute, Run: m.svc.CloseExpired},
		module.JobDef{Name: "trade.fulfill", Interval: 30 * time.Second, Run: func(ctx context.Context) error {
			if _, err := m.svc.RunFulfillment(ctx); err != nil {
				return err
			}
			// 履约重试超阈/死信告警（付了钱没开通的兜底链路，p6 §4.7）
			n, err := m.svc.CountStuckFulfillments(ctx, m.threshold())
			if err != nil {
				return err
			}
			obs.Default().SetGauge("catcube_fulfillment_stuck", float64(n))
			if m.deps.AlertRetryThreshold > 0 && n > 0 {
				obs.Default().Alert("fulfillment_retry_exceeded",
					fmt.Sprintf("%d 笔履约重试超阈(≥%d)/死信，需人工补偿", n, m.deps.AlertRetryThreshold))
			}
			return nil
		}},
		module.JobDef{Name: "trade.recon", Interval: time.Hour, Run: m.svc.RunRecon},
		module.JobDef{Name: "trade.apportion_expire", Interval: 5 * time.Minute, Run: m.svc.ExpireApportions},
		// 退款受理 ≠ 到账：处理中的退款定期查询供应商最终态（每 2 分钟）
		module.JobDef{Name: "trade.refund_sync", Interval: 2 * time.Minute, Run: m.svc.SyncRefunds},
		module.JobDef{Name: "trade.refund_compensate", Interval: 5 * time.Minute, Run: m.svc.ReapplyRefundHooks},
	)
	r.AuditPoints = append(r.AuditPoints,
		audit.Point{Action: "trade:refund:execute", Path: "/api/admin/v1/refunds", Required: true, LogFailed: true, Module: "trade"},
		audit.Point{Action: "trade:fulfillment:retry", Path: "/api/admin/v1/fulfillments/{orderID}/retry", Required: true, LogFailed: true, Module: "trade"},
		audit.Point{Action: "trade:order:batch-delete", Path: "/api/admin/v1/orders/batch-delete", Required: true, LogFailed: true, Module: "trade"},
		audit.Point{Action: "trade:pay:notify", Path: "/api/mp/v1/pay/notify", Required: true, LogFailed: true, Module: "trade"},
	)
	return nil
}

func (m *Module) Migrations() string { return migrations }

// Facade 对外契约。
func (m *Module) Facade() contract.Facade { return m }

// CheckDeactivation 实现 deactguard.Guard：有资金在途时禁止注销。
//
// 只拦"钱还没落地"的两类，不拦已完成的交易：
//   - 退款处理中（trd_refund.status=0）：退款到账前账号不能被匿名化；
//   - 进行中的分摊（trd_pledge.status=0 且 trd_apportion_group.status=0）：认缴资金在途。
//
// 已支付订单本身不影响注销（交易已完成）；待支付订单由下单侧超时关闭，也不拦截。
func (m *Module) CheckDeactivation(ctx context.Context, q db.Querier, userID int64) error {
	var refunding int
	if err := q.QueryRow(ctx, `
		SELECT count(1) FROM trd_refund r
		  JOIN trd_payment p ON p.id=r.payment_id
		  JOIN trd_order o ON o.id=p.order_id
		 WHERE o.buyer_id=$1 AND r.status=0`, userID).Scan(&refunding); err != nil {
		return err
	}
	if refunding > 0 {
		return deactguard.Block("您有退款正在处理中，请等待退款完成后再注销")
	}
	var pledging int
	if err := q.QueryRow(ctx, `
		SELECT count(1) FROM trd_pledge pl
		  JOIN trd_apportion_group g ON g.id=pl.group_id
		 WHERE pl.user_id=$1 AND pl.status=0 AND g.status=0`, userID).Scan(&pledging); err != nil {
		return err
	}
	if pledging > 0 {
		return deactguard.Block("您有进行中的费用分摊，请先退出分摊或等待成团结束后再注销")
	}
	return nil
}

func (m *Module) CreateOrder(ctx context.Context, buyerID int64, in contract.CreateOrderInput, idempotencyKey string) (contract.Order, error) {
	return m.svc.CreateOrder(ctx, buyerID, in, idempotencyKey)
}
func (m *Module) Pay(ctx context.Context, buyerID, orderID int64) (contract.PayParams, error) {
	return m.svc.Pay(ctx, buyerID, orderID)
}
func (m *Module) GetOrder(ctx context.Context, orderID int64) (contract.Order, error) {
	return m.svc.GetOrder(ctx, orderID)
}
func (m *Module) Refund(ctx context.Context, operatorID, orderID, amountFen int64, reason string) (contract.Refund, error) {
	return m.svc.Refund(ctx, operatorID, orderID, amountFen, reason)
}

// RefundApproved 带复核人记录的退款（Facade）。
func (m *Module) RefundApproved(ctx context.Context, operatorID, reviewerID, orderID, amountFen int64, reason string) (contract.Refund, error) {
	return m.svc.RefundApproved(ctx, operatorID, reviewerID, orderID, amountFen, reason)
}
func (m *Module) RegisterFulfiller(f contract.OrderFulfiller) { m.svc.RegisterFulfiller(f) }

// RegisterRefundHook 注册退款成功后的业务联动（会员收回等）。
func (m *Module) RegisterRefundHook(h contract.OrderRefundHook) { m.svc.RegisterRefundHook(h) }

// ---- 分摊认筹 Facade ----

func (m *Module) CreateApportion(ctx context.Context, in contract.ApportionInput) (contract.ApportionGroup, error) {
	return m.svc.CreateApportion(ctx, in)
}
func (m *Module) PledgeOrder(ctx context.Context, groupID, buyerID int64, idemKey string) (contract.Order, error) {
	return m.svc.PledgeOrder(ctx, groupID, buyerID, idemKey)
}
func (m *Module) ExitPledge(ctx context.Context, groupID, buyerID int64) (contract.Refund, error) {
	return m.svc.ExitPledge(ctx, groupID, buyerID)
}
func (m *Module) ApportionGroupOf(ctx context.Context, groupID int64) (contract.ApportionGroup, error) {
	return m.svc.ApportionGroupOf(ctx, groupID)
}

// ExpireApportions 手动触发未成团退款（运维入口；定时由 trade.apportion_expire Job 调用同一实现）。
func (m *Module) ExpireApportions(ctx context.Context) error { return m.svc.ExpireApportions(ctx) }

// ---- HTTP 层 ----

// trade 错误码（contracts/errors/README.md 08 段）。
const (
	codeParamInvalid  = 1     // 000001
	codeUnauthorized  = 2     // 000002
	codeInternal      = 9     // 000009
	codeOrderNotFound = 80001 // 080001
	codeForbidden     = 80002 // 080002
	codeAmountInvalid = 80003 // 080003
	codeNotPayable    = 80004 // 080004
	codeNotifyInvalid = 80005 // 080005
	codeRefundInvalid = 80006 // 080006
	codeApportionBad  = 80007 // 080007 分摊已结束/已成团
)

func (m *Module) handleCreate(w http.ResponseWriter, req *http.Request) {
	idem := req.Header.Get("Idempotency-Key")
	if idem == "" {
		writeErr(w, codeParamInvalid, "缺少 Idempotency-Key")
		return
	}
	var in contract.CreateOrderInput
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	order, err := m.svc.CreateOrder(req.Context(), userIDFrom(req.Context()), in, idem)
	if err != nil {
		writeTradeErr(w, err)
		return
	}
	writeData(w, order)
}

func (m *Module) handlePay(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	params, err := m.svc.Pay(req.Context(), userIDFrom(req.Context()), id)
	if err != nil {
		writeTradeErr(w, err)
		return
	}
	writeData(w, params)
}

func (m *Module) handleGet(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	o, err := m.svc.GetOrder(req.Context(), id)
	if err != nil {
		writeTradeErr(w, err)
		return
	}
	if o.BuyerID != userIDFrom(req.Context()) {
		writeErr(w, codeForbidden, "无权操作该订单")
		return
	}
	writeData(w, o)
}

// handleNotify 支付回调（无鉴权，验签在 service）。
func (m *Module) handleNotify(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(req.Body, 1<<20))
	headers := map[string]string{}
	for _, k := range []string{"Wechatpay-Signature", "Wechatpay-Timestamp", "Wechatpay-Nonce", "Wechatpay-Serial"} {
		headers[k] = req.Header.Get(k)
	}
	res, err := m.svc.HandleNotify(req.Context(), headers, body)
	m.auditNotify(req, res, err)
	// 乱序/重复回调：已落账并自动退款，返回成功让微信停止重试（审计仍记为 out_of_order）
	if errors.Is(err, domain.ErrNotifyOutOfOrder) {
		writeData(w, res)
		return
	}
	if err != nil {
		writeTradeErr(w, err)
		return
	}
	writeData(w, res)
}

func (m *Module) handleRefund(w http.ResponseWriter, req *http.Request) {
	var body struct {
		OrderID   int64  `json:"order_id,string"`
		AmountFen int64  `json:"amount_fen"`
		Reason    string `json:"reason"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.OrderID == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	actorID := userIDFrom(req.Context())
	reviewerID := int64(0)
	if m.deps.Policy != nil && m.deps.Policy.DualControlEnabled(req.Context(), "trade:refund") {
		rid, rerr := m.reviewerID(req, rbac.PermRefundApprove)
		if rerr != nil {
			writeErr(w, codeForbidden, "退款需复核人令牌（X-Review-Token，且与操作人不同）")
			return
		}
		if rerr := m.deps.Policy.EnforceDualControl(req.Context(), "trade:refund", actorID, rid, 0); rerr != nil {
			writeErr(w, codeForbidden, rerr.Error())
			return
		}
		reviewerID = rid
	}
	r, err := m.svc.RefundApproved(req.Context(), actorID, reviewerID, body.OrderID, body.AmountFen, body.Reason)
	if err != nil {
		writeTradeErr(w, err)
		return
	}
	m.auditAdmin(req, "trade:refund:execute", fmt.Sprintf(`{"type":"order","id":"%d"}`, body.OrderID),
		map[string]any{"reason": body.Reason, "amount_fen": body.AmountFen, "refund_id": strconv.FormatInt(r.ID, 10),
			"reviewer_id": strconv.FormatInt(reviewerID, 10)})
	writeData(w, r)
}

// reviewerID 校验复核人令牌与权限（双人复核；复核人不得为操作人）。
func (m *Module) reviewerID(req *http.Request, perm string) (int64, error) {
	token := strings.TrimSpace(req.Header.Get("X-Review-Token"))
	if token == "" {
		return 0, fmt.Errorf("缺少复核人令牌")
	}
	uid, _, err := m.deps.Identity.Authenticate(req.Context(), token)
	if err != nil {
		return 0, err
	}
	if b, err := m.deps.Identity.UserBrief(req.Context(), uid); err != nil || b.Status != 0 && b.Status != 1 {
		return 0, fmt.Errorf("复核人账号不可用")
	}
	if m.deps.RBAC != nil {
		ok, err := m.deps.RBAC.HasPerm(req.Context(), uid, perm)
		if err != nil || !ok {
			return 0, fmt.Errorf("复核人无权限")
		}
	}
	return uid, nil
}

// auditAdmin 后台操作审计（退款/履约补偿）。
func (m *Module) auditAdmin(req *http.Request, action, targetRef string, detail any) {
	if m.deps.Audit == nil {
		return
	}
	ip := req.RemoteAddr
	if i := strings.LastIndex(ip, ":"); i > 0 {
		ip = ip[:i]
	}
	_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
		Action: action, TargetRef: targetRef, Detail: detail,
		Result: audit.ResultOK, IP: ip, UserAgent: req.UserAgent(),
	})
}

func (m *Module) handleRetryFulfill(w http.ResponseWriter, req *http.Request) {
	orderID, err := strconv.ParseInt(req.PathValue("orderID"), 10, 64)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	ok, err := m.svc.RetryFulfillment(req.Context(), orderID)
	if err != nil {
		writeTradeErr(w, err)
		return
	}
	m.auditAdmin(req, "trade:fulfillment:retry", fmt.Sprintf(`{"type":"order","id":"%d"}`, orderID),
		map[string]any{"reset": ok})
	writeData(w, map[string]any{"reset": ok})
}

type orderBatchResult struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// handleAdminBatchDeleteOrders 批量删除已关闭订单：逐项返回结果，任一条失败不影响其他条目。
func (m *Module) handleAdminBatchDeleteOrders(w http.ResponseWriter, req *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 100 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	results := make([]orderBatchResult, 0, len(body.IDs))
	for _, raw := range body.IDs {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			results = append(results, orderBatchResult{ID: raw, Error: "订单号无效"})
			continue
		}
		if err := m.svc.AdminDeleteClosedOrder(req.Context(), id); err != nil {
			results = append(results, orderBatchResult{ID: raw, Error: err.Error()})
			continue
		}
		m.auditAdmin(req, "trade:order:batch-delete", fmt.Sprintf(`{"type":"order","id":"%s"}`, raw), "批量删除已关闭订单")
		results = append(results, orderBatchResult{ID: raw, OK: true})
	}
	succeeded := 0
	for _, r := range results {
		if r.OK {
			succeeded++
		}
	}
	writeData(w, map[string]any{"items": results, "succeeded": succeeded, "failed": len(results) - succeeded})
}

func (m *Module) handleAdminDeleteOrder(w http.ResponseWriter, req *http.Request) {
	id, err := pathID(req)
	if err != nil || id <= 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.AdminDeleteClosedOrder(req.Context(), id); err != nil {
		writeTradeErr(w, err)
		return
	}
	writeData(w, map[string]any{"deleted": true})
}

func (m *Module) handleAdminOrders(w http.ResponseWriter, req *http.Request) {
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
	regions := []string(nil)
	subtree := false
	if scope, ok := adminauth.ScopeFrom(req.Context()); ok && scope.Restricted {
		regions = scope.Codes
		subtree = scope.Subtree
		if len(regions) == 0 {
			writeData(w, map[string]any{"items": []contract.Order{}, "total": 0})
			return
		}
	}
	items, total, err := m.svc.AdminListOrders(req.Context(), status, limit, offset, regions, subtree)
	if err != nil {
		writeTradeErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items, "total": total})
}

// auditNotify 支付回调审计（伪造/金额不符/乱序/重复必须留痕，p6 §1.3）。
func (m *Module) auditNotify(req *http.Request, res contract.NotifyResult, err error) {
	if m.deps.Audit == nil {
		return
	}
	action, result := "trade:pay:notify:ok", audit.ResultOK
	switch {
	case errors.Is(err, domain.ErrNotifyInvalid):
		action, result = "trade:pay:notify:invalid_sign", audit.ResultDenied
	case errors.Is(err, domain.ErrNotifyAmount):
		action, result = "trade:pay:notify:amount_mismatch", audit.ResultDenied
	case errors.Is(err, domain.ErrNotifyOutOfOrder):
		action, result = "trade:pay:notify:out_of_order", audit.ResultFailed
	case err != nil:
		action, result = "trade:pay:notify:failed", audit.ResultFailed
	case res.AlreadyPaid:
		action = "trade:pay:notify:duplicate"
	}
	if result == audit.ResultOK && !res.AlreadyPaid {
		obs.Default().Inc("catcube_order_paid_total")
		obs.Default().SetGauge("catcube_pay_last_ok_unixtime", float64(time.Now().Unix()))
	}
	if result != audit.ResultOK && err != nil && !errors.Is(err, domain.ErrNotifyOutOfOrder) {
		obs.Default().Inc("catcube_pay_notify_failed_total")
	}
	target := ""
	if res.OrderID != 0 {
		target = fmt.Sprintf(`{"id":"%d","type":"order"}`, res.OrderID)
	}
	_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: 0, ActorType: audit.ActorSystem, Channel: "mp", Action: action,
		TargetRef: target, Result: result, IP: clientIP(req), RequestID: req.Header.Get("X-Request-ID"),
	})
}

func clientIP(req *http.Request) string {
	return netutil.ClientIP(req)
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

func pathID(req *http.Request) (int64, error) { return strconv.ParseInt(req.PathValue("id"), 10, 64) }

func writeTradeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrOrderNotFound), errors.Is(err, infra.ErrNotFound):
		writeErr(w, codeOrderNotFound, "订单不存在")
	case errors.Is(err, domain.ErrForbidden):
		writeErr(w, codeForbidden, "无权操作该订单")
	case errors.Is(err, domain.ErrAmountInvalid), errors.Is(err, domain.ErrBizTypeRequired), errors.Is(err, domain.ErrRefundAmount), errors.Is(err, domain.ErrRefundReason), errors.Is(err, domain.ErrOrderRefunded):
		writeErr(w, codeAmountInvalid, err.Error())
	case errors.Is(err, domain.ErrNotPayable):
		writeErr(w, codeNotPayable, "订单当前状态不可支付")
	case strings.Contains(err.Error(), "支付通道未开通"):
		writeErr(w, codeNotPayable, "支付暂未开通，请联系平台")
	case errors.Is(err, domain.ErrNotifyInvalid):
		writeErr(w, codeNotifyInvalid, "支付回调验签失败")
	case errors.Is(err, domain.ErrPaymentNotFound):
		writeErr(w, codeOrderNotFound, "支付单不存在")
	case errors.Is(err, domain.ErrApportionClosed):
		writeErr(w, codeApportionBad, err.Error())
	case errors.Is(err, domain.ErrApportionInvalid):
		writeErr(w, codeAmountInvalid, err.Error())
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
	case codeOrderNotFound:
		return http.StatusNotFound
	case codeParamInvalid, codeAmountInvalid, codeNotifyInvalid:
		return http.StatusBadRequest
	case codeNotPayable, codeApportionBad:
		return http.StatusConflict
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

var _ contract.Facade = (*Module)(nil)
