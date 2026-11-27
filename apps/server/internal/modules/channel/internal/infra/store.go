// Package infra 渠道模块仓储：HTTP 层不再直接拼 SQL。
package infra

import (
	"context"
	"strconv"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/modules/channel/contract"
	"catcube/pkg/ids"
)

type Store struct{ pool *db.Pool }

func NewStore(pool *db.Pool) *Store { return &Store{pool: pool} }

func (s *Store) FindOperatorByUser(ctx context.Context, userID int64) (contract.Operator, bool, error) {
	var o contract.Operator
	var opened *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, region_code, name, status, referrer_operator_id, opened_at
		FROM chn_operator WHERE user_id=$1`, userID).
		Scan(&o.ID, &o.UserID, &o.RegionCode, &o.Name, &o.Status, &o.ReferrerOperatorID, &opened)
	if err != nil {
		return contract.Operator{}, false, nil
	}
	if opened != nil {
		o.OpenedAt = opened.Unix()
	}
	return o, true, nil
}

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
