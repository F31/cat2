// Package app content 应用服务：发布/提交/查询/下架、状态机 #2、会员字段过滤、审核与投影。
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/quota"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/kernel/settings"
	"catcube/internal/kernel/statemachine"
	contentcontract "catcube/internal/modules/content/contract"
	"catcube/internal/modules/content/internal/domain"
	"catcube/internal/modules/content/internal/infra"
	"catcube/internal/modules/content/internal/kind"
	idcontract "catcube/internal/modules/identity/contract"
	trustcontract "catcube/internal/modules/trust/contract"
	dictcontract "catcube/internal/shared/dict/contract"
	mediacontract "catcube/internal/shared/media/contract"
	"catcube/pkg/ids"
)

// Repo 应用层仓储能力。
type Repo interface {
	// Briefs 批量内容摘要（跨模块列表展示；只读投影）。
	Briefs(ctx context.Context, ids []int64) (map[int64]contentcontract.Brief, error)
	// SessionsStartingSoon 窗口内开始的会议/活动 × 报名人（通知扫描；只读投影）。
	SessionsStartingSoon(ctx context.Context, within time.Duration, limit int) ([]infra.SessionAttendee, error)
	InsertItem(ctx context.Context, tx db.Tx, it infra.Item) error
	GetItem(ctx context.Context, id int64) (infra.Item, error)
	CardMetas(ctx context.Context, ids []int64) (map[int64]contentcontract.CardMeta, error)
	UpdateItem(ctx context.Context, tx db.Tx, it infra.Item) error
	DeleteSub(ctx context.Context, tx db.Tx, kind string, itemID int64) error
	ListByOwner(ctx context.Context, ownerID int64, kind string) ([]infra.Item, error)
	AdminList(ctx context.Context, kind string, status int16, limit, offset int) ([]infra.Item, int, error)
	UpdateStatus(ctx context.Context, tx db.Tx, id int64, status int16, reason string, publishedAt *time.Time) error
	SaveSub(ctx context.Context, tx db.Tx, kind string, itemID int64, fields map[string]any) error
	GetSub(ctx context.Context, kind string, itemID int64) (map[string]any, error)
	SignupActive(ctx context.Context, itemID, userID int64) (bool, error)
	SetSignup(ctx context.Context, tx db.Tx, itemID, userID int64, active bool) (bool, error)
	CountActive(ctx context.Context, itemID int64) (int, error)
	EventCount(ctx context.Context, itemID int64) (int, error)
	BumpEventCount(ctx context.Context, tx db.Tx, itemID int64, delta int) error
	ListSignups(ctx context.Context, userID int64) ([]infra.SignupRecord, error)
	ListSignupUsers(ctx context.Context, itemID int64) ([]infra.SignupUser, error)
	LockSignup(ctx context.Context, tx db.Tx, itemID int64) error
	ClearPending(ctx context.Context, itemID int64) error
	SetPendingAction(ctx context.Context, itemID int64, action string) error
	DeleteItem(ctx context.Context, tx db.Tx, itemID int64) error
	AdminTrashList(ctx context.Context, kind string, limit int) ([]infra.Item, error)
	SetDeleted(ctx context.Context, itemID int64, deleted bool) error
}

// Options 构造参数。
type Options struct {
	Repo     Repo
	Pool     *db.Pool
	Bus      *eventbus.Bus
	Kinds    *kind.Registry
	Dict     dictcontract.Facade
	Trust    trustcontract.Facade
	Media    mediacontract.Facade
	Policy   *policy.Engine
	Encrypt  *sensitive.Encryptor
	Identity idcontract.Facade
	// Settings 配额配置（V2.6 平台发布日配额）
	Settings *settings.Registry
}

// Service 内容应用服务。
type Service struct {
	repo     Repo
	pool     *db.Pool
	bus      *eventbus.Bus
	kinds    *kind.Registry
	dict     dictcontract.Facade
	trust    trustcontract.Facade
	media    mediacontract.Facade
	policy   *policy.Engine
	enc      *sensitive.Encryptor
	identity idcontract.Facade
	settings *settings.Registry
}

func New(o Options) *Service {
	return &Service{repo: o.Repo, pool: o.Pool, bus: o.Bus, kinds: o.Kinds, dict: o.Dict,
		trust: o.Trust, media: o.Media, policy: o.Policy, enc: o.Encrypt, identity: o.Identity, settings: o.Settings}
}

// Publish 创建内容（草稿=审核中）：校验 Kind 字段 + TagSet；联系方式加密后入库；发 ContentSubmitted。
func (s *Service) Publish(ctx context.Context, userID int64, in contentcontract.PublishInput) (contentcontract.Item, error) {
	k, ok := s.kinds.Get(in.Kind)
	if !ok {
		return contentcontract.Item{}, domain.ErrKindUnknown
	}
	if err := s.ensurePublishEligible(ctx, userID); err != nil {
		return contentcontract.Item{}, err
	}
	// V2.6：平台发布按会员等级计日配额（免费 5 / VIP 20 / SVIP 100，后台可配）
	tier := quota.Tier(ctx, s.policy, userID)
	limit := quota.Limit(ctx, s.settings, "quota.publish.daily", tier, 5)
	if ok, _ := quota.Take(ctx, s.pool, "quota.publish.daily", tier, userID, limit); !ok {
		return contentcontract.Item{}, domain.ErrPublishQuota
	}
	if err := domain.ValidTitle(in.Title); err != nil {
		return contentcontract.Item{}, err
	}
	if err := kind.Validate(k, in.Fields); err != nil {
		return contentcontract.Item{}, err
	}
	if err := validateTimedFields(in.Kind, in.Fields); err != nil {
		return contentcontract.Item{}, err
	}
	if err := validateProjectFields(in.Kind, in.Fields); err != nil {
		return contentcontract.Item{}, err
	}
	// 限制期禁止发布（trust 提供 publish.allowed 能力）
	if ok, err := s.hasCap(ctx, userID, "publish.allowed"); err == nil && !ok {
		return contentcontract.Item{}, domain.ErrRestricted
	}
	if s.dict != nil {
		if err := s.dict.ValidateTagSet(ctx, in.TagSet); err != nil {
			return contentcontract.Item{}, fmt.Errorf("content: tagset 非法: %w", err)
		}
	}
	if in.Kind == contentcontract.KindProduct {
		if in.Fields == nil {
			in.Fields = map[string]any{}
		}
		if _, ok := in.Fields["warehouse_status"]; !ok {
			in.Fields["warehouse_status"] = 0
		}
	}
	fields, err := s.prepareFields(in.Fields)
	if err != nil {
		return contentcontract.Item{}, err
	}
	it := infra.Item{
		ID: int64(ids.New()), Kind: in.Kind,
		OwnerRef: contentcontract.OwnerRef{Type: "user", ID: userID},
		Title:    in.Title, Summary: summaryOf(fields), SearchMeta: metaOf(in.Kind, fields), CoverFileID: in.CoverFileID, RegionCode: in.RegionCode,
		TagSet: in.TagSet, Status: contentcontract.StatusReviewing,
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.InsertItem(ctx, tx, it); err != nil {
			return err
		}
		if err := s.repo.SaveSub(ctx, tx, in.Kind, it.ID, fields); err != nil {
			return err
		}
		return s.publish(ctx, tx, it, "", contentcontract.EventContentSubmitted)
	}); err != nil {
		return contentcontract.Item{}, err
	}
	// V2.6：发布即机审（免审上线）；机审不通过直接拦截
	published, err := s.Submit(ctx, userID, it.ID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if published.Status != contentcontract.StatusPublished {
		return published, domain.ErrContentRejected
	}
	return published, nil
}

