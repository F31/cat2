package infra

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"catcube/internal/kernel/db"
)

// Affiliation 归属记录。
type Affiliation struct {
	ID           int64
	UserID       int64
	UserName     string
	OrgID        int64
	OrgName      string
	Role         string
	IsPrimary    bool
	Status       int16
	RejectReason string
	ProofIDs     []int64
	CreatedAt    time.Time
}

// OrgAdmin 组织管理员记录。
type OrgAdmin struct {
	ID        int64
	OrgID     int64
	UserID    int64
	Status    int16
	InvitedBy int64
}

// InsertAffiliation 写归属（user+org 唯一：重复申请覆盖为待核验）。
func (s *Store) InsertAffiliation(ctx context.Context, tx db.Tx, a Affiliation) error {
	proof, _ := json.Marshal(a.ProofIDs)
	_, err := tx.Exec(ctx, `
		INSERT INTO vfy_affiliation (id, user_id, org_id, role, proof_file_ids, status, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,0,now(),now())
		ON CONFLICT (user_id, org_id) DO UPDATE
		SET role=EXCLUDED.role, proof_file_ids=EXCLUDED.proof_file_ids,
		    status=0, reject_reason=NULL, reviewer_id=NULL, reviewed_at=NULL, updated_at=now()`,
		a.ID, a.UserID, a.OrgID, a.Role, proof)
	return err
}

// affCols 不再内联画像表子查询：用户/组织名称由 app 层经 entityref 补（UserName / OrgName）。
const affCols = `id, user_id, ''::text,
	org_id, ''::text,
	COALESCE(role,''), is_primary, status, COALESCE(reject_reason,''), COALESCE(proof_file_ids,'[]'::jsonb), created_at`

