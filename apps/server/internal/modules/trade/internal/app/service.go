// Package app trade 应用服务：下单/支付/回调/退款/履约/对账。
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/statemachine"
	idcontract "catcube/internal/modules/identity/contract"
	"catcube/internal/modules/trade/contract"
	"catcube/internal/modules/trade/internal/domain"
	"catcube/internal/modules/trade/internal/infra"
	"catcube/internal/ports"
	"catcube/pkg/ids"
)

// Repo 应用层仓储能力。
type Repo interface {
	InsertOrderIdem(ctx context.Context, tx db.Tx, o infra.Order, idem string) error
	GetOrder(ctx context.Context, id int64) (infra.Order, error)
	GetOrderByIdem(ctx context.Context, buyerID int64, idem string) (infra.Order, error)
	AdminListOrders(ctx context.Context, status int16, limit, offset int, buyerIDs []int64, regionFilter bool) ([]infra.Order, int, error)
	ListExpired(ctx context.Context, limit int) ([]int64, error)
	ListRefundedOrders(ctx context.Context, since time.Time, limit int) ([]infra.Order, error)
	CloseOrder(ctx context.Context, id int64) error
	MarkOrderPaid(ctx context.Context, tx db.Tx, id int64) (bool, error)
	MarkOrderRefunded(ctx context.Context, id int64) error
	InsertPayment(ctx context.Context, tx db.Tx, p infra.Payment) error
	GetPaymentByOutTradeNo(ctx context.Context, no string) (infra.Payment, error)
	MarkPaymentPaid(ctx context.Context, tx db.Tx, id int64, rawNotify []byte) (bool, error)
	LatestPaidPayment(ctx context.Context, orderID int64) (infra.Payment, error)
	LatestPendingPayment(ctx context.Context, orderID int64) (infra.Payment, error)
	CancelPayment(ctx context.Context, id int64) error
	InsertRefund(ctx context.Context, tx db.Tx, r infra.Refund) error
	GetRefundByIdem(ctx context.Context, idem string) (infra.Refund, error)
	MarkRefundStatus(ctx context.Context, tx db.Tx, id int64, status int16) (bool, error)
	RefundUsedFen(ctx context.Context, paymentID, excludeID int64) (int64, error)
	ReopenRefund(ctx context.Context, tx db.Tx, id int64) error
	ListProcessingRefunds(ctx context.Context, olderThan time.Duration, limit int) ([]infra.Refund, error)
	InsertFulfillment(ctx context.Context, tx db.Tx, orderID int64, bizType string) error
	PendingFulfillments(ctx context.Context, limit int) ([]infra.Fulfillment, error)
	UpdateFulfillment(ctx context.Context, orderID int64, ok bool, lastErr string) error
	UpsertRecon(ctx context.Context, date, channel string, orderCount int, amountFen int64, diff bool, detail []byte) error
	ListPaymentsPaidOn(ctx context.Context, date string) ([]infra.Payment, error)
	ListRefundsFinishedOn(ctx context.Context, date string) ([]infra.RefundOn, error)
	ReconExists(ctx context.Context, date, channel string) (bool, error)
	ResetFulfillment(ctx context.Context, orderID int64) (bool, error)
	CountRetryExceeded(ctx context.Context, threshold int) (int64, error)
	// 分摊认筹
	InsertApportion(ctx context.Context, q infra.Querier, g infra.ApportionGroup) error
	GetApportion(ctx context.Context, id int64) (infra.ApportionGroup, error)
	LockApportion(ctx context.Context, tx db.Tx, id int64) (infra.ApportionGroup, error)
	SetApportionStatus(ctx context.Context, q infra.Querier, id int64, status int16) error
	IncrPledged(ctx context.Context, q infra.Querier, id int64) error
	InsertPledge(ctx context.Context, q infra.Querier, id, groupID, userID, amountFen, paymentID int64) (bool, error)
	ListPledgerIDs(ctx context.Context, q infra.Querier, groupID int64) ([]int64, error)
	ListPendingRefunds(ctx context.Context, groupID int64) ([]infra.Pledge, error)
	GetPledge(ctx context.Context, groupID, userID int64) (infra.Pledge, error)
	MarkPledgeRefunded(ctx context.Context, q infra.Querier, id int64) error
	ListExpiredApportions(ctx context.Context, limit int) ([]int64, error)
	CountUnsettledPledges(ctx context.Context, groupID int64) (int, error)
	GetPaymentByID(ctx context.Context, id int64) (infra.Payment, error)
}

