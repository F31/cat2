// Package app discovery 应用服务：事件投影、候选预计算、搜索与解释。
package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/settings"
	"catcube/internal/modules/discovery/contract"
	"catcube/internal/modules/discovery/internal/domain"
	"catcube/internal/modules/discovery/internal/infra"
)

// 订阅的事件 Topic（R5 只订阅事件、不 import 任何模块 contract 的 Facade）。
const (
	TopicProfileUpdated         = "profile.ProfileUpdated.v1"
	TopicOrgCardUpdated         = "profile.OrgCardUpdated.v1"
	TopicContentPublished       = "content.ContentPublished.v1"
	TopicContentTakenDown       = "content.ContentTakenDown.v1"
	TopicContentRevisionPending = "content.ContentRevisionPending.v1"
	TopicContentClosed          = "content.ContentClosed.v1"
	TopicCertApproved           = "verify.CertificationApproved.v1"
	TopicMemberActivated        = "membership.MemberActivated.v1"
	TopicMemberExpired          = "membership.MemberExpired.v1"
	TopicFollowed               = "social.Followed.v1"
	TopicUserRegistered         = "identity.UserRegistered.v1"
	TopicUserDeactivated        = "identity.UserDeactivated.v1"
	TopicIdentityTypeChanged    = "identity.IdentityTypeChanged.v1"
	TopicCircleCreated          = "circle.CircleCreated.v1"
	TopicCircleEnded            = "circle.CircleEnded.v1"
	TopicCircleDissolved        = "circle.CircleDissolved.v1"
	TopicDemandPublished        = "circle.DemandPublished.v1"
	TopicDemandExpired          = "circle.DemandExpired.v1"
)

// 配置键。
const (
	KeyWeightNeed     = "dsc.weight.need"
	KeyWeightIndustry = "dsc.weight.industry"
	KeyWeightRegion   = "dsc.weight.region"
	KeyWeightIdentity = "dsc.weight.identity"
	KeyMatchTopK      = "dsc.match_topk"
	KeyABRatio        = "dsc.ab.ratio"
	KeyABExperiment   = "dsc.ab.experiment"
)

// Schemas 配置声明。
var Schemas = []settings.Schema{
	{Key: KeyWeightNeed, Type: settings.TypeInt, Default: "40", Description: "匹配权重：需求供给互补"},
	{Key: KeyWeightIndustry, Type: settings.TypeInt, Default: "25", Description: "匹配权重：行业"},
	{Key: KeyWeightRegion, Type: settings.TypeInt, Default: "20", Description: "匹配权重：区域"},
	{Key: KeyWeightIdentity, Type: settings.TypeInt, Default: "15", Description: "匹配权重：身份互补"},
	{Key: KeyMatchTopK, Type: settings.TypeInt, Default: "20", Description: "每人候选预计算 Top-K"},
	{Key: KeyABRatio, Type: settings.TypeInt, Default: "0", Description: "匹配 A/B 实验组比例（0=关闭，0-100）"},
	{Key: KeyABExperiment, Type: settings.TypeString, Default: "match-v2", Description: "匹配 A/B 实验名（分桶盐）"},
}

const minGive = 3 // 「先给后要」注册即给 3 条

// OutboxReader 事件回放读取端口（由装配根注入，避免 discovery 触碰 sys_ 表）。
type OutboxReader interface {
	List(ctx context.Context, limit int) ([]eventbus.Event, error)
	ListAfter(ctx context.Context, after time.Time, afterID string, limit int) ([]eventbus.Event, error)
}

// Repo 应用层仓储能力。
type Repo interface {
	UpsertDoc(ctx context.Context, d infra.Doc) (bool, error)
	SetActive(ctx context.Context, ref string, active bool) error
	SetVerified(ctx context.Context, userID int64) error
	SetMemberLevel(ctx context.Context, userID int64, level int16) error
	TouchActive(ctx context.Context, userID int64) error
	GetDoc(ctx context.Context, ref string) (infra.Doc, error)
	HiddenRefs(ctx context.Context, userID int64, refs []string) (map[string]bool, error)
	ShownSince(ctx context.Context, userID int64, refs []string, since time.Time) (map[string]time.Time, error)
	MarkExposed(ctx context.Context, userID int64, refs []string, bucket int16) error
	CandidatePool(ctx context.Context, my domain.Profile, excludeRefs []string, limit int) ([]infra.Doc, error)
	AllActiveDocs(ctx context.Context, limit int) ([]infra.Doc, error)
	AllProfiles(ctx context.Context, limit int) ([]infra.Doc, error)
	ReplaceCandidates(ctx context.Context, userID int64, list []domain.Ranked) error
	ListCandidates(ctx context.Context, userID int64, limit, offset int) ([]infra.Candidate, error)
	ListCandidatesFiltered(ctx context.Context, userID int64, typ string, limit, offset int) ([]infra.Candidate, error)
	Search(ctx context.Context, f infra.Filter) ([]infra.Doc, error)
	ListObjects(ctx context.Context, typ string, limit, offset int) ([]infra.Doc, error)
	Reset(ctx context.Context) error
	DeleteUser(ctx context.Context, userID int64) error
}

