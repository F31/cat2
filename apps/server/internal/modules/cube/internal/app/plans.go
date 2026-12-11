// plans.go cube 订阅三档与分摊：settings 后台可配；开通/续期经 trade 履约（幂等）。
package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/settings"
	"catcube/internal/modules/cube/contract"
	"catcube/internal/modules/cube/internal/domain"
	"catcube/internal/modules/cube/internal/infra"
	tradecontract "catcube/internal/modules/trade/contract"
	"catcube/pkg/ids"
)

// 配置键（全部后台可配）。
const (
	KeyPlan1Price  = "cube.plan.1.price_fen"
	KeyPlan2Price  = "cube.plan.2.price_fen"
	KeyPlan3Price  = "cube.plan.3.price_fen"
	KeyPlan1Cube   = "cube.plan.1.cube_limit"
	KeyPlan2Cube   = "cube.plan.2.cube_limit"
	KeyPlan3Cube   = "cube.plan.3.cube_limit"
	KeyPlan1Create = "cube.plan.1.create_limit"
	KeyPlan2Create = "cube.plan.2.create_limit"
	KeyPlan3Create = "cube.plan.3.create_limit"
	KeyPlan1Join   = "cube.plan.1.join_limit"
	KeyPlan2Join   = "cube.plan.2.join_limit"
	KeyPlan3Join   = "cube.plan.3.join_limit"
	KeyPlan1Member = "cube.plan.1.member_limit"
	KeyPlan2Member = "cube.plan.2.member_limit"
	KeyPlan3Member = "cube.plan.3.member_limit"
)

// Schemas 订阅三档配置声明（后台自动生成配置界面）。
var Schemas = []settings.Schema{
	{Key: KeyPlan1Price, Type: settings.TypeFen, Default: "0", Description: "基础档价格（分，免费）"},
	{Key: KeyPlan2Price, Type: settings.TypeFen, Default: "99900", Description: "进阶档年费（分）"},
	{Key: KeyPlan3Price, Type: settings.TypeFen, Default: "299900", Description: "高阶档年费（分）"},
	{Key: KeyPlan1Cube, Type: settings.TypeInt, Default: "1", Description: "小猫立方可加入数量"},
	{Key: KeyPlan2Cube, Type: settings.TypeInt, Default: "3", Description: "大猫立方（VIP）可加入数量"},
	{Key: KeyPlan3Cube, Type: settings.TypeInt, Default: "0", Description: "大猫立方（SVIP）可加入数量（0=不限）"},
	{Key: KeyPlan1Create, Type: settings.TypeInt, Default: "1", Description: "小猫立方可创建数量（0=不限）"},
	{Key: KeyPlan2Create, Type: settings.TypeInt, Default: "3", Description: "大猫立方（VIP）可创建数量（0=不限）"},
	{Key: KeyPlan3Create, Type: settings.TypeInt, Default: "0", Description: "大猫立方（SVIP）可创建数量（0=不限）"},
	{Key: KeyPlan1Join, Type: settings.TypeInt, Default: "1", Description: "基础档可加入猫立方数量（不含自己创建，0=不限）"},
	{Key: KeyPlan2Join, Type: settings.TypeInt, Default: "3", Description: "进阶档可加入猫立方数量（0=不限）"},
	{Key: KeyPlan3Join, Type: settings.TypeInt, Default: "0", Description: "高阶档可加入猫立方数量（0=不限）"},
	{Key: KeyPlan1Member, Type: settings.TypeInt, Default: "10", Description: "小猫立方成员上限"},
	{Key: KeyPlan2Member, Type: settings.TypeInt, Default: "50", Description: "大猫立方（VIP）成员上限"},
	{Key: KeyPlan3Member, Type: settings.TypeInt, Default: "200", Description: "大猫立方（SVIP）成员上限（0=不限）"},
}

// Plans 三档（settings 覆盖默认）。
func (s *Service) Plans(ctx context.Context) []contract.Plan {
	out := make([]contract.Plan, 0, 3)
	for _, t := range domain.DefaultTiers {
		t = s.planTier(ctx, t.Level)
		out = append(out, contract.Plan{
			Level: t.Level, Name: t.Name, CubeLimit: t.CubeLimit, CreateLimit: t.CreateLimit, JoinLimit: t.JoinLimit,
			MemberLimit: t.MemberLimit, PriceFen: t.PriceFen,
		})
	}
	return out
}

