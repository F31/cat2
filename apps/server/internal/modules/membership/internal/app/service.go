// Package app membership 应用服务：报价、开通（下单）、履约（开通/续期）、到期回落、子账号。
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/settings"
	"catcube/internal/kernel/statemachine"
	idcontract "catcube/internal/modules/identity/contract"
	memcontract "catcube/internal/modules/membership/contract"
	"catcube/internal/modules/membership/internal/domain"
	"catcube/internal/modules/membership/internal/infra"
	tradecontract "catcube/internal/modules/trade/contract"
	verifycontract "catcube/internal/modules/verify/contract"
	"catcube/internal/shared/entityref"
	"catcube/pkg/ids"
)

// 配置键（settings；后台可配、带版本）。
const (
	KeyYearFeeVIP  = "membership.year_fee_vip"
	KeyYearFeeSVIP = "membership.year_fee_svip"
	KeyDiscount3Y  = "membership.discount_3y"
	KeyDiscount5Y  = "membership.discount_5y"
)

// Schemas 配置声明（后台据此生成配置界面）。
var Schemas = []settings.Schema{
	{Key: KeyYearFeeVIP, Type: settings.TypeFen, Default: "79900", Description: "VIP 年费"},
	{Key: KeyYearFeeSVIP, Type: settings.TypeFen, Default: "199900", Description: "SVIP 年费"},
	{Key: KeyDiscount3Y, Type: settings.TypeRate, Default: "9000", Description: "3 年折扣"},
	{Key: KeyDiscount5Y, Type: settings.TypeRate, Default: "8000", Description: "5 年折扣"},

	// V2.6 权益限额（后台系统设置可改；-1 = 不限，0 = 不可用）
	{Key: "quota.contact.daily.free", Type: settings.TypeInt, Default: "0", Description: "免费：每日查看联系方式（0=不可见）"},
	{Key: "quota.contact.daily.vip", Type: settings.TypeInt, Default: "10", Description: "VIP：每日查看联系方式"},
	{Key: "quota.contact.daily.svip", Type: settings.TypeInt, Default: "-1", Description: "SVIP：每日查看联系方式（-1=不限）"},
	{Key: "quota.chat.daily.free", Type: settings.TypeInt, Default: "0", Description: "免费：每日发起单聊（仅新建会话）"},
	{Key: "quota.chat.daily.vip", Type: settings.TypeInt, Default: "5", Description: "VIP：每日发起单聊"},
	{Key: "quota.chat.daily.svip", Type: settings.TypeInt, Default: "-1", Description: "SVIP：每日发起单聊"},
	{Key: "quota.publish.daily.free", Type: settings.TypeInt, Default: "5", Description: "免费：每日平台发布条数"},
	{Key: "quota.publish.daily.vip", Type: settings.TypeInt, Default: "20", Description: "VIP：每日平台发布条数"},
	{Key: "quota.publish.daily.svip", Type: settings.TypeInt, Default: "100", Description: "SVIP：每日平台发布条数"},
	{Key: "quota.circle_post.daily.free", Type: settings.TypeInt, Default: "3", Description: "免费：每日圈内发布（跨圈合计）"},
	{Key: "quota.circle_post.daily.vip", Type: settings.TypeInt, Default: "10", Description: "VIP：每日圈内发布"},
	{Key: "quota.circle_post.daily.svip", Type: settings.TypeInt, Default: "50", Description: "SVIP：每日圈内发布"},
}

// Repo 应用层仓储能力。
type Repo interface {
	GetMember(ctx context.Context, userID int64) (infra.Member, error)
	// ExpiringMembers 窗口内到期的生效会员（通知扫描）。
	ExpiringMembers(ctx context.Context, within time.Duration, limit int) ([]infra.ExpiringMember, error)
	UpsertMember(ctx context.Context, tx db.Tx, m infra.Member) error
	ListExpired(ctx context.Context, limit int) ([]infra.Member, error)
	AdminList(ctx context.Context, level, status int16, limit int) ([]infra.Member, error)
	MarkExpired(ctx context.Context, userID int64) error
	ListSubs(ctx context.Context, masterID int64) ([]infra.SubAccount, error)
	MoveSubAccounts(ctx context.Context, tx db.Tx, fromMaster, toMaster int64) (int, error)
	AdjustMember(ctx context.Context, tx db.Tx, userID int64, level *int16, expireAt *time.Time) error
	ExpireSubsByMaster(ctx context.Context, masterID int64) error
	PurgeRemovedSubs(ctx context.Context, before time.Time) (int64, error)
	CountActiveSubs(ctx context.Context, masterID int64) (int, error)
	InsertSub(ctx context.Context, tx db.Tx, id, masterID, subUserID int64, expiresAt time.Time) error
	RemoveSub(ctx context.Context, tx db.Tx, masterID, subUserID int64) error
}