// Options 构造参数。
type Options struct {
	Repo     Repo
	Pool     *db.Pool
	Bus      *eventbus.Bus
	Settings *settings.Registry
	Outbox   OutboxReader
}

// Service discovery 应用服务。
type Service struct {
	repo     Repo
	pool     *db.Pool
	bus      *eventbus.Bus
	settings *settings.Registry
	outbox   OutboxReader
}

func New(o Options) *Service {
	return &Service{repo: o.Repo, pool: o.Pool, bus: o.Bus, settings: o.Settings, outbox: o.Outbox}
}

// Subscriptions 事件订阅（wire 注册进 bus）。
func (s *Service) Subscriptions() []eventbus.Subscription {
	return []eventbus.Subscription{
		{Topic: TopicProfileUpdated, Handler: s.HandleProfileUpdated},
		{Topic: TopicOrgCardUpdated, Handler: s.HandleOrgCardUpdated},
		{Topic: TopicContentPublished, Handler: s.HandleContentPublished},
		{Topic: TopicContentTakenDown, Handler: s.handleContentInactive},
		{Topic: TopicContentRevisionPending, Handler: s.handleContentInactive},
		{Topic: TopicContentClosed, Handler: s.handleContentInactive},
		{Topic: TopicCertApproved, Handler: s.HandleCertificationApproved},
		{Topic: TopicMemberActivated, Handler: s.HandleMemberActivated},
		{Topic: TopicMemberExpired, Handler: s.HandleMemberExpired},
		{Topic: TopicFollowed, Handler: s.HandleFollowed},
		{Topic: TopicUserRegistered, Handler: s.HandleUserRegistered},
		{Topic: TopicUserDeactivated, Handler: s.HandleUserDeactivated},
		{Topic: TopicIdentityTypeChanged, Handler: s.HandleIdentityTypeChanged},
		{Topic: TopicCircleCreated, Handler: s.HandleCircleCreated},
		{Topic: TopicCircleEnded, Handler: s.handleCircleInactive},
		{Topic: TopicCircleDissolved, Handler: s.handleCircleInactive},
		{Topic: TopicDemandPublished, Handler: s.HandleDemandPublished},
		{Topic: TopicDemandExpired, Handler: s.handleDemandInactive},
	}
}

// ---- 圈子投影（§6.9：供搜索与广场混排；需求仅全平台 scope=2 进投影）----

func (s *Service) HandleIdentityTypeChanged(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID       int64 `json:"user_id,string"`
		IdentityType int16 `json:"identity_type"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	old := "user:" + itoa(p.UserID)
	if p.IdentityType == 2 {
		old = "user:" + itoa(p.UserID)
	} else {
		old = "org:" + itoa(p.UserID)
	}
	return s.repo.SetActive(ctx, old, false)
}

func (s *Service) HandleCircleCreated(ctx context.Context, e eventbus.Event) error {
	var p struct {
		CircleID int64  `json:"circle_id,string"`
		Name     string `json:"name"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.CircleID == 0 {
		return nil
	}
	_, err := s.repo.UpsertDoc(ctx, infra.Doc{
		Ref: "circle:" + itoa(p.CircleID), Type: "circle", SubjectID: p.CircleID, Title: p.Name,
		SearchText: buildSearchText(p.Name), Active: true,
	})
	return err
}