// memberTier 按会员等级取立方档位：企业版=3、SVIP=2、VIP/非会员=基础档 1。
// 设计口径：VIP 在猫立方是"升级扩展"，不是无条件全开。
func (s *Service) memberTier(ctx context.Context, userID int64) domain.PlanTier {
	if s.policy != nil {
		actor := s.policy.NewActor(userID, 1)
		if ok, _ := s.policy.Has(ctx, actor, "member.svip"); ok {
			return s.planTier(ctx, 3)
		}
		if ok, _ := s.policy.Has(ctx, actor, "member.active"); ok {
			return s.planTier(ctx, 2)
		}
	}
	return s.planTier(ctx, 1)
}

// cubeTierOf 用户当前会员等级映射的立方档位（免费 1 / VIP 2 / SVIP 3）。
func (s *Service) cubeTierOf(ctx context.Context, userID int64) int16 {
	if s.policy == nil {
		return 1
	}
	actor := s.policy.NewActor(userID, 1)
	if ok, _ := s.policy.Has(ctx, actor, "member.svip"); ok {
		return 3
	}
	if ok, _ := s.policy.Has(ctx, actor, "member.active"); ok {
		return 2
	}
	return 1
}

// ensureWritable 会员到期/降级后立方转只读：不删数据、不解散，但拒绝写入。
func (s *Service) ensureWritable(ctx context.Context, c infra.Cube) error {
	if c.PlanLevel > s.cubeTierOf(ctx, c.LeaderID) {
		return domain.ErrReadOnly
	}
	return nil
}

// ensureCollab 小猫立方只开放群聊与关于我们（V2.6）。
func (s *Service) ensureCollab(c infra.Cube) error {
	if c.PlanLevel < 2 {
		return domain.ErrSmallModule
	}
	return nil
}

// planTier levels settings 覆盖后的档位。
func (s *Service) planTier(ctx context.Context, level int16) domain.PlanTier {
	t := domain.Tier(level)
	if s.settings == nil {
		return t
	}
	read := func(key string) (int64, bool) {
		v, err := s.settings.Int(ctx, 1, key)
		if err != nil {
			return 0, false
		}
		return v, true
	}
	switch level {
	case 2:
		if v, ok := read(KeyPlan2Price); ok {
			t.PriceFen = v
		}
		if v, ok := read(KeyPlan2Cube); ok {
			t.CubeLimit = int(v)
		}
		if v, ok := read(KeyPlan2Member); ok {
			t.MemberLimit = int(v)
		}
	case 3:
		if v, ok := read(KeyPlan3Price); ok {
			t.PriceFen = v
		}
		if v, ok := read(KeyPlan3Cube); ok {
			t.CubeLimit = int(v)
		}
		if v, ok := read(KeyPlan3Member); ok {
			t.MemberLimit = int(v)
		}
	default:
		if v, ok := read(KeyPlan1Cube); ok {
			t.CubeLimit = int(v)
		}
		if v, ok := read(KeyPlan1Member); ok {
			t.MemberLimit = int(v)
		}
	}
	// 创建/加入分开统计（新键优先；旧 cube_limit 作为创建上限兼容）
	var createKey, joinKey string
	switch level {
	case 2:
		createKey, joinKey = KeyPlan2Create, KeyPlan2Join
	case 3:
		createKey, joinKey = KeyPlan3Create, KeyPlan3Join
	default:
		createKey, joinKey = KeyPlan1Create, KeyPlan1Join
	}
	if v, ok := read(createKey); ok {
		t.CreateLimit = int(v)
		t.CubeLimit = int(v)
	} else {
		t.CreateLimit = t.CubeLimit
	}
	if v, ok := read(joinKey); ok {
		t.JoinLimit = int(v)
	}
	return t
}

// PlanOf 立方当前档位定义。
func (s *Service) PlanOf(ctx context.Context, level int16) domain.PlanTier {
	return s.planTier(ctx, level)
}