// Update 本人修改内容：校验归属与状态（审核中/展示中），字段按 kind 重新校验。
// 已展示的内容修改后回到「审核中」：状态机 published→reviewing，并发出下架事件让投影下线，
// 审核通过后由 AdminReview 重新发布（ContentPublished）恢复展示。
func (s *Service) Update(ctx context.Context, userID, itemID int64, in contentcontract.PublishInput) (contentcontract.Item, error) {
	cur, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if cur.OwnerRef.Type != "user" || cur.OwnerRef.ID != userID {
		return contentcontract.Item{}, domain.ErrForbidden
	}
	if cur.Status != contentcontract.StatusReviewing && cur.Status != contentcontract.StatusPublished {
		return contentcontract.Item{}, domain.ErrInvalidState
	}
	if in.Kind != "" && in.Kind != cur.Kind {
		return contentcontract.Item{}, domain.ErrKindUnknown
	}
	in.Kind = cur.Kind

	k, ok := s.kinds.Get(in.Kind)
	if !ok {
		return contentcontract.Item{}, domain.ErrKindUnknown
	}
	if err := domain.ValidTitle(in.Title); err != nil {
		return contentcontract.Item{}, err
	}
	if err := kind.Validate(k, in.Fields); err != nil {
		return contentcontract.Item{}, err
	}
	if err := validateTimedFields(in.Kind, in.Fields); err != nil {
		return contentcontract.Item{}, err
	}
	if err := validateProjectFields(in.Kind, in.Fields); err != nil {
		return contentcontract.Item{}, err
	}
	if ok, err := s.hasCap(ctx, userID, "publish.allowed"); err == nil && !ok {
		return contentcontract.Item{}, domain.ErrRestricted
	}
	if s.dict != nil {
		if err := s.dict.ValidateTagSet(ctx, in.TagSet); err != nil {
			return contentcontract.Item{}, fmt.Errorf("content: tagset 非法: %w", err)
		}
	}
	if in.Kind == contentcontract.KindProduct {
		if in.Fields == nil {
			in.Fields = map[string]any{}
		}
		if _, ok := in.Fields["warehouse_status"]; !ok {
			in.Fields["warehouse_status"] = 0
		}
	}
	fields, err := s.prepareFields(in.Fields)
	if err != nil {
		return contentcontract.Item{}, err
	}
	// 表单不覆盖的技术列（联系方式密文/轮播图/活动海报）在缺省时沿用原值，避免编辑后被清空
	oldFields, oldErr := s.repo.GetSub(ctx, cur.Kind, itemID)
	if oldErr == nil {
		for _, k := range []string{"contact_phone_enc", "carousel_file_ids", "poster_file_id"} {
			if _, ok := fields[k]; ok {
				continue
			}
			if v, ok := oldFields[k]; ok {
				fields[k] = v
			}
		}
	}

	revise := cur.Status == contentcontract.StatusPublished
	if revise {
		if _, err := statemachine.NewEngine(nil).Apply(ctx, domain.Machine, cur.ID, domain.StatePublished, domain.EventRevise, "user"); err != nil {
			return contentcontract.Item{}, err
		}
	}

	next := cur
	next.Title = in.Title
	next.Summary = summaryOf(fields)
	next.SearchMeta = metaOf(in.Kind, fields)
	next.CoverFileID = in.CoverFileID
	next.RegionCode = in.RegionCode
	next.TagSet = in.TagSet
	if revise {
		// V2.6 两态：修改后仍保持展示，随后在同一请求内重新机审；
		// 机审不通过才转已下架（不再进入“审核中”）
		next.RejectReason = ""
		next.PendingAction = ""
		snap, _ := json.Marshal(map[string]any{
			"title": cur.Title, "summary": cur.Summary, "search_meta": cur.SearchMeta, "cover_file_id": cur.CoverFileID,
			"region_code": cur.RegionCode, "tagset": cur.TagSet, "fields": oldFields,
		})
		next.PrevSnapshot = snap
	}

	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.UpdateItem(ctx, tx, next); err != nil {
			return err
		}
		if err := s.repo.DeleteSub(ctx, tx, in.Kind, itemID); err != nil {
			return err
		}
		if err := s.repo.SaveSub(ctx, tx, in.Kind, itemID, fields); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return contentcontract.Item{}, err
	}
	if revise {
		if err := s.reviewInline(ctx, itemID); err != nil {
			return contentcontract.Item{}, err
		}
		updated, err := s.repo.GetItem(ctx, itemID)
		if err == nil {
			next = updated
		}
	}
	return s.toItem(ctx, next, true), nil
}

// CreateFromCube 由猫立方引入创建平台草稿（项目类；仅标题+正文，字段后续在平台补全）。
func (s *Service) CreateFromCube(ctx context.Context, ownerID int64, title, body string) (int64, error) {
	if err := domain.ValidTitle(title); err != nil {
		return 0, err
	}
	it := infra.Item{
		ID: int64(ids.New()), Kind: contentcontract.KindProject,
		OwnerRef: contentcontract.OwnerRef{Type: "user", ID: ownerID},
		Title:    title, Status: contentcontract.StatusReviewing,
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.InsertItem(ctx, tx, it); err != nil {
			return err
		}
		if err := s.repo.SaveSub(ctx, tx, contentcontract.KindProject, it.ID, map[string]any{"intro": body}); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return 0, err
	}
	return it.ID, nil
}

