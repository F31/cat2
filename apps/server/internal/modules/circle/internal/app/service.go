// Package app circle 应用服务：圈子生命周期、加入四路、圈内发布与挂载。
package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
	"catcube/internal/modules/circle/contract"
	"catcube/internal/modules/circle/internal/domain"
	"catcube/internal/modules/circle/internal/infra"
	contentcontract "catcube/internal/modules/content/contract"
	idcontract "catcube/internal/modules/identity/contract"
	profilecontract "catcube/internal/modules/profile/contract"
	"catcube/pkg/ids"
)

// cubefacade circle 用到的 cube 能力（到猫立方里办；避免直接依赖实现）。
type CubeFacade interface {
	RoleOf(ctx context.Context, cubeID, userID int64) (int16, error)
	CreateProjectFromRef(ctx context.Context, cubeID, userID int64, sourceRef, title, body string) (int64, error)
}

// Repo 应用层仓储能力。
type Repo interface {
	// CirclesEndingSoon / DemandsExpiringSoon 到期提醒扫描（只读投影，逻辑在 infra）。
	CirclesEndingSoon(ctx context.Context, within time.Duration, limit int) ([]infra.ExpiringCircle, error)
	DemandsExpiringSoon(ctx context.Context, within time.Duration, limit int) ([]infra.ExpiringDemand, error)
	CreateCircle(ctx context.Context, q infra.Querier, c infra.Circle) error
	GetCircle(ctx context.Context, id int64) (infra.Circle, error)
	GetBySource(ctx context.Context, sourceRef string) (infra.Circle, error)
	ListByUser(ctx context.Context, userID int64) ([]infra.Circle, error)
	ListDiscover(ctx context.Context, q, region string, typ int16, sort string, limit, offset int) ([]infra.Circle, error)
	CountCreatedToday(ctx context.Context, userID int64) (int, error)
	CountOwned(ctx context.Context, userID int64) (int, error)
	SetStatus(ctx context.Context, q infra.Querier, id int64, status int16, dissolved bool) error
	ConvertPermanent(ctx context.Context, q infra.Querier, id int64) error
	AddMember(ctx context.Context, q infra.Querier, id, circleID, userID int64, via int16) (bool, error)
	// RemoveMember 移出成员（退出/被踢共用），并按成员行重算计数。
	RemoveMember(ctx context.Context, q infra.Querier, circleID, userID int64) (bool, error)
	IsMember(ctx context.Context, circleID, userID int64) (bool, error)
	ListMembers(ctx context.Context, circleID int64) ([]int64, error)
	// CountMembers 当前成员数（人数上限校验）
	CountMembers(ctx context.Context, circleID int64) (int, error)
	ListMemberDetails(ctx context.Context, circleID int64) ([]infra.MemberDetail, error)
	ApplicationStatus(ctx context.Context, circleID, userID int64) (int16, bool, error)
	UpsertApplication(ctx context.Context, q infra.Querier, id, circleID, userID int64) error
	ListApplications(ctx context.Context, circleID int64, status int16) ([]infra.Application, error)
	DecideApplication(ctx context.Context, q infra.Querier, circleID, applicantID, decidedBy int64, approve bool, reason string) (bool, error)
	InsertInvite(ctx context.Context, q infra.Querier, id, circleID, createdBy int64, code string, expire time.Time) error
	GetInvite(ctx context.Context, code string) (int64, time.Time, error)
	CreateDemand(ctx context.Context, q infra.Querier, d infra.Demand, contactEnc []byte) error
	GetDemand(ctx context.Context, id int64) (infra.Demand, error)
	ListDemands(ctx context.Context, circleID int64, limit int) ([]infra.Demand, error)
	CountUserPostsToday(ctx context.Context, userID int64) (int, error)
	CountAnnounceToday(ctx context.Context, circleID int64) (int, error)
	RenewDemand(ctx context.Context, q infra.Querier, id int64, expire time.Time) error
	ExpireDueDemands(ctx context.Context, limit int) ([]int64, error)
	CreateFeed(ctx context.Context, q infra.Querier, id, circleID, authorID int64, text string, images []byte, announce bool) error
	GetFeed(ctx context.Context, id int64) (infra.Feed, error)
	DeleteFeed(ctx context.Context, q infra.Querier, id, circleID int64) error
	ListFeeds(ctx context.Context, circleID int64, limit int) ([]infra.Feed, error)
	ListDueCircles(ctx context.Context, limit int) ([]int64, error)
	CreateMount(ctx context.Context, q infra.Querier, id, circleID int64, itemRef string, mountedBy int64, mountType, approval int16) error
	CountMounts(ctx context.Context, circleID int64) (int, error)
	GetMount(ctx context.Context, id int64) (infra.Mount, error)
	ListMounts(ctx context.Context, circleID int64) ([]infra.Mount, error)
	ListMyMounts(ctx context.Context, itemRef string, userID int64) ([]infra.PendingMount, error)
	ListAppliedMounts(ctx context.Context, userID int64, limit int) ([]infra.PendingMount, error)
	WithdrawMount(ctx context.Context, id, userID int64) (bool, error)
	ListPendingMounts(ctx context.Context, limit int) ([]infra.PendingMount, error)
	SetMountApproval(ctx context.Context, q infra.Querier, id int64, approve bool) error
	MarkDemandTransferred(ctx context.Context, demandID int64, ref string) error
	IsMounted(ctx context.Context, circleID int64, itemRef string) (bool, error)
}

// Options 构造参数。
type Options struct {
	Repo      Repo
	Pool      *db.Pool
	Bus       *eventbus.Bus
	Policy    *policy.Engine
	Identity  idcontract.Facade
	Profile   profilecontract.Facade
	Encryptor *sensitive.Encryptor
	Content   contentcontract.Facade
	Cube      CubeFacade
	// Settings 运营参数（额度/挂载上限/邀请码保底有效期）
	Settings *settings.Registry
}

// Service circle 应用服务。
type Service struct {
	repo     Repo
	pool     *db.Pool
	bus      *eventbus.Bus
	policy   *policy.Engine
	identity idcontract.Facade
	profile  profilecontract.Facade
	enc      *sensitive.Encryptor
	content  contentcontract.Facade
	cube     CubeFacade
	settings *settings.Registry
}

func New(o Options) *Service {
	return &Service{repo: o.Repo, pool: o.Pool, bus: o.Bus, policy: o.Policy, identity: o.Identity, profile: o.Profile,
		enc: o.Encryptor, content: o.Content, cube: o.Cube, settings: o.Settings}
}

// DisplayName 优先取最新名片展示名（组织账号为组织名），再无昵称时回退身份昵称。
// 组织账号的 idn_user.nickname 可能为空，圈子成员/动态不能因此显示用户 ID。
func (s *Service) DisplayName(ctx context.Context, uid int64) string {
	return s.DisplayNames(ctx, []int64{uid})[uid]
}

// DisplayNames 批量解析最新名片名称，避免成员/动态列表逐条查询。
func (s *Service) DisplayNames(ctx context.Context, ids []int64) map[int64]string {
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id != 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	if s.profile != nil {
		if cards, err := s.profile.CardsOfMany(ctx, unique); err == nil {
			for id, c := range cards {
				if name := strings.TrimSpace(c.Name); name != "" {
					out[id] = name
				}
			}
		}
	}
	if s.identity != nil {
		for _, id := range unique {
			if out[id] != "" {
				continue
			}
			if b, err := s.identity.UserBrief(ctx, id); err == nil {
				out[id] = strings.TrimSpace(b.Nickname)
			}
		}
	}
	return out
}

// settingInt 读运营参数（后台可改）；未配置/读取失败时回落默认值，保证不影响主流程。
func (s *Service) settingInt(ctx context.Context, key string, def int) int {
	if s.settings == nil {
		return def
	}
	v, err := s.settings.Int(ctx, 1, key)
	if err != nil || v <= 0 {
		return def
	}
	return int(v)
}

const (
	feedMaxChars      = 50
	postDailyLimit    = 3
	announceDailyMax  = 3
	defaultDemandDays = 30
)

