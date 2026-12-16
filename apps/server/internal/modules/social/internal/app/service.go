// Package app social 应用服务：关注/取关、收藏、未读；订阅内容发布做「关注=订阅」。
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/policy"
	idcontract "catcube/internal/modules/identity/contract"
	"catcube/internal/modules/social/contract"
	"catcube/internal/modules/social/internal/domain"
	"catcube/internal/modules/social/internal/infra"
	"catcube/internal/shared/entityref"
	"catcube/pkg/ids"
)

// ContentPublishedTopic 内容发布事件 topic（social R1 不 import content R2，按契约字符串订阅）。
const ContentPublishedTopic = "content.ContentPublished.v1"

// Repo 应用层仓储能力。
type Repo interface {
	InsertFollow(ctx context.Context, tx db.Tx, followerID int64, ref domain.Ref, id int64) error
	DeleteFollow(ctx context.Context, followerID int64, ref domain.Ref) (bool, error)
	IsFollowing(ctx context.Context, followerID int64, ref domain.Ref) (bool, error)
	Following(ctx context.Context, followerID int64) ([]infra.Follow, error)
	FollowersOf(ctx context.Context, ref domain.Ref) ([]int64, error)
	InsertFavorite(ctx context.Context, tx db.Tx, userID int64, ref domain.Ref, kind string, id int64, title, cover string) error
	DeleteFavorite(ctx context.Context, userID int64, ref domain.Ref) (bool, error)
	Favorites(ctx context.Context, userID int64, kind string) ([]infra.Favorite, error)
	BumpUnread(ctx context.Context, tx db.Tx, userID int64, brief []byte) error
	Unread(ctx context.Context, userID int64) (int, error)
}

// Options 构造参数。
type Options struct {
	Repo     Repo
	Pool     *db.Pool
	Bus      *eventbus.Bus
	Resolver *entityref.Registry
	// Identity 取昵称与脱敏手机号（关注/粉丝列表展示"姓名+手机号"）
	Identity idcontract.Facade
	// Policy 能力判定（关注/收藏要求 `profile.onboarded`）
	Policy *policy.Engine
	// CardIdentity 取名片当前身份类型（1 个人 / 2 组织）；用于关注对象类型归一化
	CardIdentity func(ctx context.Context, userID int64) (int16, error)
}

// Service social 应用服务。
type Service struct {
	repo         Repo
	pool         *db.Pool
	bus          *eventbus.Bus
	resolver     *entityref.Registry
	identity     idcontract.Facade
	policy       *policy.Engine
	cardIdentity func(ctx context.Context, userID int64) (int16, error)
}

func New(o Options) *Service {
	return &Service{repo: o.Repo, pool: o.Pool, bus: o.Bus, resolver: o.Resolver, identity: o.Identity, policy: o.Policy, cardIdentity: o.CardIdentity}
}

// canonicalRef 按名片当前身份类型归一化关注对象类型（个人 user / 企业 org）。
func (s *Service) canonicalRef(ctx context.Context, ref domain.Ref) domain.Ref {
	if ref.Type != "user" && ref.Type != "org" {
		return ref
	}
	if s.cardIdentity != nil {
		if t, err := s.cardIdentity(ctx, ref.ID); err == nil {
			if t == 2 {
				ref.Type = "org"
			} else if t == 1 {
				ref.Type = "user"
			}
		}
	}
	return ref
}

func otherRefType(t string) string {
	if t == "org" {
		return "user"
	}
	return "org"
}

// requireOnboarded 关注/收藏要求已入驻（设计：注册用户无此权益，入驻用户才有）。
func (s *Service) requireOnboarded(ctx context.Context, userID int64) error {
	if s.policy == nil {
		return nil
	}
	ok, err := s.policy.Has(ctx, s.policy.NewActor(userID, 1), "profile.onboarded")
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNeedOnboard
	}
	return nil
}

// personLabel 关注/粉丝列表的展示信息：姓名（名片名优先，回落昵称）+ 脱敏手机号。
func (s *Service) personLabel(ctx context.Context, title string, userID int64) (name, phone string) {
	name = title
	if s.identity == nil || userID == 0 {
		return name, ""
	}
	if brief, err := s.identity.UserBrief(ctx, userID); err == nil {
		if name == "" {
			name = brief.Nickname
		}
		phone = brief.PhoneMasked
	}
	return name, phone
}