// Submit 提交审核：状态机 #2 审核中→展示中/已下架（trust 审核结论驱动）。
func (s *Service) Submit(ctx context.Context, userID, itemID int64) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if it.OwnerRef.ID != userID {
		return contentcontract.Item{}, domain.ErrForbidden
	}
	// 发布门槛：已实名或已通过企业/机构认证 + 非限制期
	if err := s.ensurePublishEligible(ctx, userID); err != nil {
		return contentcontract.Item{}, err
	}
	// V2.6：平台发布按会员等级计日配额（免费 5 / VIP 20 / SVIP 100，后台可配）
	tier := quota.Tier(ctx, s.policy, userID)
	limit := quota.Limit(ctx, s.settings, "quota.publish.daily", tier, 5)
	if ok, _ := quota.Take(ctx, s.pool, "quota.publish.daily", tier, userID, limit); !ok {
		return contentcontract.Item{}, domain.ErrPublishQuota
	}
	if ok, err := s.hasCap(ctx, userID, "publish.allowed"); err == nil && !ok {
		return contentcontract.Item{}, domain.ErrRestricted
	}
	if it.Status != contentcontract.StatusReviewing {
		return contentcontract.Item{}, fmt.Errorf("content: 当前状态不可提交")
	}
	k, _ := s.kinds.Get(it.Kind)
	fields, _ := s.repo.GetSub(ctx, it.Kind, itemID)
	outcome := trustcontract.OutcomePassed
	if s.trust != nil {
		outcome, err = s.trust.Review(ctx, "content."+it.Kind, itemID, k.ReviewText(it.Title, fields), k.ReviewImages(it.CoverFileID, fields))
		if err != nil {
			return contentcontract.Item{}, err
		}
	}
	if outcome == trustcontract.OutcomePending {
		// V2.6：机检不可用按「免审上线」处理（举报兜底），不再挂审核中
		outcome = trustcontract.OutcomePassed
	}
	pass := outcome == trustcontract.OutcomePassed
	now := time.Now().UTC()
	newStatus := contentcontract.StatusPublished
	reason := ""
	evt := domain.EventPublish
	topic := contentcontract.EventContentPublished
	if !pass {
		newStatus = contentcontract.StatusTakenDown
		reason = "内容审核未通过"
		evt = domain.EventReject
		topic = contentcontract.EventContentTakenDown
	}
	if err := s.transition(ctx, it, newStatus, reason, &now, evt, topic, "system"); err != nil {
		return contentcontract.Item{}, err
	}
	it.Status = newStatus
	it.RejectReason = reason
	it.PublishedAt = &now
	return s.toItem(ctx, it, true), nil
}

// Close 本人关闭（展示中→已下架）。
func (s *Service) Close(ctx context.Context, userID, itemID int64) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if it.OwnerRef.ID != userID {
		return contentcontract.Item{}, domain.ErrForbidden
	}
	if it.Status != contentcontract.StatusPublished {
		return contentcontract.Item{}, domain.ErrInvalidState
	}
	// V2.6：本人删除立即下架（审核中态已移除）
	it.Status = contentcontract.StatusTakenDown
	it.RejectReason = "本人删除"
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.UpdateStatus(ctx, tx, itemID, contentcontract.StatusTakenDown, "本人删除", nil); err != nil {
			return err
		}
		if err := s.repo.UpdateItem(ctx, tx, it); err != nil {
			return err
		}
		return s.publish(ctx, tx, it, "本人删除", contentcontract.EventContentTakenDown)
	}); err != nil {
		return contentcontract.Item{}, err
	}
	return s.toItem(ctx, it, true), nil
}

// Get 详情：未展示内容非本人不可见；非会员过滤会员可见字段。
// ContactPhone 读取内容配置的合作联系电话（解密）。调用方负责会员校验与审计。
func (s *Service) ContactPhone(ctx context.Context, itemID int64) (string, error) {
	fields, err := s.repo.GetSub(ctx, contentcontract.KindProject, itemID)
	if err != nil || fields == nil {
		return "", domain.ErrNotFound
	}
	raw, ok := fields["contact_phone_enc"]
	if !ok {
		return "", domain.ErrNotFound
	}
	var enc []byte
	switch v := raw.(type) {
	case []byte:
		enc = v
	case string:
		enc = []byte(v)
	default:
		return "", domain.ErrNotFound
	}
	if len(enc) == 0 {
		return "", domain.ErrNotFound
	}
	if s.enc == nil {
		return string(enc), nil
	}
	plain, err := s.enc.Decrypt(enc)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func (s *Service) Get(ctx context.Context, viewerID, itemID int64) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if it.Status != contentcontract.StatusPublished && it.OwnerRef.ID != viewerID {
		return contentcontract.Item{}, domain.ErrNotFound
	}
	out := s.toItem(ctx, it, true)
	// 游客只返回摘要：详细字段必须登录后查看。
	if viewerID == 0 {
		out.Fields = nil
		out.MemberGate = []string{"login_required"}
		out.UnlockReason = "login_required"
		return out, nil
	}
	member, err := s.hasCap(ctx, viewerID, "member.active")
	if err != nil {
		return contentcontract.Item{}, err
	}
	fields, hidden, reason := domain.FilterMember(out.Fields, memberFields(out.Kind), member)
	out.Fields = fields
	out.MemberGate = hidden
	out.UnlockReason = reason
	return out, nil
}

// Briefs 批量取内容摘要（标题/类型/发布人），供其他模块列表展示。
func (s *Service) Briefs(ctx context.Context, ids []int64) (map[int64]contentcontract.Brief, error) {
	return s.repo.Briefs(ctx, ids)
}

// SessionsStartingSoon 窗口内开始的会议/活动及其报名人（通知模块扫描；只读投影）。
func (s *Service) SessionsStartingSoon(ctx context.Context, within time.Duration, limit int) ([]contentcontract.SessionAttendee, error) {
	rows, err := s.repo.SessionsStartingSoon(ctx, within, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contentcontract.SessionAttendee, 0, len(rows))
	for _, r := range rows {
		out = append(out, contentcontract.SessionAttendee{ItemID: r.ItemID, Title: r.Title, StartAt: r.StartAt, UserID: r.UserID})
	}
	return out, nil
}

// CardMetasOf 批量取列表卡片投影（发布人/封面），供 BFF 列表聚合避免 N+1。
func (s *Service) CardMetasOf(ctx context.Context, itemIDs []int64) (map[int64]contentcontract.CardMeta, error) {
	return s.repo.CardMetas(ctx, itemIDs)
}

// ListByOwner 我的发布。
func (s *Service) ListByOwner(ctx context.Context, ownerID int64, kindName string) ([]contentcontract.Item, error) {
	rows, err := s.repo.ListByOwner(ctx, ownerID, kindName)
	if err != nil {
		return nil, err
	}
	out := make([]contentcontract.Item, 0, len(rows))
	for _, it := range rows {
		out = append(out, s.toItem(ctx, it, true))
	}
	return out, nil
}