// Create 建圈（已实名；临时圈 7/30/90/180；配额 1/日、同时最多 3 个）。
func (s *Service) Create(ctx context.Context, userID int64, in contract.CreateInput) (contract.CircleBrief, error) {
	if err := domain.ValidateCreate(in.Name, in.Type, in.DurationDays); err != nil {
		return contract.CircleBrief{}, err
	}

	if err := s.requireRealname(ctx, userID); err != nil {
		return contract.CircleBrief{}, err
	}
	if !s.hasCap(ctx, userID, "profile.onboarded") {
		return contract.CircleBrief{}, domain.ErrNotOnboard
	}
	// V2.6：区域与行业为必填（服务端强制；放在门槛之后，保证未实名/未入驻提示优先）
	if strings.TrimSpace(in.RegionCode) == "" {
		return contract.CircleBrief{}, domain.ErrRegionRequired
	}
	if len(in.IndustryCodes) == 0 {
		return contract.CircleBrief{}, domain.ErrIndustryRequired
	}
	// V2.6：建圈 = 已入驻 + 已实名；小猫圈 1 个（永久），大猫圈 VIP 5 / SVIP 10；均无期限
	member := s.hasCap(ctx, userID, "member.active")
	if in.Auto && !member {
		in.Type = contract.TypeSmall
	}
	if in.Type != contract.TypeSmall && in.Type != contract.TypeBig {
		in.Type = contract.TypeSmall
	}
	if !member && in.Type == contract.TypeBig {
		return contract.CircleBrief{}, domain.ErrMemberOnly
	}
	owned, err := s.repo.CountOwned(ctx, userID)
	if err != nil {
		return contract.CircleBrief{}, err
	}
	if !in.Auto {
		if in.Type == contract.TypeSmall {
			if owned >= s.settingInt(ctx, "circle.small_limit", 1) {
				return contract.CircleBrief{}, domain.ErrCircleLimit
			}
		} else {
			limit := s.settingInt(ctx, "circle.big_limit_vip", 5)
			if s.hasCap(ctx, userID, "member.svip") {
				limit = s.settingInt(ctx, "circle.big_limit_svip", 10)
			}
			if owned >= limit {
				return contract.CircleBrief{}, domain.ErrCircleLimit
			}
		}
	}
	c := infra.Circle{
		ID: int64(ids.New()), Name: in.Name, Intro: in.Intro, CoverFileID: in.CoverFileID,
		RegionCode: in.RegionCode, Industry: in.IndustryCodes, Type: in.Type,
		DurationDays: 0, OwnerUserID: userID, OrgID: in.OrgID, SourceRef: in.SourceRef,
	}
	c.EndAt = nil
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.CreateCircle(ctx, tx, c); err != nil {
			return err
		}
		return s.publish(ctx, tx, contract.NewCircleCreated(ids.New().String(), contract.CirclePayload{
			CircleID: c.ID, Name: c.Name, OwnerID: userID,
		}))
	})
	if err != nil {
		return contract.CircleBrief{}, err
	}
	return toBrief(c), nil
}

// CreateFromContent 活动/会议自动建圈：内容所有者、已展示、幂等；建圈后直接挂载内容。
func (s *Service) CreateFromContent(ctx context.Context, userID, itemID int64) (contract.CircleBrief, error) {
	if s.content == nil {
		return contract.CircleBrief{}, domain.ErrInvalidInput
	}
	it, err := s.content.Get(ctx, userID, itemID)
	if err != nil {
		return contract.CircleBrief{}, err
	}
	if it.OwnerRef.ID != userID {
		return contract.CircleBrief{}, domain.ErrNoPermission
	}
	if it.Kind != contentcontract.KindEvent && it.Kind != contentcontract.KindMeeting {
		return contract.CircleBrief{}, domain.ErrInvalidInput
	}
	if it.Status != contentcontract.StatusPublished && it.Status != contentcontract.StatusReviewing {
		return contract.CircleBrief{}, domain.ErrNotFound
	}
	sourceRef := "content." + it.Kind + ":" + itoa64(itemID)
	if old, err := s.repo.GetBySource(ctx, sourceRef); err == nil {
		return toBrief(old), nil
	} else if !errors.Is(err, infra.ErrNotFound) {
		return contract.CircleBrief{}, err
	}
	name := truncateRunes(it.Title, 64)
	if name == "" {
		name = "活动圈"
	}
	intro := "由活动「" + name + "」自动创建"
	if v, ok := it.Fields["intro"].(string); ok && strings.TrimSpace(v) != "" {
		intro = truncateRunes(v, 500)
	}
	cb, err := s.Create(ctx, userID, contract.CreateInput{
		Name: name, Intro: intro, CoverFileID: it.CoverFileID, RegionCode: it.RegionCode,
		IndustryCodes: it.TagSet.Industry, Type: contract.TypeBig, SourceRef: sourceRef, Auto: true,
	})
	if err != nil {
		// 并发下唯一索引冲突：回查已建圈子。
		if old, gerr := s.repo.GetBySource(ctx, sourceRef); gerr == nil {
			return toBrief(old), nil
		}
		return contract.CircleBrief{}, err
	}
	_, _, _ = s.Mount(ctx, cb.ID, userID, sourceRef) // 自动挂载；失败不阻断建圈
	return cb, nil
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// Brief 圈子摘要。
func (s *Service) Brief(ctx context.Context, circleID int64) (contract.CircleBrief, error) {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return contract.CircleBrief{}, err
	}
	return toBrief(c), nil
}

// RoleOf 我的角色（0 非成员 / 1 圈主 / 2 成员）。
func (s *Service) RoleOf(ctx context.Context, circleID, userID int64) (int16, error) {
	role, _, err := s.roleOf(ctx, circleID, userID)
	return role, err
}

// IsMember 是否圈成员。
func (s *Service) IsMember(ctx context.Context, circleID, userID int64) (bool, error) {
	return s.repo.IsMember(ctx, circleID, userID)
}

// ListMine 我加入/创建的圈子。
func (s *Service) ListMine(ctx context.Context, userID int64) ([]contract.CircleBrief, error) {
	rows, err := s.repo.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.CircleBrief, 0, len(rows))
	for _, c := range rows {
		b := toBrief(c)
		if c.OwnerUserID == userID {
			b.MyRole = 1
		} else if joined, err := s.repo.IsMember(ctx, c.ID, userID); err == nil && joined {
			b.MyRole = 2
		} else if st, found, err := s.repo.ApplicationStatus(ctx, c.ID, userID); err == nil && found && st == 1 {
			b.ApplyStatus = 1
		}
		out = append(out, b)
	}
	return out, nil
}

// Detail 圈详情（非成员仅见关于本圈由前端裁剪）。
func (s *Service) Detail(ctx context.Context, viewerID, circleID int64) (contract.CircleDetail, error) {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		if errors.Is(err, infra.ErrNotFound) {
			return contract.CircleDetail{}, domain.ErrNotFound
		}
		return contract.CircleDetail{}, err
	}
	// 封禁/归档：前台不可见（后台经专用列表查看）
	if c.Status == contract.CircleBanned || c.Status == contract.CircleArchived {
		return contract.CircleDetail{}, domain.ErrNotFound
	}
	role, joined, err := s.roleOf(ctx, circleID, viewerID)
	if err != nil {
		return contract.CircleDetail{}, err
	}
	apply, reason := contract.ApplyNone, ""
	if viewerID > 0 && !joined {
		if st, found, err := s.repo.ApplicationStatus(ctx, circleID, viewerID); err == nil && found {
			apply = contractApplyStatus(st)
			if st == 2 {
				apps, _ := s.repo.ListApplications(ctx, circleID, 2)
				for _, a := range apps {
					if a.ApplicantID == viewerID {
						reason = a.Reason
						break
					}
				}
			}
		}
	}
	return contract.CircleDetail{
		CircleBrief: toBrief(c), Intro: c.Intro, CoverFileID: c.CoverFileID, RegionCode: c.RegionCode,
		IndustryCodes: c.Industry, MyRole: role, Joined: joined,
		Recommendable: !time.Now().UTC().Before(c.RecommendableAt),
		ApplyStatus:   apply, ApplyReason: reason,
	}, nil
}

