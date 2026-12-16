// Package bff 只读聚合层：组合各模块 contract（不 import 模块根包），
// 为小程序提供首屏单次聚合（feed）与详情页聚合（detail）。
package bff

import (
	"catcube/internal/kernel/authctx"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"catcube/internal/kernel/adminauth"
	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/netutil"
	"catcube/internal/kernel/obs"
	"catcube/internal/kernel/pagination"
	"catcube/internal/kernel/rbac"
	"catcube/internal/kernel/settings"
	circlecontract "catcube/internal/modules/circle/contract"
	contentcontract "catcube/internal/modules/content/contract"
	cubecontract "catcube/internal/modules/cube/contract"
	discoverycontract "catcube/internal/modules/discovery/contract"
	idcontract "catcube/internal/modules/identity/contract"
	membershipcontract "catcube/internal/modules/membership/contract"
	msgcontract "catcube/internal/modules/msg/contract"
	profilecontract "catcube/internal/modules/profile/contract"
	socialcontract "catcube/internal/modules/social/contract"
	trustcontract "catcube/internal/modules/trust/contract"
	verifycontract "catcube/internal/modules/verify/contract"
	"catcube/internal/ports"
	"catcube/internal/shared/entityref"
)

// Deps 聚合依赖（全部为模块 contract）。
type Deps struct {
	Identity   idcontract.Facade
	Discovery  discoverycontract.Facade
	Profile    profilecontract.Facade
	Social     socialcontract.Facade
	Msg        msgcontract.Facade
	Trust      trustcontract.Facade
	Verify     verifycontract.Facade
	Membership membershipcontract.Facade
	Content    contentcontract.Facade
	Cube       cubecontract.Facade
	Circle     circlecontract.Facade
	RBAC       *rbac.Store
	// Cache 首屏聚合短 TTL 缓存（可空 = 不缓存）
	Cache ports.Cache
	// ContactDailyLimit 单用户每日联系方式查看上限（0=不限）；防批量抓取（p6 §1.5）
	ContactDailyLimit int
	Audit             *audit.Recorder
	// Settings 后台配置（后台聚合路由复用 admin.security.* 策略：IP 白名单/短信二次验证）
	Settings *settings.Registry
}

// Aggregator 只读聚合器。
type Aggregator struct{ deps Deps }

func New(deps Deps) *Aggregator { return &Aggregator{deps: deps} }

// Register 注册聚合路由（bff 不属于依赖阶梯，直接挂 mux）。
func (a *Aggregator) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/mp/v1/feed", a.optionalAuth(a.handleFeed))
	mux.HandleFunc("GET /api/mp/v1/feed/home", a.optionalAuth(a.handleHomeFeed))
	mux.HandleFunc("POST /api/mp/v1/feed/refresh", a.optionalAuth(a.handleFeed))
	mux.HandleFunc("GET /api/mp/v1/search", a.optionalAuth(a.handleSearch))
	// 详情页游客可看（浏览/搜索/详情=游客可），登录态可选：已登录回关注/会员态，未登录 uid=0。
	mux.HandleFunc("GET /api/mp/v1/aggregate/detail", a.optionalAuth(a.handleDetail))
	mux.HandleFunc("GET /api/mp/v1/objects/detail", a.optionalAuth(a.handleObjectDetail))
	mux.HandleFunc("GET /api/mp/v1/objects", a.optionalAuth(a.handleObjects))
	// 联系方式揭示：会员权益（手机号），非会员 120007 由前端引导开通。
	mux.HandleFunc("GET /api/mp/v1/aggregate/contact", a.auth(a.handleContact))
	// 猫立方首页聚合（立方列表+待办数+未读单次返回）
	mux.HandleFunc("GET /api/mp/v1/aggregate/cube-home", a.auth(a.handleCubeHome))
	// 圈详情聚合（非成员裁剪视图：圈信息+成员数+圈主+加入状态）
	mux.HandleFunc("GET /api/mp/v1/aggregate/circle-detail", a.optionalAuth(a.handleCircleDetail))
	// 用户 360（后台治理，只读聚合；p4 §4.1）
	mux.HandleFunc("GET /api/admin/v1/users/{id}/360", a.adminAuthPerm(rbac.PermUserRead, a.handleUser360))
	// 用户检索筛选（p4 §4.2：昵称/手机号盲精确/状态/实名/会员等级/注册时间）
	mux.HandleFunc("GET /api/admin/v1/governance/users", a.adminAuthPerm(rbac.PermUserRead, a.handleGovernanceUsers))
	// 运营管理 → 组织管理（六类主体聚合）
	mux.HandleFunc("GET /api/admin/v1/orgs", a.adminAuthPerm(rbac.PermOrgManage, a.handleAdminOrgs))
	mux.HandleFunc("GET /api/admin/v1/orgs/{id}", a.adminAuthPerm(rbac.PermOrgManage, a.handleAdminOrgDetail))
}

// CubeHomeData 猫立方首页聚合。
type CubeHomeData struct {
	Cubes     []cubecontract.CubeBrief `json:"cubes"`
	TodoCount int                      `json:"todo_count"`
	Unread    int                      `json:"unread"`
}

// handleCubeHome 猫立方首页：立方列表 + 待办数 + 未读（单次聚合）。
func (a *Aggregator) handleCubeHome(w http.ResponseWriter, req *http.Request) {
	uid := userIDFrom(req.Context())
	if a.deps.Cache != nil {
		if raw, ok, err := a.deps.Cache.Get(req.Context(), cubeHomeCacheKey(uid)); err == nil && ok {
			var cached CubeHomeData
			if json.Unmarshal(raw, &cached) == nil {
				writeData(w, cached)
				return
			}
		}
	}
	cubes, err := a.deps.Cube.ListMine(req.Context(), uid)
	if err != nil {
		writeErrCode(w, http.StatusInternalServerError, 9, "服务错误")
		return
	}
	// 待办数：一次分组聚合，替代"逐立方拉全量任务再计数"（立方多、任务多时是 N+1 + 大结果集）
	todo := 0
	if len(cubes) > 0 {
		ids := make([]int64, 0, len(cubes))
		for _, c := range cubes {
			ids = append(ids, c.ID)
		}
		if counts, err := a.deps.Cube.TaskCounts(req.Context(), ids); err == nil {
			for _, n := range counts {
				todo += n
			}
		}
	}
	// 未读：单次聚合，替代拉全部会话再累加
	unread := 0
	if n, err := a.deps.Msg.UnreadTotal(req.Context(), uid); err == nil {
		unread = n
	}
	data := CubeHomeData{Cubes: cubes, TodoCount: todo, Unread: unread}
	if a.deps.Cache != nil {
		if raw, err := json.Marshal(data); err == nil {
			_ = a.deps.Cache.Set(req.Context(), cubeHomeCacheKey(uid), raw, 15*time.Second)
		}
	}
	writeData(w, data)
}

// CircleDetailData 圈详情聚合（非成员裁剪）。
type CircleDetailData struct {
	Circle      circlecontract.CircleDetail `json:"circle"`
	Owner       *profilecontract.Card       `json:"owner,omitempty"`
	MemberCount int                         `json:"member_count"`
	Joined      bool                        `json:"joined"`
}

func cubeHomeCacheKey(uid int64) string {
	return "bff:cube-home:" + strconv.FormatInt(uid, 10)
}