// ChangePlan 购买/升级订阅（生成 cube_plan 订单；履约在支付成功后）。
func (s *Service) ChangePlan(ctx context.Context, cubeID, userID int64, level int16, years int) (tradecontract.Order, error) {
	if !domain.ValidTier(level) {
		return tradecontract.Order{}, domain.ErrBadTier
	}
	if years <= 0 {
		years = 1
	}
	c, err := s.repo.GetCube(ctx, cubeID)
	if err != nil {
		return tradecontract.Order{}, err
	}
	if c.LeaderID != userID {
		return tradecontract.Order{}, domain.ErrNoPermission
	}
	tier := s.planTier(ctx, level)
	if err := s.checkTierUpgrade(ctx, c, level); err != nil {
		return tradecontract.Order{}, err
	}
	amount := tier.PriceFen * int64(years)
	return s.trade.CreateOrder(ctx, userID, tradecontract.CreateOrderInput{
		BizType: "cube_plan", BizRef: strconv.FormatInt(cubeID, 10),
		AmountFen: amount, Subject: "猫立方订阅",
		PriceSnapshot: map[string]any{"cube_id": strconv.FormatInt(cubeID, 10), "level": level, "years": years},
		ExpireMinutes: 30,
	}, "")
}

// checkTierUpgrade 当前成员数不得超过目标档上限（降档约束）。
func (s *Service) checkTierUpgrade(ctx context.Context, c infra.Cube, level int16) error {
	tier := s.planTier(ctx, level)
	if tier.MemberLimit == 0 {
		return nil
	}
	n, err := s.repo.CountMembers(ctx, c.ID)
	if err != nil {
		return err
	}
	if n > tier.MemberLimit {
		return domain.ErrMemberLimit
	}
	return nil
}

// Fulfill 实现 trade.OrderFulfiller（biz_type=cube_plan）：开通/续期订阅（幂等）。
func (s *Service) Fulfill(ctx context.Context, order tradecontract.Order) error {
	if order.BizType != "cube_plan" {
		return nil
	}
	cubeID, err := strconv.ParseInt(order.BizRef, 10, 64)
	if err != nil {
		return err
	}
	var snap struct {
		Level int16 `json:"level"`
		Years int   `json:"years"`
	}
	_ = json.Unmarshal(order.PriceSnapshot, &snap)
	if snap.Years <= 0 {
		snap.Years = 1
	}
	base := time.Now().UTC()
	if c, err := s.repo.GetCube(ctx, cubeID); err == nil && c.PlanExpireAt != nil && c.PlanExpireAt.After(base) && c.PlanLevel == snap.Level {
		base = *c.PlanExpireAt // 同档续期顺延
	}
	expire := base.AddDate(snap.Years, 0, 0)
	return s.repo.SetPlan(ctx, cubeID, snap.Level, expire)
}

// ---- 分摊 ----