// Discover 圈子发现（公开；登录用户带加入/申请状态）。
func (s *Service) Discover(ctx context.Context, viewerID int64, f contract.DiscoverFilter) ([]contract.CircleDiscoverItem, string, error) {
	if f.Limit <= 0 || f.Limit > 50 {
		f.Limit = 20
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	rows, err := s.repo.ListDiscover(ctx, strings.TrimSpace(f.Q), strings.TrimSpace(f.Region), f.Type, f.Sort, f.Limit, f.Offset)
	if err != nil {
		return nil, "", err
	}
	out := make([]contract.CircleDiscoverItem, 0, len(rows))
	ownerIDs := make([]int64, 0, len(rows))
	for _, c := range rows {
		ownerIDs = append(ownerIDs, c.OwnerUserID)
	}
	ownerNames := s.DisplayNames(ctx, ownerIDs)
	for _, c := range rows {
		item := contract.CircleDiscoverItem{
			CircleBrief: toBrief(c), Intro: c.Intro, RegionCode: c.RegionCode, CreatedAt: c.CreatedAt,
		}
		item.OwnerName = ownerNames[c.OwnerUserID]
		if viewerID > 0 {
			if c.OwnerUserID == viewerID {
				item.Joined, item.ApplyStatus = true, contract.ApplyApproved
			} else if m, _ := s.repo.IsMember(ctx, c.ID, viewerID); m {
				item.Joined, item.ApplyStatus = true, contract.ApplyApproved
			} else if st, found, _ := s.repo.ApplicationStatus(ctx, c.ID, viewerID); found {
				item.ApplyStatus = contractApplyStatus(st)
			}
		}
		out = append(out, item)
	}
	next := ""
	if len(rows) == f.Limit {
		next = strconv.Itoa(f.Offset + f.Limit)
	}
	return out, next, nil
}

// MemberItems 成员展示列表（含圈主与昵称）。
func (s *Service) MemberItems(ctx context.Context, circleID, viewerID int64) ([]contract.CircleMember, error) {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return nil, err
	}
	if ok, err := s.isMemberOrOwner(ctx, circleID, viewerID); err != nil || !ok {
		return nil, domain.ErrNoPermission
	}
	rows, err := s.repo.ListMemberDetails(ctx, circleID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.CircleMember, 0, len(rows)+1)
	memberIDs := make([]int64, 0, len(rows)+1)
	memberIDs = append(memberIDs, c.OwnerUserID)
	for _, m := range rows {
		memberIDs = append(memberIDs, m.UserID)
	}
	memberNames := s.DisplayNames(ctx, memberIDs)
	seenOwner := false
	add := func(uid int64, role, via int16, at time.Time) {
		nick := memberNames[uid]
		out = append(out, contract.CircleMember{UserID: uid, Nickname: nick, Role: role, JoinedVia: via, JoinedAt: at})
		if uid == c.OwnerUserID {
			seenOwner = true
		}
	}
	add(c.OwnerUserID, 1, contract.ViaOrg, c.CreatedAt)
	for _, m := range rows {
		if m.UserID == c.OwnerUserID {
			if !seenOwner {
				add(m.UserID, 1, m.JoinedVia, m.JoinedAt)
			}
			continue
		}
		add(m.UserID, 2, m.JoinedVia, m.JoinedAt)
	}
	return out, nil
}

// ListFeeds 圈内动态（仅成员/圈主）。
func (s *Service) ListFeeds(ctx context.Context, circleID, viewerID int64, limit int) ([]contract.CircleFeed, error) {
	if ok, err := s.isMemberOrOwner(ctx, circleID, viewerID); err != nil || !ok {
		return nil, domain.ErrNoPermission
	}
	rows, err := s.repo.ListFeeds(ctx, circleID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contract.CircleFeed, 0, len(rows))
	authorIDs := make([]int64, 0, len(rows))
	for _, f := range rows {
		authorIDs = append(authorIDs, f.AuthorID)
	}
	authorNames := s.DisplayNames(ctx, authorIDs)
	for _, f := range rows {
		item := contract.CircleFeed{ID: f.ID, CircleID: f.CircleID, AuthorID: f.AuthorID, Text: f.Text,
			ImageFileIDs: f.ImageFileIDs, IsAnnouncement: f.IsAnnouncement, CreatedAt: f.CreatedAt}
		item.AuthorName = authorNames[f.AuthorID]
		out = append(out, item)
	}
	return out, nil
}

// DeleteFeed 圈主或作者删除圈内动态（软删除，保留审计记录）。
func (s *Service) DeleteFeed(ctx context.Context, circleID, feedID, userID int64) error {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return err
	}
	f, err := s.repo.GetFeed(ctx, feedID)
	if err != nil || f.CircleID != circleID {
		return domain.ErrNotFound
	}
	if c.OwnerUserID != userID && f.AuthorID != userID {
		return domain.ErrNoPermission
	}
	return s.repo.DeleteFeed(ctx, s.pool, feedID, circleID)
}

// ListApplications 圈主查看入圈申请。
func (s *Service) ListApplications(ctx context.Context, circleID, ownerID int64, status int16) ([]contract.CircleApplication, error) {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return nil, err
	}
	if c.OwnerUserID != ownerID {
		return nil, domain.ErrNoPermission
	}
	rawStatus := int16(-1)
	switch status {
	case contract.ApplyPending:
		rawStatus = 0
	case contract.ApplyApproved:
		rawStatus = 1
	case contract.ApplyRejected:
		rawStatus = 2
	}
	rows, err := s.repo.ListApplications(ctx, circleID, rawStatus)
	if err != nil {
		return nil, err
	}
	out := make([]contract.CircleApplication, 0, len(rows))
	applicantIDs := make([]int64, 0, len(rows))
	for _, a := range rows {
		applicantIDs = append(applicantIDs, a.ApplicantID)
	}
	applicantNames := s.DisplayNames(ctx, applicantIDs)
	for _, a := range rows {
		item := contract.CircleApplication{ID: a.ID, CircleID: a.CircleID, ApplicantID: a.ApplicantID,
			Status: contractApplyStatus(a.Status), Reason: a.Reason, CreatedAt: a.CreatedAt}
		item.Nickname = applicantNames[a.ApplicantID]
		out = append(out, item)
	}
	return out, nil
}

// DecideApplication 圈主通过/拒绝入圈申请。
func (s *Service) DecideApplication(ctx context.Context, circleID, ownerID, applicantID int64, approve bool, reason string) error {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return err
	}
	if c.OwnerUserID != ownerID {
		return domain.ErrNoPermission
	}
	if !approve && strings.TrimSpace(reason) == "" {
		return domain.ErrInvalidInput
	}
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		ok, err := s.repo.DecideApplication(ctx, tx, circleID, applicantID, ownerID, approve, reason)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrInvalidState
		}
		if !approve {
			return s.publish(ctx, tx, contract.NewJoinRejected(ids.New().String(), contract.ApplyPayload{
				CircleID: circleID, Name: c.Name, UserID: applicantID, OwnerID: ownerID, Reason: reason,
			}))
		}
		if _, err := s.repo.AddMember(ctx, tx, int64(ids.New()), circleID, applicantID, contract.ViaApply); err != nil {
			return err
		}
		if err := s.publish(ctx, tx, contract.NewMemberJoined(ids.New().String(), contract.MemberPayload{
			CircleID: circleID, CircleName: c.Name, OwnerID: c.OwnerUserID, UserID: applicantID, Via: contract.ViaApply,
		})); err != nil {
			return err
		}
		return s.publish(ctx, tx, contract.NewJoinApproved(ids.New().String(), contract.ApplyPayload{
			CircleID: circleID, Name: c.Name, UserID: applicantID, OwnerID: ownerID,
		}))
	})
	if err != nil {
		slog.Error("circle 审核入圈失败", "circle", circleID, "applicant", applicantID, "err", err)
	}
	return err
}