func (s *Service) handleCircleInactive(ctx context.Context, e eventbus.Event) error {
	var p struct {
		CircleID int64 `json:"circle_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.CircleID == 0 {
		return nil
	}
	return s.repo.SetActive(ctx, "circle:"+itoa(p.CircleID), false)
}

func (s *Service) HandleDemandPublished(ctx context.Context, e eventbus.Event) error {
	var p struct {
		CircleID int64  `json:"circle_id,string"`
		DemandID int64  `json:"demand_id,string"`
		Title    string `json:"title"`
		Scope    int16  `json:"scope"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.DemandID == 0 {
		return nil
	}
	if p.Scope != 2 { // 仅本圈不进平台搜索/广场
		return nil
	}
	_, err := s.repo.UpsertDoc(ctx, infra.Doc{
		Ref: "circle.demand:" + itoa(p.DemandID), Type: "circle.demand", SubjectID: p.DemandID,
		Title: p.Title, SearchText: buildSearchText(p.Title), Active: true,
	})
	return err
}

func (s *Service) handleDemandInactive(ctx context.Context, e eventbus.Event) error {
	var p struct {
		DemandID int64 `json:"demand_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.DemandID == 0 {
		return nil
	}
	return s.repo.SetActive(ctx, "circle.demand:"+itoa(p.DemandID), false)
}

// ---- 投影处理器 ----

type profilePayload struct {
	UserID           int64  `json:"user_id,string"`
	Name             string `json:"name"`
	Intro            string `json:"intro"`
	SubjectTypeCode  string `json:"subject_type_code"`
	SearchDocVersion int    `json:"search_doc_version"`
	Match            struct {
		Region   string   `json:"region"`
		Industry []string `json:"industry"`
		Need     []string `json:"need"`
		Offer    []string `json:"offer"`
	} `json:"match_profile"`
}

func (s *Service) HandleProfileUpdated(ctx context.Context, e eventbus.Event) error {
	return s.projectProfile(ctx, e, domain.TypeUser)
}
func (s *Service) HandleOrgCardUpdated(ctx context.Context, e eventbus.Event) error {
	return s.projectProfile(ctx, e, domain.TypeOrg)
}

func (s *Service) projectProfile(ctx context.Context, e eventbus.Event, docType string) error {
	var p profilePayload
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	ref := docType + ":" + itoa(p.UserID)
	if _, err := s.repo.UpsertDoc(ctx, infra.Doc{
		Ref: ref, Type: docType, SubjectID: p.UserID, Owner: ref, Title: p.Name, Summary: p.Intro,
		SearchText: buildSearchText(p.Name, p.Intro),
		Region:     p.Match.Region, Industry: p.Match.Industry, Need: p.Match.Need, Offer: p.Match.Offer,
		Active: true, Version: p.SearchDocVersion,
	}); err != nil {
		return err
	}
	return s.recompute(ctx, p.UserID, domain.Profile{
		DocType: docType, Region: p.Match.Region, Industry: p.Match.Industry, Need: p.Match.Need, Offer: p.Match.Offer,
	})
}

type contentPayload struct {
	ItemID   int64  `json:"item_id,string"`
	Kind     string `json:"kind"`
	OwnerRef struct {
		Type string `json:"type"`
		ID   int64  `json:"id,string"`
	} `json:"owner_ref"`
	Title            string         `json:"title"`
	Summary          string         `json:"summary"`
	Meta             map[string]any `json:"meta"`
	RegionCode       string         `json:"region_code"`
	SearchDocVersion int            `json:"search_doc_version"`
	TagSet           struct {
		Industry []string `json:"industry"`
		Region   string   `json:"region"`
		Need     []string `json:"need"`
		Offer    []string `json:"offer"`
	} `json:"tagset"`
}

func buildSearchText(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(p)
		if b.Len() >= 4000 {
			break
		}
	}
	return b.String()
}

// metaSearchText 把内容字段里的可读文本拼进检索列（跳过 file_id/编码等内部字段）。
func metaSearchText(meta map[string]any) string {
	if len(meta) == 0 {
		return ""
	}
	keys := make([]string, 0, len(meta))
	for k := range meta {
		if strings.HasSuffix(k, "_id") || strings.HasSuffix(k, "_file_id") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var vals []string
	for _, k := range keys {
		collectMetaText(meta[k], &vals)
	}
	return buildSearchText(vals...)
}

func collectMetaText(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		if s := strings.TrimSpace(x); s != "" {
			*out = append(*out, s)
		}
	case []any:
		for _, item := range x {
			collectMetaText(item, out)
		}
	case map[string]any:
		for _, item := range x {
			collectMetaText(item, out)
		}
	}
}

func (s *Service) HandleContentPublished(ctx context.Context, e eventbus.Event) error {
	var p contentPayload
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.ItemID == 0 {
		return nil
	}
	region := p.RegionCode
	if region == "" {
		region = p.TagSet.Region
	}
	owner := ""
	if p.OwnerRef.ID > 0 {
		owner = p.OwnerRef.Type + ":" + itoa(p.OwnerRef.ID)
	}
	_, err := s.repo.UpsertDoc(ctx, infra.Doc{
		Ref: "content." + p.Kind + ":" + itoa(p.ItemID), Type: "content." + p.Kind, SubjectID: p.ItemID,
		Owner: owner,
		Title: p.Title, Summary: p.Summary, Meta: p.Meta,
		SearchText: buildSearchText(p.Title, p.Summary, metaSearchText(p.Meta)),
		Region:     region, Industry: p.TagSet.Industry, Need: p.TagSet.Need, Offer: p.TagSet.Offer,
		Active: true, Version: p.SearchDocVersion,
	})
	return err
}

func (s *Service) handleContentInactive(ctx context.Context, e eventbus.Event) error {
	var p contentPayload
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.ItemID == 0 {
		return nil
	}
	return s.repo.SetActive(ctx, "content."+p.Kind+":"+itoa(p.ItemID), false)
}

func (s *Service) HandleCertificationApproved(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	return s.repo.SetVerified(ctx, p.UserID)
}

func (s *Service) HandleMemberActivated(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
		Level  int16 `json:"level"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	return s.repo.SetMemberLevel(ctx, p.UserID, p.Level)
}

func (s *Service) HandleMemberExpired(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	return s.repo.SetMemberLevel(ctx, p.UserID, 0)
}

func (s *Service) HandleFollowed(ctx context.Context, e eventbus.Event) error {
	var p struct {
		FollowerID int64 `json:"follower_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.FollowerID == 0 {
		return nil
	}
	return s.repo.TouchActive(ctx, p.FollowerID)
}

// HandleUserRegistered 注册即给：无画像也按粗标签给 3 条（先给后要）。
func (s *Service) HandleUserRegistered(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	return s.recompute(ctx, p.UserID, domain.Profile{DocType: domain.TypeUser})
}

func (s *Service) HandleUserDeactivated(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	return s.repo.DeleteUser(ctx, p.UserID)
}

// ---- 候选预计算 ----

func (s *Service) recompute(ctx context.Context, userID int64, my domain.Profile) error {
	selfRefs := []string{"user:" + itoa(userID), "org:" + itoa(userID)}
	pool, err := s.repo.CandidatePool(ctx, my, selfRefs, 200)
	if err != nil {
		return err
	}
	if len(pool) < minGive {
		fallback, err := s.repo.AllActiveDocs(ctx, 50)
		if err != nil {
			return err
		}
		pool = mergeUnique(pool, fallback, selfRefs)
	}
	// 冷启动兜底只允许人/企业/内容进入推荐，圈子与需求不在 feed 卡片范围。
	pool = filterPoolTypes(pool, "circle", "demand")
	pool = diversifyPool(pool, 200)
	pool = capPerOwner(pool, 2)
	w := s.weightsFor(ctx, userID)
	cold := my.Region == "" && len(my.Industry) == 0 && len(my.Need) == 0 && len(my.Offer) == 0
	ranked := make([]domain.Ranked, 0, len(pool))
	for _, d := range pool {
		if cold {
			// 画像为空时不伪造匹配分/理由，只按活跃度保留候选。
			ranked = append(ranked, domain.Ranked{Ref: d.Ref, MemberLevel: d.MemberLevel, LastActive: d.LastActive.Unix()})
			continue
		}
		score, reason := domain.Evaluate(my, domain.Profile{
			DocType: d.Type, Region: d.Region, Industry: d.Industry, Need: d.Need, Offer: d.Offer,
		}, w)
		ranked = append(ranked, domain.Ranked{Ref: d.Ref, Score: score, Reason: reason,
			MemberLevel: d.MemberLevel, LastActive: d.LastActive.Unix()})
	}
	domain.SortCandidates(ranked)
	if k := s.topK(ctx); k > 0 && len(ranked) > k {
		ranked = ranked[:k]
	}
	return s.repo.ReplaceCandidates(ctx, userID, ranked)
}

// RefreshAll 周期性为全部人/组织画像重算候选（跨用户新加入场景的收敛）。
func (s *Service) RefreshAll(ctx context.Context) (int, error) {
	docs, err := s.repo.AllProfiles(ctx, 2000)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range docs {
		if err := s.recompute(ctx, d.SubjectID, domain.Profile{
			DocType: d.Type, Region: d.Region, Industry: d.Industry, Need: d.Need, Offer: d.Offer,
		}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// ---- 只读接口 ----

// Recommended 「为你推荐」：候选与公开内容混排；游客只读公开内容。
func (s *Service) Recommended(ctx context.Context, userID int64, limit int) ([]contract.Card, error) {
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	if userID == 0 {
		docs, err := s.repo.Search(ctx, infra.Filter{
			Limit: limit, ExcludeTypes: []string{"circle", "demand"},
		})
		if err != nil {
			return nil, err
		}
		return docsToCards(docs), nil
	}
	// 首页「为你推荐」只返回已有匹配分的候选，按 score DESC 稳定排序；
	// 内容/公开信息放在「最新发布」，避免 0 分卡片混入推荐。
	rows, err := s.repo.ListCandidatesFiltered(ctx, userID, "", limit, 0)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Card, 0, len(rows))
	for _, r := range rows {
		if r.Score > 0 {
			out = append(out, cardOfCandidate(r))
		}
	}
	return out, nil
}

// Feed 匹配卡片流（offset 用于换一批）。
// 对外 /matches 必须走画像候选；纯时间序只用于「最新发布」等明确场景。
func (s *Service) Feed(ctx context.Context, userID int64, limit, offset int) ([]contract.Card, error) {
	return s.mixedFeed(ctx, userID, limit, offset)
}

func (s *Service) FeedFiltered(ctx context.Context, userID int64, typ string, limit, offset int) ([]contract.Card, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	if typ != "" && !domain.ValidType(typ) {
		return nil, domain.ErrBadType
	}
	// 内容类目直读投影：审核通过即出现在对应 tab，不受画像候选 Top-K 与 30 分钟重算影响。
	// 人与企业仍走预计算候选（个性化匹配，首页只读）。
	if strings.HasPrefix(typ, "content.") {
		docs, err := s.repo.Search(ctx, infra.Filter{Type: typ, Limit: limit, Offset: offset})
		if err != nil {
			return nil, err
		}
		return docsToCards(docs), nil
	}
	// typ 为空与 Feed 一致：人/企业候选 + 公开内容混排，而不是退回全量时间序。
	if typ == "" {
		return s.mixedFeed(ctx, userID, limit, offset)
	}
	rows, err := s.repo.ListCandidatesFiltered(ctx, userID, typ, limit, offset)
	if err != nil {
		return nil, err
	}
	return candidatesToCards(rows), nil
}

// mixedFeed 「全部」页：人/企业候选与公开内容各取 limit 条后交替，去重并按 limit 截断。
// 两个来源都按同一个 offset 翻页，保证「换一批」稳定、不漏不重。
func (s *Service) mixedFeed(ctx context.Context, userID int64, limit, offset int) ([]contract.Card, error) {
	rows, err := s.repo.ListCandidatesFiltered(ctx, userID, "", limit, offset)
	if err != nil {
		return nil, err
	}
	docs, err := s.repo.Search(ctx, infra.Filter{TypePrefix: "content.", Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	out := make([]contract.Card, 0, limit)
	seen := make(map[string]bool, limit)
	refs := make([]string, 0, len(rows)+len(docs))
	for _, r := range rows {
		refs = append(refs, r.Ref)
	}
	for _, d := range docs {
		refs = append(refs, d.Ref)
	}
	shown, _ := s.repo.ShownSince(ctx, userID, refs, time.Now().Add(-7*24*time.Hour))
	strong := make(map[string]bool, len(shown))
	hidden := make(map[string]bool, len(shown))
	for ref, at := range shown {
		hidden[ref] = true
		if time.Since(at) < 24*time.Hour {
			strong[ref] = true
		}
	}
	selfUser, selfOrg := "user:"+itoa(userID), "org:"+itoa(userID)
	softCards := make([]contract.Card, 0, limit)
	push := func(c contract.Card, isSoft bool) {
		if len(out) >= limit || seen[c.Ref] || strong[c.Ref] || c.Ref == selfUser || c.Ref == selfOrg {
			return
		}
		if isSoft {
			seen[c.Ref] = true
			softCards = append(softCards, c)
			return
		}
		seen[c.Ref] = true
		out = append(out, c)
	}
	add := func(c contract.Card) {
		_, wasShown := shown[c.Ref]
		push(c, wasShown)
	}
	for i := 0; i < len(rows) || i < len(docs); i++ {
		if i < len(rows) {
			add(cardOfCandidate(rows[i]))
		}
		if i < len(docs) {
			add(cardOfDoc(docs[i]))
		}
		if len(out) >= limit {
			break
		}
	}
	// 24h 内强去重；24h~7d 只降权，冷门小样本时补到列表尾部。
	for _, c := range softCards {
		if len(out) >= limit {
			break
		}
		out = append(out, c)
	}
	if len(out) == 0 && (len(rows) > 0 || len(docs) > 0) {
		// 极端情况：全部在 24h 内看过，仍允许重复展示，不能把广场清空。
		seen = make(map[string]bool, limit)
		strong = map[string]bool{}
		for i := 0; i < len(rows) || i < len(docs); i++ {
			if i < len(rows) {
				push(cardOfCandidate(rows[i]), false)
			}
			if i < len(docs) {
				push(cardOfDoc(docs[i]), false)
			}
			if len(out) >= limit {
				break
			}
		}
	}
	if len(out) >= 10 {
		// 10% 探索位：用尚未展示的内容替换最后一张，避免同一批人/内容长期垄断。
		leftover := make([]contract.Card, 0, len(docs))
		for _, d := range docs {
			c := cardOfDoc(d)
			if !seen[c.Ref] && !hidden[c.Ref] && c.Ref != selfUser && c.Ref != selfOrg {
				leftover = append(leftover, c)
			}
		}
		if len(leftover) > 0 {
			out[len(out)-1] = leftover[rand.Intn(len(leftover))]
		}
	}
	if len(out) > 0 && userID > 0 {
		shown := make([]string, 0, len(out))
		for _, c := range out {
			shown = append(shown, c.Ref)
		}
		_ = s.repo.MarkExposed(ctx, userID, shown, s.BucketFor(ctx, userID))
	}
	return out, nil
}

// candidatesToCards 候选 → 卡片。
func candidatesToCards(rows []infra.Candidate) []contract.Card {
	out := make([]contract.Card, 0, len(rows))
	for _, c := range rows {
		out = append(out, cardOfCandidate(c))
	}
	return out
}

// cardOfCandidate 单条候选 → 卡片（含匹配分数与推荐理由）。
func cardOfCandidate(c infra.Candidate) contract.Card {
	return contract.Card{Ref: c.Ref, Type: c.Type, Title: c.Title, Cover: c.Cover,
		Region: c.Region, Score: c.Score, MemberLevel: c.MemberLevel, Verified: c.Verified, Reason: toReasons(c.Reason)}
}

// cardOfDoc 投影文档 → 卡片（无个性化评分）。
// ListObjects 统一对象列表（obj_object 视图）。
func (s *Service) ListObjects(ctx context.Context, typ string, limit, offset int) ([]contract.Card, error) {
	docs, err := s.repo.ListObjects(ctx, typ, limit, offset)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Card, 0, len(docs))
	for _, d := range docs {
		out = append(out, cardOfDoc(d))
	}
	return out, nil
}

func cardOfDoc(d infra.Doc) contract.Card {
	published := ""
	if !d.LastActive.IsZero() {
		published = d.LastActive.Format("2006-01-02")
	}
	ownerID := ""
	if sep := strings.LastIndex(d.Owner, ":"); sep >= 0 {
		ownerID = d.Owner[sep+1:]
	}
	return contract.Card{Ref: d.Ref, Type: d.Type, Title: d.Title, Summary: d.Summary, Meta: d.Meta, Industry: d.Industry, Cover: d.Cover,
		OwnerID:     ownerID,
		PublishedAt: published,
		Region:      d.Region, MemberLevel: d.MemberLevel, Verified: d.Verified,
		Need: d.Need, Offer: d.Offer}
}

// PublicFeed 游客/公开广场：不依赖画像候选，直接读公开投影。
func (s *Service) PublicFeed(ctx context.Context, typ string, limit, offset int) ([]contract.Card, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	if typ != "" && !domain.ValidType(typ) {
		return nil, domain.ErrBadType
	}
	f := infra.Filter{Type: typ, Limit: limit, Offset: offset}
	if typ == "" {
		f.ExcludeTypes = []string{"circle", "demand"}
	}
	docs, err := s.repo.Search(ctx, f)
	if err != nil {
		return nil, err
	}
	return docsToCards(docs), nil
}

// docsToCards 投影文档 → 卡片（游客/内容类目共用，无个性化评分）。
func docsToCards(docs []infra.Doc) []contract.Card {
	out := make([]contract.Card, 0, len(docs))
	for _, d := range docs {
		out = append(out, cardOfDoc(d))
	}
	return out
}

// Search 六类内容检索。
func (s *Service) Search(ctx context.Context, q contract.SearchQuery) ([]contract.Card, error) {
	items, _, err := s.SearchPage(ctx, q)
	return items, err
}

// SearchPage 搜索 keyset 分页：items 为当前页，next 为空表示没有更多。
func (s *Service) SearchPage(ctx context.Context, q contract.SearchQuery) ([]contract.Card, string, error) {
	if q.Type != "" && !domain.ValidType(q.Type) {
		return nil, "", domain.ErrBadType
	}
	limit := q.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	exclude := []string(nil)
	if q.Type == "" {
		exclude = []string{"circle", "demand"}
	}
	f := infra.Filter{
		Keyword: q.Keyword, Type: q.Type, Region: q.Region,
		Industry: q.Industry, Need: q.Need, Offer: q.Offer, Limit: limit + 1,
		ExcludeTypes: exclude,
	}
	if q.Cursor != "" {
		c, err := decodeSearchCursor(q.Cursor)
		if err != nil {
			return nil, "", domain.ErrBadType
		}
		f.Cursor = c
	}
	rows, err := s.repo.Search(ctx, f)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = encodeSearchCursor(infra.SearchCursor{Score: last.Score, LastActive: last.LastActive, Ref: last.Ref})
	}
	out := make([]contract.Card, 0, len(rows))
	for _, d := range rows {
		out = append(out, contract.Card{Ref: d.Ref, Type: d.Type, Title: d.Title, Cover: d.Cover,
			Region: d.Region, MemberLevel: d.MemberLevel, Verified: d.Verified})
	}
	return out, next, nil
}

type searchCursorPayload struct {
	Score float64 `json:"s"`
	Time  int64   `json:"t"`
	Ref   string  `json:"r"`
}

func encodeSearchCursor(c infra.SearchCursor) string {
	raw, _ := json.Marshal(searchCursorPayload{Score: c.Score, Time: c.LastActive.Unix(), Ref: c.Ref})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeSearchCursor(s string) (*infra.SearchCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	var p searchCursorPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Ref == "" {
		return nil, domain.ErrBadType
	}
	return &infra.SearchCursor{Score: p.Score, LastActive: time.Unix(p.Time, 0), Ref: p.Ref}, nil
}

// Explain 候选匹配解释（先读预计算，缺失时按当前画像即时计算）。
func (s *Service) Explain(ctx context.Context, userID int64, ref string) (contract.Explain, error) {
	rows, err := s.repo.ListCandidates(ctx, userID, 200, 0)
	if err != nil {
		return contract.Explain{}, err
	}
	for _, c := range rows {
		if c.Ref == ref {
			return contract.Explain{Ref: ref, Score: c.Score, Reason: toReasons(c.Reason)}, nil
		}
	}
	my, err := s.repo.GetDoc(ctx, refOf(domain.TypeUser, userID))
	if err != nil {
		return contract.Explain{}, domain.ErrNoProfile
	}
	their, err := s.repo.GetDoc(ctx, ref)
	if err != nil {
		return contract.Explain{}, domain.ErrNoCandidate
	}
	score, reason := domain.Evaluate(
		domain.Profile{DocType: my.Type, Region: my.Region, Industry: my.Industry, Need: my.Need, Offer: my.Offer},
		domain.Profile{DocType: their.Type, Region: their.Region, Industry: their.Industry, Need: their.Need, Offer: their.Offer},
		s.weightsFor(ctx, userID))
	return contract.Explain{Ref: ref, Score: score, Reason: toReasons(reason)}, nil
}

// Rebuild 投影影子表重建：先写 dsc_shadow，成功后再原子切换，失败不影响线上表。
func (s *Service) Rebuild(ctx context.Context) (int, error) {
	before := s.countDocs(ctx)
	if s.outbox == nil {
		return 0, nil
	}
	if _, err := s.pool.Exec(ctx, `
		DROP SCHEMA IF EXISTS dsc_shadow CASCADE;
		CREATE SCHEMA dsc_shadow;
		CREATE TABLE dsc_shadow.dsc_search_doc (LIKE public.dsc_search_doc INCLUDING ALL);
		CREATE TABLE dsc_shadow.dsc_match_candidates (LIKE public.dsc_match_candidates INCLUDING ALL);
		CREATE TABLE dsc_shadow.dsc_exposure (LIKE public.dsc_exposure INCLUDING ALL);`); err != nil {
		return 0, err
	}
	shadowPool, err := s.pool.CloneWithSearchPath(ctx, "dsc_shadow,public")
	if err != nil {
		return 0, err
	}
	defer shadowPool.Close()
	shadow := *s
	shadow.repo = infra.NewStore(shadowPool)
	if err := shadow.repo.Reset(ctx); err != nil {
		return 0, err
	}

	cutoffTime, cutoffID, n, err := shadow.replayFrom(ctx, time.Time{}, "")
	if err != nil {
		return 0, err
	}
	var after int
	if err := shadowPool.QueryRow(ctx, `SELECT count(1) FROM dsc_search_doc`).Scan(&after); err != nil {
		return n, err
	}
	if before > 0 && after == 0 {
		return n, fmt.Errorf("discovery: 影子投影为空，拒绝切换（回放 %d 条）", n)
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `DROP VIEW IF EXISTS obj_object`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `ALTER TABLE dsc_search_doc RENAME TO dsc_search_doc_old`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DROP TABLE dsc_search_doc_old`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `ALTER TABLE dsc_shadow.dsc_search_doc SET SCHEMA public`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `CREATE OR REPLACE VIEW obj_object AS
			SELECT doc_ref AS ref, doc_type AS object_type, subject_id, title, summary, meta, cover,
			       region_code AS region, industry, need, offer, member_level, verified, active,
			       search_doc_version, last_active_at
			FROM dsc_search_doc`)
		return err
	}); err != nil {
		return n, err
	}
	// 切换期间的新事件在旧表处理过，必须在切换后补放到新表。
	delta := 0
	if !cutoffTime.IsZero() || cutoffID != "" {
		_, _, delta, err = s.replayFrom(ctx, cutoffTime, cutoffID)
		if err != nil {
			return n, err
		}
	}
	_, _ = s.pool.Exec(ctx, `DROP SCHEMA IF EXISTS dsc_shadow CASCADE`)
	return n + delta, nil
}