// Options 构造参数。
type Options struct {
	Repo            Repo
	Pool            *db.Pool
	Bus             *eventbus.Bus
	Trade           tradecontract.Facade
	Verify          verifycontract.Facade
	Identity        idcontract.Facade
	Settings        *settings.Registry
	Policy          *policy.Engine
	Entities        *entityref.Registry
	TestModeAllowed bool
	PayEnabled      bool
}

// Service membership 应用服务。
type Service struct {
	repo            Repo
	pool            *db.Pool
	bus             *eventbus.Bus
	trade           tradecontract.Facade
	verify          verifycontract.Facade
	identity        idcontract.Facade
	settings        *settings.Registry
	policy          *policy.Engine
	entities        *entityref.Registry
	testModeAllowed bool
	payEnabled      bool
}

func New(o Options) *Service {
	return &Service{repo: o.Repo, pool: o.Pool, bus: o.Bus, trade: o.Trade, verify: o.Verify,
		identity: o.Identity, settings: o.Settings, policy: o.Policy, entities: o.Entities,
		testModeAllowed: o.TestModeAllowed, payEnabled: o.PayEnabled}
}

// Quote 报价（多年价=年费×年限×系数）。
func (s *Service) Quote(ctx context.Context, level int16, years int) (memcontract.Quote, error) {
	if !domain.ValidLevel(level) {
		return memcontract.Quote{}, domain.ErrLevelUnknown
	}
	if !domain.ValidYears(years) {
		return memcontract.Quote{}, domain.ErrYearsInvalid
	}
	unit := s.unitFen(ctx, level)
	coeff := s.discount(ctx, years)
	original, total := domain.Quote(unit, years, coeff)
	return memcontract.Quote{Level: level, Years: years, UnitFen: unit, OriginalFen: original,
		DiscountRate: coeff, TotalFen: total, TestMode: s.testMode(ctx), PayEnabled: s.payEnabled}, nil
}