// Apply 申请加入（圈主审）。
func (s *Service) Apply(ctx context.Context, circleID, userID int64) error {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return err
	}
	if c.Status != contract.CircleActive {
		return domain.ErrEnded
	}
	if err := s.requireRealname(ctx, userID); err != nil {
		return err
	}
	if ok, err := s.isMemberOrOwner(ctx, circleID, userID); err != nil || ok {
		return err
	}
	if st, found, err := s.repo.ApplicationStatus(ctx, circleID, userID); err != nil {
		return err
	} else if found && st != 2 {
		return nil // 待审/已通过幂等
	}
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.UpsertApplication(ctx, tx, int64(ids.New()), circleID, userID); err != nil {
			return err
		}
		return s.publish(ctx, tx, contract.NewJoinApplied(ids.New().String(), contract.ApplyPayload{
			CircleID: circleID, Name: c.Name, UserID: userID, OwnerID: c.OwnerUserID,
		}))
	})
	return err
}

// ApproveApply 圈主通过申请（与 Apply 幂等结合使用）。
func (s *Service) ApproveApply(ctx context.Context, circleID, ownerID, applicantID int64) error {
	return s.DecideApplication(ctx, circleID, ownerID, applicantID, true, "")
}

// InviteCode 生成邀请码（=圈剩余存续期；可重置旧链作废；圈主与成员均可生成）。
func (s *Service) InviteCode(ctx context.Context, circleID, userID int64) (string, time.Time, error) {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return "", time.Time{}, err
	}
	if c.Status != contract.CircleActive {
		return "", time.Time{}, domain.ErrEnded
	}
	ok, err := s.isMemberOrOwner(ctx, circleID, userID)
	if err != nil {
		return "", time.Time{}, err
	}
	if !ok {
		return "", time.Time{}, domain.ErrNoPermission
	}
	// 常设圈长期有效；限期圈跟随结束时间，但至少给 7 天可用期，
	// 避免"圈主刚分享、码就过期"（分享后 30 秒报失效的根因）。
	expire := time.Now().UTC().AddDate(0, 0, 3650)
	if c.EndAt != nil && c.EndAt.After(time.Now().UTC().AddDate(0, 0, s.settingInt(ctx, "circle.invite_min_ttl_days", 7))) {
		expire = *c.EndAt
	}
	code := "I" + strings.ToUpper(strconv.FormatInt(int64(ids.New()), 36))
	if err := s.repo.InsertInvite(ctx, s.pool, int64(ids.New()), circleID, userID, code, expire); err != nil {
		return "", time.Time{}, err
	}
	return code, expire, nil
}

// JoinByInvite 凭邀请链接直接加入。
// 失效判定只看"邀请是否被重置"与"圈子是否仍在进行"：邀请码的 expire_at 仅作参考，
// 避免限期圈临近结束（甚至 end_at 刚过、状态还没被定时任务翻）时，
// 圈主刚分享出去的码立刻被判"邀请失效"。
func (s *Service) JoinByInvite(ctx context.Context, userID int64, code string) (contract.CircleBrief, error) {
	circleID, _, err := s.repo.GetInvite(ctx, code)
	if err != nil {
		return contract.CircleBrief{}, domain.ErrInviteInvalid
	}
	// V2.6：加入圈子不设门槛（注册即登录），但受单圈人数上限约束（小猫 10 / 大猫 50·200）
	c, err := s.repo.GetCircle(ctx, circleID)
	if err == nil {
		limit := s.settingInt(ctx, "circle.member_limit_small", 10)
		if c.Type == contract.TypeBig {
			limit = s.settingInt(ctx, "circle.member_limit_big_vip", 50)
			if s.hasCap(ctx, c.OwnerUserID, "member.svip") {
				limit = s.settingInt(ctx, "circle.member_limit_big_svip", 200)
			}
		}
		if n, _ := s.repo.CountMembers(ctx, circleID); n >= limit {
			return contract.CircleBrief{}, domain.ErrMemberLimit
		}
	}
	if err != nil {
		return contract.CircleBrief{}, err
	}
	if c.Status != contract.CircleActive {
		return contract.CircleBrief{}, domain.ErrEnded
	}
	if c.EndAt != nil && time.Now().UTC().After(*c.EndAt) {
		return contract.CircleBrief{}, domain.ErrEnded
	}
	if _, err := s.repo.AddMember(ctx, s.pool, int64(ids.New()), circleID, userID, contract.ViaInvite); err != nil {
		return contract.CircleBrief{}, err
	}
	_ = s.emitMemberJoined(ctx, c, userID, contract.ViaInvite)
	return toBrief(c), nil
}

// JoinFromContentSignup 报名即入圈：按活动/会议来源找到自动圈，成员幂等加入。
func (s *Service) JoinFromContentSignup(ctx context.Context, payload []byte) error {
	var p contentcontract.SignupPayload
	if err := json.Unmarshal(payload, &p); err != nil || p.ItemID == 0 || p.UserID == 0 {
		return nil
	}
	sourceRef := "content." + p.Kind + ":" + itoa64(p.ItemID)
	c, err := s.repo.GetBySource(ctx, sourceRef)
	if errors.Is(err, infra.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if c.Status != contract.CircleActive || c.OwnerUserID == p.UserID {
		return nil
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		changed, err := s.repo.AddMember(ctx, tx, int64(ids.New()), c.ID, p.UserID, contract.ViaEvent)
		if err != nil || !changed {
			return err
		}
		return s.publish(ctx, tx, contract.NewMemberJoined(ids.New().String(), contract.MemberPayload{
			CircleID: c.ID, CircleName: c.Name, OwnerID: c.OwnerUserID, UserID: p.UserID, Via: contract.ViaEvent,
		}))
	})
}

// Members 成员 ID 列表。
func (s *Service) Members(ctx context.Context, circleID int64) ([]int64, error) {
	return s.repo.ListMembers(ctx, circleID)
}

// Leave 成员本人退出圈子（圈主不能退出，只能解散或转让）。
func (s *Service) Leave(ctx context.Context, circleID, userID int64) error {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return err
	}
	if c.OwnerUserID == userID {
		return domain.ErrOwnerCannotLeave
	}
	if c.Status != contract.CircleActive {
		return domain.ErrEnded
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		ok, err := s.repo.RemoveMember(ctx, tx, circleID, userID)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrNotMember
		}
		return s.publish(ctx, tx, contract.NewMemberLeft(ids.New().String(), contract.MemberPayload{
			CircleID: circleID, CircleName: c.Name, OwnerID: c.OwnerUserID, UserID: userID, Reason: "left",
		}))
	})
}

// RemoveMember 圈主把成员移出圈子。
func (s *Service) RemoveMember(ctx context.Context, circleID, operatorID, targetID int64) error {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return err
	}
	if c.OwnerUserID != operatorID {
		return domain.ErrNoPermission
	}
	if targetID == 0 || targetID == c.OwnerUserID {
		return domain.ErrInvalidInput
	}
	if c.Status != contract.CircleActive {
		return domain.ErrEnded
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		ok, err := s.repo.RemoveMember(ctx, tx, circleID, targetID)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrNotMember
		}
		return s.publish(ctx, tx, contract.NewMemberLeft(ids.New().String(), contract.MemberPayload{
			CircleID: circleID, CircleName: c.Name, OwnerID: c.OwnerUserID, UserID: targetID, Reason: "removed",
		}))
	})
}

