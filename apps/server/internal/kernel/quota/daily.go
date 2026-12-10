package quota

import (
	"context"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/settings"
)

// PG 计数存储（sys_quota_counter，按自然日窗口）。
type PG struct{ Pool *db.Pool }

// day 自然日（Asia/Shanghai）。
func day(t time.Time) time.Time {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.UTC
	}
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// Incr 原子自增并返回新值。
func (p PG) Incr(ctx context.Context, key string, scope Scope, scopeID int64, at time.Time) (int64, error) {
	var n int64
	err := p.Pool.QueryRow(ctx, `
		INSERT INTO sys_quota_counter (quota_key, scope, scope_id, window_date, count)
		VALUES ($1,$2,$3,$4,1)
		ON CONFLICT (quota_key, scope, scope_id, window_date)
		DO UPDATE SET count = sys_quota_counter.count + 1
		RETURNING count`, key, string(scope), scopeID, day(at)).Scan(&n)
	return n, err
}

// Get 当前计数。
func (p PG) Get(ctx context.Context, key string, scope Scope, scopeID int64, at time.Time) (int64, error) {
	var n int64
	err := p.Pool.QueryRow(ctx, `
		SELECT COALESCE(count,0) FROM sys_quota_counter
		 WHERE quota_key=$1 AND scope=$2 AND scope_id=$3 AND window_date=$4`,
		key, string(scope), scopeID, day(at)).Scan(&n)
	if err != nil {
		return 0, nil // 无记录视为 0
	}
	return n, nil
}

// Tier 会员等级档位（free / vip / svip），用于拼配额配置键。
func Tier(ctx context.Context, p *policy.Engine, userID int64) string {
	if p == nil {
		return "free"
	}
	actor := p.NewActor(userID, 1)
	if ok, _ := p.Has(ctx, actor, "member.svip"); ok {
		return "svip"
	}
	if ok, _ := p.Has(ctx, actor, "member.active"); ok {
		return "vip"
	}
	return "free"
}

// Limit 读取配额上限：-1 不限，0 不可用；缺配置时取 def。
func Limit(ctx context.Context, s *settings.Registry, key, tier string, def int64) int64 {
	if s == nil {
		return def
	}
	if v, err := s.Int(ctx, 1, key+"."+tier); err == nil {
		return v
	}
	return def
}

// Take 尝试消耗一次配额；返回是否允许与上限（limit=-1 表示不限）。
func Take(ctx context.Context, p *db.Pool, key, tier string, userID int64, limit int64) (bool, int64) {
	if limit < 0 {
		return true, limit
	}
	if limit == 0 {
		return false, limit
	}
	n, err := PG{Pool: p}.Incr(ctx, key+"."+tier, ScopeUser, userID, time.Now())
	if err != nil {
		return true, limit // 计数失败不阻断业务
	}
	return n <= limit, limit
}