func (s *Service) replayFrom(ctx context.Context, after time.Time, afterID string) (time.Time, string, int, error) {
	events, err := s.outbox.ListAfter(ctx, after, afterID, 5000)
	if err != nil {
		return after, afterID, 0, err
	}
	n := 0
	lastTime, lastID := after, afterID
	for {
		for _, e := range events {
			if err := s.dispatch(ctx, e); err != nil {
				return lastTime, lastID, n, err
			}
			n++
			lastTime, lastID = e.OccurredAt, e.ID
		}
		if len(events) < 5000 {
			break
		}
		events, err = s.outbox.ListAfter(ctx, lastTime, lastID, 5000)
		if err != nil {
			return lastTime, lastID, n, err
		}
	}
	return lastTime, lastID, n, nil
}

func (s *Service) countDocs(ctx context.Context) int {
	var n int
	_ = s.pool.QueryRow(ctx, `SELECT count(1) FROM dsc_search_doc`).Scan(&n)
	return n
}

func (s *Service) dispatch(ctx context.Context, e eventbus.Event) error {
	switch e.Topic {
	case TopicProfileUpdated:
		return s.HandleProfileUpdated(ctx, e)
	case TopicOrgCardUpdated:
		return s.HandleOrgCardUpdated(ctx, e)
	case TopicContentPublished:
		return s.HandleContentPublished(ctx, e)
	case TopicContentTakenDown, TopicContentClosed, TopicContentRevisionPending:
		return s.handleContentInactive(ctx, e)
	case TopicCertApproved:
		return s.HandleCertificationApproved(ctx, e)
	case TopicMemberActivated:
		return s.HandleMemberActivated(ctx, e)
	case TopicMemberExpired:
		return s.HandleMemberExpired(ctx, e)
	case TopicFollowed:
		return s.HandleFollowed(ctx, e)
	case TopicUserRegistered:
		return s.HandleUserRegistered(ctx, e)
	case TopicUserDeactivated:
		return s.HandleUserDeactivated(ctx, e)
	case TopicIdentityTypeChanged:
		return s.HandleIdentityTypeChanged(ctx, e)
	case TopicCircleCreated:
		return s.HandleCircleCreated(ctx, e)
	case TopicCircleEnded, TopicCircleDissolved:
		return s.handleCircleInactive(ctx, e)
	case TopicDemandPublished:
		return s.HandleDemandPublished(ctx, e)
	case TopicDemandExpired:
		return s.handleDemandInactive(ctx, e)
	default:
		return nil
	}
}