// Dissolve 圈主解散（永久删除，通知全员由事件消费方处理）。
func (s *Service) Dissolve(ctx context.Context, circleID, userID int64) error {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return err
	}
	if c.OwnerUserID != userID {
		return domain.ErrNoPermission
	}
	members, _ := s.repo.ListMembers(ctx, circleID)
	members = appendUnique(members, c.OwnerUserID)
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.SetStatus(ctx, tx, circleID, contract.CircleDissolved, true); err != nil {
			return err
		}
		for _, uid := range members {
			if err := s.publish(ctx, tx, contract.NewCircleDissolved(ids.New().String(), contract.CirclePayload{
				CircleID: circleID, Name: c.Name, UserID: uid,
			})); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// AdminDissolve 平台代操作解散（无圈主校验；审计由模块层写）。
func (s *Service) AdminDissolve(ctx context.Context, circleID int64) error {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return err
	}
	members, _ := s.repo.ListMembers(ctx, circleID)
	members = appendUnique(members, c.OwnerUserID)
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.SetStatus(ctx, tx, circleID, contract.CircleDissolved, true); err != nil {
			return err
		}
		for _, uid := range members {
			if err := s.publish(ctx, tx, contract.NewCircleDissolved(ids.New().String(), contract.CirclePayload{
				CircleID: circleID, Name: c.Name, UserID: uid,
			})); err != nil {
				return err
			}
		}
		return nil
	})
}

func appendUnique(ids []int64, id int64) []int64 {
	for _, v := range ids {
		if v == id {
			return ids
		}
	}
	return append(ids, id)
}

// ContentMounted 内容是否已挂载到该圈。
func (s *Service) ContentMounted(ctx context.Context, circleID int64, itemRef string) (bool, error) {
	return s.repo.IsMounted(ctx, circleID, itemRef)
}

// AdminSetStatus 平台批量封禁/归档/解封/恢复；返回变更前后状态（审计由模块层写）。
func (s *Service) AdminSetStatus(ctx context.Context, circleID int64, action string) (int16, int16, error) {
	var before, after int16
	var name string
	err := s.pool.InTx(ctx, func(tx db.Tx) error {
		var cur int16
		var prev *int16
		if err := tx.QueryRow(ctx, `SELECT status, prev_status, name FROM cir_circle WHERE id=$1 FOR UPDATE`, circleID).
			Scan(&cur, &prev, &name); err != nil {
			return domain.ErrNotFound
		}
		before = cur
		switch action {
		case "ban":
			if cur != contract.CircleActive && cur != contract.CircleEnded {
				return domain.ErrInvalidState
			}
			after = contract.CircleBanned
		case "archive":
			if cur != contract.CircleActive && cur != contract.CircleEnded {
				return domain.ErrInvalidState
			}
			after = contract.CircleArchived
		case "unban":
			if cur != contract.CircleBanned {
				return domain.ErrInvalidState
			}
			after = contract.CircleActive
			if prev != nil && *prev == contract.CircleEnded {
				after = contract.CircleEnded
			}
		case "restore":
			if cur != contract.CircleArchived {
				return domain.ErrInvalidState
			}
			after = contract.CircleActive
			if prev != nil && *prev == contract.CircleEnded {
				after = contract.CircleEnded
			}
		default:
			return domain.ErrInvalidState
		}
		keepPrev := action == "ban" || action == "archive"
		var prevArg any
		if keepPrev {
			prevArg = cur
		}
		if _, err := tx.Exec(ctx, `
			UPDATE cir_circle SET status=$2::smallint, prev_status=$3::smallint,
				archived_at=CASE WHEN $2::smallint=4 THEN now() ELSE archived_at END,
				updated_at=now(), version=version+1 WHERE id=$1`, circleID, after, prevArg); err != nil {
			return err
		}
		// 封禁/归档：从广场与搜索下架；解封/恢复：重新上架
		if after == contract.CircleBanned || after == contract.CircleArchived {
			return s.publish(ctx, tx, contract.NewCircleEnded(ids.New().String(), contract.CirclePayload{
				CircleID: circleID, Name: name,
			}))
		}
		return s.publish(ctx, tx, contract.NewCircleCreated(ids.New().String(), contract.CirclePayload{
			CircleID: circleID, Name: name,
		}))
	})
	return before, after, err
}

// CardContext 圈名片数据：校验成员/圈主并复用有效邀请码（无则新建）。
func (s *Service) CardContext(ctx context.Context, circleID, userID int64) (contract.CircleDetail, string, error) {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return contract.CircleDetail{}, "", err
	}
	if c.Status != contract.CircleActive {
		return contract.CircleDetail{}, "", domain.ErrEnded
	}
	ok, err := s.isMemberOrOwner(ctx, circleID, userID)
	if err != nil || !ok {
		return contract.CircleDetail{}, "", domain.ErrNoPermission
	}
	var code string
	err = s.pool.QueryRow(ctx, `
		SELECT code FROM cir_invite
		WHERE circle_id=$1 AND status=0 AND expire_at>now()
		ORDER BY created_at DESC LIMIT 1`, circleID).Scan(&code)
	if err != nil {
		code, _, err = s.InviteCode(ctx, circleID, userID)
		if err != nil {
			return contract.CircleDetail{}, "", err
		}
	}
	d, err := s.Detail(ctx, userID, circleID)
	if err != nil {
		return contract.CircleDetail{}, "", err
	}
	return d, code, nil
}

// ResetInvites 圈主重置邀请：旧链接/二维码立即失效（PRD §11.4）。
func (s *Service) ResetInvites(ctx context.Context, circleID, userID int64) (int64, error) {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return 0, err
	}
	if c.OwnerUserID != userID {
		return 0, domain.ErrNoPermission
	}
	if c.Status != contract.CircleActive {
		return 0, domain.ErrEnded
	}
	var n int64
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE cir_invite SET status=1 WHERE circle_id=$1 AND status=0`, circleID)
		if err != nil {
			return err
		}
		n = tag.RowsAffected()
		_, err = tx.Exec(ctx, `UPDATE cir_circle SET version=version+1, updated_at=now() WHERE id=$1`, circleID)
		return err
	})
	return n, err
}

// ConvertToPermanent 已结束转常设（圈主）。
func (s *Service) ConvertToPermanent(ctx context.Context, circleID, userID int64) error {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return err
	}
	if c.OwnerUserID != userID {
		return domain.ErrNoPermission
	}
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.ConvertPermanent(ctx, tx, circleID)
	})
	return err
}

// EndDue 到期转「已结束」（只读不删；SchedulerJob）。
func (s *Service) EndDue(ctx context.Context) error {
	idsDue, err := s.repo.ListDueCircles(ctx, 200)
	if err != nil {
		return err
	}
	for _, id := range idsDue {
		c, err := s.repo.GetCircle(ctx, id)
		if err != nil {
			continue
		}
		_ = s.pool.InTx(ctx, func(tx db.Tx) error {
			if err := s.repo.SetStatus(ctx, tx, id, contract.CircleEnded, false); err != nil {
				return err
			}
			return s.publish(ctx, tx, contract.NewCircleEnded(ids.New().String(), contract.CirclePayload{
				CircleID: id, Name: c.Name, OwnerID: c.OwnerUserID,
			}))
		})
	}
	return nil
}

// EndOwnedByUser 账号注销：其名下圈子自动转已结束，并通知全部成员。
func (s *Service) EndOwnedByUser(ctx context.Context, userID int64) error {
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM cir_circle WHERE owner_user_id=$1 AND status=0`, userID)
	if err != nil {
		return err
	}
	type c struct {
		id   int64
		name string
	}
	var list []c
	for rows.Next() {
		var x c
		if rows.Scan(&x.id, &x.name) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	for _, x := range list {
		_ = s.pool.InTx(ctx, func(tx db.Tx) error {
			if err := s.repo.SetStatus(ctx, tx, x.id, contract.CircleEnded, false); err != nil {
				return err
			}
			return s.publish(ctx, tx, contract.NewCircleEnded(ids.New().String(), contract.CirclePayload{
				CircleID: x.id, Name: x.name, OwnerID: userID,
			}))
		})
	}
	return nil
}

// ---- 圈内发布（§6）----