// InitiateApportion 猫王发起分摊（人数 N，不设价；每人=档价÷N）。
func (s *Service) InitiateApportion(ctx context.Context, cubeID, userID int64, level int16, n int, memberIDs []int64) (tradecontract.ApportionGroup, error) {
	if !domain.ValidTier(level) {
		return tradecontract.ApportionGroup{}, domain.ErrBadTier
	}
	c, err := s.repo.GetCube(ctx, cubeID)
	if err != nil {
		return tradecontract.ApportionGroup{}, err
	}
	if c.LeaderID != userID {
		return tradecontract.ApportionGroup{}, domain.ErrNoPermission
	}
	tier := s.planTier(ctx, level)
	if tier.PriceFen <= 0 {
		return tradecontract.ApportionGroup{}, domain.ErrBadTier
	}
	limit := tier.MemberLimit
	if limit == 0 {
		limit = 1 << 30
	}
	if n < 2 || n > limit {
		return tradecontract.ApportionGroup{}, domain.ErrInvalidInput
	}
	per := tier.PriceFen / int64(n)
	if per <= 0 {
		return tradecontract.ApportionGroup{}, domain.ErrBadTier
	}
	ids := make([]string, 0, len(memberIDs))
	for _, id := range memberIDs {
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	return s.trade.CreateApportion(ctx, tradecontract.ApportionInput{
		CubePlanRef: strconv.FormatInt(cubeID, 10),
		InitiatorID: userID, PerFen: per, TargetN: n,
		Deadline: time.Now().UTC().AddDate(0, 0, 7),
		Snapshot: map[string]any{"cube_id": strconv.FormatInt(cubeID, 10), "level": level, "member_ids": ids},
	})
}

// PledgeApportion 认筹下单（认筹者无需已是成员；成团后自动成为共建成员）。
func (s *Service) PledgeApportion(ctx context.Context, cubeID, groupID, userID int64) (tradecontract.Order, error) {
	o, err := s.trade.PledgeOrder(ctx, groupID, userID, "")
	if errors.Is(err, tradecontract.ErrApportionClosed) {
		return tradecontract.Order{}, domain.ErrApportionClosed
	}
	return o, err
}

// ExitApportion 截止前退出退认筹。
func (s *Service) ExitApportion(ctx context.Context, cubeID, groupID, userID int64) (tradecontract.Refund, error) {
	return s.trade.ExitPledge(ctx, groupID, userID)
}

// ApportionOf 分摊组查询。
func (s *Service) ApportionOf(ctx context.Context, groupID int64) (tradecontract.ApportionGroup, error) {
	return s.trade.ApportionGroupOf(ctx, groupID)
}

// HandleApportionFormed 订阅 trade.ApportionFormed：开通订阅 + 成团成员入立方（标共建成员，不受上限）。
func (s *Service) HandleApportionFormed(ctx context.Context, payload []byte) error {
	var p struct {
		GroupID       int64           `json:"group_id,string"`
		CubePlanRef   string          `json:"cube_plan_ref"`
		InitiatorID   int64           `json:"initiator_id,string"`
		TargetN       int             `json:"target_n"`
		PledgedCount  int             `json:"pledged_count"`
		PledgerIDs    []int64         `json:"pledger_ids"`
		PriceSnapshot json.RawMessage `json:"price_snapshot"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	cubeID, err := strconv.ParseInt(p.CubePlanRef, 10, 64)
	if err != nil {
		return nil
	}
	var snap struct {
		Level     int16    `json:"level"`
		MemberIDs []string `json:"member_ids"`
	}
	_ = json.Unmarshal(p.PriceSnapshot, &snap)
	expire := time.Now().UTC().AddDate(1, 0, 0)
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		seen := make(map[int64]bool)
		add := func(uid int64) error {
			if uid == 0 || seen[uid] {
				return nil
			}
			seen[uid] = true
			// 已是有效成员则保持原角色（避免把猫王/猫蜜降级为共建成员）
			if m, ok, err := s.repo.GetMember(ctx, cubeID, uid); err != nil {
				return err
			} else if ok && m.Status != 2 {
				return nil
			}
			return s.repo.AddMember(ctx, tx, int64(ids.New()), cubeID, uid, contract.RoleCoBuild, 0)
		}
		// 发起时快照里的成员
		for _, idStr := range snap.MemberIDs {
			uid, err := strconv.ParseInt(idStr, 10, 64)
			if err != nil {
				continue
			}
			if err := add(uid); err != nil {
				return err
			}
		}
		// 实际认筹人 + 发起人（成团后都应有共建身份）
		for _, uid := range p.PledgerIDs {
			if err := add(uid); err != nil {
				return err
			}
		}
		return add(p.InitiatorID)
	})
	if err != nil {
		return err
	}
	return s.repo.SetPlan(ctx, cubeID, snap.Level, expire)
}

// ---- 项目关联（§4）----

// LinkReq 引入申请（契约类型别名）。
type LinkReq = contract.LinkReq

// RequestLink 引入平台项目：本组织/本人项目直接加；他组织需项目方确认；普通成员发起需猫蜜确认。
func (s *Service) RequestLink(ctx context.Context, cubeID, userID, contentItemID int64) (direct bool, projectID int64, reqID int64, err error) {
	if s.content == nil {
		return false, 0, 0, domain.ErrNotFound
	}
	item, err := s.content.Get(ctx, 0, contentItemID)
	if err != nil {
		return false, 0, 0, domain.ErrNotFound
	}
	manage, err := s.canManage(ctx, cubeID, userID)
	if err != nil {
		return false, 0, 0, err
	}
	ownerID := item.OwnerRef.ID
	// 本人内容 或 管理者引入本人/本组织内容 → 直接加
	if ownerID == userID {
		id, err := s.addPlatformProject(ctx, cubeID, userID, contentItemID, item.Title)
		return true, id, 0, err
	}
	role := int16(2) // 普通成员发起 → 猫蜜确认
	if manage {
		role = 1 // 管理者引入他人内容 → 项目方确认
	}
	l := infra.LinkReq{ID: int64(ids.New()), CubeID: cubeID, ContentProjectID: contentItemID, InitiatorID: userID, TargetRole: role}
	if err := s.repo.CreateLinkReq(ctx, s.pool, l); err != nil {
		return false, 0, 0, err
	}
	return false, 0, l.ID, nil
}

// fillLinkReqTitles 用 content.Briefs 批量补引入申请的内容标题（不再跨模块查内容表）。
func (s *Service) fillLinkReqTitles(ctx context.Context, list []infra.LinkReq) {
	if s.content == nil || len(list) == 0 {
		return
	}
	ids := make([]int64, 0, len(list))
	seen := make(map[int64]bool, len(list))
	for _, l := range list {
		if l.ContentProjectID != 0 && !seen[l.ContentProjectID] {
			seen[l.ContentProjectID] = true
			ids = append(ids, l.ContentProjectID)
		}
	}
	if len(ids) == 0 {
		return
	}
	briefs, err := s.content.Briefs(ctx, ids)
	if err != nil {
		return
	}
	for i := range list {
		if b, ok := briefs[list[i].ContentProjectID]; ok {
			list[i].ContentProjectTitle = b.Title
		}
	}
}

// getLinkReq 取引入申请并补标题。
func (s *Service) getLinkReq(ctx context.Context, id int64) (infra.LinkReq, error) {
	l, err := s.repo.GetLinkReq(ctx, id)
	if err != nil {
		return l, err
	}
	if s.content != nil && l.ContentProjectID != 0 {
		if briefs, berr := s.content.Briefs(ctx, []int64{l.ContentProjectID}); berr == nil {
			l.ContentProjectTitle = briefs[l.ContentProjectID].Title
		}
	}
	return l, nil
}

// DecideLink 引入申请决议（猫蜜确认 target_role=2 / 项目方确认 target_role=1）。
func (s *Service) DecideLink(ctx context.Context, cubeID, userID, reqID int64, approve bool) (int64, error) {
	l, err := s.getLinkReq(ctx, reqID)
	if err != nil {
		return 0, err
	}
	if l.CubeID != cubeID {
		return 0, domain.ErrNotFound
	}
	if l.Status != 0 {
		return 0, domain.ErrNoPermission
	}
	if l.TargetRole == 2 {
		if ok, err := s.canManage(ctx, cubeID, userID); err != nil || !ok {
			return 0, domain.ErrNoPermission
		}
	} else {
		// 项目方确认：校验引入方为内容所有者
		if s.content == nil {
			return 0, domain.ErrNoPermission
		}
		item, err := s.content.Get(ctx, 0, l.ContentProjectID)
		if err != nil || item.OwnerRef.ID != userID {
			return 0, domain.ErrNoPermission
		}
	}
	if !approve {
		if err := s.repo.SetLinkReqStatus(ctx, s.pool, reqID, 2); err != nil {
			return 0, err
		}
		return 0, nil
	}
	title := ""
	if s.content != nil {
		if item, e := s.content.Get(ctx, 0, l.ContentProjectID); e == nil {
			title = item.Title
		}
	}
	projectID, err := s.addPlatformProject(ctx, cubeID, userID, l.ContentProjectID, title)
	if err != nil {
		return 0, err
	}
	if err := s.repo.SetLinkReqStatus(ctx, s.pool, reqID, 1); err != nil {
		return 0, err
	}
	return projectID, nil
}

// addPlatformProject 创建立方内项目（引用平台项目，type=2 承接）。
func (s *Service) addPlatformProject(ctx context.Context, cubeID, userID, contentItemID int64, name string) (int64, error) {
	if name == "" {
		name = "平台项目"
	}
	v := contentItemID
	p := infra.Project{ID: int64(ids.New()), CubeID: cubeID, Type: 2, Name: name, LeaderID: userID, ContentProject: &v}
	err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.CreateProject(ctx, tx, p); err != nil {
			return err
		}
		return s.publish(ctx, tx, contract.NewProjectCreated(ids.New().String(), contract.ProjectPayload{
			CubeID: cubeID, ProjectID: p.ID, Name: p.Name, OperatorID: userID,
		}))
	})
	if err != nil {
		return 0, err
	}
	return p.ID, nil
}

// LinkRequests 引入申请列表。
func (s *Service) LinkRequests(ctx context.Context, cubeID int64) ([]LinkReq, error) {
	rows, err := s.repo.ListLinkReqs(ctx, cubeID, -1)
	if err != nil {
		return nil, err
	}
	s.fillLinkReqTitles(ctx, rows)
	out := make([]LinkReq, 0, len(rows))
	for _, l := range rows {
		out = append(out, LinkReq{ID: l.ID, CubeID: l.CubeID, ContentProjectID: l.ContentProjectID,
			ContentProjectTitle: l.ContentProjectTitle,
			InitiatorID:         l.InitiatorID, TargetRole: l.TargetRole, Status: l.Status, CreatedAt: l.CreatedAt})
	}
	return out, nil
}

// CreateProjectFromRef 由来源引用引入项目（circle「到猫立方里办」）。requires 建项目权限（猫王/猫蜜）。
func (s *Service) CreateProjectFromRef(ctx context.Context, cubeID, userID int64, sourceRef, title, body string) (int64, error) {
	ok, err := s.canManage(ctx, cubeID, userID)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, domain.ErrNoPermission
	}
	if title == "" {
		title = "来源引入项目"
	}
	p := infra.Project{ID: int64(ids.New()), CubeID: cubeID, Type: 2, Name: title,
		LeaderID: userID, SourceRef: sourceRef, RelatedRef: sourceRef}
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.CreateProject(ctx, tx, p); err != nil {
			return err
		}
		if body != "" {
			if err := s.repo.CreateResearch(ctx, tx, infra.Research{ID: int64(ids.New()), ProjectID: p.ID, Content: body, OperatorID: userID}); err != nil {
				return err
			}
		}
		return s.publish(ctx, tx, contract.NewProjectCreated(ids.New().String(), contract.ProjectPayload{
			CubeID: cubeID, ProjectID: p.ID, Name: p.Name, SourceRef: sourceRef, OperatorID: userID,
		}))
	})
	if err != nil {
		return 0, err
	}
	if s.msg != nil {
		_, _ = s.msg.EnsureGroup(ctx, "cube.project:"+strconv.FormatInt(p.ID, 10), p.Name, userID)
	}
	return p.ID, nil
}

// ProjectCube 项目所属立方（群成员解析用）。
func (s *Service) ProjectCube(ctx context.Context, projectID int64) (int64, error) {
	p, err := s.getProject(ctx, projectID)
	if err != nil {
		return 0, err
	}
	return p.CubeID, nil
}

// PublishToPlatform 立方内未发布项目「发布到平台」：调 content.CreateFromCube 回写 ID。
func (s *Service) PublishToPlatform(ctx context.Context, cubeID, projectID, userID int64) (int64, error) {
	p, err := s.getProject(ctx, projectID)
	if err != nil {
		return 0, err
	}
	if p.CubeID != cubeID {
		return 0, domain.ErrNotFound
	}
	ok, err := s.canManage(ctx, cubeID, userID)
	if err != nil || !ok {
		return 0, domain.ErrNoPermission
	}
	if p.ContentProject != nil && *p.ContentProject != 0 {
		return 0, domain.ErrInvalidInput
	}
	if s.content == nil {
		return 0, domain.ErrNotFound
	}
	itemID, err := s.content.CreateFromCube(ctx, p.LeaderID, p.Name, "由猫立方引入")
	if err != nil {
		return 0, err
	}
	if err := s.repo.UpdateProjectContentID(ctx, s.pool, projectID, itemID); err != nil {
		return 0, err
	}
	return itemID, nil
}