// Signup 报名活动/会议：仅展示中内容；重复报名幂等；满员拒绝。
func (s *Service) Signup(ctx context.Context, userID, itemID int64) (contentcontract.SignupState, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.SignupState{}, err
	}
	if !signupKind(it.Kind) {
		return contentcontract.SignupState{}, domain.ErrNotSignupable
	}
	if it.Status != contentcontract.StatusPublished {
		// 已下架/已结束的活动仍返回「报名已截止」，便于前端提示；审核中一律 404。
		if signupKind(it.Kind) && it.Status == contentcontract.StatusTakenDown {
			return contentcontract.SignupState{}, domain.ErrSignupClosed
		}
		return contentcontract.SignupState{}, domain.ErrNotFound
	}
	fields, _ := s.repo.GetSub(ctx, it.Kind, itemID)
	if signupClosed(fields) {
		return contentcontract.SignupState{}, domain.ErrSignupClosed
	}
	state, err := s.SignupState(ctx, userID, itemID)
	if err != nil {
		return contentcontract.SignupState{}, err
	}
	if state.SignedUp {
		return state, nil
	}
	if state.Limit > 0 && state.Count >= state.Limit {
		return contentcontract.SignupState{}, domain.ErrSignupFull
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		// 同一内容串行化报名，避免并发下超卖/重复计数。
		if err := s.repo.LockSignup(ctx, tx, itemID); err != nil {
			return err
		}
		st, err := s.SignupState(ctx, userID, itemID)
		if err != nil {
			return err
		}
		if st.SignedUp {
			return nil
		}
		if st.Limit > 0 && st.Count >= st.Limit {
			return domain.ErrSignupFull
		}
		changed, err := s.repo.SetSignup(ctx, tx, itemID, userID, true)
		if err != nil {
			return err
		}
		if !changed {
			return nil
		}
		if it.Kind == contentcontract.KindEvent {
			if err := s.repo.BumpEventCount(ctx, tx, itemID, 1); err != nil {
				return err
			}
		}
		if s.bus == nil {
			return nil
		}
		return s.bus.Publish(ctx, tx, contentcontract.NewSignupEvent(ids.New().String(), contentcontract.SignupPayload{
			ItemID: it.ID, Kind: it.Kind, OwnerRef: it.OwnerRef, Title: it.Title, UserID: userID,
		}))
	}); err != nil {
		return contentcontract.SignupState{}, err
	}
	return s.SignupState(ctx, userID, itemID)
}

// CancelSignup 取消报名；未报名幂等；已下架内容仍允许取消。
func (s *Service) CancelSignup(ctx context.Context, userID, itemID int64) (contentcontract.SignupState, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.SignupState{}, err
	}
	if !signupKind(it.Kind) {
		return contentcontract.SignupState{}, domain.ErrNotSignupable
	}
	state, err := s.SignupState(ctx, userID, itemID)
	if err != nil {
		return contentcontract.SignupState{}, err
	}
	if !state.SignedUp {
		return state, nil
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.LockSignup(ctx, tx, itemID); err != nil {
			return err
		}
		changed, err := s.repo.SetSignup(ctx, tx, itemID, userID, false)
		if err != nil {
			return err
		}
		if changed && it.Kind == contentcontract.KindEvent {
			return s.repo.BumpEventCount(ctx, tx, itemID, -1)
		}
		return nil
	}); err != nil {
		return contentcontract.SignupState{}, err
	}
	return s.SignupState(ctx, userID, itemID)
}

// SignupState 报名状态；count 活动取展示总数，会议取有效报名数。
func (s *Service) SignupState(ctx context.Context, userID, itemID int64) (contentcontract.SignupState, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.SignupState{}, err
	}
	if !signupKind(it.Kind) {
		return contentcontract.SignupState{}, domain.ErrNotSignupable
	}
	signed, err := s.repo.SignupActive(ctx, itemID, userID)
	if err != nil {
		return contentcontract.SignupState{}, err
	}
	var count int
	if it.Kind == contentcontract.KindEvent {
		count, err = s.repo.EventCount(ctx, itemID)
	} else {
		count, err = s.repo.CountActive(ctx, itemID)
	}
	if err != nil {
		return contentcontract.SignupState{}, err
	}
	fields, _ := s.repo.GetSub(ctx, it.Kind, itemID)
	return contentcontract.SignupState{SignedUp: signed, Count: count, Limit: intField(fields, "participant_limit")}, nil
}

// ListSignups 我的活动：当前用户已报名的活动/会议。
func (s *Service) ListSignups(ctx context.Context, userID int64) ([]contentcontract.SignupItem, error) {
	rows, err := s.repo.ListSignups(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]contentcontract.SignupItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, contentcontract.SignupItem{Item: s.toItem(ctx, r.Item, true), SignedUpAt: r.SignedUpAt})
	}
	return out, nil
}

// AdminSignupUsers 后台查看活动/会议报名名单（不校验主办方归属）。
func (s *Service) AdminSignupUsers(ctx context.Context, itemID int64) ([]contentcontract.SignupUser, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if !signupKind(it.Kind) {
		return nil, domain.ErrNotSignupable
	}
	rows, err := s.repo.ListSignupUsers(ctx, itemID)
	if err != nil {
		return nil, err
	}
	out := make([]contentcontract.SignupUser, 0, len(rows))
	for _, r := range rows {
		u := contentcontract.SignupUser{UserID: r.UserID, SignedUpAt: r.SignedUpAt}
		if s.identity != nil {
			if b, err := s.identity.UserBrief(ctx, r.UserID); err == nil {
				u.Nickname = b.Nickname
				u.AvatarFileID = b.AvatarID
			}
		}
		out = append(out, u)
	}
	return out, nil
}

// ListSignupUsers 主办方查看报名名单（仅内容所有者）。
func (s *Service) ListSignupUsers(ctx context.Context, ownerID, itemID int64) ([]contentcontract.SignupUser, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if it.OwnerRef.ID != ownerID {
		return nil, domain.ErrForbidden
	}
	if !signupKind(it.Kind) {
		return nil, domain.ErrNotSignupable
	}
	rows, err := s.repo.ListSignupUsers(ctx, itemID)
	if err != nil {
		return nil, err
	}
	out := make([]contentcontract.SignupUser, 0, len(rows))
	for _, r := range rows {
		u := contentcontract.SignupUser{UserID: r.UserID, SignedUpAt: r.SignedUpAt}
		if s.identity != nil {
			if b, err := s.identity.UserBrief(ctx, r.UserID); err == nil {
				u.Nickname = b.Nickname
				u.AvatarFileID = b.AvatarID
			}
		}
		out = append(out, u)
	}
	return out, nil
}

func signupClosed(fields map[string]any) bool {
	v, ok := fields["end_at"].(string)
	if !ok || v == "" {
		return false
	}
	end, err := time.Parse(time.RFC3339, v)
	return err == nil && time.Now().UTC().After(end)
}

func signupKind(kind string) bool {
	return kind == contentcontract.KindEvent || kind == contentcontract.KindMeeting
}