func scanAff(row pgx.Row) (Affiliation, error) {
	var a Affiliation
	var proof []byte
	err := row.Scan(&a.ID, &a.UserID, &a.UserName, &a.OrgID, &a.OrgName, &a.Role, &a.IsPrimary, &a.Status, &a.RejectReason, &proof, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	_ = json.Unmarshal(proof, &a.ProofIDs)
	return a, err
}

// AffiliationsOf 某账号的归属列表。
func (s *Store) AffiliationsOf(ctx context.Context, userID int64) ([]Affiliation, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+affCols+` FROM vfy_affiliation WHERE user_id=$1 ORDER BY is_primary DESC, created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Affiliation
	for rows.Next() {
		a, err := scanAff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AffiliationsOfOrg 某组织的成员归属列表。
func (s *Store) AffiliationsOfOrg(ctx context.Context, orgID int64) ([]Affiliation, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+affCols+` FROM vfy_affiliation WHERE org_id=$1 ORDER BY status, created_at`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Affiliation
	for rows.Next() {
		a, err := scanAff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// InsertVerifiedAffiliation 管理端辅助加入：直接写入已核验归属。
func (s *Store) InsertVerifiedAffiliation(ctx context.Context, tx db.Tx, a Affiliation, reviewerID int64) error {
	proof, _ := json.Marshal(a.ProofIDs)
	_, err := tx.Exec(ctx, `
		INSERT INTO vfy_affiliation (id, user_id, org_id, role, proof_file_ids, status, reviewer_id, reviewed_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,1,$6,now(),now(),now())
		ON CONFLICT (user_id, org_id) DO UPDATE
		SET role=EXCLUDED.role, proof_file_ids=EXCLUDED.proof_file_ids,
		    status=1, reject_reason=NULL, reviewer_id=EXCLUDED.reviewer_id, reviewed_at=now(), updated_at=now()`,
		a.ID, a.UserID, a.OrgID, a.Role, proof, reviewerID)
	return err
}

// RemoveAffiliation 移除已核验归属。
func (s *Store) RemoveAffiliation(ctx context.Context, orgID, userID, operatorID int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE vfy_affiliation SET status=3, is_primary=false, reviewer_id=$3, reviewed_at=now(), updated_at=now()
		WHERE org_id=$1 AND user_id=$2 AND status=1`, orgID, userID, operatorID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// GetAffiliation 单条。
func (s *Store) GetAffiliation(ctx context.Context, id int64) (Affiliation, error) {
	return scanAff(s.pool.QueryRow(ctx, `SELECT `+affCols+` FROM vfy_affiliation WHERE id=$1`, id))
}

// UpsertVerifiedAffiliation 个人组织认证通过后，直接把归属落成"已核验"。
// 否则申请人拿到了认证与标识，但名片上的单位归属仍为空/待核验，前后不一致。
func (s *Store) UpsertVerifiedAffiliation(ctx context.Context, tx db.Tx, id, userID, orgID, reviewerID int64, role string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO vfy_affiliation (id, user_id, org_id, role, proof_file_ids, status, reviewer_id, reviewed_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,'[]'::jsonb,1,$5,now(),now(),now())
		ON CONFLICT (user_id, org_id) DO UPDATE
		SET status=1, reviewer_id=EXCLUDED.reviewer_id, reviewed_at=now(), reject_reason=NULL,
		    role=COALESCE(NULLIF(EXCLUDED.role,''), vfy_affiliation.role), updated_at=now()`,
		id, userID, orgID, role, reviewerID)
	return err
}

// DecideAffiliation 核验/驳回/代处理（幂等：仅待核验可改）。
func (s *Store) DecideAffiliation(ctx context.Context, tx db.Tx, id, reviewerID int64, status int16, reason string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE vfy_affiliation SET status=$3, reviewer_id=$2, reject_reason=$4, reviewed_at=now(), updated_at=now()
		WHERE id=$1 AND status=0`, id, reviewerID, status, nullStr(reason))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// SetPrimary 设为主单位（清除同用户其他主单位）。
func (s *Store) SetPrimary(ctx context.Context, tx db.Tx, userID, id int64) error {
	if _, err := tx.Exec(ctx, `UPDATE vfy_affiliation SET is_primary=false WHERE user_id=$1 AND is_primary`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE vfy_affiliation SET is_primary=true, updated_at=now() WHERE id=$1 AND user_id=$2 AND status=1`, id, userID)
	return err
}

// OrphanAffiliations 超期未核验（平台代处理；sla 由调用方给定）。
func (s *Store) OrphanAffiliations(ctx context.Context, orgID int64, olderThanDays int, limit int) ([]Affiliation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+affCols+` FROM vfy_affiliation
		WHERE status=0 AND ($1=0 OR org_id=$1) AND created_at < now() - ($2 || ' days')::interval
		ORDER BY created_at LIMIT $3`, orgID, olderThanDays, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Affiliation
	for rows.Next() {
		a, err := scanAff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PendingAffiliations 组织待核验归属。
func (s *Store) PendingAffiliations(ctx context.Context, orgID int64, limit int) ([]Affiliation, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+affCols+` FROM vfy_affiliation WHERE org_id=$1 AND status=0 ORDER BY created_at LIMIT $2`, orgID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Affiliation
	for rows.Next() {
		a, err := scanAff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PendingAffiliationsForAdmin 当前用户作为组织管理员可审核的全部待核验归属。
func (s *Store) PendingAffiliationsForAdmin(ctx context.Context, userID int64, limit int) ([]Affiliation, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+affCols+` FROM vfy_affiliation
		WHERE status=0 AND org_id IN (
			SELECT org_id FROM vfy_org_admin WHERE user_id=$1 AND status=1
		)
		ORDER BY created_at LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAffiliations(rows)
}

// PendingAffiliationsAll 平台待核验归属（后台审核列表）。
func (s *Store) PendingAffiliationsAll(ctx context.Context, limit int) ([]Affiliation, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+affCols+` FROM vfy_affiliation
		WHERE status=0 ORDER BY created_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAffiliations(rows)
}

func scanAffiliations(rows pgx.Rows) ([]Affiliation, error) {
	var out []Affiliation
	for rows.Next() {
		a, err := scanAff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// OverdueAffiliations 超期未核验（平台代处理）。
func (s *Store) OverdueAffiliations(ctx context.Context, days, limit int) ([]Affiliation, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+affCols+` FROM vfy_affiliation
		WHERE status=0 AND created_at < now() - ($1 || ' days')::interval
		ORDER BY created_at LIMIT $2`, strconv.Itoa(days), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Affiliation
	for rows.Next() {
		a, err := scanAff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// InsertOrgAdmin 邀请管理员（待确认）。
func (s *Store) InsertOrgAdmin(ctx context.Context, tx db.Tx, id, orgID, inviterID, inviteeID int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO vfy_org_admin (id, org_id, user_id, status, invited_by, created_at, updated_at)
		VALUES ($1,$2,$3,0,$4,now(),now())
		ON CONFLICT (org_id, user_id) DO UPDATE
		SET status=0, invited_by=EXCLUDED.invited_by, reason=NULL, confirmed_at=NULL, updated_at=now()`,
		id, orgID, inviteeID, inviterID)
	return err
}

// ConfirmOrgAdmin 被邀请人确认（仅待确认可确认）。
func (s *Store) ConfirmOrgAdmin(ctx context.Context, tx db.Tx, inviteID, userID int64) (bool, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE vfy_org_admin SET status=1, confirmed_at=now(), updated_at=now()
		WHERE id=$1 AND user_id=$2 AND status=0`, inviteID, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// UpsertActiveOrgAdmin 直接置为在任（组织认证通过时首任/平台重置）。
func (s *Store) UpsertActiveOrgAdmin(ctx context.Context, tx db.Tx, id, orgID, userID int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO vfy_org_admin (id, org_id, user_id, status, confirmed_at, created_at, updated_at)
		VALUES ($1,$2,$3,1,now(),now(),now())
		ON CONFLICT (org_id, user_id) DO UPDATE
		SET status=1, reason=NULL, confirmed_at=now(), updated_at=now()`, id, orgID, userID)
	return err
}

// RemoveOrgAdmin 移除/停用管理员（平台重置）。
func (s *Store) RemoveOrgAdmin(ctx context.Context, tx db.Tx, orgID, userID int64, reason string) error {
	_, err := tx.Exec(ctx, `
		UPDATE vfy_org_admin SET status=2, reason=$3, updated_at=now()
		WHERE org_id=$1 AND user_id=$2 AND status IN (0,1)`, orgID, userID, reason)
	return err
}

// OrgAdminsOf 组织管理员列表。
func (s *Store) OrgAdminsOf(ctx context.Context, orgID int64) ([]OrgAdmin, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, org_id, user_id, status, COALESCE(invited_by,0) FROM vfy_org_admin
		WHERE org_id=$1 AND status IN (0,1) ORDER BY status, created_at`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OrgAdmin
	for rows.Next() {
		var a OrgAdmin
		if err := rows.Scan(&a.ID, &a.OrgID, &a.UserID, &a.Status, &a.InvitedBy); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ActiveOrgAdmin 是否在任。
func (s *Store) ActiveOrgAdmin(ctx context.Context, orgID, userID int64) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(1) FROM vfy_org_admin WHERE org_id=$1 AND user_id=$2 AND status=1`, orgID, userID).Scan(&n)
	return n > 0, err
}