// Options 构造参数。
type Options struct {
	Repo     Repo
	Pool     *db.Pool
	Bus      *eventbus.Bus
	Pay      ports.Pay
	OpenID   func(ctx context.Context, userID int64) (string, error)
	Identity idcontract.Facade
}

// Service trade 应用服务。
type Service struct {
	repo     Repo
	pool     *db.Pool
	bus      *eventbus.Bus
	pay      ports.Pay
	openID   func(ctx context.Context, userID int64) (string, error)
	identity idcontract.Facade

	mu          sync.RWMutex
	fulfillers  map[string]contract.OrderFulfiller
	refundHooks map[string]contract.OrderRefundHook
}

func New(o Options) *Service {
	return &Service{repo: o.Repo, pool: o.Pool, bus: o.Bus, pay: o.Pay, openID: o.OpenID, identity: o.Identity,
		fulfillers:  map[string]contract.OrderFulfiller{},
		refundHooks: map[string]contract.OrderRefundHook{}}
}

// RegisterRefundHook 注册退款成功后的业务联动（同业务类型覆盖）。
func (s *Service) RegisterRefundHook(h contract.OrderRefundHook) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refundHooks[h.BizType()] = h
}

// RegisterFulfiller 注册履约方。
func (s *Service) RegisterFulfiller(f contract.OrderFulfiller) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fulfillers[f.BizType()] = f
}

// CreateOrder 下单（幂等键去重）。
func (s *Service) CreateOrder(ctx context.Context, buyerID int64, in contract.CreateOrderInput, idemKey string) (contract.Order, error) {
	if err := domain.ValidateCreate(in.BizType, in.AmountFen); err != nil {
		return contract.Order{}, err
	}
	if idemKey != "" {
		if o, err := s.repo.GetOrderByIdem(ctx, buyerID, idemKey); err == nil {
			return toOrder(o), nil
		} else if !errors.Is(err, infra.ErrNotFound) {
			return contract.Order{}, err
		}
	}
	expire := in.ExpireMinutes
	if expire <= 0 {
		expire = 30
	}
	o := infra.Order{
		ID: int64(ids.New()), BizType: in.BizType, BizRef: in.BizRef, BuyerID: buyerID,
		AmountFen: in.AmountFen, PriceSnapshot: infra.MarshalSnapshot(in.PriceSnapshot),
		Status: contract.StatusPending, PayExpireAt: time.Now().UTC().Add(time.Duration(expire) * time.Minute),
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.InsertOrderIdem(ctx, tx, o, idemKey); err != nil {
			return err
		}
		return s.emit(ctx, tx, contract.EventOrderCreated, o)
	}); err != nil {
		if idemKey != "" {
			if existing, e := s.repo.GetOrderByIdem(ctx, buyerID, idemKey); e == nil {
				return toOrder(existing), nil
			}
		}
		return contract.Order{}, err
	}
	return toOrder(o), nil
}