func (s *Service) testMode(ctx context.Context) bool {
	if !s.testModeAllowed || s.settings == nil {
		return false
	}
	v, err := s.settings.Get(ctx, 1, "system.test_mode")
	if err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// Open 开通/续费：企业版资格校验 → 创建 trade 订单。
func (s *Service) Open(ctx context.Context, userID int64, level int16, years int) (memcontract.OrderResult, error) {
	q, err := s.Quote(ctx, level, years)
	if err != nil {
		return memcontract.OrderResult{}, err
	}
	// V2.6：开通会员要求「已入驻 + 已实名」（两个条件并列，不做前置链）
	if s.policy != nil {
		actor := s.policy.NewActor(userID, 1)
		if ok, err := s.policy.Has(ctx, actor, "profile.onboarded"); err == nil && !ok {
			return memcontract.OrderResult{}, domain.ErrNotOnboarded
		}
		if ok, err := s.policy.Has(ctx, actor, "realname"); err == nil && !ok {
			return memcontract.OrderResult{}, domain.ErrNotRealname
		}
	}
	snapshot := map[string]any{
		"level": level, "years": years, "unit_fen": q.UnitFen,
		"original_fen": q.OriginalFen, "discount_rate": q.DiscountRate, "total_fen": q.TotalFen,
	}
	// 测试模式：不创建支付订单，直接履约开通会员。
	if q.TestMode {
		raw, _ := json.Marshal(snapshot)
		order := tradecontract.Order{ID: int64(ids.New()), BizType: "member", BuyerID: userID, PriceSnapshot: raw}
		if err := s.Fulfill(ctx, order); err != nil {
			return memcontract.OrderResult{}, err
		}
		return memcontract.OrderResult{OrderID: order.ID, AmountFen: 0, OriginalFen: q.OriginalFen, TestMode: true}, nil
	}
	order, err := s.trade.CreateOrder(ctx, userID, tradecontract.CreateOrderInput{
		BizType: "member", BizRef: fmt.Sprintf("level:%d", level), BuyerID: userID,
		AmountFen: q.TotalFen, PriceSnapshot: snapshot, Subject: "猫平方会员",
	}, "member:"+fmt.Sprint(ids.New()))
	if err != nil {
		return memcontract.OrderResult{}, err
	}
	return memcontract.OrderResult{OrderID: order.ID, AmountFen: q.TotalFen, OriginalFen: q.OriginalFen}, nil
}

// Fulfill 履约（trade.OrderFulfiller）：OrderPaid 后开通/续期，幂等。
func (s *Service) Fulfill(ctx context.Context, order tradecontract.Order) error {
	if order.BizType != "member" {
		return nil
	}
	var snap struct {
		Level int16 `json:"level"`
		Years int   `json:"years"`
	}
	_ = json.Unmarshal(order.PriceSnapshot, &snap)
	if snap.Years <= 0 {
		snap.Years = 1
	}
	// 幂等：同一订单已履约则跳过
	cur, err := s.repo.GetMember(ctx, order.BuyerID)
	has := err == nil
	if err != nil && !errors.Is(err, infra.ErrNotFound) {
		return err
	}
	if has && cur.LastOrderID == order.ID {
		return nil
	}
	base := time.Now().UTC()
	if has && cur.ExpiresAt.After(base) && cur.Status == 1 {
		base = cur.ExpiresAt // 续期：在现有到期时间上叠加
	}
	if _, err := statemachine.NewEngine(nil).Apply(ctx, domain.Machine, order.BuyerID, domain.StateOf(cur.Status, has), domain.EventActivate, "system"); err != nil {
		return err
	}
	newExpire := base.Add(time.Duration(snap.Years) * 365 * 24 * time.Hour)
	m := infra.Member{UserID: order.BuyerID, Level: snap.Level, Status: 1, ExpiresAt: newExpire,
		LastOrderID: order.ID, PriceSnapshot: order.PriceSnapshot}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.UpsertMember(ctx, tx, m)
	}); err != nil {
		return err
	}
	return s.emit(ctx, memcontract.NewMemberActivated(ids.New().String(), memcontract.MemberPayload{
		UserID: order.BuyerID, Level: snap.Level, ExpiresAt: newExpire.Format(time.RFC3339),
	}))
}

// Me 我的会员状态。
func (s *Service) Me(ctx context.Context, userID int64) (memcontract.Member, bool, error) {
	m, err := s.repo.GetMember(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		return memcontract.Member{UserID: userID}, false, nil
	}
	if err != nil {
		return memcontract.Member{}, false, err
	}
	active := m.Status == 1 && m.ExpiresAt.After(time.Now().UTC())
	return memcontract.Member{UserID: m.UserID, Level: m.Level, Status: m.Status, ExpiresAt: m.ExpiresAt}, active, nil
}

// ExpiringMembers 窗口内到期的生效会员（通知扫描；只读投影）。
func (s *Service) ExpiringMembers(ctx context.Context, within time.Duration, limit int) ([]memcontract.ExpiringMember, error) {
	rows, err := s.repo.ExpiringMembers(ctx, within, limit)
	if err != nil {
		return nil, err
	}
	out := make([]memcontract.ExpiringMember, 0, len(rows))
	for _, r := range rows {
		out = append(out, memcontract.ExpiringMember{UserID: r.UserID, ExpiresAt: r.ExpiresAt})
	}
	return out, nil
}

// LevelOf 生效会员的等级。
func (s *Service) LevelOf(ctx context.Context, userID int64) (int16, bool, error) {
	m, err := s.repo.GetMember(ctx, userID)
	if errors.Is(err, infra.ErrNotFound) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	active := m.Status == 1 && m.ExpiresAt.After(time.Now().UTC())
	return m.Level, active, nil
}