// PublishDemand 发布需求（每人每日跨圈合计 3 条；VIP 可选全平台）。
func (s *Service) PublishDemand(ctx context.Context, circleID, userID int64, in contract.DemandInput) (contract.Demand, error) {
	if err := domain.ValidateDemand(in.Title, in.Content); err != nil {
		return contract.Demand{}, err
	}
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return contract.Demand{}, err
	}
	if c.Status != contract.CircleActive {
		return contract.Demand{}, domain.ErrEnded
	}
	if ok, err := s.isMemberOrOwner(ctx, circleID, userID); err != nil || !ok {
		return contract.Demand{}, domain.ErrNoPermission
	}
	n, err := s.repo.CountUserPostsToday(ctx, userID)
	if err != nil {
		return contract.Demand{}, err
	}
	tier := quota.Tier(ctx, s.policy, userID)
	limit := quota.Limit(ctx, s.settings, "quota.circle_post.daily", tier, 3)
	if n >= int(limit) {
		return contract.Demand{}, domain.ErrPostQuota
	}
	if ok, _ := quota.Take(ctx, s.pool, "quota.circle_post.daily", tier, userID, limit); !ok {
		return contract.Demand{}, domain.ErrPostQuota
	}
	scope := in.Scope
	if scope != 2 {
		scope = 1
	} else if !s.hasCap(ctx, userID, "member.active") {
		scope = 1 // 非会员仅本圈
	}
	days := in.Days
	if days <= 0 {
		days = s.settingInt(ctx, "circle.demand_days", defaultDemandDays)
	}
	var enc []byte
	if in.ContactPhone != "" {
		if s.enc != nil {
			if v, err := s.enc.Encrypt([]byte(in.ContactPhone)); err == nil {
				enc = v
			}
		} else {
			enc = []byte(in.ContactPhone)
		}
	}
	d := infra.Demand{
		ID: int64(ids.New()), CircleID: circleID, AuthorID: userID, Title: in.Title, Content: in.Content,
		DemandType: in.DemandType, RegionCode: in.RegionCode, Industry: in.IndustryCodes,
		ExpireAt: time.Now().UTC().AddDate(0, 0, days), Scope: scope,
	}
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.CreateDemand(ctx, tx, d, enc); err != nil {
			return err
		}
		return s.publish(ctx, tx, contract.NewDemandPublished(ids.New().String(), contract.DemandPayload{
			CircleID: circleID, DemandID: d.ID, AuthorID: userID, Title: d.Title, Scope: scope,
		}))
	})
	if err != nil {
		return contract.Demand{}, err
	}
	out := toDemand(d)
	out.AuthorName = s.DisplayName(ctx, userID)
	if s.hasCap(ctx, userID, "member.active") {
		out.ContactPhone = in.ContactPhone
	}
	return out, nil
}

// ListDemands 需求列表（联系方式会员可见）。
func (s *Service) ListDemands(ctx context.Context, circleID, viewerID int64, limit int) ([]contract.Demand, error) {
	if ok, err := s.isMemberOrOwner(ctx, circleID, viewerID); err != nil || !ok {
		return nil, domain.ErrNoPermission
	}
	rows, err := s.repo.ListDemands(ctx, circleID, limit)
	if err != nil {
		return nil, err
	}
	member := s.hasCap(ctx, viewerID, "member.active")
	authorIDs := make([]int64, 0, len(rows))
	for _, d := range rows {
		authorIDs = append(authorIDs, d.AuthorID)
	}
	authorNames := s.DisplayNames(ctx, authorIDs)
	out := make([]contract.Demand, 0, len(rows))
	for _, d := range rows {
		cd := toDemand(d)
		cd.AuthorName = authorNames[d.AuthorID]
		if member && s.enc != nil {
			if enc, err := s.repoDemandContact(ctx, d.ID); err == nil && len(enc) > 0 {
				if plain, err := s.enc.Decrypt(enc); err == nil {
					cd.ContactPhone = string(plain)
				}
			}
		}
		out = append(out, cd)
	}
	return out, nil
}

// RenewDemand 一键续期 30 天（作者）。
func (s *Service) RenewDemand(ctx context.Context, demandID, userID int64) error {
	d, err := s.repo.GetDemand(ctx, demandID)
	if err != nil {
		return err
	}
	if d.AuthorID != userID {
		return domain.ErrNoPermission
	}
	return s.repo.RenewDemand(ctx, s.pool, demandID, time.Now().UTC().AddDate(0, 0, s.settingInt(ctx, "circle.demand_days", defaultDemandDays)))
}

// PublishFeed 圈内动态/公告（公告仅圈主、每圈每日 ≤3 条不占个人额度）。
func (s *Service) PublishFeed(ctx context.Context, circleID, userID int64, text string, imageFileIDs []int64, announcement bool) (int64, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, domain.ErrInvalidInput
	}
	if utf8.RuneCountInString(text) > feedMaxChars {
		return 0, domain.ErrFeedTooLong
	}
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return 0, err
	}
	if c.Status != contract.CircleActive {
		return 0, domain.ErrEnded
	}
	if announcement {
		if c.OwnerUserID != userID {
			return 0, domain.ErrNoPermission
		}
		n, err := s.repo.CountAnnounceToday(ctx, circleID)
		if err != nil {
			return 0, err
		}
		if n >= s.settingInt(ctx, "circle.announce_daily_max", announceDailyMax) {
			return 0, domain.ErrAnnounceQuota
		}
	} else {
		if ok, err := s.isMemberOrOwner(ctx, circleID, userID); err != nil || !ok {
			return 0, domain.ErrNoPermission
		}
		n, err := s.repo.CountUserPostsToday(ctx, userID)
		if err != nil {
			return 0, err
		}
		{
			tier := quota.Tier(ctx, s.policy, userID)
			limit := quota.Limit(ctx, s.settings, "quota.circle_post.daily", tier, 3)
			if n >= int(limit) {
				return 0, domain.ErrPostQuota
			}
			if ok, _ := quota.Take(ctx, s.pool, "quota.circle_post.daily", tier, userID, limit); !ok {
				return 0, domain.ErrPostQuota
			}
		}
	}
	imgs, _ := json.Marshal(imageFileIDs)
	id := int64(ids.New())
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.CreateFeed(ctx, tx, id, circleID, userID, text, imgs, announcement); err != nil {
			return err
		}
		members, err := s.repo.ListMembers(ctx, circleID)
		if err != nil {
			return err
		}
		title := truncateRunes(strings.TrimSpace(text), 80)
		for _, uid := range members {
			if uid == userID {
				continue
			}
			if err := s.publish(ctx, tx, contract.NewFeedPublished(ids.New().String(), contract.FeedPayload{
				CircleID: circleID, FeedID: id, AuthorID: userID, UserID: uid,
				CircleName: c.Name, Title: title, Announce: announcement,
			})); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return 0, err
	}
	return id, nil
}

// CirclesEndingSoon 窗口内结束的圈子（通知模块扫描；只读投影）。
func (s *Service) CirclesEndingSoon(ctx context.Context, within time.Duration, limit int) ([]contract.ExpiringCircle, error) {
	rows, err := s.repo.CirclesEndingSoon(ctx, within, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contract.ExpiringCircle, 0, len(rows))
	for _, r := range rows {
		out = append(out, contract.ExpiringCircle{ID: r.ID, Name: r.Name, OwnerID: r.OwnerID, EndAt: r.EndAt})
	}
	return out, nil
}

// DemandsExpiringSoon 窗口内过期的需求（通知模块扫描；只读投影）。
func (s *Service) DemandsExpiringSoon(ctx context.Context, within time.Duration, limit int) ([]contract.ExpiringDemand, error) {
	rows, err := s.repo.DemandsExpiringSoon(ctx, within, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contract.ExpiringDemand, 0, len(rows))
	for _, r := range rows {
		out = append(out, contract.ExpiringDemand{ID: r.ID, AuthorID: r.AuthorID, Title: r.Title, ExpireAt: r.ExpireAt})
	}
	return out, nil
}