// ---- 内部 ----

func (s *Service) weights(ctx context.Context) domain.Weights {
	w := domain.DefaultWeights()
	if s.settings == nil {
		return w
	}
	if v, err := s.settings.Int(ctx, 1, KeyWeightNeed); err == nil && v > 0 {
		w.Need = int(v)
	}
	if v, err := s.settings.Int(ctx, 1, KeyWeightIndustry); err == nil && v > 0 {
		w.Industry = int(v)
	}
	if v, err := s.settings.Int(ctx, 1, KeyWeightRegion); err == nil && v > 0 {
		w.Region = int(v)
	}
	if v, err := s.settings.Int(ctx, 1, KeyWeightIdentity); err == nil && v > 0 {
		w.Identity = int(v)
	}
	return w
}

// BucketFor 返回用户 A/B 桶（0-99）；未开启实验返回 -1。
func (s *Service) BucketFor(ctx context.Context, userID int64) int16 {
	if s.settings == nil || userID == 0 {
		return -1
	}
	ratio, err := s.settings.Int(ctx, 1, KeyABRatio)
	if err != nil || ratio <= 0 || ratio > 100 {
		return -1
	}
	exp := "match-v2"
	if v, err := s.settings.Get(ctx, 1, KeyABExperiment); err == nil && strings.TrimSpace(v) != "" {
		exp = strings.TrimSpace(v)
	}
	return int16(domain.ABBucket(userID, exp))
}