var _ = pgx.ErrNoRows

// PendingOrgCerts 企业管理员视角的待审认证（reviewer_type=2 且属于其管理员的组织）。
// 此前企业侧"待核验"只查归属表（vfy_affiliation），个人组织认证（cert_type=3）永远不出现。
func (s *Store) PendingOrgCerts(ctx context.Context, reviewerID int64, limit int) ([]Cert, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+certCols+`, reviewer_type FROM vfy_certification c
		WHERE c.status=0 AND c.reviewer_type=2
		  AND EXISTS (SELECT 1 FROM vfy_org_admin a
		              WHERE a.org_id=c.target_org_id AND a.user_id=$1 AND a.status=1)
		ORDER BY c.submitted_at LIMIT $2`, reviewerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cert
	for rows.Next() {
		c, err := scanCertFull(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCert 单条认证。
func (s *Store) GetCert(ctx context.Context, id int64) (Cert, error) {
	return scanCertFull(s.pool.QueryRow(ctx, `SELECT `+certCols+`, reviewer_type FROM vfy_certification WHERE id=$1`, id))
}

// InsertPending 写入待审认证（含审核方与 extra）。
func (s *Store) InsertPending(ctx context.Context, tx db.Tx, c Cert, reviewerType int16, extra []byte) error {
	material, _ := json.Marshal(c.MaterialIDs)
	if len(extra) == 0 {
		extra = []byte("{}")
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO vfy_certification (id, user_id, cert_type, target_org_id, material_file_ids, extra,
			status, reviewer_type, submitted_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now(),now(),now())`,
		c.ID, c.UserID, c.CertType, nullID(c.TargetOrgID), material, extra, c.Status, reviewerType)
	return err
}

// DecideCert 审核认证（幂等：仅待审可改）。
func (s *Store) DecideCert(ctx context.Context, tx db.Tx, id, reviewerID int64, status int16, reason string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE vfy_certification SET status=$3, reviewer_id=$2, reject_reason=$4,
			reviewed_at=now(), updated_at=now()
		WHERE id=$1 AND status=0`, id, reviewerID, status, nullStr(reason))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// SetCertExtraKey 往认证记录的 extra 里写一个键（jsonb 合并，保留已有键）。
// 用途：认证通过时快照企业名称（extra.org_name），后续改名可与之比对。
func (s *Store) SetCertExtraKey(ctx context.Context, tx db.Tx, id int64, key, value string) error {
	_, err := tx.Exec(ctx, `
		UPDATE vfy_certification
		   SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object($2::text, $3::text),
		       updated_at = now()
		 WHERE id=$1`, id, key, value)
	return err
}

// PendingCerts 待审列表（reviewerType=0 表示全部，orgID>0 时限定组织类）。
func (s *Store) PendingCerts(ctx context.Context, reviewerType int16, orgID int64, limit int) ([]Cert, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+certCols+`, reviewer_type FROM vfy_certification
		WHERE status=0 AND ($1=0 OR reviewer_type=$1) AND ($2=0 OR target_org_id=$2)
		ORDER BY submitted_at LIMIT $3`, reviewerType, orgID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cert
	for rows.Next() {
		c, err := scanCertFull(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// AdminCerts 后台认证列表：按类型/状态筛选，status=-1 表示全部。
func (s *Store) AdminCerts(ctx context.Context, certType, status int16, limit int) ([]Cert, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+certCols+`, reviewer_type FROM vfy_certification
		WHERE ($1=0 OR cert_type=$1) AND ($2=-1 OR status=$2) AND status<>3
		ORDER BY submitted_at DESC LIMIT $3`, certType, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cert
	for rows.Next() {
		c, err := scanCertFull(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func scanCertFull(row pgx.Row) (Cert, error) {
	var c Cert
	var material, extra []byte
	err := row.Scan(&c.ID, &c.UserID, &c.CertType, &c.TargetOrgID, &material, &extra,
		&c.RealNameEnc, &c.IDNoEnc, &c.Status, &c.RejectReason, &c.SubmitterAt, &c.ReviewedAt, &c.ReviewerType)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	_ = json.Unmarshal(material, &c.MaterialIDs)
	_ = json.Unmarshal(extra, &c.Extra)
	return c, err
}

// CertsOfType 某账号某类认证的全部记录（含个人组织信息的待审/已认证/未认证）。
func (s *Store) CertsOfType(ctx context.Context, userID int64, certType int16) ([]Cert, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+certCols+` FROM vfy_certification
		WHERE user_id=$1 AND cert_type=$2 ORDER BY submitted_at, id`, userID, certType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cert
	for rows.Next() {
		c, err := scanCert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CertsOfTypeMany 批量取某类认证的全部记录。
func (s *Store) CertsOfTypeMany(ctx context.Context, userIDs []int64, certType int16) (map[int64][]Cert, error) {
	if len(userIDs) == 0 {
		return map[int64][]Cert{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+certCols+` FROM vfy_certification
		WHERE cert_type=$2 AND user_id = ANY($1) ORDER BY user_id, submitted_at, id`, userIDs, certType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]Cert{}
	for rows.Next() {
		c, err := scanCert(rows)
		if err != nil {
			return nil, err
		}
		out[c.UserID] = append(out[c.UserID], c)
	}
	return out, rows.Err()
}

// DeleteCert 删除认证/条目记录（仅个人组织信息未通过或未认证条目由服务层校验后调用）。
func (s *Store) DeleteCert(ctx context.Context, tx db.Tx, id int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM vfy_certification WHERE id=$1`, id)
	return err
}

// LatestOfType 某账号某类认证的最近一条。
func (s *Store) LatestOfType(ctx context.Context, userID int64, certType int16) (Cert, error) {
	return scanCertFull(s.pool.QueryRow(ctx, `
		SELECT `+certCols+`, reviewer_type FROM vfy_certification
		WHERE user_id=$1 AND cert_type=$2 ORDER BY submitted_at DESC LIMIT 1`, userID, certType))
}

// LatestCertTypes 每个用户每类认证的最新状态（仅返回已通过的类型，按类型升序）。
func (s *Store) LatestCertTypes(ctx context.Context, userIDs []int64) (map[int64][]int16, error) {
	if len(userIDs) == 0 {
		return map[int64][]int16{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (user_id, cert_type) user_id, cert_type, status
		  FROM vfy_certification
		 WHERE user_id = ANY($1) AND status=1
		 ORDER BY user_id, cert_type, submitted_at DESC, id DESC`, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]int16{}
	for rows.Next() {
		var uid int64
		var ct, st int16
		if err := rows.Scan(&uid, &ct, &st); err != nil {
			return nil, err
		}
		if st == 1 {
			out[uid] = append(out[uid], ct)
		}
	}
	return out, rows.Err()
}

// LatestApprovedCerts 每个用户每类最新一条且已通过的认证记录（带 extra/目标组织）。
func (s *Store) LatestApprovedCerts(ctx context.Context, userIDs []int64) (map[int64][]Cert, error) {
	if len(userIDs) == 0 {
		return map[int64][]Cert{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (user_id, cert_type) `+certCols+`
		  FROM vfy_certification
		 WHERE user_id = ANY($1) AND status=1
		 ORDER BY user_id, cert_type, submitted_at DESC, id DESC`, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]Cert{}
	for rows.Next() {
		c, err := scanCert(rows)
		if err != nil {
			return nil, err
		}
		if c.Status == 1 {
			out[c.UserID] = append(out[c.UserID], c)
		}
	}
	return out, rows.Err()
}

// OrgRelationCertsByTargets 以目标组织为关联方的已通过组织关系认证。
func (s *Store) OrgRelationCertsByTargets(ctx context.Context, orgIDs []int64) (map[int64][]Cert, error) {
	if len(orgIDs) == 0 {
		return map[int64][]Cert{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+certCols+` FROM vfy_certification
		 WHERE cert_type=6 AND status=1 AND target_org_id = ANY($1)
		 ORDER BY submitted_at DESC, id DESC`, orgIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]Cert{}
	for rows.Next() {
		c, err := scanCert(rows)
		if err != nil {
			return nil, err
		}
		out[c.TargetOrgID] = append(out[c.TargetOrgID], c)
	}
	return out, rows.Err()
}

// GetAffiliationByUserOrg 按 user+org 取归属。
func (s *Store) GetAffiliationByUserOrg(ctx context.Context, userID, orgID int64) (Affiliation, error) {
	return scanAff(s.pool.QueryRow(ctx, `SELECT `+affCols+` FROM vfy_affiliation WHERE user_id=$1 AND org_id=$2`, userID, orgID))
}

// BadgeDef 标识定义。
type BadgeDef struct {
	Code  string
	Label string
	Level int16
	Style []byte
}

// BadgeDefs 全部标识定义。
func (s *Store) BadgeDefs(ctx context.Context) ([]BadgeDef, error) {
	rows, err := s.pool.Query(ctx, `SELECT code, label, level, COALESCE(style,'null'::jsonb) FROM vfy_badge_def ORDER BY level, code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BadgeDef
	for rows.Next() {
		var d BadgeDef
		if err := rows.Scan(&d.Code, &d.Label, &d.Level, &d.Style); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// UpsertBadgeDef 新增/更新标识定义（后台配置；新增类型不改接口）。
func (s *Store) UpsertBadgeDef(ctx context.Context, tx db.Tx, d BadgeDef) error {
	style := d.Style
	if len(style) == 0 {
		style = []byte("null")
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO vfy_badge_def (code, label, level, style) VALUES ($1,$2,$3,$4::jsonb)
		ON CONFLICT (code) DO UPDATE SET label=EXCLUDED.label, level=EXCLUDED.level, style=EXCLUDED.style`,
		d.Code, d.Label, d.Level, style)
	return err
}

// SetBadgeGrant 授予/撤销标识（幂等）。
func (s *Store) SetBadgeGrant(ctx context.Context, tx db.Tx, subjectType string, subjectID int64, code string, grant bool) error {
	if grant {
		_, err := tx.Exec(ctx, `
			INSERT INTO vfy_badge_grant (subject_type, subject_id, badge_code, granted_at, revoked_at)
			VALUES ($1,$2,$3,now(),NULL)
			ON CONFLICT (subject_type, subject_id, badge_code) DO UPDATE SET revoked_at=NULL, granted_at=now()`,
			subjectType, subjectID, code)
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE vfy_badge_grant SET revoked_at=now()
		WHERE subject_type=$1 AND subject_id=$2 AND badge_code=$3 AND revoked_at IS NULL`,
		subjectType, subjectID, code)
	return err
}

// RevokeCert 撤销已通过的认证（status 1→2）。
func (s *Store) RevokeCert(ctx context.Context, tx db.Tx, certID, reviewerID int64, reason string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE vfy_certification SET status=2, reject_reason=$2, reviewer_id=$3, reviewed_at=now(), updated_at=now()
		 WHERE id=$1 AND status=1`, certID, reason, reviewerID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// HasOtherApprovedCert 除指定记录外，是否还有其它已通过的同类别认证。
func (s *Store) HasOtherApprovedCert(ctx context.Context, userID, excludeID int64, types []int16) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(1) FROM vfy_certification
		 WHERE user_id=$1 AND id<>$2 AND status=1 AND cert_type = ANY($3)`,
		userID, excludeID, types).Scan(&n)
	return n > 0, err
}

// DeactivateOrgAdmin 解除组织管理员在任状态。
func (s *Store) DeactivateOrgAdmin(ctx context.Context, tx db.Tx, orgID, userID int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE vfy_org_admin SET status=0, updated_at=now()
		 WHERE org_id=$1 AND user_id=$2 AND status=1`, orgID, userID)
	return err
}
