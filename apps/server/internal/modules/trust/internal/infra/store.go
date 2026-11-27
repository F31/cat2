// Package infra 审核模块仓储：HTTP/用例层不再直接拼 SQL。
package infra

import (
	"context"

	"catcube/internal/kernel/db"
)

type Store struct{ pool *db.Pool }

func NewStore(pool *db.Pool) *Store { return &Store{pool: pool} }

func (s *Store) SensitiveWords(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT word FROM trs_sensitive_word WHERE status=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) ViolationPoints(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(points),0) FROM trs_violation_score WHERE user_id=$1`, userID).Scan(&n)
	return n, err
}