// Pay 发起支付（一单多笔，out_trade_no 唯一）。
func (s *Service) Pay(ctx context.Context, buyerID, orderID int64) (contract.PayParams, error) {
	o, err := s.repo.GetOrder(ctx, orderID)
	if err != nil {
		return contract.PayParams{}, mapNotFound(err)
	}
	if o.BuyerID != buyerID {
		return contract.PayParams{}, domain.ErrForbidden
	}
	if o.Status != contract.StatusPending {
		return contract.PayParams{}, domain.ErrNotPayable
	}
	// 复用未支付的支付单，避免同一订单多次预支付导致用户重复扣款
	reused := false
	out := ""
	var p infra.Payment
	if existing, e := s.repo.LatestPendingPayment(ctx, orderID); e == nil {
		p = existing
		out = existing.OutTradeNo
		reused = true
	} else if !errors.Is(e, infra.ErrNotFound) {
		return contract.PayParams{}, e
	}
	createPayment := func() error {
		out = fmt.Sprintf("CC%d%d", o.ID, ids.New())
		p = infra.Payment{ID: int64(ids.New()), OrderID: o.ID, OutTradeNo: out, Channel: "wechat", AmountFen: o.AmountFen}
		return s.pool.InTx(ctx, func(tx db.Tx) error {
			return s.repo.InsertPayment(ctx, tx, p)
		})
	}
	if p.ID == 0 {
		if err := createPayment(); err != nil {
			return contract.PayParams{}, err
		}
	}
	openID := ""
	if s.openID != nil {
		openID, err = s.openID(ctx, buyerID)
		if err != nil {
			return contract.PayParams{}, err
		}
	}
	if s.pay == nil {
		return contract.PayParams{}, domain.ErrNotPayable
	}
	prepay, err := s.pay.Prepay(ctx, ports.PayRequest{
		OutTradeNo: out, AmountFen: o.AmountFen, Subject: "猫平方订单", OpenID: openID,
	})
	if err != nil && reused {
		// 旧支付单在渠道侧可能已失效：关闭本地旧单并重新开一笔，再试一次
		if cerr := s.repo.CancelPayment(ctx, p.ID); cerr == nil {
			if cerr := createPayment(); cerr == nil {
				prepay, err = s.pay.Prepay(ctx, ports.PayRequest{
					OutTradeNo: out, AmountFen: o.AmountFen, Subject: "猫平方订单", OpenID: openID,
				})
			}
		}
	}
	if err != nil {
		return contract.PayParams{}, err
	}
	return contract.PayParams{
		OrderID: o.ID, OutTradeNo: out, PrepayID: prepay.PrepayID, AmountFen: o.AmountFen,
		TimeStamp: prepay.TimeStamp, NonceStr: prepay.NonceStr, Package: prepay.Package,
		SignType: prepay.SignType, PaySign: prepay.PaySign,
	}, nil
}