// Follow 关注（幂等）。设计要求：关注权益从"入驻用户"起，注册用户没有。
func (s *Service) Follow(ctx context.Context, followerID int64, target string) error {
	if err := s.requireOnboarded(ctx, followerID); err != nil {
		return err
	}
	ref, err := domain.ParseRef(target)
	if err != nil {
		return err
	}
	if ref.Type != "user" && ref.Type != "org" {
		return domain.ErrInvalidTarget
	}
	if ref.ID == followerID {
		return errors.New("social: 不能关注自己")
	}
	ref = s.canonicalRef(ctx, ref)
	if s.identity != nil {
		if brief, berr := s.identity.UserBrief(ctx, ref.ID); berr == nil && brief.Status == 3 {
			return domain.ErrTargetUnavailable
		}
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		// 清理旧身份类型的重复关注（例如账号由个人升级为企业后遗留的 user:ID 记录）
		if _, err := tx.Exec(ctx, `DELETE FROM soc_follow WHERE follower_id=$1 AND followee_id=$2 AND followee_type=$3`,
			followerID, ref.ID, otherRefType(ref.Type)); err != nil {
			return err
		}
		return s.repo.InsertFollow(ctx, tx, followerID, ref, int64(ids.New()))
	}); err != nil {
		return err
	}
	return s.emit(ctx, contract.NewFollowed(ids.New().String(), contract.FollowPayload{
		FollowerID: followerID, FolloweeID: followeeID(ref), TargetType: ref.Type, TargetID: ref.ID,
	}))
}

func followeeID(ref domain.Ref) int64 {
	if ref.Type == "user" {
		return ref.ID
	}
	return 0
}

