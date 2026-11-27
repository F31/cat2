// Package infra 渠道模块仓储：HTTP 层不再直接拼 SQL。
package infra

import (
	"context"
	"strconv"

	"catcube/internal/kernel/db"
	"catcube/pkg/ids"
)

type Store struct{ pool *db.Pool }

func NewStore(pool *db.Pool) *Store { return &Store{pool: pool} }

// EnsureInviteCode 返回已有邀请码；没有则创建并返回。
func (s *Store) EnsureInviteCode(ctx context.Context, operatorID int64, regionCode string) (string, error) {
	var code string
	if err := s.pool.QueryRow(ctx, `
		SELECT code FROM chn_link WHERE operator_id=$1 AND channel='invite_code' AND status=0
		ORDER BY created_at DESC LIMIT 1`, operatorID).Scan(&code); err == nil {
		return code, nil
	}
	code = "inv" + strconv.FormatInt(int64(ids.New()), 36)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO chn_link (id, operator_id, channel, code, region_code, status)
		VALUES ($1,$2,'invite_code',$3,$4,0)`, int64(ids.New()), operatorID, code, regionCode)
	return code, err
}