// HandleNotify 支付回调：验签 → 幂等 → 状态机 → 履约待办 + OrderPaid。
func (s *Service) HandleNotify(ctx context.Context, headers map[string]string, body []byte) (contract.NotifyResult, error) {
	if s.pay == nil {
		return contract.NotifyResult{}, domain.ErrNotifyInvalid
	}
	outNo, amount, err := s.pay.VerifyNotify(ctx, headers, body)
	if err != nil {
		return contract.NotifyResult{}, domain.ErrNotifyInvalid
	}
	p, err := s.repo.GetPaymentByOutTradeNo(ctx, outNo)
	if err != nil {
		return contract.NotifyResult{}, mapNotFound(err)
	}
	o, err := s.repo.GetOrder(ctx, p.OrderID)
	if err != nil {
		return contract.NotifyResult{}, mapNotFound(err)
	}
	// 幂等：支付单已支付 → 不重复置状态、不重复发事件
	if p.Status == contract.StatusPaid {
		return contract.NotifyResult{OrderID: o.ID, AlreadyPaid: true}, nil
	}
	if amount != 0 && amount != p.AmountFen {
		return contract.NotifyResult{}, domain.ErrNotifyAmount
	}
	if o.Status != contract.StatusPending {
		// 订单已关闭/已支付（乱序或重复支付）：钱已到账，先落库支付成功，再原路退回这笔支付。
		if p.Status != contract.StatusPaid {
			_ = s.pool.InTx(ctx, func(tx db.Tx) error {
				_, err := s.repo.MarkPaymentPaid(ctx, tx, p.ID, body)
				return err
			})
			if np, e := s.repo.GetPaymentByOutTradeNo(ctx, outNo); e == nil {
				p = np
			}
		}
		if p.Status == contract.StatusPaid {
			reason := fmt.Sprintf("notify:duplicate:%d", p.ID)
			if o.Status == contract.StatusClosed {
				reason = fmt.Sprintf("notify:closed:%d", p.ID)
			}
			if _, rerr := s.refundPayment(ctx, p, p.AmountFen, reason, 0, 0); rerr != nil {
				slog.Error("trade 乱序/重复支付自动退款失败", "order", o.ID, "payment", p.ID, "err", rerr)
			}
		}
		return contract.NotifyResult{OrderID: o.ID, AlreadyPaid: o.Status == contract.StatusPaid}, domain.ErrNotifyOutOfOrder
	}
	var overRefund bool
	alreadyPaid := false
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		claimed, err := s.repo.MarkPaymentPaid(ctx, tx, p.ID, body)
		if err != nil {
			return err
		}
		if !claimed {
			// 另一并发回调已抢占支付单：本事务不再重复发事件/写履约。
			alreadyPaid = true
			return nil
		}
		if _, err := statemachine.NewEngine(nil).Apply(ctx, domain.Machine, o.ID, domain.StatePending, domain.EventPay, "payment"); err != nil {
			return err
		}
		claimed, err = s.repo.MarkOrderPaid(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if !claimed {
			return fmt.Errorf("trade: order already paid or closed")
		}
		// 分摊认筹：同事务锁组行计数，达 N 即时成团（强一致，杜绝超额）
		if o.BizType == contract.ApportionBizType {
			over, formed, serr := s.settleApportion(ctx, tx, o, p)
			if serr != nil {
				return serr
			}
			if emitErr := s.emit(ctx, tx, contract.EventOrderPaid, o); emitErr != nil {
				return emitErr
			}
			if over {
				overRefund = true
				return nil
			}
			if formed {
				groupID, _ := strconv.ParseInt(o.BizRef, 10, 64)
				return s.emitApportionFormed(ctx, tx, groupID)
			}
			return nil
		}
		if err := s.repo.InsertFulfillment(ctx, tx, o.ID, o.BizType); err != nil {
			return err
		}
		return s.emit(ctx, tx, contract.EventOrderPaid, o)
	})
	if err != nil {
		return contract.NotifyResult{}, err
	}
	// 超额认筹：提交后原路退回（幂等键=支付单+原因）
	if overRefund {
		if _, rerr := s.Refund(ctx, 0, o.ID, o.AmountFen, fmt.Sprintf("apportion:%s:over", o.BizRef)); rerr != nil {
			slog.Warn("trade 超额认筹退款失败", "order", o.ID, "err", rerr)
		}
	}
	return contract.NotifyResult{OrderID: o.ID, AlreadyPaid: alreadyPaid}, nil
}

// Refund 后台发起退款（幂等键=payment_id+reason，原路退回）。
func (s *Service) Refund(ctx context.Context, operatorID, orderID, amountFen int64, reason string) (contract.Refund, error) {
	return s.RefundApproved(ctx, operatorID, 0, orderID, amountFen, reason)
}

// RefundApproved 带复核人记录的退款（reviewerID=0 表示未启用双人复核）。
func (s *Service) RefundApproved(ctx context.Context, operatorID, reviewerID, orderID, amountFen int64, reason string) (contract.Refund, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 128 {
		return contract.Refund{}, domain.ErrRefundReason
	}
	o, err := s.repo.GetOrder(ctx, orderID)
	if err != nil {
		return contract.Refund{}, mapNotFound(err)
	}
	if o.Status == contract.StatusRefunded {
		return contract.Refund{}, domain.ErrOrderRefunded
	}
	if o.Status != contract.StatusPaid {
		return contract.Refund{}, domain.ErrNotPayable
	}
	pay, err := s.repo.LatestPaidPayment(ctx, orderID)
	if err != nil {
		return contract.Refund{}, domain.ErrPaymentNotFound
	}
	if amountFen == 0 {
		amountFen = pay.AmountFen
	}
	return s.refundPayment(ctx, pay, amountFen, reason, operatorID, reviewerID)
}