// weightsFor 按用户稳定分桶选择对照组/实验组权重。
func (s *Service) weightsFor(ctx context.Context, userID int64) domain.Weights {
	w := s.weights(ctx)
	bucket := s.BucketFor(ctx, userID)
	if bucket < 0 {
		return w
	}
	ratio, _ := s.settings.Int(ctx, 1, KeyABRatio)
	if int(bucket) >= int(ratio) {
		return w
	}
	// 实验组：更偏行业/区域，降低身份固定加分。
	return domain.Weights{Need: 35, Industry: 30, Region: 25, Identity: 10}
}

func (s *Service) topK(ctx context.Context) int {
	if s.settings == nil {
		return 20
	}
	if v, err := s.settings.Int(ctx, 1, KeyMatchTopK); err == nil && v > 0 {
		return int(v)
	}
	return 20
}

func toReasons(items []domain.ReasonItem) []contract.Reason {
	out := make([]contract.Reason, 0, len(items))
	for _, r := range items {
		out = append(out, contract.Reason{Dimension: r.Dimension, Text: r.Text})
	}
	return out
}

func refOf(docType string, id int64) string { return docType + ":" + itoa(id) }

func itoa(id int64) string { return fmt.Sprintf("%d", id) }

func mergeUnique(a, b []infra.Doc, excludeRefs []string) []infra.Doc {
	skip := make(map[string]bool, len(excludeRefs))
	for _, ref := range excludeRefs {
		skip[ref] = true
	}
	seen := make(map[string]bool, len(excludeRefs))
	out := make([]infra.Doc, 0, len(a)+len(b))
	for _, d := range a {
		if !skip[d.Ref] && !skip[d.Owner] && !seen[d.Ref] {
			seen[d.Ref] = true
			out = append(out, d)
		}
	}
	for _, d := range b {
		if !skip[d.Ref] && !skip[d.Owner] && !seen[d.Ref] {
			seen[d.Ref] = true
			out = append(out, d)
		}
	}
	return out
}