// handleCircleDetail 圈详情聚合：圈信息 + 圈主名片 + 成员数 + 加入状态。
func (a *Aggregator) handleCircleDetail(w http.ResponseWriter, req *http.Request) {
	idStr := strings.TrimPrefix(req.URL.Query().Get("ref"), "circle:")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeErr(w, 1, "参数错误")
		return
	}
	uid := userIDFrom(req.Context())
	d, err := a.deps.Circle.Detail(req.Context(), uid, id)
	if err != nil {
		writeErrCode(w, http.StatusNotFound, 140001, "圈子不存在或不可见")
		return
	}
	out := CircleDetailData{Circle: d, MemberCount: d.MemberCount, Joined: d.Joined}
	// 非成员裁剪：仅「关于本圈」+加入状态，不返回动态/需求/成员明细
	if card, err := a.deps.Profile.CardOf(req.Context(), d.OwnerUserID); err == nil {
		if uid == 0 {
			card = guestCard(card)
		}
		out.Owner = &card
	}
	writeData(w, out)
}

// HomeFeedData 广场首屏：为你推荐 + 最新发布 + 画像进度 + 未读。
type HomeFeedData struct {
	Recommended     []discoverycontract.Card   `json:"recommended"`
	Latest          []discoverycontract.Card   `json:"latest"`
	NextOffset      int                        `json:"next_offset"`
	ProfileProgress profilecontract.Completion `json:"profile_progress"`
	Unread          UnreadData                 `json:"unread"`
}

// enrichCardOwners 为列表卡片补全发布人信息与封面。
// 两段式批量查询（内容投影一次 + 名片一次），替代原先"每条内容一次 Get、每个作者一次 CardOf"
// 的串行 N+1（50 条列表最多约 80 次往返）。
func (a *Aggregator) enrichCardOwners(ctx context.Context, cards []discoverycontract.Card) {
	type fill struct {
		idx       int
		ownerID   int64
		contentID int64
		meta      contentcontract.CardMeta
	}
	fills := make([]fill, 0, len(cards))
	itemIDs := make([]int64, 0, len(cards))
	for i := range cards {
		if cards[i].Type != "user" && cards[i].Type != "org" && !strings.HasPrefix(cards[i].Type, "content.") {
			continue
		}
		sep := strings.LastIndex(cards[i].Ref, ":")
		if sep < 0 {
			continue
		}
		id, err := strconv.ParseInt(cards[i].Ref[sep+1:], 10, 64)
		if err != nil || id == 0 {
			continue
		}
		if strings.HasPrefix(cards[i].Type, "content.") {
			fills = append(fills, fill{idx: i, contentID: id})
			itemIDs = append(itemIDs, id)
			continue
		}
		fills = append(fills, fill{idx: i, ownerID: id})
	}
	if len(fills) == 0 {
		return
	}

	// 1) 内容投影：一次查询取回发布人与封面；取不到的卡片按旧行为跳过
	if len(itemIDs) > 0 {
		metas, err := a.deps.Content.CardMetasOf(ctx, itemIDs)
		if err != nil {
			metas = map[int64]contentcontract.CardMeta{}
		}
		kept := fills[:0]
		for _, f := range fills {
			if f.contentID == 0 {
				kept = append(kept, f)
				continue
			}
			meta, ok := metas[f.contentID]
			if !ok || meta.OwnerID == 0 {
				continue
			}
			f.meta = meta
			f.ownerID = meta.OwnerID
			kept = append(kept, f)
		}
		fills = kept
	}

	// 2) 名片：按去重后的发布人批量查询
	ownerIDs := make([]int64, 0, len(fills))
	seen := make(map[int64]bool, len(fills))
	for _, f := range fills {
		if f.ownerID == 0 || seen[f.ownerID] {
			continue
		}
		seen[f.ownerID] = true
		ownerIDs = append(ownerIDs, f.ownerID)
	}
	profiles := map[int64]profilecontract.Card{}
	if len(ownerIDs) > 0 {
		if m, err := a.deps.Profile.CardsOfMany(ctx, ownerIDs); err == nil {
			profiles = m
		}
	}
	personalOrgs := map[int64][]verifycontract.PersonalOrgEntry{}
	if len(ownerIDs) > 0 && a.deps.Verify != nil {
		if m, err := a.deps.Verify.PersonalOrgsOfMany(ctx, ownerIDs); err == nil {
			personalOrgs = m
		}
	}

	// 3) 回填（名片缺失时用零值，与旧实现一致）
	for _, f := range fills {
		if f.contentID != 0 {
			cover := ""
			if f.meta.CoverFileID != 0 {
				cover = strconv.FormatInt(f.meta.CoverFileID, 10)
			}
			cards[f.idx].Cover = cover
			if cover != "" {
				cards[f.idx].Images = []string{cover}
			} else {
				cards[f.idx].Images = nil
			}
		}
		p := profiles[f.ownerID]
		cards[f.idx].OwnerName = p.Name
		cards[f.idx].OwnerID = strconv.FormatInt(f.ownerID, 10)
		cards[f.idx].Visibility = p.VisibilitySettings
		// 名片主体卡片的展示字段以名片当前设置为准（供需/行业开关已由 profile.Public 过滤）
		if cards[f.idx].Type == "user" || cards[f.idx].Type == "org" {
			cards[f.idx].Region = p.RegionCode
			cards[f.idx].Industry = p.IndustryCodes
			cards[f.idx].Need = p.NeedCodes
			cards[f.idx].Offer = p.OfferCodes
		}
		if p.IdentityType == 1 {
			// 个人组织信息受「展示认证项」开关控制；关闭时名片/广场不展示组织与职务
			showCert := true
			if v, ok := p.VisibilitySettings["realname"]; ok {
				showCert = v
			}
			if showCert {
				orgs := publicOwnerOrgs(personalOrgs[f.ownerID])
				cards[f.idx].OwnerOrgs = orgs
				if len(orgs) > 0 {
					cards[f.idx].OwnerOrg = orgs[0].OrgName
					cards[f.idx].OwnerSub = strings.Trim(strings.Join([]string{orgs[0].OrgName, orgs[0].Position}, " · "), " · ")
				} else {
					cards[f.idx].OwnerOrg = p.Name
					cards[f.idx].OwnerSub = ""
				}
			} else {
				cards[f.idx].OwnerOrgs = nil
				cards[f.idx].OwnerOrg = p.Name
				cards[f.idx].OwnerSub = ""
			}
			cards[f.idx].OwnerExtra = ""
			cards[f.idx].OwnerAssociation = ""
			cards[f.idx].OwnerIdentity = ""
		} else {
			cards[f.idx].OwnerOrg = p.Company
			if cards[f.idx].OwnerOrg == "" {
				cards[f.idx].OwnerOrg = p.Name
			}
			cards[f.idx].OwnerSub = strings.Trim(strings.Join([]string{p.Company, p.JobTitle}, " · "), " ·")
			if cards[f.idx].OwnerSub == "" {
				cards[f.idx].OwnerSub = p.Background
			}
			cards[f.idx].OwnerExtra = strings.Trim(strings.Join([]string{p.Association, p.IdentityTag}, " · "), " ·")
			cards[f.idx].OwnerAssociation = p.Association
			cards[f.idx].OwnerIdentity = p.IdentityTag
		}
		cards[f.idx].OwnerAdvantage = p.AdvantageField
		if p.AvatarFileID != 0 {
			cards[f.idx].Avatar = strconv.FormatInt(p.AvatarFileID, 10)
		}
	}
}

// publicOwnerOrgs 公开广场展示的个人组织信息：所有条目都展示，
// 已认证（status=1）标识为主色，其余（未认证/审核中/未通过）统一置灰。
func publicOwnerOrgs(entries []verifycontract.PersonalOrgEntry) []discoverycontract.OwnerOrg {
	out := make([]discoverycontract.OwnerOrg, 0, len(entries))
	for _, e := range entries {
		out = append(out, discoverycontract.OwnerOrg{
			ID: e.ID, OrgName: e.OrgName, Position: e.Position, Verified: e.Status == verifycontract.CertApproved,
		})
	}
	return out
}

