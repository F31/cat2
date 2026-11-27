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

func (s *Store) ListAudits(ctx context.Context, sql string, args ...any) ([]AuditRecord, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditRecord{}
	for rows.Next() {
		var r AuditRecord
		if err := rows.Scan(&r.ID, &r.ActorID, &r.ActorType, &r.Channel, &r.Action, &r.Target, &r.Detail, &r.Result,
			&r.IP, &r.UA, &r.RID, &r.Hash, &r.CreatedAt, &r.Archived); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DeniedLast5m(ctx context.Context) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `
		SELECT count(1) FROM sys_audit WHERE result=1 AND created_at > now() - interval '5 minutes'`).Scan(&n)
	return n, err
}

func (s *Store) ArchiveBoundary(ctx context.Context, days string) (int64, string, error) {
	var lastID int64
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(max(id),0) FROM sys_audit WHERE created_at < now() - ($1 || ' days')::interval AND archived_at IS NULL`,
		days).Scan(&lastID); err != nil || lastID == 0 {
		return lastID, "", err
	}
	var boundary string
	err := s.pool.QueryRow(ctx, `SELECT btrim(hash) FROM sys_audit WHERE id=$1`, lastID).Scan(&boundary)
	return lastID, boundary, err
}

func (s *Store) ArchiveAudits(ctx context.Context, lastID int64, days string) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE sys_audit SET archived_at=now()
		WHERE id <= $1 AND created_at < now() - ($2 || ' days')::interval AND archived_at IS NULL`, lastID, days)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *Store) InsertAuditArchive(ctx context.Context, id int64, boundary string, lastID, rows int64) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sys_audit_archive (id, boundary_hash, last_audit_id, rows_archived, archived_at)
		VALUES ($1,$2,$3,$4,now())`, id, boundary, lastID, rows)
	return err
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