// refundPayment 针对指定支付单发起退款：校验累计已退金额（处理中+成功），幂等键=支付单+原因。
// 同时用于后台退款、乱序/重复支付自动退款。
func (s *Service) refundPayment(ctx context.Context, pay infra.Payment, amountFen int64, reason string, operatorID, reviewerID int64) (contract.Refund, error) {
	if amountFen <= 0 || amountFen > pay.AmountFen {
		return contract.Refund{}, domain.ErrRefundAmount
	}
	idem := fmt.Sprintf("%d:%s", pay.ID, reason)
	existing, exErr := s.repo.GetRefundByIdem(ctx, idem)
	if exErr == nil && existing.AmountFen != amountFen {
		return contract.Refund{}, domain.ErrRefundAmount
	}
	retryExisting := exErr == nil && existing.Status == 2
	if exErr == nil && !retryExisting {
		return toRefund(existing), nil
	}
	// 累计已退（处理中+成功）不得超过支付金额，排除本次重试的退款单
	used, err := s.repo.RefundUsedFen(ctx, pay.ID, existing.ID)
	if err != nil {
		return contract.Refund{}, err
	}
	if used+amountFen > pay.AmountFen {
		return contract.Refund{}, domain.ErrRefundAmount
	}
	var r infra.Refund
	if retryExisting {
		// 上次失败：沿用同一退款单号重试（供应商按退款单号幂等）
		if err := s.pool.InTx(ctx, func(tx db.Tx) error {
			return s.repo.ReopenRefund(ctx, tx, existing.ID)
		}); err != nil {
			return contract.Refund{}, err
		}
		r = existing
		r.Status = 0
	} else {
		r = infra.Refund{ID: int64(ids.New()), PaymentID: pay.ID, Reason: reason, AmountFen: amountFen,
			Status: 0, RefundNo: fmt.Sprintf("RF%d", ids.New()), OperatorID: operatorID, ReviewerID: reviewerID, IdemKey: idem}
		if err := s.pool.InTx(ctx, func(tx db.Tx) error {
			return s.repo.InsertRefund(ctx, tx, r)
		}); err != nil {
			if exist, e := s.repo.GetRefundByIdem(ctx, idem); e == nil && exist.AmountFen == amountFen {
				return toRefund(exist), nil
			}
			return contract.Refund{}, err
		}
	}
	status := int16(1)
	if s.pay != nil {
		if _, err := s.pay.Refund(ctx, pay.OutTradeNo, r.RefundNo, amountFen, pay.AmountFen); err != nil {
			status = 2
		} else if qs, _, qerr := s.pay.QueryRefund(ctx, r.RefundNo); qerr == nil {
			// 受理不等于到账：以查询结果决定状态；仍处理中则保持 0，由 trade.refund_sync 兜底
			switch qs {
			case ports.RefundStatusSuccess:
				status = 1
			case ports.RefundStatusFailed:
				status = 2
			default:
				status = 0
			}
		} else {
			status = 0
		}
	}
	if err := s.applyRefundResult(ctx, r, status); err != nil {
		return contract.Refund{}, err
	}
	// 退款成功：同步通知业务方收回权益（如会员），不依赖异步事件，避免权益残留
	if status == 1 {
		if o, err := s.repo.GetOrder(ctx, pay.OrderID); err == nil {
			s.mu.RLock()
			hook := s.refundHooks[o.BizType]
			s.mu.RUnlock()
			if hook != nil {
				if err := hook.OnOrderRefunded(ctx, toOrder(o)); err != nil {
					slog.Warn("trade 退款联动失败", "order", o.ID, "biz", o.BizType, "err", err)
				}
			}
		}
	}
	r.Status = status
	return toRefund(r), nil
}