// publicPersonalOrgs 对外名片展示的个人组织信息：所有条目都展示，修剪公开不需要的审核/材料字段。
func publicPersonalOrgs(entries []verifycontract.PersonalOrgEntry) []verifycontract.PersonalOrgEntry {
	out := make([]verifycontract.PersonalOrgEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, verifycontract.PersonalOrgEntry{
			ID: e.ID, OrgID: e.OrgID, OrgName: e.OrgName, Position: e.Position,
			Status: e.Status, SortOrder: e.SortOrder, SubmittedAt: e.SubmittedAt, ReviewedAt: e.ReviewedAt,
		})
	}
	return out
}

// cardPreview 无分享令牌的游客只能看到"姓名 + 简介"（预览级）。
// 完整公开资料需要分享链接里的令牌（见 guestCard）。
func cardPreview(card profilecontract.Card) profilecontract.Card {
	return profilecontract.Card{
		UserID:       card.UserID,
		IdentityType: card.IdentityType,
		Name:         card.Name,
		AvatarFileID: card.AvatarFileID,
		Intro:        card.Intro,
	}
}

// guestCard 游客可见的名片字段：公开资料全给（头像/地区/行业/需求/供给/优势/单位/职务…），
// 只剔除联系方式与仅本人可见的状态字段。游客点开分享名片即可看完整资料，无需登录。
func guestCard(card profilecontract.Card) profilecontract.Card {
	return profilecontract.Card{
		UserID:             card.UserID,
		SubjectTypeCode:    card.SubjectTypeCode,
		OrgTypeCode:        card.OrgTypeCode,
		IdentityType:       card.IdentityType,
		Name:               card.Name,
		AvatarFileID:       card.AvatarFileID,
		RegionCode:         card.RegionCode,
		IndustryCodes:      card.IndustryCodes,
		NeedCodes:          card.NeedCodes,
		OfferCodes:         card.OfferCodes,
		AdvantageField:     card.AdvantageField,
		Background:         card.Background,
		TargetCustomers:    card.TargetCustomers,
		TargetChannels:     card.TargetChannels,
		CoreStrength:       card.CoreStrength,
		OrgHonor:           card.OrgHonor,
		OrgDelivery:        card.OrgDelivery,
		Company:            card.Company,
		JobTitle:           card.JobTitle,
		Association:        card.Association,
		IdentityTag:        card.IdentityTag,
		Intro:              card.Intro,
		ProfileTier:        card.ProfileTier,
		HasContact:         card.HasContact,
		VisibilitySettings: card.VisibilitySettings,
	}
}