func intField(f map[string]any, key string) int {
	switch v := f[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

// HandleReportConfirmed trust.ReportConfirmed 订阅：举报核实后下架内容（trust 不直接改内容表）。
func (s *Service) HandleReportConfirmed(ctx context.Context, e eventbus.Event) error {
	var p struct {
		TargetType string `json:"target_type"`
		TargetID   int64  `json:"target_id,string"`
		ReasonCode string `json:"reason_code"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return err
	}
	if !strings.HasPrefix(p.TargetType, "content.") || p.TargetID == 0 {
		return nil
	}
	it, err := s.repo.GetItem(ctx, p.TargetID)
	if err != nil {
		return nil // 已删除/不存在，忽略
	}
	if it.Status != contentcontract.StatusPublished {
		return nil
	}
	return s.transition(ctx, it, contentcontract.StatusTakenDown, "举报核实下架", nil,
		domain.EventTakeDown, contentcontract.EventContentTakenDown, "admin")
}

// AdminList 后台内容列表。
func (s *Service) AdminList(ctx context.Context, kind string, status int16, limit, offset int) ([]contentcontract.Item, int, error) {
	rows, total, err := s.repo.AdminList(ctx, kind, status, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	out := make([]contentcontract.Item, 0, len(rows))
	for _, it := range rows {
		out = append(out, s.toItem(ctx, it, false))
	}
	if len(out) > 0 && s.identity != nil {
		for i := range out {
			id := out[i].OwnerRef.ID
			if id <= 0 {
				continue
			}
			if u, err := s.identity.UserBrief(ctx, id); err == nil {
				out[i].OwnerName = u.Nickname
				out[i].OwnerPhone = u.PhoneMasked
			}
		}
	}
	if len(out) > 0 {
		ids := make([]int64, 0, len(out))
		for _, it := range out {
			ids = append(ids, it.ID)
		}
		created := map[int64]time.Time{}
		if rs, err := s.pool.Query(ctx, `SELECT id, created_at FROM cnt_item WHERE id = ANY($1)`, ids); err == nil {
			for rs.Next() {
				var id int64
				var at time.Time
				if rs.Scan(&id, &at) == nil {
					created[id] = at
				}
			}
			rs.Close()
		}
		for i := range out {
			if at, ok := created[out[i].ID]; ok {
				t := at
				out[i].CreatedAt = &t
			}
		}
	}
	return out, total, nil
}

// AdminTakedown 后台下架（展示中→已下架；非法态由状态机拒绝）。
func (s *Service) AdminTakedown(ctx context.Context, itemID int64, reason string) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if reason == "" {
		reason = "后台下架"
	}
	if err := s.transition(ctx, it, contentcontract.StatusTakenDown, reason, nil,
		domain.EventTakeDown, contentcontract.EventContentTakenDown, "admin"); err != nil {
		return contentcontract.Item{}, err
	}
	it.Status = contentcontract.StatusTakenDown
	it.RejectReason = reason
	return s.toItem(ctx, it, false), nil
}

// TakedownOwned 账号注销后下架该用户全部内容（保留数据用于审计，不再公开展示）。
func (s *Service) TakedownOwned(ctx context.Context, userID int64) error {
	rows, err := s.pool.Query(ctx, `
		SELECT id, kind, title, COALESCE(cover_file_id,0) FROM cnt_item
		WHERE owner_type='user' AND owner_id=$1 AND status <> 2`, userID)
	if err != nil {
		return err
	}
	type item struct {
		id    int64
		kind  string
		title string
		cover int64
	}
	var list []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.id, &it.kind, &it.title, &it.cover) == nil {
			list = append(list, it)
		}
	}
	rows.Close()
	if len(list) == 0 {
		return nil
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		for _, it := range list {
			if _, err := tx.Exec(ctx, `
				UPDATE cnt_item SET status=2, reject_reason='账号已注销',
					search_doc_version=search_doc_version+1, version=version+1, updated_at=now()
				WHERE id=$1`, it.id); err != nil {
				return err
			}
			if s.bus != nil {
				if err := s.bus.Publish(ctx, tx, contentcontract.NewEvent(ids.New().String(),
					contentcontract.EventContentTakenDown, contentcontract.ContentPayload{
						ItemID: it.id, Kind: it.kind, Title: it.title, Status: contentcontract.StatusTakenDown,
						OwnerRef: contentcontract.OwnerRef{Type: "user", ID: userID}, Reason: "账号已注销",
					})); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if s.media != nil {
		for _, it := range list {
			for _, id := range s.ownedMediaIDs(ctx, it.kind, it.id, it.cover) {
				_ = s.media.PurgeUnreferenced(ctx, id)
			}
		}
	}
	return nil
}

// ownedMediaIDs 内容下架后收集封面与子表图片，尝试立即删除无引用对象。
func (s *Service) ownedMediaIDs(ctx context.Context, kind string, itemID, cover int64) []int64 {
	out := make([]int64, 0, 8)
	if cover != 0 {
		out = append(out, cover)
	}
	fields, err := s.repo.GetSub(ctx, kind, itemID)
	if err != nil {
		return out
	}
	for _, key := range []string{"image_file_ids", "carousel_file_ids", "poster_file_id", "cover_file_id"} {
		switch v := fields[key].(type) {
		case []any:
			for _, x := range v {
				if n, ok := x.(float64); ok {
					out = append(out, int64(n))
				}
			}
		case []string:
			for _, x := range v {
				if n, err := strconv.ParseInt(x, 10, 64); err == nil {
					out = append(out, n)
				}
			}
		case float64:
			if v != 0 {
				out = append(out, int64(v))
			}
		case string:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n != 0 {
				out = append(out, n)
			}
		}
	}
	return out
}

// AdminGet 后台读取完整内容（不做会员字段过滤）。
func (s *Service) AdminGet(ctx context.Context, itemID int64) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	return s.toItem(ctx, it, true), nil
}

// AdminCreateProduct 后台产品库三步入库：代企业创建产品草稿，进入审核中。
func (s *Service) AdminCreateProduct(ctx context.Context, ownerID int64, in contentcontract.PublishInput) (contentcontract.Item, error) {
	if ownerID == 0 {
		return contentcontract.Item{}, domain.ErrNotFound
	}
	if s.identity != nil {
		if _, err := s.identity.UserBrief(ctx, ownerID); err != nil {
			return contentcontract.Item{}, domain.ErrNotFound
		}
	}
	in.Kind = contentcontract.KindProduct
	if in.Fields == nil {
		in.Fields = map[string]any{}
	}
	in.Fields["warehouse_status"] = 1 // 后台入库=待审
	return s.Publish(ctx, ownerID, in)
}

// AdminTrashList 回收站列表。
func (s *Service) AdminTrashList(ctx context.Context, kind string, limit int) ([]contentcontract.Item, error) {
	items, err := s.repo.AdminTrashList(ctx, kind, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contentcontract.Item, 0, len(items))
	for _, it := range items {
		out = append(out, s.toItem(ctx, it, false))
	}
	return out, nil
}

// AdminTrash 移入回收站（软删除）。
func (s *Service) AdminTrash(ctx context.Context, itemID int64) error {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return err
	}
	if it.Status != contentcontract.StatusTakenDown {
		return domain.ErrInvalidState
	}
	return s.repo.SetDeleted(ctx, itemID, true)
}

// AdminUndelete 从回收站恢复。
func (s *Service) AdminUndelete(ctx context.Context, itemID int64) error {
	return s.repo.SetDeleted(ctx, itemID, false)
}

// AdminDelete 物理删除已下架内容（后台二次确认后调用）。
func (s *Service) AdminDelete(ctx context.Context, itemID int64) error {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return err
	}
	if it.Status != contentcontract.StatusTakenDown {
		return domain.ErrInvalidState
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.DeleteSub(ctx, tx, it.Kind, it.ID); err != nil {
			return err
		}
		return s.repo.DeleteItem(ctx, tx, itemID)
	})
}

// AdminPrevious 返回修改前快照（仅 revision 待审/驳回后存在）。
func (s *Service) AdminPrevious(ctx context.Context, itemID int64) (map[string]any, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if len(it.PrevSnapshot) == 0 {
		return nil, nil
	}
	var snap revisionSnapshot
	if err := json.Unmarshal(it.PrevSnapshot, &snap); err != nil {
		return nil, err
	}
	return map[string]any{
		"title": snap.Title, "summary": snap.Summary, "region_code": snap.RegionCode,
		"tagset": snap.TagSet, "fields": snap.Fields,
	}, nil
}

// AdminReview 产品入库/内容人工审核：审核中→展示中或已下架。
func (s *Service) AdminReview(ctx context.Context, itemID int64, approve bool, reason string) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	// V2.6：内容免审上线，展示中的内容也允许平台下架（举报/巡检）；通过则无操作
	if it.Status == contentcontract.StatusPublished {
		if approve {
			return s.toItem(ctx, it, true), nil
		}
		it.Status = contentcontract.StatusTakenDown
		it.RejectReason = "平台下架"
		if err := s.pool.InTx(ctx, func(tx db.Tx) error {
			if err := s.repo.UpdateStatus(ctx, tx, itemID, contentcontract.StatusTakenDown, "平台下架", nil); err != nil {
				return err
			}
			return s.publish(ctx, tx, it, "平台下架", contentcontract.EventContentTakenDown)
		}); err != nil {
			return contentcontract.Item{}, err
		}
		it.RejectReason = "平台下架"
		return s.toItem(ctx, it, true), nil
	}
	if it.Status != contentcontract.StatusReviewing {
		return contentcontract.Item{}, domain.ErrInvalidState
	}
	now := time.Now().UTC()
	if it.PendingAction == "delete" {
		if approve {
			if err := s.pool.InTx(ctx, func(tx db.Tx) error {
				return s.repo.UpdateStatus(ctx, tx, itemID, contentcontract.StatusTakenDown, "删除已通过", nil)
			}); err != nil {
				return contentcontract.Item{}, err
			}
			_ = s.repo.ClearPending(ctx, itemID)
			it.Status = contentcontract.StatusTakenDown
			it.RejectReason = "删除已通过"
			return s.toItem(ctx, it, true), nil
		}
		if err := s.transition(ctx, it, contentcontract.StatusPublished, "删除申请未通过", &now,
			domain.EventPublish, contentcontract.EventContentPublished, "system"); err != nil {
			return contentcontract.Item{}, err
		}
		_ = s.repo.ClearPending(ctx, itemID)
		it.Status = contentcontract.StatusPublished
		it.RejectReason = ""
		it.PublishedAt = &now
		return s.toItem(ctx, it, true), nil
	}
	if approve {
		if err := s.transition(ctx, it, contentcontract.StatusPublished, reason, &now,
			domain.EventPublish, contentcontract.EventContentPublished, "system"); err != nil {
			return contentcontract.Item{}, err
		}
		_ = s.repo.ClearPending(ctx, itemID)
		it.Status = contentcontract.StatusPublished
		it.RejectReason = reason
		it.PublishedAt = &now
		return s.toItem(ctx, it, true), nil
	}
	if reason == "" {
		reason = "审核未通过"
	}
	topic := contentcontract.EventContentTakenDown
	if it.PendingAction == "revision" {
		topic = contentcontract.EventContentRevisionRejected
	}
	if err := s.transition(ctx, it, contentcontract.StatusTakenDown, reason, nil,
		domain.EventReject, topic, "system"); err != nil {
		return contentcontract.Item{}, err
	}
	it.Status = contentcontract.StatusTakenDown
	it.RejectReason = reason
	return s.toItem(ctx, it, true), nil
}

// RestoreRevision 用户恢复修改前内容：驳回修改后可直接重新上架原版本。
func (s *Service) RestoreRevision(ctx context.Context, userID, itemID int64) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if it.OwnerRef.ID != userID || it.Status != contentcontract.StatusTakenDown {
		return contentcontract.Item{}, domain.ErrInvalidState
	}
	if err := s.repo.SetPendingAction(ctx, itemID, "restore"); err != nil {
		return contentcontract.Item{}, err
	}
	it.PendingAction = "restore"
	return s.toItem(ctx, it, true), nil
}

// AdminRequestRestore 后台提交恢复申请（进入待审核）。
func (s *Service) AdminRequestRestore(ctx context.Context, itemID int64) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if it.Status != contentcontract.StatusTakenDown {
		return contentcontract.Item{}, domain.ErrInvalidState
	}
	if err := s.repo.SetPendingAction(ctx, itemID, "restore"); err != nil {
		return contentcontract.Item{}, err
	}
	it.PendingAction = "restore"
	return s.toItem(ctx, it, true), nil
}

// AdminRejectRestore 驳回恢复申请，内容保持下架。
func (s *Service) AdminRejectRestore(ctx context.Context, itemID int64) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if it.Status != contentcontract.StatusTakenDown || it.PendingAction != "restore" {
		return contentcontract.Item{}, domain.ErrInvalidState
	}
	_ = s.repo.ClearPending(ctx, itemID)
	it.PendingAction = ""
	return s.toItem(ctx, it, true), nil
}

// AdminRestore 后台恢复上架：有修改前快照则恢复原版本，否则恢复当前版本。
func (s *Service) AdminRestore(ctx context.Context, itemID int64, reason string) (contentcontract.Item, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return contentcontract.Item{}, err
	}
	if it.Status != contentcontract.StatusTakenDown {
		return contentcontract.Item{}, domain.ErrInvalidState
	}
	if it.PendingAction == "revision" && len(it.PrevSnapshot) > 0 {
		return s.restoreSnapshot(ctx, it, reason)
	}
	// 后台可直接把已下架内容恢复上架：不再要求先有"恢复申请"，
	// 否则运营面对下架内容无从恢复（线上曾出现 5 条卡在恢复待审）。
	now := time.Now().UTC()
	if err := s.transition(ctx, it, contentcontract.StatusPublished, reason, &now,
		domain.EventPublish, contentcontract.EventContentPublished, "admin"); err != nil {
		return contentcontract.Item{}, err
	}
	_ = s.repo.ClearPending(ctx, itemID)
	it.Status = contentcontract.StatusPublished
	it.RejectReason = reason
	it.PublishedAt = &now
	return s.toItem(ctx, it, true), nil
}

type revisionSnapshot struct {
	Title       string              `json:"title"`
	Summary     string              `json:"summary"`
	SearchMeta  []byte              `json:"search_meta"`
	CoverFileID int64               `json:"cover_file_id"`
	RegionCode  string              `json:"region_code"`
	TagSet      dictcontract.TagSet `json:"tagset"`
	Fields      map[string]any      `json:"fields"`
}

func (s *Service) restoreSnapshot(ctx context.Context, it infra.Item, reason string) (contentcontract.Item, error) {
	var snap revisionSnapshot
	if err := json.Unmarshal(it.PrevSnapshot, &snap); err != nil {
		return contentcontract.Item{}, domain.ErrInvalidState
	}
	next := it
	next.Title = snap.Title
	next.Summary = snap.Summary
	next.SearchMeta = snap.SearchMeta
	next.CoverFileID = snap.CoverFileID
	next.RegionCode = snap.RegionCode
	next.TagSet = snap.TagSet
	next.Status = contentcontract.StatusPublished
	next.PendingAction = ""
	next.PrevSnapshot = nil
	next.RejectReason = reason
	now := time.Now().UTC()
	next.PublishedAt = &now
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.UpdateItem(ctx, tx, next); err != nil {
			return err
		}
		if err := s.repo.DeleteSub(ctx, tx, next.Kind, next.ID); err != nil {
			return err
		}
		if err := s.repo.SaveSub(ctx, tx, next.Kind, next.ID, snap.Fields); err != nil {
			return err
		}
		if err := s.repo.UpdateStatus(ctx, tx, next.ID, contentcontract.StatusPublished, reason, &now); err != nil {
			return err
		}
		return s.publish(ctx, tx, next, reason, contentcontract.EventContentPublished)
	}); err != nil {
		return contentcontract.Item{}, err
	}
	return s.toItem(ctx, next, true), nil
}

// ApplyVerdict 内容安全异步结论回写：审核中→展示/下架；已展示内容若图片复核命中则下架。
func (s *Service) ApplyVerdict(ctx context.Context, itemID int64, pass bool, reason string) error {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	switch it.Status {
	case contentcontract.StatusReviewing:
		if pass {
			if err := s.transition(ctx, it, contentcontract.StatusPublished, "", &now,
				domain.EventPublish, contentcontract.EventContentPublished, "system"); err != nil {
				return err
			}
			it.Status = contentcontract.StatusPublished
			it.PublishedAt = &now
		} else {
			if reason == "" {
				reason = "内容审核未通过"
			}
			if err := s.transition(ctx, it, contentcontract.StatusTakenDown, reason, nil,
				domain.EventReject, contentcontract.EventContentTakenDown, "system"); err != nil {
				return err
			}
			it.Status = contentcontract.StatusTakenDown
			it.RejectReason = reason
		}
	case contentcontract.StatusPublished:
		if !pass {
			if reason == "" {
				reason = "图片机检未通过"
			}
			if err := s.transition(ctx, it, contentcontract.StatusTakenDown, reason, nil,
				domain.EventTakeDown, contentcontract.EventContentTakenDown, "system"); err != nil {
				return err
			}
			it.Status = contentcontract.StatusTakenDown
			it.RejectReason = reason
		}
	}
	return nil
}

// OwnerOf 内容归属人（供 trust 违规记分/限制）。
func (s *Service) OwnerOf(ctx context.Context, itemID int64) (int64, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return 0, err
	}
	return it.OwnerRef.ID, nil
}

// ReviewText 取审核素材（供 review provider）。
func (s *Service) ReviewText(ctx context.Context, itemID int64) (string, []string, error) {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return "", nil, err
	}
	k, ok := s.kinds.Get(it.Kind)
	if !ok {
		return "", nil, domain.ErrKindUnknown
	}
	fields, _ := s.repo.GetSub(ctx, it.Kind, itemID)
	return k.ReviewText(it.Title, fields), k.ReviewImages(it.CoverFileID, fields), nil
}

// ---- 内部 ----

func (s *Service) transition(ctx context.Context, it infra.Item, to int16, reason string, publishedAt *time.Time, event, topic, actor string) error {
	from := statusState(it.Status)
	if _, err := statemachine.NewEngine(nil).Apply(ctx, domain.Machine, it.ID, from, event, actor); err != nil {
		return err
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.UpdateStatus(ctx, tx, it.ID, to, reason, publishedAt); err != nil {
			return err
		}
		it.Status = to
		it.RejectReason = reason
		return s.publish(ctx, tx, it, reason, topic)
	})
}

func (s *Service) publish(ctx context.Context, tx db.Tx, it infra.Item, reason, topic string) error {
	if s.bus == nil {
		return nil
	}
	var meta map[string]string
	if len(it.SearchMeta) > 0 {
		_ = json.Unmarshal(it.SearchMeta, &meta)
	}
	return s.bus.Publish(ctx, tx, contentcontract.NewEvent(ids.New().String(), topic, contentcontract.ContentPayload{
		ItemID: it.ID, Kind: it.Kind, OwnerRef: it.OwnerRef, Title: it.Title, Summary: it.Summary, Meta: meta,
		CoverFileID: it.CoverFileID, RegionCode: it.RegionCode, TagSet: it.TagSet,
		Status: it.Status, SearchDocVersion: it.SearchDocVersion + 1, Reason: reason,
	}))
}

// validateProjectFields 项目字段校验（前端校验之外的后端兜底）：
//   - amount_wan 预算金额（万元）：必须为非负数字、≤1,000,000、最多 2 位小数；
//   - budget_text 预算说明：≤40 字，且不允许出现负号（"﹣100万"这类曾经能存进去）；
//   - contact_phone 合作联系电话：非空时必须是 11 位手机号。
func validateProjectFields(k string, f map[string]any) error {
	if k != contentcontract.KindProject {
		return nil
	}
	if v, ok := f["amount_wan"]; ok && v != nil {
		amt, ok := toFloat64(v)
		if !ok || math.IsNaN(amt) || math.IsInf(amt, 0) {
			return domain.ErrInvalidAmount
		}
		if amt < 0 || amt > 1_000_000 {
			return domain.ErrInvalidAmount
		}
		// 最多两位小数（避免 0.001 这种精度噪音写进库）
		if math.Abs(amt*100-math.Round(amt*100)) > 1e-9 {
			return domain.ErrInvalidAmount
		}
	}
	if s, ok := f["budget_text"].(string); ok {
		s = strings.TrimSpace(s)
		if utf8.RuneCountInString(s) > 40 || strings.Contains(s, "-") {
			return domain.ErrInvalidBudget
		}
	}
	if s, ok := f["contact_phone"].(string); ok {
		s = strings.TrimSpace(s)
		if s != "" && !validMobile(s) {
			return domain.ErrInvalidPhone
		}
	}
	return nil
}

// toFloat64 宽松数值转换：兼容 json 解码出来的 float64 与前端传来的数字字符串。
func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// validMobile 中国大陆手机号（11 位，1 开头）。
func validMobile(s string) bool {
	if len(s) != 11 || s[0] != '1' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// validateTimedFields 会议/活动时间与人数校验（前端校验之外的后端兜底）。
func validateTimedFields(k string, f map[string]any) error {
	if k != contentcontract.KindMeeting && k != contentcontract.KindEvent {
		return nil
	}
	parse := func(key string) time.Time {
		s, _ := f[key].(string)
		if s == "" {
			return time.Time{}
		}
		t, _ := time.Parse(time.RFC3339, s)
		return t
	}
	start, end := parse("start_at"), parse("end_at")
	if !start.IsZero() && !end.IsZero() && end.Before(start) {
		return domain.ErrInvalidTime
	}
	limit, count := intField(f, "participant_limit"), intField(f, "participant_count")
	if limit < 0 || count < 0 || (limit > 0 && count > limit) {
		return domain.ErrInvalidCount
	}
	return nil
}

func (s *Service) prepareFields(in map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	if phone, ok := out["contact_phone"].(string); ok && phone != "" {
		delete(out, "contact_phone")
		if s.enc != nil {
			enc, err := s.enc.Encrypt([]byte(phone))
			if err != nil {
				return nil, err
			}
			out["contact_phone_enc"] = enc
		} else {
			out["contact_phone_enc"] = []byte(phone)
		}
	}
	return out, nil
}

func (s *Service) toItem(ctx context.Context, it infra.Item, includeFields bool) contentcontract.Item {
	out := contentcontract.Item{
		ID: it.ID, Kind: it.Kind, OwnerRef: it.OwnerRef, Title: it.Title, Summary: it.Summary,
		CoverFileID: it.CoverFileID, RegionCode: it.RegionCode, TagSet: it.TagSet,
		Status: it.Status, RejectReason: it.RejectReason, PublishedAt: it.PublishedAt,
		PendingAction: it.PendingAction,
		Fields:        map[string]any{},
	}
	if includeFields {
		f, err := s.repo.GetSub(ctx, it.Kind, it.ID)
		if err == nil && f != nil {
			// 联系方式明文永不下发：只回一个"是否已配置"的标记，
			// 会员通过 /aggregate/contact 揭示（带会员校验、日限频与审计）。
			if enc, ok := f["contact_phone_enc"]; ok && enc != nil {
				switch v := enc.(type) {
				case []byte:
					out.HasContact = len(v) > 0
				case string:
					out.HasContact = v != ""
				}
			}
			delete(f, "contact_phone_enc")
			out.Fields = f
		}
	}
	return out
}

func (s *Service) hasCap(ctx context.Context, userID int64, capability string) (bool, error) {
	if s.policy == nil {
		return false, nil
	}
	return s.policy.Has(ctx, s.policy.NewActor(userID, 1), capability)
}

// ensurePublishEligible 发布/提交门槛：个人实名，或企业/机构认证主体已核验。
func (s *Service) ensurePublishEligible(ctx context.Context, userID int64) error {
	// V2.6：发布 = 已入驻 + 已实名（两个条件并列）
	if ok, err := s.hasCap(ctx, userID, "profile.onboarded"); err == nil && !ok {
		return domain.ErrNotOnboarded
	}
	okReal, err := s.hasCap(ctx, userID, "realname")
	if err != nil {
		return err
	}
	if !okReal {
		// 企业/机构认证账号：设计要求"组织实名 = 管理员实名"，
		// 因此除认证主体外，还要求该组织存在已实名的管理员。
		if okVerified, verr := s.hasCap(ctx, userID, "verified"); verr == nil && okVerified {
			if okOrg, e := s.hasCap(ctx, userID, "realname.org"); e == nil && okOrg {
				okReal = true
			}
		}
	}
	if !okReal {
		return domain.ErrNotRealname
	}
	return nil
}

func summaryOf(fields map[string]any) string {
	for _, key := range []string{"intro", "core_strength", "cooperation_demand", "application_scenario", "agenda", "ticketing_plan"} {
		v, ok := fields[key].(string)
		if !ok {
			continue
		}
		s := strings.TrimSpace(strings.ReplaceAll(v, "\n", " "))
		if s == "" {
			continue
		}
		if utf8.RuneCountInString(s) > 80 {
			r := []rune(s)
			s = string(r[:80]) + "…"
		}
		return s
	}
	return ""
}

func metaOf(kind string, fields map[string]any) []byte {
	out := map[string]string{}
	for key, v := range fields {
		// 文件/加密字段不进入检索；其余字段（含正文 intro、优势、需求等）都参与关键词检索。
		if strings.HasSuffix(key, "_file_id") || strings.HasSuffix(key, "_file_ids") || key == "contact_phone_enc" {
			continue
		}
		switch x := v.(type) {
		case string:
			if s := strings.TrimSpace(x); s != "" {
				out[key] = s
			}
		case []string:
			if s := strings.TrimSpace(strings.Join(x, " ")); s != "" {
				out[key] = s
			}
		case []any:
			vals := make([]string, 0, len(x))
			for _, item := range x {
				if s := strings.TrimSpace(fmt.Sprint(item)); s != "" && s != "<nil>" {
					vals = append(vals, s)
				}
			}
			if len(vals) > 0 {
				out[key] = strings.Join(vals, " ")
			}
		}
	}
	b, _ := json.Marshal(out)
	return b
}

func statusState(status int16) string {
	switch status {
	case contentcontract.StatusPublished:
		return domain.StatePublished
	case contentcontract.StatusTakenDown:
		return domain.StateTakenDown
	default:
		return domain.StateReviewing
	}
}

func memberFields(kindName string) []string {
	// 联系方式单独走会员揭示接口；其余详情登录后可见。
	return []string{"contact_phone"}
}

// reviewInline 对已展示内容重跑机审；不通过则直接下架（V2.6 两态，无审核中）。
func (s *Service) reviewInline(ctx context.Context, itemID int64) error {
	it, err := s.repo.GetItem(ctx, itemID)
	if err != nil {
		return err
	}
	k, ok := s.kinds.Get(it.Kind)
	if !ok {
		return nil
	}
	fields, _ := s.repo.GetSub(ctx, it.Kind, itemID)
	outcome := trustcontract.OutcomePassed
	if s.trust != nil {
		outcome, err = s.trust.Review(ctx, "content."+it.Kind, itemID, k.ReviewText(it.Title, fields), k.ReviewImages(it.CoverFileID, fields))
		if err != nil {
			return err
		}
	}
	if outcome == trustcontract.OutcomePassed || outcome == trustcontract.OutcomePending {
		return nil
	}
	reason := "修改后未通过自动检测"
	it.Status = contentcontract.StatusTakenDown
	it.RejectReason = reason
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.UpdateStatus(ctx, tx, itemID, contentcontract.StatusTakenDown, reason, nil); err != nil {
			return err
		}
		if err := s.repo.UpdateItem(ctx, tx, it); err != nil {
			return err
		}
		return s.publish(ctx, tx, it, reason, contentcontract.EventContentTakenDown)
	})
}
