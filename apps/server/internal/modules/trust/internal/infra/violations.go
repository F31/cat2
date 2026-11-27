package infra

import (
	"context"
	"time"

	"catcube/internal/kernel/db"
)

// ViolationRow 用户违规记录（后台）。
type ViolationRow struct {
	ID           int64     `json:"id,string"`
	UserID       int64     `json:"user_id,string"`
	Nickname     string    `json:"nickname,omitempty"`
	Points       int       `json:"points"`
	SourceTaskID int64     `json:"source_task_id,string,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// RestrictionRow 用户限制记录。
type RestrictionRow struct {
	ID        int64      `json:"id,string"`
	UserID    int64      `json:"user_id,string"`
	Nickname  string     `json:"nickname,omitempty"`
	Type      int16      `json:"type"`
	Days      int        `json:"days"`
	Reason    string     `json:"reason,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	LiftedAt  *time.Time `json:"lifted_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// ListViolations 用户违规记分（可按 user_id 过滤）。
func ListViolations(ctx context.Context, pool *db.Pool, userID int64, limit int) ([]ViolationRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := pool.Query(ctx, `
		SELECT v.id,v.user_id,COALESCE(u.nickname,''),v.points,COALESCE(v.source_task_id,0),v.created_at
		FROM trs_violation_score v LEFT JOIN idn_user u ON u.id=v.user_id
		WHERE ($1=0 OR v.user_id=$1) ORDER BY v.created_at DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ViolationRow{}
	for rows.Next() {
		var r ViolationRow
		if rows.Scan(&r.ID, &r.UserID, &r.Nickname, &r.Points, &r.SourceTaskID, &r.CreatedAt) == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// ListRestrictions 用户限制/封禁记录。
func ListRestrictions(ctx context.Context, pool *db.Pool, userID int64, limit int) ([]RestrictionRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := pool.Query(ctx, `
		SELECT r.id,r.user_id,COALESCE(u.nickname,''),r.type,r.days,COALESCE(r.reason,''),
		       r.expires_at,r.lifted_at,r.created_at
		FROM trs_restriction r LEFT JOIN idn_user u ON u.id=r.user_id
		WHERE ($1=0 OR r.user_id=$1) ORDER BY r.created_at DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RestrictionRow{}
	for rows.Next() {
		var r RestrictionRow
		if rows.Scan(&r.ID, &r.UserID, &r.Nickname, &r.Type, &r.Days, &r.Reason,
			&r.ExpiresAt, &r.LiftedAt, &r.CreatedAt) == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}