// withoutSelf 排除自己。
func withoutSelf(cards []discoverycontract.Card, uid int64) []discoverycontract.Card {
	if uid == 0 {
		return cards
	}
	self := strconv.FormatInt(uid, 10)
	out := cards[:0]
	for _, c := range cards {
		if c.OwnerID == self {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (a *Aggregator) handleHomeFeed(w http.ResponseWriter, req *http.Request) {
	uid := userIDFrom(req.Context())
	offset, _ := strconv.Atoi(req.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	limit = pagination.Clamp(limit, pagination.DefaultLimit, 50)
	// 登录用户按画像匹配（权重由后台“匹配规则配置”控制）；异常时回退公开流。
	var rec []discoverycontract.Card
	var latest []discoverycontract.Card
	var err error
	if uid == 0 {
		rec, err = a.deps.Discovery.PublicFeed(req.Context(), "", 10, 0)
		if err == nil {
			latest, err = a.deps.Discovery.PublicFeed(req.Context(), "", limit, offset)
		}
	} else {
		rec, err = a.deps.Discovery.Recommended(req.Context(), uid, 10)
		if err == nil {
			latest, err = a.deps.Discovery.FeedFiltered(req.Context(), uid, "", limit, offset)
		}
		if err != nil {
			slog.Warn("home feed personalized failed, fallback public", "err", err)
			rec, err = a.deps.Discovery.PublicFeed(req.Context(), "", 10, 0)
			if err == nil {
				latest, err = a.deps.Discovery.PublicFeed(req.Context(), "", limit, offset)
			}
		}
	}
	if err != nil {
		writeErr(w, 9, "服务错误")
		return
	}
	if rec == nil {
		rec = []discoverycontract.Card{}
	}
	if latest == nil {
		latest = []discoverycontract.Card{}
	}
	a.enrichCards(req.Context(), rec)
	a.enrichCards(req.Context(), latest)
	rec = withoutSelf(rec, uid)
	latest = withoutSelf(latest, uid)
	rec = a.dropDeactivatedCards(req.Context(), rec)
	latest = a.dropDeactivatedCards(req.Context(), latest)
	var progress profilecontract.Completion
	var follow, msgUnread int
	if uid > 0 {
		progress, follow, msgUnread = a.engagement(req.Context(), uid)
	}
	writeData(w, HomeFeedData{
		Recommended: rec, Latest: latest, NextOffset: offset + limit,
		ProfileProgress: progress,
		Unread:          UnreadData{Follow: follow, Msg: msgUnread, Total: follow + msgUnread},
	})
}

// FeedData 首屏聚合：卡片流 + 画像进度 + 未读数。
type FeedData struct {
	Items           []discoverycontract.Card   `json:"items"`
	ProfileProgress profilecontract.Completion `json:"profile_progress"`
	Unread          UnreadData                 `json:"unread"`
}

// UnreadData 未读汇总（关注 + 消息）。
type UnreadData struct {
	Follow int `json:"follow"`
	Msg    int `json:"msg"`
	Total  int `json:"total"`
}

// DetailData 详情页聚合。
type DetailData struct {
	Ref     string                 `json:"ref"`
	Type    string                 `json:"type"`
	Card    *profilecontract.Card  `json:"card,omitempty"`
	Content *contentcontract.Item  `json:"content,omitempty"`
	Owner   *profilecontract.Card  `json:"owner,omitempty"`
	Works   []contentcontract.Item `json:"works,omitempty"`
	Badges  []verifycontract.Badge `json:"badges,omitempty"`
	// CertLabels 已通过认证的展示标签（个人认证/个人组织认证/企业认证…）
	CertLabels []string `json:"cert_labels,omitempty"`
	// CertMarks 已通过认证的展示内容（名称 + 明细）
	CertMarks []string `json:"cert_marks,omitempty"`
	// PersonalIdentity 个人身份信息（个人认证身份 + 个人组织认证组织/职务），由认证结果驱动
	PersonalIdentity *verifycontract.PersonalIdentity `json:"personal_identity,omitempty"`
	// PersonalOrgs 个人组织信息（已认证 + 未认证，按名片排序）
	PersonalOrgs []verifycontract.PersonalOrgEntry `json:"personal_orgs,omitempty"`
	Member       *membershipcontract.Member        `json:"member,omitempty"`
	// VipLevel 名片主体的会员等级（公开展示：VIP 标识；0=非会员）
	VipLevel  int16 `json:"vip_level,omitempty"`
	Following bool  `json:"following"`
	// 圈子分享落地页（PRD §5.12.6/§11.4）：来源圈 + 非成员摘要态。
	FromCircle  *FromCircle `json:"from_circle,omitempty"`
	PreviewOnly bool        `json:"preview_only,omitempty"`
}

// FromCircle 分享来源圈（服务端校验归属后下发，客户端不可伪造）。
type FromCircle struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  int16  `json:"status"`
	Joined  bool   `json:"joined"`
	CanJoin bool   `json:"can_join"`
}

func (a *Aggregator) handleSearch(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	eligible := q.Get("eligible") == "1"
	items, next, err := a.deps.Discovery.SearchPage(req.Context(), discoverycontract.SearchQuery{
		Keyword: q.Get("q"), Type: q.Get("type"), Region: q.Get("region"),
		Industry: csv(q.Get("industry")), Need: csv(q.Get("need")), Offer: csv(q.Get("offer")),
		Limit: limit, Cursor: q.Get("cursor"),
	})
	if err != nil {
		if strings.Contains(err.Error(), "未知内容类型") {
			writeErrCode(w, http.StatusBadRequest, 160001, "未知内容类型")
			return
		}
		writeErrCode(w, http.StatusInternalServerError, 9, "服务错误")
		return
	}
	// 搜索直接读投影，缺发布者资料与认证信息；在 BFF 统一补全。
	a.enrichCards(req.Context(), items)
	items = a.dropDeactivatedCards(req.Context(), items)
	if eligible {
		items = a.filterCertifiableOrgs(req.Context(), items)
	}
	if items == nil {
		items = []discoverycontract.Card{}
	}
	writeData(w, map[string]any{"items": items, "next_cursor": next})
}

func csv(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// certMarkStrings 把认证展示项格式化为「名称：明细」字符串列表。
func certMarkStrings(marks []verifycontract.CertMark) []string {
	out := make([]string, 0, len(marks))
	for _, m := range marks {
		if m.Label == "" {
			continue
		}
		if m.Detail != "" {
			out = append(out, m.Label+"："+m.Detail)
		} else {
			out = append(out, m.Label)
		}
	}
	return out
}

// enrichCardCertMarks 给用户/企业卡片补认证展示内容（批量）。
func (a *Aggregator) enrichCardCertMarks(ctx context.Context, cards []discoverycontract.Card) {
	ids := make([]int64, 0, len(cards))
	for i := range cards {
		if cards[i].Type != "user" && cards[i].Type != "org" {
			continue
		}
		if v, ok := cards[i].Visibility["realname"]; ok && !v {
			continue
		}
		if sep := strings.LastIndex(cards[i].Ref, ":"); sep >= 0 {
			if id, err := strconv.ParseInt(cards[i].Ref[sep+1:], 10, 64); err == nil && id != 0 {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	marks, err := a.deps.Verify.CertMarksOfMany(ctx, ids)
	if err != nil {
		return
	}
	for i := range cards {
		if cards[i].Type != "user" && cards[i].Type != "org" {
			continue
		}
		if v, ok := cards[i].Visibility["realname"]; ok && !v {
			continue
		}
		if sep := strings.LastIndex(cards[i].Ref, ":"); sep >= 0 {
			if id, err := strconv.ParseInt(cards[i].Ref[sep+1:], 10, 64); err == nil {
				cards[i].CertMarks = certMarkStrings(marks[id])
			}
		}
	}
}

// enrichCards 统一补全卡片展示信息：发布者/头像 + 认证标签 + 认证内容。
// 所有返回 discoverycontract.Card 列表的接口都走这里，避免某个入口漏掉认证信息。
// isDeactivated 用户是否已注销（注销账号不再展示在广场/详情，也不能被关注）。
func (a *Aggregator) isDeactivated(ctx context.Context, userID int64) bool {
	if userID == 0 || a.deps.Identity == nil {
		return false
	}
	b, err := a.deps.Identity.UserBrief(ctx, userID)
	return err == nil && b.Status == 3
}

func cardOwnerID(c discoverycontract.Card) int64 {
	if c.OwnerID != "" {
		if id, err := strconv.ParseInt(c.OwnerID, 10, 64); err == nil && id > 0 {
			return id
		}
	}
	if _, id, ok := splitRef(c.Ref); ok {
		return id
	}
	return 0
}

// isCertifiableOrg 组织是否可被选为个人组织认证目标：正常状态、已入驻、已通过企业/机构认证。
func (a *Aggregator) isCertifiableOrg(ctx context.Context, orgID int64) bool {
	if orgID == 0 || a.isDeactivated(ctx, orgID) {
		return false
	}
	if a.deps.Identity != nil {
		if b, err := a.deps.Identity.UserBrief(ctx, orgID); err != nil || b.Status != 0 {
			return false
		}
	}
	if a.deps.Profile != nil {
		if on, err := a.deps.Profile.IsOnboarded(ctx, orgID); err != nil || !on {
			return false
		}
	}
	if a.deps.Verify != nil {
		if certs, err := a.deps.Verify.CertsOf(ctx, orgID); err == nil {
			for _, c := range certs {
				if c.Status == 1 && (c.CertType == verifycontract.CertEnterprise || c.CertType == verifycontract.CertInstitution) {
					return true
				}
			}
		}
	}
	return false
}

// filterCertifiableOrgs 仅保留可提交个人组织认证的组织。
func (a *Aggregator) filterCertifiableOrgs(ctx context.Context, cards []discoverycontract.Card) []discoverycontract.Card {
	if len(cards) == 0 {
		return cards
	}
	out := cards[:0]
	for _, c := range cards {
		if c.Type != "org" {
			continue
		}
		if _, id, ok := splitRef(c.Ref); ok && a.isCertifiableOrg(ctx, id) {
			out = append(out, c)
		}
	}
	return out
}

// dropDeactivatedCards 过滤已注销账号的卡片（用户/组织卡片及其发布内容）。
func (a *Aggregator) dropDeactivatedCards(ctx context.Context, cards []discoverycontract.Card) []discoverycontract.Card {
	if a.deps.Identity == nil || len(cards) == 0 {
		return cards
	}
	state := make(map[int64]bool, len(cards))
	out := cards[:0]
	for _, c := range cards {
		owner := cardOwnerID(c)
		if owner == 0 {
			out = append(out, c)
			continue
		}
		dead, ok := state[owner]
		if !ok {
			dead = a.isDeactivated(ctx, owner)
			state[owner] = dead
		}
		if dead {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (a *Aggregator) enrichCards(ctx context.Context, cards []discoverycontract.Card) {
	a.enrichCardOwners(ctx, cards)
	a.enrichCardRealnames(ctx, cards)
	a.enrichCardCertLabels(ctx, cards)
	a.enrichCardCertMarks(ctx, cards)
}

// enrichCardRealnames 批量补实名标记（小字“已实名”，不属于认证展示开关控制范围）。
func (a *Aggregator) enrichCardRealnames(ctx context.Context, cards []discoverycontract.Card) {
	ids := make([]int64, 0, len(cards))
	for i := range cards {
		if cards[i].Type != "user" && cards[i].Type != "org" {
			continue
		}
		if _, id, ok := splitRef(cards[i].Ref); ok && id != 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	infos, err := a.deps.Verify.RealnameInfos(ctx, ids)
	if err != nil {
		return
	}
	realname := make(map[int64]bool, len(infos))
	for _, info := range infos {
		if info.UserID != 0 {
			realname[info.UserID] = true
		}
	}
	for i := range cards {
		if cards[i].Type != "user" && cards[i].Type != "org" {
			continue
		}
		if _, id, ok := splitRef(cards[i].Ref); ok && realname[id] {
			cards[i].Realname = true
		}
	}
}

// enrichCardCertLabels 给用户/企业卡片补认证标签（批量，避免 N+1）。
func (a *Aggregator) enrichCardCertLabels(ctx context.Context, cards []discoverycontract.Card) {
	ids := make([]int64, 0, len(cards))
	for i := range cards {
		if cards[i].Type != "user" && cards[i].Type != "org" {
			continue
		}
		if v, ok := cards[i].Visibility["realname"]; ok && !v {
			continue
		}
		if sep := strings.LastIndex(cards[i].Ref, ":"); sep >= 0 {
			if id, err := strconv.ParseInt(cards[i].Ref[sep+1:], 10, 64); err == nil && id != 0 {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	labels, err := a.deps.Verify.CertLabelsOfMany(ctx, ids)
	if err != nil {
		return
	}
	for i := range cards {
		if cards[i].Type != "user" && cards[i].Type != "org" {
			continue
		}
		if v, ok := cards[i].Visibility["realname"]; ok && !v {
			continue
		}
		if sep := strings.LastIndex(cards[i].Ref, ":"); sep >= 0 {
			if id, err := strconv.ParseInt(cards[i].Ref[sep+1:], 10, 64); err == nil {
				cards[i].CertLabels = labels[id]
			}
		}
	}
}

func (a *Aggregator) handleFeed(w http.ResponseWriter, req *http.Request) {
	uid := userIDFrom(req.Context())
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(req.URL.Query().Get("offset"))
	typ := strings.TrimSpace(req.URL.Query().Get("type"))

	var (
		cards []discoverycontract.Card
		err   error
	)
	if uid == 0 {
		cards, err = a.deps.Discovery.PublicFeed(req.Context(), typ, limit, offset)
	} else {
		cards, err = a.deps.Discovery.FeedFiltered(req.Context(), uid, typ, limit, offset)
	}
	if err != nil {
		writeErr(w, 9, "服务错误")
		return
	}
	a.enrichCards(req.Context(), cards)
	cards = a.dropDeactivatedCards(req.Context(), cards)
	// 认证标识以 verify 为准：投影里的 verified 可能因「先认证、后建画像」或事件时序缺失，
	// 这里按 ref 批量补齐，避免列表页逐条查询（N+1）。
	refs := make([]entityref.Ref, 0, len(cards))
	for i := range cards {
		t := cards[i].Type
		if t != "user" && t != "org" {
			continue
		}
		_, id, ok := splitRef(cards[i].Ref)
		if !ok {
			continue
		}
		refs = append(refs, entityref.Ref{Type: t, ID: id})
	}
	if len(refs) > 0 {
		if badgeMap, err := a.deps.Verify.BadgesOfMany(req.Context(), refs); err == nil {
			for i := range cards {
				t := cards[i].Type
				if t != "user" && t != "org" {
					continue
				}
				_, id, ok := splitRef(cards[i].Ref)
				if !ok {
					continue
				}
				for _, b := range badgeMap[fmt.Sprintf("%s:%d", t, id)] {
					if b.Code == verifycontract.BadgeRealname || b.Code == verifycontract.BadgeVerified {
						cards[i].Verified = true
						break
					}
				}
			}
		}
	}
	if cards == nil {
		cards = []discoverycontract.Card{}
	}
	var progress profilecontract.Completion
	var follow, msgUnread int
	if uid > 0 {
		progress, follow, msgUnread = a.engagement(req.Context(), uid)
	}
	writeData(w, FeedData{
		Items:           cards,
		ProfileProgress: progress,
		Unread:          UnreadData{Follow: follow, Msg: msgUnread, Total: follow + msgUnread},
	})
}

// engagement 并行读取首页所需的画像完成度、关注未读、消息未读，降低串行等待。
func (a *Aggregator) engagement(ctx context.Context, uid int64) (profilecontract.Completion, int, int) {
	var progress profilecontract.Completion
	var follow, msgUnread int
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		progress, _ = a.deps.Profile.CompletionOf(ctx, uid)
	}()
	go func() {
		defer wg.Done()
		follow, _ = a.deps.Social.Unread(ctx, uid)
	}()
	go func() {
		defer wg.Done()
		msgUnread, _ = a.deps.Msg.UnreadTotal(ctx, uid)
	}()
	wg.Wait()
	return progress, follow, msgUnread
}

// ObjectOwner 统一对象的所有者投影。
type ObjectOwner struct {
	Type string `json:"type"`
	Ref  string `json:"ref"`
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// ObjectDetailData 七类对象统一详情。
type ObjectDetailData struct {
	ObjectType       string                            `json:"object_type"`
	ObjectID         string                            `json:"object_id"`
	Ref              string                            `json:"ref"`
	Title            string                            `json:"title"`
	Summary          string                            `json:"summary,omitempty"`
	Cover            string                            `json:"cover,omitempty"`
	Region           string                            `json:"region,omitempty"`
	Owner            *ObjectOwner                      `json:"owner,omitempty"`
	Fields           map[string]any                    `json:"fields"`
	Media            []string                          `json:"media,omitempty"`
	Status           int16                             `json:"status"`
	PublishedAt      *time.Time                        `json:"published_at,omitempty"`
	Badges           []verifycontract.Badge            `json:"badges,omitempty"`
	CertLabels       []string                          `json:"cert_labels,omitempty"`
	CertMarks        []string                          `json:"cert_marks,omitempty"`
	PersonalIdentity *verifycontract.PersonalIdentity  `json:"personal_identity,omitempty"`
	PersonalOrgs     []verifycontract.PersonalOrgEntry `json:"personal_orgs,omitempty"`
	Member           *membershipcontract.Member        `json:"member,omitempty"`
	Following        bool
	Actions          []string                     `json:"actions"`
	Permissions      map[string]bool              `json:"permissions"`
	Card             *profilecontract.Card        `json:"card,omitempty"`
	Content          *contentcontract.Item        `json:"content,omitempty"`
	Circle           *circlecontract.CircleDetail `json:"circle,omitempty"`
}

func objectTypes(typ string) (objectType, legacyType string, ok bool) {
	switch typ {
	case "user", "person":
		return "person", "user", true
	case "org", "company":
		return "org", "org", true
	case "content.project", "project":
		return "project", "content.project", true
	case "content.product", "product":
		return "product", "content.product", true
	case "content.meeting", "meeting":
		return "meeting", "content.meeting", true
	case "content.event", "event":
		return "event", "content.event", true
	case "circle":
		return "circle", "circle", true
	default:
		return "", "", false
	}
}

// handleObjectDetail 统一对象详情：七类对象共享一套返回结构，内部按类型分发。
func (a *Aggregator) handleObjects(w http.ResponseWriter, r *http.Request) {
	typ := r.URL.Query().Get("type")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	cards, err := a.deps.Discovery.ListObjects(r.Context(), typ, limit, offset)
	if err != nil {
		writeErrCode(w, http.StatusInternalServerError, 1, "对象列表加载失败")
		return
	}
	a.enrichCards(r.Context(), cards)
	cards = a.dropDeactivatedCards(r.Context(), cards)
	writeData(w, map[string]any{"items": cards, "limit": limit, "offset": offset})
}

func (a *Aggregator) handleObjectDetail(w http.ResponseWriter, req *http.Request) {
	ref := strings.TrimSpace(req.URL.Query().Get("ref"))
	typ, id, ok := splitRef(ref)
	if !ok {
		writeErr(w, 1, "参数错误")
		return
	}
	objectType, legacyType, ok := objectTypes(typ)
	if !ok {
		writeErr(w, 1, "不支持的对象类型")
		return
	}
	uid := userIDFrom(req.Context())
	out := ObjectDetailData{
		ObjectType:  objectType,
		ObjectID:    strconv.FormatInt(id, 10),
		Ref:         objectType + ":" + strconv.FormatInt(id, 10),
		Fields:      map[string]any{},
		Actions:     []string{},
		Permissions: map[string]bool{},
	}

	switch objectType {
	case "person", "org":
		if a.isDeactivated(req.Context(), id) {
			writeErrCode(w, http.StatusNotFound, 1, "用户已注销")
			return
		}
		card, err := a.deps.Profile.CardOf(req.Context(), id)
		if err != nil {
			writeErrCode(w, http.StatusNotFound, 1, "对象不存在")
			return
		}
		if uid == 0 {
			card.NeedCodes, card.OfferCodes = nil, nil
			card.AdvantageField, card.Background = "", ""
			card.TargetCustomers, card.TargetChannels = "", ""
			card.CoreStrength, card.OrgHonor, card.OrgDelivery = "", "", ""
		}
		out.Card = &card
		out.Title = card.Name
		out.Summary = card.Intro
		out.Cover = strconv.FormatInt(card.AvatarFileID, 10)
		out.Region = card.RegionCode
		out.Fields = map[string]any{
			"identity_type": card.IdentityType, "subject_type_code": card.SubjectTypeCode,
			"industry_codes": card.IndustryCodes, "need_codes": card.NeedCodes, "offer_codes": card.OfferCodes,
			"advantage_field": card.AdvantageField, "background": card.Background,
			"target_customers": card.TargetCustomers, "target_channels": card.TargetChannels,
			"core_strength": card.CoreStrength, "intro": card.Intro,
			"org_honor": card.OrgHonor, "org_delivery": card.OrgDelivery,
		}
		if uid == 0 {
			for _, k := range []string{"need_codes", "offer_codes", "advantage_field", "background", "target_customers", "target_channels", "core_strength", "org_honor", "org_delivery"} {
				delete(out.Fields, k)
			}
		}
		out.Actions = []string{"follow", "contact", "share"}
		out.Permissions["can_edit"] = uid == id
		if badges, err := a.deps.Verify.BadgesOf(req.Context(), entityref.Ref{Type: legacyType, ID: id}); err == nil {
			out.Badges = badges
		}
		if labels, err := a.deps.Verify.CertLabelsOf(req.Context(), id); err == nil {
			out.CertLabels = labels
		}
		if marks, err := a.deps.Verify.CertMarksOf(req.Context(), id); err == nil {
			out.CertMarks = certMarkStrings(marks)
		}
		if out.Card != nil {
			if v, ok := out.Card.VisibilitySettings["realname"]; ok && !v {
				out.CertLabels = nil
				out.CertMarks = nil
			}
		}
		if out.Card != nil && out.Card.IdentityType == 1 {
			if ident, err := a.deps.Verify.PersonalIdentityOf(req.Context(), id); err == nil &&
				(ident.IdentityLabel != "" || ident.OrgName != "" || ident.Position != "") {
				out.PersonalIdentity = &ident
			}
		}
		if m, active, err := a.deps.Membership.Me(req.Context(), id); err == nil && active {
			out.Member = &m
		}
		if uid > 0 {
			out.Following, _ = a.deps.Social.IsFollowing(req.Context(), uid, "user:"+strconv.FormatInt(id, 10))
		}
	case "project", "product", "meeting", "event":
		item, err := a.deps.Content.Get(req.Context(), uid, id)
		if err != nil {
			writeErrCode(w, http.StatusNotFound, 1, "对象不存在")
			return
		}
		out.Content = &item
		out.Title = item.Title
		out.Summary = item.Summary
		out.Status = item.Status
		out.PublishedAt = item.PublishedAt
		out.Region = item.RegionCode
		out.Fields = item.Fields
		out.Cover = strconv.FormatInt(item.CoverFileID, 10)
		out.Media = []string{}
		if item.CoverFileID != 0 {
			out.Media = append(out.Media, strconv.FormatInt(item.CoverFileID, 10))
		}
		for _, key := range []string{"image_file_ids", "carousel_file_ids"} {
			switch v := item.Fields[key].(type) {
			case []any:
				for _, x := range v {
					out.Media = append(out.Media, fmt.Sprint(x))
				}
			case []string:
				out.Media = append(out.Media, v...)
			}
		}
		if item.Fields["poster_file_id"] != nil {
			out.Media = append(out.Media, fmt.Sprint(item.Fields["poster_file_id"]))
		}
		ownerType := "person"
		if item.OwnerRef.Type == "org" {
			ownerType = "org"
		}
		out.Owner = &ObjectOwner{
			Type: ownerType,
			Ref:  ownerType + ":" + strconv.FormatInt(item.OwnerRef.ID, 10),
			ID:   strconv.FormatInt(item.OwnerRef.ID, 10),
		}
		if owner, err := a.deps.Profile.CardOf(req.Context(), item.OwnerRef.ID); err == nil {
			out.Owner.Name = owner.Name
			out.Owner.Ref = ownerType + ":" + strconv.FormatInt(owner.UserID, 10)
			_ = owner
		}
		out.Actions = []string{"follow", "contact", "share"}
		if item.Kind == contentcontract.KindMeeting || item.Kind == contentcontract.KindEvent {
			out.Actions = append(out.Actions, "signup")
		}
		out.Permissions["can_edit"] = uid > 0 && uid == item.OwnerRef.ID
		if uid > 0 {
			out.Following, _ = a.deps.Social.IsFollowing(req.Context(), uid, "user:"+strconv.FormatInt(item.OwnerRef.ID, 10))
		}
	case "circle":
		d, err := a.deps.Circle.Detail(req.Context(), uid, id)
		if err != nil {
			writeErrCode(w, http.StatusNotFound, 1, "圈子不存在")
			return
		}
		out.Circle = &d
		out.Title = d.Name
		out.Summary = d.Intro
		out.Region = d.RegionCode
		out.Status = d.Status
		out.Fields = map[string]any{
			"type": d.Type, "member_count": d.MemberCount, "my_role": d.MyRole,
			"joined": d.Joined, "industry_codes": d.IndustryCodes, "intro": d.Intro,
		}
		out.Owner = &ObjectOwner{Type: "person", Ref: "person:" + strconv.FormatInt(d.OwnerUserID, 10), ID: strconv.FormatInt(d.OwnerUserID, 10)}
		if owner, err := a.deps.Profile.CardOf(req.Context(), d.OwnerUserID); err == nil {
			out.Owner.Name = owner.Name
		}
		if d.CoverFileID != 0 {
			out.Cover = strconv.FormatInt(d.CoverFileID, 10)
			out.Media = []string{out.Cover}
		}
		out.Actions = []string{"share"}
		if !d.Joined && d.Status == 0 {
			out.Actions = append(out.Actions, "join")
		}
		out.Permissions["can_edit"] = uid > 0 && uid == d.OwnerUserID
	}
	writeData(w, out)
}

func (a *Aggregator) handleDetail(w http.ResponseWriter, req *http.Request) {
	ref := req.URL.Query().Get("ref")
	typ, id, ok := splitRef(ref)
	if !ok {
		writeErr(w, 1, "参数错误")
		return
	}
	uid := userIDFrom(req.Context())
	out := DetailData{Ref: ref, Type: typ}
	guestFull := false

	switch {
	case typ == "user" || typ == "org":
		if a.isDeactivated(req.Context(), id) {
			writeErrCode(w, http.StatusNotFound, 1, "用户已注销")
			return
		}
		if card, err := a.deps.Profile.CardOf(req.Context(), id); err == nil {
			if uid == 0 {
				// 游客：只有分享链接自带的令牌有效时，才返回完整公开资料；
				// 否则仅返回姓名与简介（名片详情本身不是公开可爬的）。
				share := req.URL.Query().Get("share")
				full, _ := a.deps.Profile.ShareTokenValid(req.Context(), id, share)
				if full {
					card = guestCard(card)
					guestFull = true
				} else {
					card = cardPreview(card)
				}
			} else if uid != id {
				// 登录但未入驻（且不是看自己）：按设计只给名称+简介；
				// 已入驻用户看完整公开资料。
				if on, _ := a.deps.Profile.IsOnboarded(req.Context(), uid); !on {
					card = cardPreview(card)
				}
			}
			out.Card = &card
			// VIP 标识公开展示（名片页 + 广场卡片都要）
			if lv, active, err := a.deps.Membership.LevelOf(req.Context(), id); err == nil && active {
				out.VipLevel = lv
			}
		}
		// 认证标识是公开信任信息，游客也应看到（不必登录）
		if badges, err := a.deps.Verify.BadgesOf(req.Context(), entityref.Ref{Type: typ, ID: id}); err == nil {
			out.Badges = badges
		}
		if labels, err := a.deps.Verify.CertLabelsOf(req.Context(), id); err == nil {
			out.CertLabels = labels
		}
		if marks, err := a.deps.Verify.CertMarksOf(req.Context(), id); err == nil {
			out.CertMarks = certMarkStrings(marks)
		}
		showCert := true
		if out.Card != nil {
			if v, ok := out.Card.VisibilitySettings["realname"]; ok && !v {
				showCert = false
				out.CertLabels = nil
				out.CertMarks = nil
			}
		}
		if out.Card != nil && out.Card.IdentityType == 1 && showCert {
			if ident, err := a.deps.Verify.PersonalIdentityOf(req.Context(), id); err == nil &&
				(ident.IdentityLabel != "" || ident.OrgName != "" || ident.Position != "") {
				out.PersonalIdentity = &ident
			}
			if orgs, err := a.deps.Verify.PersonalOrgsOf(req.Context(), id); err == nil {
				out.PersonalOrgs = publicPersonalOrgs(orgs)
			}
		}
		// 本人、已登录用户、以及持有效分享令牌的游客看到同一套完整公开名片，
		// 包括会员状态和已发布内容，避免本人查看与他人查看信息不一致。
		if uid > 0 || guestFull {
			if m, active, err := a.deps.Membership.Me(req.Context(), id); err == nil && active {
				out.Member = &m
			}
			if items, err := a.deps.Content.ListByOwner(req.Context(), id, ""); err == nil {
				works := make([]contentcontract.Item, 0, 8)
				for _, it := range items {
					if it.Status != 1 {
						continue
					}
					works = append(works, it)
					if len(works) >= 8 {
						break
					}
				}
				out.Works = works
			}
		}
		if uid > 0 {
			if following, err := a.deps.Social.IsFollowing(req.Context(), uid, ref); err == nil {
				out.Following = following
			}
		}
	case strings.HasPrefix(typ, "content."):
		if item, err := a.deps.Content.Get(req.Context(), uid, id); err == nil {
			out.Content = &item
			if uid > 0 {
				// “关注Ta”关注的是发布者本人，而不是这一条内容，后续发布才能触达。
				out.Following, _ = a.deps.Social.IsFollowing(req.Context(), uid, "user:"+strconv.FormatInt(item.OwnerRef.ID, 10))
			}
			if card, err := a.deps.Profile.CardOf(req.Context(), item.OwnerRef.ID); err == nil {
				if uid == 0 {
					card = guestCard(card)
				}
				out.Owner = &card
			}
		}
		// 来自圈子的分享：校验内容确属该圈，非成员只给摘要（§5.12.6/§11.4）
		if cid, _ := strconv.ParseInt(req.URL.Query().Get("from_circle"), 10, 64); cid > 0 && out.Content != nil {
			if mounted, _ := a.deps.Circle.ContentMounted(req.Context(), cid, ref); mounted {
				if d, err := a.deps.Circle.Detail(req.Context(), uid, cid); err == nil {
					joined := d.Joined || d.MyRole > 0
					out.FromCircle = &FromCircle{
						ID: strconv.FormatInt(d.ID, 10), Name: d.Name, Status: d.Status,
						Joined: joined, CanJoin: d.Status == 0 && !joined,
					}
					if !joined {
						c := *out.Content
						c.Fields = nil
						c.MemberGate = append(c.MemberGate, "circle_preview")
						out.Content = &c
						out.PreviewOnly = true
					}
				}
			}
		}
	default:
		writeErr(w, 1, "不支持的实体类型")
		return
	}
	writeData(w, out)
}

// ContactData 联系方式（会员可见）。
type ContactData struct {
	Ref   string `json:"ref"`
	Phone string `json:"phone"`
}

// handleContact 揭示联系方式（手机号）：登录 + 会员权益校验 + 日限频后解密下发。
// 支持两类 ref：user/org（名片联系方式）与 content.*（项目/产品的合作联系电话）。
func (a *Aggregator) handleContact(w http.ResponseWriter, req *http.Request) {
	ref := req.URL.Query().Get("ref")
	typ, id, ok := splitRef(ref)
	isContent := strings.HasPrefix(typ, "content.")
	if !ok || (!isContent && typ != "user" && typ != "org") {
		writeErr(w, 1, "参数错误")
		return
	}
	uid := userIDFrom(req.Context())
	// V2.6 权益：免费不可见 / VIP 按日配额 / SVIP 不限；同一对象当天重复查看只计 1 次
	limit := a.contactDailyLimit(req.Context(), uid)
	if limit == 0 {
		a.auditContact(req, uid, id, audit.ResultDenied, "not_member")
		writeErrCode(w, http.StatusForbidden, 120007, "查看联系方式需要会员权益")
		return
	}
	if limit > 0 && !a.contactSeen(req.Context(), uid, ref) {
		if a.contactLimited(req, uid, limit) {
			obs.Default().Alert("contact_scrape_suspected", "联系方式查看超日限频")
			writeErrCode(w, http.StatusTooManyRequests, 120008, "今日查看联系方式次数已达上限")
			a.auditContact(req, uid, id, audit.ResultDenied, "daily_limit")
			return
		}
		a.contactMark(req.Context(), uid, ref)
	}
	var err error
	var phone string
	if isContent {
		phone, err = a.deps.Content.ContactPhone(req.Context(), id)
	} else {
		phone, err = a.deps.Profile.ContactPhone(req.Context(), id)
	}
	if err != nil {
		writeErrCode(w, http.StatusInternalServerError, 9, "服务错误")
		return
	}
	obs.Default().Inc("catcube_contact_reveal_total")
	a.auditContact(req, uid, id, audit.ResultOK, "")
	writeData(w, ContactData{Ref: ref, Phone: phone})
}

// auditContact 联系方式查看审计（只记对象，不落手机号明文）。
func (a *Aggregator) auditContact(req *http.Request, viewer, target int64, result audit.Result, reason string) {
	if a.deps.Audit == nil {
		return
	}
	detail := map[string]any{}
	if reason != "" {
		detail["reason"] = reason
	}
	_ = a.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: viewer, ActorType: audit.ActorUser, Channel: "mp", Action: "profile:contact:view",
		TargetRef: `{"type":"user","id":"` + strconv.FormatInt(target, 10) + `"}`,
		Detail:    detail, Result: result, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
	})
}

// contactLimited 是否已达当日查看上限（含本次）。
// contactDailyLimit V2.6：按会员等级读取每日联系方式配额（0=不可见，-1=不限）。
func (a *Aggregator) contactDailyLimit(ctx context.Context, uid int64) int64 {
	tier := "free"
	if level, active, err := a.deps.Membership.LevelOf(ctx, uid); err == nil && active {
		tier = "vip"
		if level >= 2 {
			tier = "svip"
		}
	}
	def := map[string]int64{"free": 0, "vip": 10, "svip": -1}[tier]
	if a.deps.Settings == nil {
		return def
	}
	if v, err := a.deps.Settings.Int(ctx, 1, "quota.contact.daily."+tier); err == nil {
		return v
	}
	return def
}

// contactSeen 同一对象当天是否已查看过（重复查看不计数）。
func (a *Aggregator) contactSeen(ctx context.Context, uid int64, ref string) bool {
	if a.deps.Cache == nil {
		return false
	}
	_, ok, err := a.deps.Cache.Get(ctx, contactSeenKey(uid, ref))
	return err == nil && ok
}

// contactMark 标记对象已查看 + 当日计数 +1（TTL 至次日零点）。
func (a *Aggregator) contactMark(ctx context.Context, uid int64, ref string) {
	if a.deps.Cache == nil {
		return
	}
	ttl := time.Until(nextDay())
	_ = a.deps.Cache.Set(ctx, contactSeenKey(uid, ref), []byte("1"), ttl)
	n := 0
	if raw, ok, err := a.deps.Cache.Get(ctx, contactKey(uid)); err == nil && ok {
		n, _ = strconv.Atoi(string(raw))
	}
	_ = a.deps.Cache.Set(ctx, contactKey(uid), []byte(strconv.Itoa(n+1)), ttl)
}

func (a *Aggregator) contactLimited(req *http.Request, uid int64, limit int64) bool {
	if limit <= 0 || a.deps.Cache == nil {
		return false
	}
	raw, ok, err := a.deps.Cache.Get(req.Context(), contactKey(uid))
	if err != nil || !ok {
		return false
	}
	n, _ := strconv.Atoi(string(raw))
	return int64(n) >= limit
}

func contactSeenKey(uid int64, ref string) string {
	return "contact:seen:" + strconv.FormatInt(uid, 10) + ":" + ref + ":" + time.Now().Format("20060102")
}

func contactKey(uid int64) string {
	return "contact:day:" + strconv.FormatInt(uid, 10) + ":" + time.Now().Format("20060102")
}

func nextDay() time.Time {
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, n.Location()).AddDate(0, 0, 1)
}

// adminGuard 后台守卫：与 wire 的后台路由共用 adminauth 的同一套策略
// （认证 → 管理员准入 → IP 白名单 → 短信二次验证 → 数据范围），避免两处实现漂移。
func (a *Aggregator) adminGuard() adminauth.Guard {
	g := adminauth.Guard{
		Authenticate: a.deps.Identity.Authenticate,
		UserBrief: func(ctx context.Context, uid int64) (int, int16, error) {
			b, err := a.deps.Identity.UserBrief(ctx, uid)
			return b.AuthzVer, b.Status, err
		},
		IsAdmin: func(ctx context.Context, uid int64) (bool, error) {
			if a.deps.RBAC != nil {
				return a.deps.RBAC.IsAdmin(ctx, uid)
			}
			return a.deps.Identity.IsAdmin(ctx, uid)
		},
		HasPerm: func(ctx context.Context, uid int64, p string) (bool, error) {
			if a.deps.RBAC == nil {
				return true, nil
			}
			return a.deps.RBAC.HasPerm(ctx, uid, p)
		},
		// 后台聚合接口同样受后台安全策略约束：BFF 不能再绕过 IP 白名单与二次验证
		IPAllowlist: func(ctx context.Context) string {
			if a.deps.Settings == nil {
				return ""
			}
			v, err := a.deps.Settings.Get(ctx, 1, "admin.security.ip_allowlist")
			if err != nil {
				return ""
			}
			return v
		},
		StepUpRequired: func(ctx context.Context, uid int64) (bool, error) {
			if a.deps.Settings == nil || a.deps.Identity == nil {
				return false, nil
			}
			en, err := a.deps.Settings.Get(ctx, 1, "admin.security.sms_2fa_enabled")
			if err != nil || !strings.EqualFold(strings.TrimSpace(en), "true") {
				return false, nil
			}
			return a.deps.Identity.AdminStepUpRequired(ctx, uid)
		},
		WriteError: writeErrCode,
		OnDenied: func(ctx context.Context, req *http.Request, uid int64, action string) {
			if a.deps.Audit == nil {
				return
			}
			_ = a.deps.Audit.Record(ctx, nil, audit.Entry{
				ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: action,
				Detail: map[string]any{"path": req.URL.Path, "method": req.Method},
				Result: audit.ResultDenied,
				IP:     netutil.ClientIP(req), RequestID: obs.RequestID(ctx),
			})
		},
	}
	if a.deps.RBAC != nil {
		g.IsSuper = a.deps.RBAC.IsSuper
		g.RegionScope = a.deps.RBAC.RegionScope
	}
	return g
}

// adminAuthPerm 在管理员门槛上追加权限点（perm="" 表示仅要求管理员）。
func (a *Aggregator) adminAuthPerm(perm string, next http.HandlerFunc) http.HandlerFunc {
	g := a.adminGuard()
	inner := next
	if perm != "" {
		inner = g.RequirePerm(perm, next)
	}
	return g.WrapAdmin(func(w http.ResponseWriter, req *http.Request) {
		uid, _ := adminauth.UserIDFrom(req.Context())
		inner(w, req.WithContext(authctx.WithUserID(req.Context(), uid)))
	})
}

func (a *Aggregator) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		token := authctx.Bearer(req)
		if token == "" {
			writeErr(w, 2, "未登录")
			return
		}
		uid, ver, err := a.deps.Identity.Authenticate(req.Context(), token)
		if err != nil {
			writeErr(w, 2, "登录已失效")
			return
		}
		brief, err := a.deps.Identity.UserBrief(req.Context(), uid)
		if err != nil || brief.AuthzVer != ver || (brief.Status != 0 && brief.Status != 1) {
			writeErr(w, 2, "登录已失效")
			return
		}
		next(w, req.WithContext(authctx.WithUserID(req.Context(), uid)))
	}
}

// optionalAuth 可选登录：无令牌或令牌失效时以游客（uid=0）继续；只有需要登录的接口才强制 401。
func (a *Aggregator) optionalAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		guest := func() {
			next(w, req.WithContext(authctx.WithUserID(req.Context(), 0)))
		}
		token := authctx.Bearer(req)
		if token == "" {
			guest()
			return
		}
		uid, ver, err := a.deps.Identity.Authenticate(req.Context(), token)
		if err != nil {
			guest()
			return
		}
		brief, err := a.deps.Identity.UserBrief(req.Context(), uid)
		if err != nil || brief.AuthzVer != ver || (brief.Status != 0 && brief.Status != 1) {
			guest()
			return
		}
		next(w, req.WithContext(authctx.WithUserID(req.Context(), uid)))
	}
}

func userIDFrom(ctx context.Context) int64 { return authctx.UserID(ctx) }

func splitRef(ref string) (string, int64, bool) {
	i := strings.LastIndex(ref, ":")
	if i <= 0 || i == len(ref)-1 {
		return "", 0, false
	}
	id, err := strconv.ParseInt(ref[i+1:], 10, 64)
	if err != nil || id <= 0 {
		return "", 0, false
	}
	return ref[:i], id, true
}

func writeData(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": data})
}

func writeErr(w http.ResponseWriter, code int, message string) {
	status := http.StatusInternalServerError
	switch code {
	case 1:
		status = http.StatusBadRequest
	case 2:
		status = http.StatusUnauthorized
	}
	writeErrCode(w, status, code, message)
}

func writeErrCode(w http.ResponseWriter, status, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message})
}