// SubAccounts 子账号列表。
func (s *Service) SubAccounts(ctx context.Context, masterID int64) ([]memcontract.SubAccount, error) {
	rows, err := s.repo.ListSubs(ctx, masterID)
	if err != nil {
		return nil, err
	}
	// 子账号姓名经 entityref 解析（profile 注册了 user 解析器），不再跨模块查画像表
	names := s.resolveUserNames(ctx, rows)
	out := make([]memcontract.SubAccount, 0, len(rows))
	for _, a := range rows {
		name := a.SubUserName
		if n, ok := names[a.SubUserID]; ok {
			name = n
		}
		out = append(out, memcontract.SubAccount{ID: a.ID, MasterID: a.MasterID, SubUserID: a.SubUserID,
			SubUserName: name, Status: a.Status, InvitedAt: a.InvitedAt})
	}
	return out, nil
}

// resolveUserNames 批量解析用户显示名（失败返回空 map，调用方回退原值）。
func (s *Service) resolveUserNames(ctx context.Context, rows []infra.SubAccount) map[int64]string {
	out := map[int64]string{}
	if s.entities == nil || len(rows) == 0 {
		return out
	}
	for _, a := range rows {
		if a.SubUserID == 0 {
			continue
		}
		info, err := s.entities.Resolve(ctx, entityref.Ref{Type: "user", ID: a.SubUserID})
		if err != nil || info.Title == "" {
			continue
		}
		out[a.SubUserID] = info.Title
	}
	return out
}

// InviteSub 邀请子账号（企业版主账号；须目标已实名；上限 3）。
func (s *Service) InviteSub(ctx context.Context, masterID, subUserID int64) error {
	m, err := s.repo.GetMember(ctx, masterID)
	if errors.Is(err, infra.ErrNotFound) || (err == nil && (m.Level < memcontract.LevelSVIP || m.Status != 1)) {
		return domain.ErrNotSVIP
	}
	if err != nil {
		return err
	}
	ok, err := s.hasCap(ctx, subUserID, "realname")
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrSubNotRealname
	}
	n, err := s.repo.CountActiveSubs(ctx, masterID)
	if err != nil {
		return err
	}
	if n >= 3 {
		return domain.ErrSubLimit
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.InsertSub(ctx, tx, int64(ids.New()), masterID, subUserID, m.ExpiresAt)
	}); err != nil {
		return err
	}
	return s.emit(ctx, memcontract.NewSubAccountChanged(ids.New().String(), memcontract.SubAccountPayload{MasterID: masterID, SubUserID: subUserID, Action: "invite"}))
}

// TransferMaster 平台代操作：把 masterID 名下子账号迁移到 toUserID。
func (s *Service) TransferMaster(ctx context.Context, masterID, toUserID int64) (int, error) {
	moved := 0
	err := s.pool.InTx(ctx, func(tx db.Tx) error {
		n, err := s.repo.MoveSubAccounts(ctx, tx, masterID, toUserID)
		moved = n
		return err
	})
	if err != nil {
		return 0, err
	}
	if s.bus != nil {
		_ = s.bus.Publish(ctx, nil, memcontract.NewSubAccountChanged(ids.New().String(),
			memcontract.SubAccountPayload{MasterID: toUserID, SubUserID: masterID, Action: "transfer_master"}))
	}
	return moved, nil
}

// AdjustMember 会员人工调整（等级/到期时间；双人复核待 RBAC #13）。
func (s *Service) AdjustMember(ctx context.Context, userID int64, level *int16, expireAt *time.Time) error {
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.AdjustMember(ctx, tx, userID, level, expireAt)
	})
}

// RemoveSub 移除子账号。
func (s *Service) RemoveSub(ctx context.Context, masterID, subUserID int64) error {
	m, err := s.repo.GetMember(ctx, masterID)
	if err != nil || m.Level < memcontract.LevelSVIP {
		return domain.ErrNotSVIP
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.RemoveSub(ctx, tx, masterID, subUserID)
	}); err != nil {
		return err
	}
	return s.emit(ctx, memcontract.NewSubAccountChanged(ids.New().String(), memcontract.SubAccountPayload{MasterID: masterID, SubUserID: subUserID, Action: "remove"}))
}