// capPerOwner 同一归属主体最多保留 n 条候选，避免单一发布者刷屏。
func capPerOwner(list []infra.Doc, n int) []infra.Doc {
	if n <= 0 {
		return list
	}
	seen := make(map[string]int, len(list))
	out := make([]infra.Doc, 0, len(list))
	for _, d := range list {
		key := d.Owner
		if key == "" {
			key = d.Ref
		}
		if seen[key] >= n {
			continue
		}
		seen[key]++
		out = append(out, d)
	}
	return out
}

// diversifyPool 给候选池设类型配额，避免内容把人和企业挤掉；未用满的配额由溢出项补齐。
func filterPoolTypes(list []infra.Doc, excluded ...string) []infra.Doc {
	skip := make(map[string]bool, len(excluded))
	for _, t := range excluded {
		skip[t] = true
	}
	out := list[:0]
	for _, d := range list {
		if !skip[d.Type] {
			out = append(out, d)
		}
	}
	return out
}

func diversifyPool(list []infra.Doc, limit int) []infra.Doc {
	if len(list) <= 1 || limit <= 0 {
		return list
	}
	quota := map[string]int{"user": 35, "org": 35, "content": 120, "other": 10}
	used := map[string]int{}
	out := make([]infra.Doc, 0, limit)
	var overflow []infra.Doc
	for _, d := range list {
		cat := docCategory(d.Type)
		if used[cat] < quota[cat] {
			used[cat]++
			out = append(out, d)
		} else {
			overflow = append(overflow, d)
		}
	}
	for _, d := range overflow {
		if len(out) >= limit || docCategory(d.Type) == "content" {
			continue
		}
		out = append(out, d)
	}
	return out
}

func docCategory(docType string) string {
	switch {
	case docType == domain.TypeUser:
		return "user"
	case docType == domain.TypeOrg:
		return "org"
	case strings.HasPrefix(docType, "content."):
		return "content"
	default:
		return "other"
	}
}
