// Package infra 运维模块仓储：审计详情等查询不再写在 HTTP 层。
package infra

import (
	"context"

	"catcube/internal/kernel/db"
)

type Store struct{ pool *db.Pool }

func NewStore(pool *db.Pool) *Store { return &Store{pool: pool} }

type AuditRecord struct {
	ID, ActorID, CreatedAt                     int64
	ActorType, Result                          int16
	Channel, Action, Target, IP, UA, RID, Hash string
	PrevHash                                   string
	Detail                                     []byte
	Archived                                   bool
}

func (s *Store) AuditDetail(ctx context.Context, id int64) (AuditRecord, error) {
	var r AuditRecord
	err := s.pool.QueryRow(ctx, `
		SELECT id, actor_id, actor_type, channel, action, COALESCE(target_ref::text,''), detail, result,
		       COALESCE(host(ip),''), COALESCE(user_agent,''), COALESCE(request_id,''), btrim(hash), btrim(prev_hash),
		       EXTRACT(EPOCH FROM created_at)::bigint, archived_at IS NOT NULL
		FROM sys_audit WHERE id=$1`, id).
		Scan(&r.ID, &r.ActorID, &r.ActorType, &r.Channel, &r.Action, &r.Target, &r.Detail, &r.Result,
			&r.IP, &r.UA, &r.RID, &r.Hash, &r.PrevHash, &r.CreatedAt, &r.Archived)
	return r, err
}