// ExpireDemands 需求到期沉底标「已过期」（SchedulerJob）。
func (s *Service) ExpireDemands(ctx context.Context) error {
	idsDue, err := s.repo.ExpireDueDemands(ctx, 200)
	if err != nil {
		return err
	}
	for _, id := range idsDue {
		d, err := s.repo.GetDemand(ctx, id)
		if err != nil {
			continue
		}
		_ = s.pool.InTx(ctx, func(tx db.Tx) error {
			return s.publish(ctx, tx, contract.NewDemandExpired(ids.New().String(), contract.DemandPayload{
				CircleID: d.CircleID, DemandID: d.ID, AuthorID: d.AuthorID, Title: d.Title,
			}))
		})
	}
	return nil
}

// ---- 内部 ----

func (s *Service) roleOf(ctx context.Context, circleID, userID int64) (role int16, joined bool, err error) {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return 0, false, err
	}
	if c.OwnerUserID == userID {
		return 1, true, nil
	}
	m, err := s.repo.IsMember(ctx, circleID, userID)
	if err != nil {
		return 0, false, err
	}
	if m {
		return 2, true, nil
	}
	return 0, false, nil
}

func (s *Service) isMemberOrOwner(ctx context.Context, circleID, userID int64) (bool, error) {
	role, joined, err := s.roleOf(ctx, circleID, userID)
	if err != nil {
		return false, err
	}
	return joined && role > 0, nil
}

func (s *Service) requireRealname(ctx context.Context, userID int64) error {
	if s.policy == nil {
		return nil
	}
	ok, err := s.policy.Has(ctx, s.policy.NewActor(userID, 1), "realname")
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotRealname
	}
	return nil
}

func (s *Service) hasCap(ctx context.Context, userID int64, cap string) bool {
	if s.policy == nil {
		return false
	}
	ok, err := s.policy.Has(ctx, s.policy.NewActor(userID, 1), cap)
	return err == nil && ok
}

// emitMemberJoined 通知圈主"有新成员加入"（不再发给新成员本人，也不涉及任何审核）。
func (s *Service) emitMemberJoined(ctx context.Context, c infra.Circle, userID int64, via int16) error {
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.publish(ctx, tx, contract.NewMemberJoined(ids.New().String(), contract.MemberPayload{
			CircleID: c.ID, CircleName: c.Name, OwnerID: c.OwnerUserID, UserID: userID, Via: via,
		}))
	})
}

func (s *Service) publish(ctx context.Context, tx db.Tx, e eventbus.Event) error {
	if s.bus == nil {
		return nil
	}
	return s.bus.Publish(ctx, tx, e)
}

// repoDemandContact 读取需求联系方式密文（会员可见）。
func (s *Service) repoDemandContact(ctx context.Context, demandID int64) ([]byte, error) {
	var enc []byte
	err := s.pool.QueryRow(ctx, `SELECT contact_phone_enc FROM cir_demand WHERE id=$1`, demandID).Scan(&enc)
	return enc, err
}

func contractApplyStatus(st int16) int16 {
	switch st {
	case 0:
		return contract.ApplyPending
	case 1:
		return contract.ApplyApproved
	case 2:
		return contract.ApplyRejected
	default:
		return contract.ApplyNone
	}
}

func toBrief(c infra.Circle) contract.CircleBrief {
	return contract.CircleBrief{ID: c.ID, Name: c.Name, Type: c.Type, Status: c.Status,
		OwnerUserID: c.OwnerUserID, MemberCount: c.MemberCount, EndAt: c.EndAt}
}

func toDemand(d infra.Demand) contract.Demand {
	return contract.Demand{ID: d.ID, CircleID: d.CircleID, AuthorID: d.AuthorID, Title: d.Title,
		Content: d.Content, DemandType: d.DemandType, RegionCode: d.RegionCode, IndustryCodes: d.Industry,
		ExpireAt: d.ExpireAt, Scope: d.Scope, Status: d.Status, CreatedAt: d.CreatedAt}
}

// ---- 挂载与到猫立方里办（§6.6/6.7）----

// mountLimit 单圈挂载上限（默认 50，可由 settings 覆盖后传入）。
const mountLimit = 50

// Mount 挂载：本人项目/产品直接挂载；他人内容申请挂载（需对方确认，approval_status=0）。
func (s *Service) Mount(ctx context.Context, circleID, userID int64, itemRef string) (contract.Mount, bool, error) {
	c, err := s.repo.GetCircle(ctx, circleID)
	if err != nil {
		return contract.Mount{}, false, err
	}
	if c.Status != contract.CircleActive {
		return contract.Mount{}, false, domain.ErrEnded
	}
	if c.Type == contract.TypeSmall {
		return contract.Mount{}, false, domain.ErrSmallNoMount
	}
	if ok, err := s.isMemberOrOwner(ctx, circleID, userID); err != nil || !ok {
		return contract.Mount{}, false, domain.ErrNoPermission
	}
	ownerID, err := s.itemOwner(ctx, itemRef)
	if err != nil {
		return contract.Mount{}, false, domain.ErrInvalidInput
	}
	// 同一内容在同一圈只允许一条有效/待确认记录；重复申请按幂等返回已有记录。
	var existingID int64
	_ = s.pool.QueryRow(ctx,
		`SELECT id FROM cir_mount WHERE circle_id=$1 AND item_ref=$2 AND status=0 AND approval_status<>2 ORDER BY created_at DESC LIMIT 1`,
		circleID, itemRef).Scan(&existingID)
	if existingID != 0 {
		existing, err := s.repo.GetMount(ctx, existingID)
		if err != nil {
			return contract.Mount{}, false, err
		}
		return toMount(existing), existing.ApprovalStatus == 1, nil
	}
	n, err := s.repo.CountMounts(ctx, circleID)
	if err != nil {
		return contract.Mount{}, false, err
	}
	if n >= s.settingInt(ctx, "circle.mount_limit", mountLimit) {
		return contract.Mount{}, false, domain.ErrMountLimit
	}
	// 本人内容直接挂载；他人内容生成待确认申请，由内容所有者决定。
	mountType := int16(1)
	approval := int16(1)
	direct := true
	if ownerID != userID {
		mountType = 2
		approval = 0
		direct = false
	}
	m := infra.Mount{ID: int64(ids.New()), CircleID: circleID, ItemRef: itemRef,
		MountedBy: userID, MountType: mountType, ApprovalStatus: approval}
	if err := s.repo.CreateMount(ctx, s.pool, m.ID, circleID, itemRef, userID, mountType, approval); err != nil {
		return contract.Mount{}, false, err
	}
	return toMount(m), direct, nil
}

// ListMounts 圈内挂载列表。
func (s *Service) ListMounts(ctx context.Context, circleID, viewerID int64) ([]contract.Mount, error) {
	if ok, err := s.isMemberOrOwner(ctx, circleID, viewerID); err != nil || !ok {
		return nil, domain.ErrNoPermission
	}
	rows, err := s.repo.ListMounts(ctx, circleID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Mount, 0, len(rows))
	for _, m := range rows {
		cm := toMount(m)
		// 列表展示：解析内容标题/类型/时间地点；失败时保留 item_ref，页面仍可跳转。
		if s.content != nil {
			if id, err := itemIDFromRef(m.ItemRef); err == nil {
				if it, err := s.content.Get(ctx, viewerID, id); err == nil {
					cm.Title = it.Title
					cm.Kind = it.Kind
					if v, ok := it.Fields["start_at"].(string); ok {
						cm.StartAt = v
					}
					if v, ok := it.Fields["location"].(string); ok {
						cm.Location = v
					}
					cm.CanDecide = m.ApprovalStatus == 0 && it.OwnerRef.ID == viewerID
				}
			}
		}
		out = append(out, cm)
	}
	return out, nil
}

// ListMyMounts 当前用户在某内容上的有效挂载（用于详情页展示与取消）。
func (s *Service) ListMyMounts(ctx context.Context, itemRef string, userID int64) ([]contract.Mount, error) {
	rows, err := s.repo.ListMyMounts(ctx, itemRef, userID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Mount, 0, len(rows))
	for _, r := range rows {
		cm := toMount(r.Mount)
		cm.CircleName = r.CircleName
		cm.CanWithdraw = true
		out = append(out, cm)
	}
	return out, nil
}

