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

func (s *Store) GetOperatorRegionStatus(ctx context.Context, id int64) (string, int16, error) {
	var region string
	var status int16
	err := s.pool.QueryRow(ctx, `SELECT region_code, status FROM chn_operator WHERE id=$1`, id).Scan(&region, &status)
	return region, status, err
}

func (s *Store) RegionOccupied(ctx context.Context, region string, excludeID int64) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(1) FROM chn_operator WHERE region_code=$1 AND status=1 AND id<>$2`, region, excludeID).Scan(&n)
	return n > 0, err
}

func (s *Store) SetOperatorOpened(ctx context.Context, id int64, status int16) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE chn_operator SET status=$2, opened_at=now(), suspended_at=NULL, updated_at=now(), version=version+1 WHERE id=$1`, id, status)
	return err
}

func (s *Store) SetOperatorSuspended(ctx context.Context, id int64, status int16) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE chn_operator SET status=$2, suspended_at=now(), updated_at=now(), version=version+1 WHERE id=$1`, id, status)
	return err
}

func (s *Store) GetOperatorStatus(ctx context.Context, id int64) (int16, error) {
	var status int16
	err := s.pool.QueryRow(ctx, `SELECT status FROM chn_operator WHERE id=$1`, id).Scan(&status)
	return status, err
}

func (s *Store) FindAttribution(ctx context.Context, userID int64) (contract.Attribution, bool, error) {
	var a contract.Attribution
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, operator_id, region_code, source, EXTRACT(EPOCH FROM bound_at)::bigint
		FROM chn_attribution WHERE user_id=$1 AND unbind_at IS NULL`, userID).
		Scan(&a.ID, &a.UserID, &a.OperatorID, &a.RegionCode, &a.Source, &a.BoundAt)
	if err != nil {
		return contract.Attribution{}, false, nil
	}
	return a, true, nil
}

func (s *Store) LinkByCode(ctx context.Context, code string) (operatorID int64, region string, err error) {
	err = s.pool.QueryRow(ctx, `SELECT operator_id, region_code FROM chn_link WHERE code=$1 AND status=0`, code).Scan(&operatorID, &region)
	return
}

func (s *Store) CreateAttribution(ctx context.Context, id, userID, operatorID int64, region, code string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO chn_attribution (id, user_id, operator_id, region_code, source, source_ref)
		VALUES ($1,$2,$3,$4,3,$5)`, id, userID, operatorID, region, code)
	return err
}

func (s *Store) FindOperatorIDByUser(ctx context.Context, userID int64) (int64, bool) {
	var id int64
	if err := s.pool.QueryRow(ctx, `SELECT id FROM chn_operator WHERE user_id=$1`, userID).Scan(&id); err != nil {
		return 0, false
	}
	return id, true
}

func (s *Store) SetOperatorReapply(ctx context.Context, id int64, region, name string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE chn_operator SET region_code=$2, name=$3, status=0, reason='', updated_at=now(), version=version+1
		WHERE id=$1`, id, region, name)
	return err
}

func (s *Store) CreateOperator(ctx context.Context, id, userID, referrerID int64, region, name string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO chn_operator (id, user_id, region_code, name, status, referrer_operator_id)
		VALUES ($1,$2,$3,$4,0,$5)`, id, userID, region, name, referrerID)
	return err
}

func (s *Store) ListOperators(ctx context.Context, status int16, regionCode string, limit int) ([]contract.Operator, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT id, user_id, region_code, name, status, referrer_operator_id, opened_at FROM chn_operator WHERE 1=1`
	args := []any{}
	if status >= 0 {
		args = append(args, status)
		q += ` AND status=$` + strconv.Itoa(len(args))
	}
	if regionCode != "" {
		args = append(args, regionCode)
		q += ` AND region_code=$` + strconv.Itoa(len(args))
	}
	q += ` ORDER BY created_at DESC LIMIT ` + strconv.Itoa(limit)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []contract.Operator{}
	for rows.Next() {
		var o contract.Operator
		var opened *time.Time
		if err := rows.Scan(&o.ID, &o.UserID, &o.RegionCode, &o.Name, &o.Status, &o.ReferrerOperatorID, &opened); err != nil {
			return nil, err
		}
		if opened != nil {
			o.OpenedAt = opened.Unix()
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) Commissions(ctx context.Context, operatorID int64, month string, limit int) ([]contract.Commission, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	q := `SELECT id, order_id, biz_type, base_fen, ratio_bp, amount_fen, month, status FROM chn_commission WHERE operator_id=$1`
	args := []any{operatorID}
	if month != "" {
		q += ` AND month=$2`
		args = append(args, month)
	}
	q += ` ORDER BY created_at DESC LIMIT ` + strconv.Itoa(limit)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []contract.Commission{}
	for rows.Next() {
		var c contract.Commission
		if err := rows.Scan(&c.ID, &c.OrderID, &c.BizType, &c.BaseFen, &c.RatioBp, &c.AmountFen, &c.Month, &c.Status); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SumCommission(ctx context.Context, operatorID int64, month string) (monthFen, totalFen int64) {
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(sum(amount_fen),0) FROM chn_commission WHERE operator_id=$1 AND month=$2`, operatorID, month).Scan(&monthFen)
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(sum(amount_fen),0) FROM chn_commission WHERE operator_id=$1`, operatorID).Scan(&totalFen)
	return
}

func (s *Store) AnnualTarget(ctx context.Context, operatorID int64, year int) (paidMembers, landingProjects int) {
	_ = s.pool.QueryRow(ctx, `
		SELECT paid_member_count, landing_project_count FROM chn_annual_target WHERE operator_id=$1 AND year=$2`,
		operatorID, year).Scan(&paidMembers, &landingProjects)
	return
}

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