// applyRefundResult 回写退款最终状态；成功时标记订单已退款并发布 RefundSucceeded。
func (s *Service) applyRefundResult(ctx context.Context, r infra.Refund, status int16) error {
	var claimed bool
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		ok, err := s.repo.MarkRefundStatus(ctx, tx, r.ID, status)
		claimed = ok
		return err
	}); err != nil {
		return err
	}
	if !claimed {
		// 已被其他链路终结（并发兜底查询/重试），不重复回写订单与事件
		return nil
	}
	if status != 1 {
		return nil
	}
	pay, err := s.repo.GetPaymentByID(ctx, r.PaymentID)
	if err != nil {
		return nil
	}
	o, err := s.repo.GetOrder(ctx, pay.OrderID)
	if err != nil {
		return nil
	}
	// 订单状态回写为已退款（对账与后台列表使用）
	if err := s.repo.MarkOrderRefunded(ctx, o.ID); err != nil {
		return err
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if s.bus == nil {
			return nil
		}
		return s.bus.Publish(ctx, tx, contract.NewRefundSucceeded(ids.New().String(), contract.RefundPayload{
			RefundID: r.ID, OrderID: o.ID, BuyerID: o.BuyerID, AmountFen: r.AmountFen,
		}))
	})
}

// SyncRefunds 处理中退款的状态兜底查询（SchedulerJob）：SUCCESS 置成功，FAILED 置失败并告警。
func (s *Service) SyncRefunds(ctx context.Context) error {
	if s.pay == nil {
		return nil
	}
	refunds, err := s.repo.ListProcessingRefunds(ctx, 30*time.Second, 100)
	if err != nil {
		return err
	}
	for _, r := range refunds {
		qs, _, qerr := s.pay.QueryRefund(ctx, r.RefundNo)
		if qerr != nil {
			slog.Warn("trade 退款状态查询失败", "refund", r.ID, "err", qerr)
			continue
		}
		switch qs {
		case ports.RefundStatusSuccess:
			if err := s.applyRefundResult(ctx, r, 1); err != nil {
				slog.Warn("trade 退款成功状态回写失败", "refund", r.ID, "err", err)
			}
		case ports.RefundStatusFailed:
			if err := s.applyRefundResult(ctx, r, 2); err != nil {
				slog.Warn("trade 退款失败状态回写失败", "refund", r.ID, "err", err)
				continue
			}
			slog.Warn("trade 退款失败（供应商最终态）", "refund", r.ID, "refund_no", r.RefundNo)
		}
	}
	return nil
}

// ReapplyRefundHooks 重放最近已退款订单的业务联动，补偿同步 hook 失败/进程中断（幂等）。
func (s *Service) ReapplyRefundHooks(ctx context.Context) error {
	orders, err := s.repo.ListRefundedOrders(ctx, time.Now().UTC().Add(-7*24*time.Hour), 200)
	if err != nil {
		return err
	}
	for _, o := range orders {
		s.mu.RLock()
		hook := s.refundHooks[o.BizType]
		s.mu.RUnlock()
		if hook == nil {
			continue
		}
		if err := hook.OnOrderRefunded(ctx, toOrder(o)); err != nil {
			slog.Warn("trade 退款联动补偿失败", "order", o.ID, "biz", o.BizType, "err", err)
		}
	}
	return nil
}

// GetOrder 查询订单。
func (s *Service) GetOrder(ctx context.Context, orderID int64) (contract.Order, error) {
	o, err := s.repo.GetOrder(ctx, orderID)
	if err != nil {
		return contract.Order{}, mapNotFound(err)
	}
	return toOrder(o), nil
}

// AdminListOrders 后台订单列表。
// 地区筛选由 identity.UserIDsByRegion 解析为买家 ID 集合，本模块不再直读用户表。
func (s *Service) AdminListOrders(ctx context.Context, status int16, limit, offset int, regions []string, subtree bool) ([]contract.Order, int, error) {
	var buyerIDs []int64
	filterByRegion := len(regions) > 0
	if filterByRegion {
		if s.identity == nil {
			return nil, 0, nil
		}
		ids, err := s.identity.UserIDsByRegion(ctx, regions, subtree)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			return nil, 0, nil // 该地区无用户 → 无订单，避免退化成"不过滤"
		}
		buyerIDs = ids
	}
	rows, total, err := s.repo.AdminListOrders(ctx, status, limit, offset, buyerIDs, filterByRegion)
	if err != nil {
		return nil, 0, err
	}
	out := make([]contract.Order, 0, len(rows))
	for _, o := range rows {
		out = append(out, toOrder(o))
	}
	return out, total, nil
}

// CloseExpired 关闭超时未支付订单（SchedulerJob）。
func (s *Service) CloseExpired(ctx context.Context) error {
	orders, err := s.repo.ListExpired(ctx, 100)
	if err != nil {
		return err
	}
	for _, id := range orders {
		o, err := s.repo.GetOrder(ctx, id)
		if err != nil {
			continue
		}
		if _, err := statemachine.NewEngine(nil).Apply(ctx, domain.Machine, id, domain.StatePending, domain.EventTimeout, "system"); err != nil {
			continue
		}
		if err := s.repo.CloseOrder(ctx, id); err != nil {
			continue
		}
		_ = s.pool.InTx(ctx, func(tx db.Tx) error {
			return s.emit(ctx, tx, contract.EventOrderClosed, o)
		})
	}
	return nil
}

// AdminDeleteClosedOrder 后台归档已关闭订单（软删，保留支付/履约审计链）。
func (s *Service) AdminDeleteClosedOrder(ctx context.Context, orderID int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE trd_order SET deleted_at=now(), updated_at=now() WHERE id=$1 AND status=2 AND deleted_at IS NULL`, orderID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotPayable
	}
	return nil
}

// RunFulfillment 履约待办：按 biz_type 调用注册的履约方，失败重试（≥8 死信）。
func (s *Service) RunFulfillment(ctx context.Context) (int, error) {
	list, err := s.repo.PendingFulfillments(ctx, 50)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, f := range list {
		s.mu.RLock()
		ful, ok := s.fulfillers[f.BizType]
		s.mu.RUnlock()
		if !ok {
			_ = s.repo.UpdateFulfillment(ctx, f.OrderID, false, "未注册履约方:"+f.BizType)
			continue
		}
		o, err := s.repo.GetOrder(ctx, f.OrderID)
		if err != nil {
			continue
		}
		if err := ful.Fulfill(ctx, toOrder(o)); err != nil {
			_ = s.repo.UpdateFulfillment(ctx, f.OrderID, false, err.Error())
			continue
		}
		_ = s.repo.UpdateFulfillment(ctx, f.OrderID, true, "")
		done++
	}
	return done, nil
}

// RetryFulfillment 后台手动补偿：死信履约单重置重试。
func (s *Service) RetryFulfillment(ctx context.Context, orderID int64) (bool, error) {
	return s.repo.ResetFulfillment(ctx, orderID)
}

// CountStuckFulfillments 重试超阈/死信履约数（告警与看板）。
func (s *Service) CountStuckFulfillments(ctx context.Context, threshold int) (int64, error) {
	return s.repo.CountRetryExceeded(ctx, threshold)
}

// RunRecon 真实对账：下载微信前一日交易账单，与本地支付/退款逐笔比对；差异写入 trd_recon。
func (s *Service) RunRecon(ctx context.Context) error {
	if s.pay == nil {
		return nil
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.UTC
	}
	date := time.Now().In(loc).AddDate(0, 0, -1).Format("2006-01-02")
	if done, err := s.repo.ReconExists(ctx, date, "wechat"); err == nil && done {
		return nil
	}
	bill, err := s.pay.TradeBill(ctx, date)
	if err != nil {
		// 支付通道未接入/开发态无账单：跳过而不是制造“一致”假象
		if strings.Contains(err.Error(), "支付通道未开通") || strings.Contains(err.Error(), "开发态不提供") {
			slog.Info("trade 对账跳过（支付账单不可用）", "date", date, "err", err)
			return nil
		}
		return err
	}
	type agg struct {
		amount int64
		refund int64
	}
	billMap := map[string]agg{}
	for _, r := range bill {
		a := billMap[r.OutTradeNo]
		if r.OrderAmountFen > a.amount {
			a.amount = r.OrderAmountFen
		}
		a.refund += r.RefundFen
		billMap[r.OutTradeNo] = a
	}
	pays, err := s.repo.ListPaymentsPaidOn(ctx, date)
	if err != nil {
		return err
	}
	dbMap := map[string]int64{}
	for _, p := range pays {
		dbMap[p.OutTradeNo] = p.AmountFen
	}
	refunds, err := s.repo.ListRefundsFinishedOn(ctx, date)
	if err != nil {
		return err
	}
	dbRefund := map[string]int64{}
	for _, r := range refunds {
		dbRefund[r.OutTradeNo] += r.AmountFen
	}
	var missingLocal, missingProvider, amountDiff, refundDiff []string
	for out, a := range billMap {
		amt, ok := dbMap[out]
		if !ok {
			missingLocal = append(missingLocal, out)
			continue
		}
		if amt != a.amount {
			amountDiff = append(amountDiff, fmt.Sprintf("%s: bill=%d db=%d", out, a.amount, amt))
		}
		if a.refund != dbRefund[out] {
			refundDiff = append(refundDiff, fmt.Sprintf("%s: bill=%d db=%d", out, a.refund, dbRefund[out]))
		}
	}
	for out := range dbMap {
		if _, ok := billMap[out]; !ok {
			missingProvider = append(missingProvider, out)
		}
	}
	for out, amt := range dbRefund {
		if _, ok := billMap[out]; !ok && amt > 0 {
			refundDiff = append(refundDiff, fmt.Sprintf("%s: dbRefund=%d bill=0", out, amt))
		}
	}
	sort.Strings(missingLocal)
	sort.Strings(missingProvider)
	sort.Strings(amountDiff)
	sort.Strings(refundDiff)
	diff := len(missingLocal)+len(missingProvider)+len(amountDiff)+len(refundDiff) > 0
	var cnt int
	var total int64
	for _, a := range billMap {
		cnt++
		total += a.amount
	}
	detail, _ := json.Marshal(map[string]any{
		"bill_date":        date,
		"bill_orders":      len(billMap),
		"db_payments":      len(dbMap),
		"missing_local":    missingLocal,
		"missing_provider": missingProvider,
		"amount_diff":      amountDiff,
		"refund_diff":      refundDiff,
	})
	if diff {
		slog.Warn("trade 对账存在差异", "date", date, "detail", string(detail))
	}
	return s.repo.UpsertRecon(ctx, date, "wechat", cnt, total, diff, detail)
}

// ---- 内部 ----

func (s *Service) emit(ctx context.Context, tx db.Tx, topic string, o infra.Order) error {
	if s.bus == nil {
		return nil
	}
	return s.bus.Publish(ctx, tx, contract.NewOrderEvent(ids.New().String(), topic, contract.OrderPayload{
		OrderID: o.ID, BizType: o.BizType, BizRef: o.BizRef, BuyerID: o.BuyerID,
		AmountFen: o.AmountFen, PriceSnapshot: o.PriceSnapshot,
	}))
}

func mapNotFound(err error) error {
	if errors.Is(err, infra.ErrNotFound) {
		return domain.ErrOrderNotFound
	}
	return err
}

func toOrder(o infra.Order) contract.Order {
	return contract.Order{
		ID: o.ID, BizType: o.BizType, BizRef: o.BizRef, BuyerID: o.BuyerID, AmountFen: o.AmountFen,
		PriceSnapshot: o.PriceSnapshot, Status: o.Status, PayExpireAt: o.PayExpireAt, PaidAt: o.PaidAt, ClosedAt: o.ClosedAt,
	}
}

func toRefund(r infra.Refund) contract.Refund {
	return contract.Refund{ID: r.ID, PaymentID: r.PaymentID, AmountFen: r.AmountFen, Status: r.Status}
}