// RefundQuote 退款金额（剩余完整年数×年费×系数，取订单快照）。
func (s *Service) RefundQuote(ctx context.Context, orderID int64) (int64, error) {
	order, err := s.trade.GetOrder(ctx, orderID)
	if err != nil {
		return 0, err
	}
	var snap struct {
		UnitFen      int64 `json:"unit_fen"`
		Years        int   `json:"years"`
		DiscountRate int   `json:"discount_rate"`
	}
	_ = json.Unmarshal(order.PriceSnapshot, &snap)
	m, err := s.repo.GetMember(ctx, order.BuyerID)
	if err != nil {
		return 0, domain.ErrNotActive
	}
	return domain.RefundAmount(snap.UnitFen, snap.Years, snap.DiscountRate, m.ExpiresAt, time.Now().UTC()), nil
}

// AdminList 后台会员列表。
func (s *Service) AdminList(ctx context.Context, level, status int16, limit int) ([]infra.Member, error) {
	return s.repo.AdminList(ctx, level, status, limit)
}

// ExpireDue 到期回落（SchedulerJob）。
func (s *Service) ExpireDue(ctx context.Context) error {
	list, err := s.repo.ListExpired(ctx, 200)
	if err != nil {
		return err
	}
	for _, m := range list {
		if _, err := statemachine.NewEngine(nil).Apply(ctx, domain.Machine, m.UserID, domain.StateActive, domain.EventExpire, "system"); err != nil {
			continue
		}
		if err := s.repo.MarkExpired(ctx, m.UserID); err != nil {
			continue
		}
		// 企业版主账号过期 → 子账号同步回落（归属记录保留 30 天）
		if m.Level >= memcontract.LevelSVIP {
			_ = s.repo.ExpireSubsByMaster(ctx, m.UserID)
		}
		_ = s.emit(ctx, memcontract.NewMemberExpired(ids.New().String(), memcontract.MemberPayload{UserID: m.UserID, Level: m.Level}))
	}
	// 归属记录保留期清理（30 天）
	_, _ = s.repo.PurgeRemovedSubs(ctx, time.Now().UTC().AddDate(0, 0, -30))
	return nil
}

// ---- 内部 ----

func (s *Service) hasCap(ctx context.Context, userID int64, capability string) (bool, error) {
	if s.policy == nil {
		return false, nil
	}
	return s.policy.Has(ctx, s.policy.NewActor(userID, 1), capability)
}

func (s *Service) unitFen(ctx context.Context, level int16) int64 {
	key := KeyYearFeeVIP
	def := int64(79900)
	if level == memcontract.LevelSVIP {
		key = KeyYearFeeSVIP
		def = 199900
	}
	if s.settings == nil {
		return def
	}
	v, err := s.settings.Int(ctx, 1, key)
	if err != nil || v <= 0 {
		return def
	}
	return v
}

func (s *Service) discount(ctx context.Context, years int) int {
	if s.settings == nil {
		return domain.DiscountCoeff(years, 9000, 8000)
	}
	c3, _ := s.settings.Int(ctx, 1, KeyDiscount3Y)
	c5, _ := s.settings.Int(ctx, 1, KeyDiscount5Y)
	if c3 <= 0 {
		c3 = 9000
	}
	if c5 <= 0 {
		c5 = 8000
	}
	return domain.DiscountCoeff(years, int(c3), int(c5))
}

func (s *Service) emit(ctx context.Context, e eventbus.Event) error {
	if s.bus == nil {
		return nil
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.bus.Publish(ctx, tx, e)
	})
}

// RevokeOnRefund 退款成功后撤回会员权益：会员订单全额/部分退款均视为终止当前会员期。
// 通过订单业务类型判断，非会员订单（如立方/活动）不受影响。
func (s *Service) RevokeOnRefund(ctx context.Context, orderID, buyerID int64) error {
	if s.trade == nil {
		return nil
	}
	o, err := s.trade.GetOrder(ctx, orderID)
	if err != nil {
		return nil
	}
	if o.BizType != "member" {
		return nil
	}
	// 仅当被退款的订单就是当前会员期对应的最后一笔订单时才收回；
	// 若用户退款后已重新购买（last_order_id 已变），不能误伤新会员期。
	_, err = s.pool.Exec(ctx, `
		UPDATE mbr_member SET status=2, expires_at=LEAST(expires_at, now()), updated_at=now()
		 WHERE user_id=$1 AND last_order_id=$2`, buyerID, orderID)
	return err
}