// RemoveUser 注销账号后清理关注/粉丝/收藏等关系数据。
func (s *Service) RemoveUser(ctx context.Context, userID int64) error {
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM soc_follow WHERE follower_id=$1 OR (followee_type='user' AND followee_id=$1)`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM soc_favorite WHERE user_id=$1`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM soc_follow_unread WHERE user_id=$1`, userID)
		return err
	})
}

// Unfollow 取关（幂等）。
func (s *Service) Unfollow(ctx context.Context, followerID int64, target string) error {
	ref, err := domain.ParseRef(target)
	if err != nil {
		return err
	}
	ref = s.canonicalRef(ctx, ref)
	removed, err := s.repo.DeleteFollow(ctx, followerID, ref)
	if err != nil {
		return err
	}
	// 兼容旧数据：同时清理另一身份类型的记录
	if alt, aerr := s.repo.DeleteFollow(ctx, followerID, domain.Ref{Type: otherRefType(ref.Type), ID: ref.ID}); aerr == nil && alt {
		removed = true
	}
	if removed {
		return s.emit(ctx, contract.NewUnfollowed(ids.New().String(), contract.FollowPayload{
			FollowerID: followerID, TargetType: ref.Type, TargetID: ref.ID,
		}))
	}
	return nil
}

// IsFollowing 是否已关注。
func (s *Service) IsFollowing(ctx context.Context, followerID int64, target string) (bool, error) {
	ref, err := domain.ParseRef(target)
	if err != nil {
		return false, err
	}
	ref = s.canonicalRef(ctx, ref)
	ok, err := s.repo.IsFollowing(ctx, followerID, ref)
	if err != nil || ok {
		return ok, err
	}
	// 兼容旧身份类型记录
	return s.repo.IsFollowing(ctx, followerID, domain.Ref{Type: otherRefType(ref.Type), ID: ref.ID})
}

// Following 我关注的。
func (s *Service) Following(ctx context.Context, userID int64) ([]contract.FollowItem, error) {
	rows, err := s.repo.Following(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.FollowItem, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, f := range rows {
		ref := s.canonicalRef(ctx, f.Ref)
		if ref.Type == "user" || ref.Type == "org" {
			key := fmt.Sprintf("%s:%d", ref.Type, ref.ID)
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		item := contract.FollowItem{
			FollowerID: f.FollowerID,
			Target:     contract.Target{Type: ref.Type, ID: ref.ID},
			CreatedAt:  f.CreatedAt,
		}
		item.Title, item.Cover = s.backfill(ctx, ref)
		if ref.Type == "user" || ref.Type == "org" {
			item.Title, item.PhoneMasked = s.personLabel(ctx, item.Title, ref.ID)
		}
		out = append(out, item)
	}
	return out, nil
}

// Followers 关注我的人。
func (s *Service) Followers(ctx context.Context, userID int64) ([]contract.FollowItem, error) {
	ids_, err := s.repo.FollowersOf(ctx, domain.Ref{Type: "user", ID: userID})
	if err != nil {
		return nil, err
	}
	// 企业/机构名片以 org:<userID> 被关注；合并两类粉丝，兼容个人名片与组织名片。
	orgIDs, err := s.repo.FollowersOf(ctx, domain.Ref{Type: "org", ID: userID})
	if err != nil {
		return nil, err
	}
	seen := make(map[int64]bool, len(ids_)+len(orgIDs))
	ids_ = append(ids_, orgIDs...)
	unique := ids_[:0]
	for _, id := range ids_ {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	ids_ = unique
	out := make([]contract.FollowItem, 0, len(ids_))
	for _, fid := range ids_ {
		// 粉丝的类型以其名片当前身份为准（企业账号显示为企业，不按关注记录里的 user/org 猜测）
		ref := s.canonicalRef(ctx, domain.Ref{Type: "user", ID: fid})
		title, cover := s.backfill(ctx, ref)
		title, phone := s.personLabel(ctx, title, fid)
		out = append(out, contract.FollowItem{FollowerID: fid, Target: contract.Target{Type: ref.Type, ID: ref.ID}, Title: title, PhoneMasked: phone, Cover: cover})
	}
	return out, nil
}

// Favorite 收藏（kind 由目标类型推导）。
func (s *Service) Favorite(ctx context.Context, userID int64, target string) error {
	// 收藏同样从"入驻用户"起（设计要求注册用户为 X）
	if err := s.requireOnboarded(ctx, userID); err != nil {
		return err
	}
	ref, err := domain.ParseRef(target)
	if err != nil {
		return err
	}
	kind, ok := domain.KindOf(ref.Type)
	if !ok || kind == domain.KindPerson || kind == domain.KindCompany {
		return domain.ErrKindRequired
	}
	// V2.6：收藏时记录快照，便于内容被删/下架后仍可展示
	title, cover := s.backfill(ctx, ref)
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.InsertFavorite(ctx, tx, userID, ref, kind, int64(ids.New()), title, cover)
	})
}

// CleanInvalidFavorites 清理已失效（目标删除/下架）的收藏，返回清理数量。
func (s *Service) CleanInvalidFavorites(ctx context.Context, userID int64) (int, error) {
	rows, err := s.repo.Favorites(ctx, userID, "")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range rows {
		if title, _ := s.backfill(ctx, f.Ref); title != "" {
			continue
		}
		ok, err := s.repo.DeleteFavorite(ctx, userID, f.Ref)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}

// Unfavorite 取消收藏。
func (s *Service) Unfavorite(ctx context.Context, userID int64, target string) error {
	ref, err := domain.ParseRef(target)
	if err != nil {
		return err
	}
	_, err = s.repo.DeleteFavorite(ctx, userID, ref)
	return err
}

// Favorites 我的收藏（按 kind）。
func (s *Service) Favorites(ctx context.Context, userID int64, kind string) ([]contract.FavoriteItem, error) {
	rows, err := s.repo.Favorites(ctx, userID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]contract.FavoriteItem, 0, len(rows))
	for _, f := range rows {
		item := contract.FavoriteItem{ID: f.ID, Kind: f.Kind, Target: contract.Target{Type: f.Ref.Type, ID: f.Ref.ID}, CreatedAt: f.CreatedAt}
		item.Title, item.Cover = s.backfill(ctx, f.Ref)
		// 回填不到（已删除/下架）→ 用快照并标记失效
		if item.Title == "" {
			item.Title = f.SnapshotTitle
			item.Cover = f.SnapshotCover
			item.Invalid = true
		}
		if item.Title == "" {
			item.Title = "内容已失效"
		}
		out = append(out, item)
	}
	return out, nil
}

// Unread 未读关注动态数。
func (s *Service) Unread(ctx context.Context, userID int64) (int, error) {
	return s.repo.Unread(ctx, userID)
}

// HandleContentPublished 订阅内容发布：为每个关注者累加未读并产生通知事件（供 notice 消费）。
func (s *Service) HandleContentPublished(ctx context.Context, e eventbus.Event) error {
	var p struct {
		ItemID   int64  `json:"item_id,string"`
		Kind     string `json:"kind"`
		Title    string `json:"title"`
		OwnerRef struct {
			Type string `json:"type"`
			ID   int64  `json:"id,string"`
		} `json:"owner_ref"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return nil
	}
	if p.OwnerRef.Type != "user" || p.OwnerRef.ID == 0 {
		return nil
	}
	followers, err := s.repo.FollowersOf(ctx, domain.Ref{Type: "user", ID: p.OwnerRef.ID})
	if err != nil {
		return err
	}
	brief, _ := json.Marshal(map[string]any{"author_id": p.OwnerRef.ID, "item_id": p.ItemID, "title": p.Title})
	authorName, _ := s.backfill(ctx, domain.Ref{Type: "user", ID: p.OwnerRef.ID})
	if authorName == "" {
		authorName = "你关注的人"
	}
	for _, fid := range followers {
		if fid == p.OwnerRef.ID {
			continue
		}
		if err := s.pool.InTx(ctx, func(tx db.Tx) error {
			return s.repo.BumpUnread(ctx, tx, fid, brief)
		}); err != nil {
			return err
		}
		_ = s.emit(ctx, contract.NewFolloweePublished(ids.New().String(), contract.FolloweePublishedPayload{
			UserID: fid, AuthorID: p.OwnerRef.ID, ItemID: p.ItemID, Kind: p.Kind, Title: p.Title, AuthorName: authorName,
		}))
	}
	return nil
}

// ---- 内部 ----

func (s *Service) backfill(ctx context.Context, ref domain.Ref) (title, cover string) {
	if s.resolver == nil {
		return "", ""
	}
	info, err := s.resolver.Resolve(ctx, entityref.Ref{Type: ref.Type, ID: ref.ID})
	if err != nil {
		return "", ""
	}
	return info.Title, info.Cover
}

func (s *Service) emit(ctx context.Context, e eventbus.Event) error {
	if s.bus == nil {
		return nil
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.bus.Publish(ctx, tx, e)
	})
}