// WithdrawMount 取消本人挂载。
func (s *Service) WithdrawMount(ctx context.Context, mountID, userID int64) error {
	m, err := s.repo.GetMount(ctx, mountID)
	if err != nil {
		return err
	}
	if m.MountedBy != userID || m.Status != 0 || m.ApprovalStatus == 2 {
		return domain.ErrNoPermission
	}
	ok, err := s.repo.WithdrawMount(ctx, mountID, userID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return nil
}

// ListAppliedMounts 我发起的挂载申请（跨内容）。
func (s *Service) ListAppliedMounts(ctx context.Context, userID int64) ([]contract.Mount, error) {
	rows, err := s.repo.ListAppliedMounts(ctx, userID, 100)
	if err != nil {
		return nil, err
	}
	s.fillMountTitles(ctx, rows)
	out := make([]contract.Mount, 0, len(rows))
	for _, r := range rows {
		cm := toMount(r.Mount)
		cm.CircleName = r.CircleName
		cm.Title = r.Title
		cm.Kind = r.Kind
		cm.CanWithdraw = r.Status == 0 && r.ApprovalStatus != 2
		out = append(out, cm)
	}
	return out, nil
}

// ListPendingMounts 内容所有者跨圈查看待确认挂载（不要求其为圈成员）。
// 所有者过滤在补全内容摘要后进行（Brief.OwnerID），不再跨模块 JOIN 内容表。
func (s *Service) ListPendingMounts(ctx context.Context, ownerID int64) ([]contract.Mount, error) {
	rows, err := s.repo.ListPendingMounts(ctx, 400)
	if err != nil {
		return nil, err
	}
	briefs := s.mountBriefs(ctx, rows)
	out := make([]contract.Mount, 0, len(rows))
	for _, r := range rows {
		b, ok := briefs[contentIDOfRef(r.ItemRef)]
		if !ok || b.OwnerID != ownerID {
			continue
		}
		cm := toMount(r.Mount)
		cm.CircleName = r.CircleName
		cm.Title = b.Title
		cm.Kind = b.Kind
		cm.CanDecide = true
		out = append(out, cm)
		if len(out) >= 100 {
			break
		}
	}
	return out, nil
}

// mountBriefs 批量取挂载内容摘要（content.Briefs）；content 不可用时返回空 map。
func (s *Service) mountBriefs(ctx context.Context, rows []infra.PendingMount) map[int64]contentcontract.Brief {
	empty := map[int64]contentcontract.Brief{}
	if s.content == nil || len(rows) == 0 {
		return empty
	}
	ids := make([]int64, 0, len(rows))
	seen := make(map[int64]bool, len(rows))
	for _, r := range rows {
		id := contentIDOfRef(r.ItemRef)
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return empty
	}
	briefs, err := s.content.Briefs(ctx, ids)
	if err != nil {
		return empty
	}
	return briefs
}

// fillMountTitles 给挂载行补内容标题与类型。
func (s *Service) fillMountTitles(ctx context.Context, rows []infra.PendingMount) {
	briefs := s.mountBriefs(ctx, rows)
	for i := range rows {
		if b, ok := briefs[contentIDOfRef(rows[i].ItemRef)]; ok {
			rows[i].Title = b.Title
			rows[i].Kind = b.Kind
		}
	}
}

// contentIDOfRef 从 item_ref（形如 content.project:123）取内容 ID。
func contentIDOfRef(ref string) int64 {
	sep := strings.LastIndex(ref, ":")
	if sep < 0 {
		return 0
	}
	id, err := strconv.ParseInt(ref[sep+1:], 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// DecideMount 内容所有者确认/拒绝他人的挂载申请。
func (s *Service) DecideMount(ctx context.Context, mountID, userID int64, approve bool) error {
	m, err := s.repo.GetMount(ctx, mountID)
	if err != nil {
		return err
	}
	if m.ApprovalStatus != 0 {
		return domain.ErrNoPermission
	}
	ownerID, err := s.itemOwner(ctx, m.ItemRef)
	if err != nil || ownerID != userID {
		return domain.ErrNoPermission
	}
	return s.repo.SetMountApproval(ctx, s.pool, mountID, approve)
}

// ToCube 「到猫立方里办」：四前提校验（来自本圈 / 需多方协作 / 已加入立方 / 有建项目权限），
// 全满足才调 cube.CreateProjectFromRef（只带标题+正文+来源引用）。
func (s *Service) ToCube(ctx context.Context, circleID, demandID, cubeID, userID int64) (int64, error) {
	d, err := s.repo.GetDemand(ctx, demandID)
	if err != nil {
		return 0, err
	}
	if d.CircleID != circleID { // 前提1：来自本圈
		return 0, domain.ErrInvalidInput
	}
	if s.cube == nil {
		return 0, domain.ErrInvalidInput
	}
	role, err := s.cube.RoleOf(ctx, cubeID, userID) // 前提3/4：已加入立方且有建项目权限
	if err != nil {
		return 0, err
	}
	if role != 1 && role != 2 { // 1猫王/2猫蜜
		return 0, domain.ErrNoPermission
	}
	sourceRef := "circle.demand:" + itoa64(demandID)
	projectID, err := s.cube.CreateProjectFromRef(ctx, cubeID, userID, sourceRef, d.Title, d.Content)
	if err != nil {
		return 0, err
	}
	_ = s.repo.MarkDemandTransferred(ctx, demandID, sourceRef)
	return projectID, nil
}

// projectCreatedPayload 订阅 cube.ProjectCreated 回写「已转入猫立方办」。
type projectCreatedPayload struct {
	CubeID    int64  `json:"cube_id,string"`
	ProjectID int64  `json:"project_id,string"`
	Name      string `json:"name"`
	SourceRef string `json:"source_ref"`
}

// HandleCubeProjectCreated 订阅 cube.ProjectCreated：来源圈条目回写状态。
func (s *Service) HandleCubeProjectCreated(ctx context.Context, payload []byte) error {
	var p projectCreatedPayload
	if err := json.Unmarshal(payload, &p); err != nil || p.SourceRef == "" {
		return nil
	}
	parts := strings.SplitN(p.SourceRef, ":", 2)
	if len(parts) != 2 || parts[0] != "circle.demand" {
		return nil
	}
	demandID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil
	}
	return s.repo.MarkDemandTransferred(ctx, demandID, p.SourceRef)
}

func itemIDFromRef(itemRef string) (int64, error) {
	parts := strings.SplitN(itemRef, ":", 2)
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "content.") {
		return 0, domain.ErrInvalidInput
	}
	return strconv.ParseInt(parts[1], 10, 64)
}

// itemOwner 解析被挂载内容归属人（仅 content.* 支持）。
func (s *Service) itemOwner(ctx context.Context, itemRef string) (int64, error) {
	if s.content == nil {
		return 0, domain.ErrInvalidInput
	}
	id, err := itemIDFromRef(itemRef)
	if err != nil {
		return 0, domain.ErrInvalidInput
	}
	it, err := s.content.Get(ctx, 0, id)
	if err != nil {
		return 0, err
	}
	return it.OwnerRef.ID, nil
}

// ---- 审核对象提供者（circle.demand）----

// ReviewText 审核素材（需求标题+正文）。
func (s *Service) ReviewText(ctx context.Context, demandID int64) (string, []string, error) {
	d, err := s.repo.GetDemand(ctx, demandID)
	if err != nil {
		return "", nil, err
	}
	return d.Title + "\n" + d.Content, nil, nil
}

// DemandOwner 需求归属人。
func (s *Service) DemandOwner(ctx context.Context, demandID int64) (int64, error) {
	d, err := s.repo.GetDemand(ctx, demandID)
	if err != nil {
		return 0, err
	}
	return d.AuthorID, nil
}

func toMount(m infra.Mount) contract.Mount {
	return contract.Mount{ID: m.ID, CircleID: m.CircleID, ItemRef: m.ItemRef, MountedBy: m.MountedBy,
		MountType: m.MountType, ApprovalStatus: m.ApprovalStatus, Status: m.Status, CreatedAt: m.CreatedAt}
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }
