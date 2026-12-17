// Package displayname 提供统一的用户展示名解析：最新名片名称优先，账号昵称兜底。
// 各业务模块复用同一规则，避免圈子、猫立方、消息等入口显示不一致。
package displayname

import (
	"context"
	"strings"

	idcontract "catcube/internal/modules/identity/contract"
	profilecontract "catcube/internal/modules/profile/contract"
	"catcube/internal/shared/entityref"
)

type Resolver struct {
	profile  profilecontract.Facade
	identity idcontract.Facade
	entities *entityref.Registry
}

// New 使用 profile 批量名片接口解析（圈子、猫立方等已依赖 profile 的模块）。
func New(profile profilecontract.Facade, identity idcontract.Facade) *Resolver {
	return &Resolver{profile: profile, identity: identity}
}

// NewFromEntities 使用跨模块实体引用解析（消息模块等受层级约束不能依赖 profile 的模块）。
func NewFromEntities(entities *entityref.Registry, identity idcontract.Facade) *Resolver {
	return &Resolver{entities: entities, identity: identity}
}

func (r *Resolver) Name(ctx context.Context, userID int64) string {
	return r.Names(ctx, []int64{userID})[userID]
}

// Names 通过名片批量接口一次取回名称；名片缺失时回退身份昵称。
func (r *Resolver) Names(ctx context.Context, ids []int64) map[int64]string {
	out := make(map[int64]string, len(ids))
	if r == nil || len(ids) == 0 {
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
	if r.profile != nil {
		if cards, err := r.profile.CardsOfMany(ctx, unique); err == nil {
			for id, c := range cards {
				if name := strings.TrimSpace(c.Name); name != "" {
					out[id] = name
				}
			}
		}
	}
	if r.entities != nil {
		for _, id := range unique {
			if out[id] != "" {
				continue
			}
			if info, err := r.entities.Resolve(ctx, entityref.Ref{Type: "user", ID: id}); err == nil {
				if name := strings.TrimSpace(info.Title); name != "" {
					out[id] = name
				}
			}
		}
	}
	if r.identity != nil {
		for _, id := range unique {
			if out[id] != "" {
				continue
			}
			if b, err := r.identity.UserBrief(ctx, id); err == nil {
				out[id] = strings.TrimSpace(b.Nickname)
			}
		}
	}
	return out
}
