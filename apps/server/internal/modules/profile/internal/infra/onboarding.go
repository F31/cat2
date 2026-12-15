package infra

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"catcube/internal/kernel/db"

	"github.com/jackc/pgx/v5"
)

// Onboarding 入驻审核记录。
type Onboarding struct {
	ID             int64
	UserID         int64
	IdentityType   int16
	Name           string
	AvatarFileID   int64
	OrgName        string
	LicenseFileIDs []int64
	// Extra 类型差异化字段（区域/行业/需求/组织类型/交付/简介/身份标签）
	Extra        map[string]any
	Status       int16 // 0待审/1通过/2驳回
	RejectReason string
	CreatedAt    time.Time
	ReviewedAt   *time.Time
}

const onboardingCols = `id, user_id, identity_type, name, COALESCE(avatar_file_id,0), org_name,
	COALESCE(license_file_ids,'[]'::jsonb), status, reject_reason, created_at, extra`

func scanOnboarding(row pgx.Row) (Onboarding, error) {
	var o Onboarding
	var raw []byte
	var extra []byte
	err := row.Scan(&o.ID, &o.UserID, &o.IdentityType, &o.Name, &o.AvatarFileID, &o.OrgName,
		&raw, &o.Status, &o.RejectReason, &o.CreatedAt, &extra)
	if err != nil {
		return o, err
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &o.LicenseFileIDs)
	}
	if len(extra) > 0 {
		_ = json.Unmarshal(extra, &o.Extra)
	}
	return o, nil
}

func extraJSON(m map[string]any) []byte {
	if len(m) == 0 {
		return nil
	}
	b, _ := json.Marshal(m)
	return b
}

// SubmitOnboarding 提交入驻申请（覆盖同一用户旧的待审记录）。
func (s *Store) SubmitOnboarding(ctx context.Context, o Onboarding) error {
	lic, _ := json.Marshal(o.LicenseFileIDs)
	var avatar any
	if o.AvatarFileID > 0 {
		avatar = o.AvatarFileID
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM prf_onboarding WHERE user_id=$1 AND status=0`, o.UserID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO prf_onboarding (id, user_id, identity_type, name, avatar_file_id, org_name, license_file_ids, status, extra)
			VALUES ($1,$2,$3,$4,$5,$6,$7,0,$8)`,
			o.ID, o.UserID, o.IdentityType, o.Name, avatar, o.OrgName, lic, extraJSON(o.Extra))
		return err
	})
}

// SubmitApprovedOnboarding 已通过企业/机构认证的组织：直接视为入驻（不再重复交执照）。
func (s *Store) SubmitApprovedOnboarding(ctx context.Context, o Onboarding) error {
	lic, _ := json.Marshal(o.LicenseFileIDs)
	var avatar any
	if o.AvatarFileID > 0 {
		avatar = o.AvatarFileID
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM prf_onboarding WHERE user_id=$1 AND status=0`, o.UserID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO prf_onboarding (id, user_id, identity_type, name, avatar_file_id, org_name, license_file_ids, status, reviewed_at, extra)
			VALUES ($1,$2,$3,$4,$5,$6,$7,1,now(),$8)`,
			o.ID, o.UserID, o.IdentityType, o.Name, avatar, o.OrgName, lic, extraJSON(o.Extra))
		return err
	})
}

// SetOnboardingExtra 合并写入 extra 的子键（如 ocr 识别结果）。
func (s *Store) SetOnboardingExtra(ctx context.Context, id int64, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE prf_onboarding SET extra = jsonb_set(COALESCE(extra,'{}'::jsonb), ARRAY[$2]::text[], $3::jsonb), updated_at=now()
		 WHERE id=$1`, id, key, raw)
	return err
}

// LatestOnboarding 该用户最近一次入驻申请（无则 ErrNotFound）。
func (s *Store) LatestOnboarding(ctx context.Context, userID int64) (Onboarding, error) {
	o, err := scanOnboarding(s.pool.QueryRow(ctx, `
		SELECT `+onboardingCols+` FROM prf_onboarding
		 WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1`, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return o, ErrNotFound
	}
	return o, err
}

// OnboardingByID 按 ID 取入驻记录。
func (s *Store) OnboardingByID(ctx context.Context, id int64) (Onboarding, error) {
	o, err := scanOnboarding(s.pool.QueryRow(ctx, `
		SELECT `+onboardingCols+` FROM prf_onboarding WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return o, ErrNotFound
	}
	return o, err
}

// ListOnboardingCardMismatches 已通过入驻但名片身份类型不一致的记录（补偿同步用）。
func (s *Store) ListOnboardingCardMismatches(ctx context.Context, limit int) ([]Onboarding, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+onboardingCols+` FROM prf_onboarding o
		 WHERE o.id IN (
			SELECT DISTINCT ON (user_id) id FROM prf_onboarding
			 ORDER BY user_id, created_at DESC, id DESC
		 )
		 AND o.status=1
		 AND EXISTS (SELECT 1 FROM prf_card c WHERE c.user_id=o.user_id AND c.identity_type <> o.identity_type)
		 ORDER BY o.created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Onboarding
	for rows.Next() {
		o, err := scanOnboarding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// IsOnboarded 是否已通过入驻审核。
func (s *Store) IsOnboarded(ctx context.Context, userID int64) (bool, error) {
	// 以最近一次入驻记录的状态为准：撤销后即使历史记录仍是“通过”，也算未入驻
	var status int16
	err := s.pool.QueryRow(ctx, `
		SELECT status FROM prf_onboarding WHERE user_id=$1
		 ORDER BY created_at DESC, id DESC LIMIT 1`, userID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return status == 1, nil
}

// ListOnboardings 后台列表（status<0 全部）。
func (s *Store) ListOnboardings(ctx context.Context, status int16, limit int) ([]Onboarding, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+onboardingCols+` FROM prf_onboarding
		 WHERE ($1 < 0 OR status=$1) ORDER BY status, created_at DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Onboarding
	for rows.Next() {
		o, err := scanOnboarding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// DecideOnboarding 审核入驻（仅待审可处理）。
// RevokeOnboarding 撤销已通过的入驻（status 1→2），用户回到未入驻状态并可重新提交。
func (s *Store) RevokeOnboarding(ctx context.Context, id, reviewerID int64, reason string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE prf_onboarding SET status=2, reject_reason=$2, reviewer_id=$3, reviewed_at=now(), updated_at=now()
		 WHERE user_id=(SELECT user_id FROM prf_onboarding WHERE id=$1) AND status=1`, id, reason, reviewerID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) DecideOnboarding(ctx context.Context, id, reviewerID int64, status int16, reason string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE prf_onboarding SET status=$2, reject_reason=$3, reviewer_id=$4, reviewed_at=now(), updated_at=now()
		 WHERE id=$1 AND status=0`, id, status, reason, reviewerID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
