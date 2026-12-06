// Package infra profile 仓储（PG，prf_ 前缀）。
package infra

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"catcube/internal/kernel/db"
	"catcube/internal/modules/profile/internal/domain"
)

// IdentityChange 身份变更申请。
type IdentityChange struct {
	ID       int64
	UserID   int64
	UserName string
	FromType int16
	ToType   int16
	Status   int16
	Reason   string
	// Kind 变更类型：identity=个人/组织身份切换；org_name=认证企业改名。
	Kind      string
	ToName    string
	CreatedAt time.Time
}

// ErrNotFound 记录不存在。
var ErrNotFound = errors.New("infra: 名片不存在")

// Card 名片记录（本模块 infra 可见）。
type Card struct {
	UserID           int64
	SubjectTypeCode  string
	OrgTypeCode      string
	IdentityType     int16
	Name             string
	AvatarFileID     int64
	RegionCode       string
	IndustryCodes    []string
	NeedCodes        []string
	OfferCodes       []string
	AdvantageField   string
	Background       string
	TargetCustomers  string
	TargetChannels   string
	QualificationIDs []int64
	CoreStrength     string
	Intro            string
	OrgHonor         string
	OrgDelivery      string
	Company          string
	JobTitle         string
	Association      string
	IdentityTag      string
	ContactPhoneEnc  []byte
	Visibility       domain.Visibility
	ProfileTier      int16
	SearchDocVersion int
	LockedFields     []string
	Version          int
}

// Store profile 仓储。
type Store struct{ pool *db.Pool }

func NewStore(pool *db.Pool) *Store { return &Store{pool: pool} }

const cols = `user_id, subject_type_code, COALESCE(org_type_code,''), identity_type, COALESCE(name,''),
	COALESCE(avatar_file_id,0), COALESCE(region_code,''), COALESCE(industry_codes,''),
	COALESCE(need_codes,''), COALESCE(offer_codes,''), COALESCE(advantage_field,''),
	COALESCE(background,''), COALESCE(target_customers,''), COALESCE(target_channels,''),
	COALESCE(qualification_file_ids,'[]'::jsonb), COALESCE(core_strength,''), COALESCE(intro,''),
	COALESCE(org_honor,''), COALESCE(org_delivery,''),
	contact_phone_enc, visibility_settings, profile_tier, search_doc_version, locked_fields,
	COALESCE(company,''), COALESCE(job_title,''), COALESCE(association,''), COALESCE(identity_tag,''), version`

// rowScanner 兼容 pgx.Row 与 pgx.Rows（批量读取复用同一列解析）。
type rowScanner interface {
	Scan(dest ...any) error
}

func scan(row pgx.Row) (Card, error) { return scanCard(row) }

func scanCard(row rowScanner) (Card, error) {
	var c Card
	var industry, need, offer string
	var qualRaw, visRaw, lockRaw []byte
	err := row.Scan(&c.UserID, &c.SubjectTypeCode, &c.OrgTypeCode, &c.IdentityType, &c.Name,
		&c.AvatarFileID, &c.RegionCode, &industry, &need, &offer, &c.AdvantageField,
		&c.Background, &c.TargetCustomers, &c.TargetChannels, &qualRaw, &c.CoreStrength, &c.Intro,
		&c.OrgHonor, &c.OrgDelivery, &c.ContactPhoneEnc, &visRaw, &c.ProfileTier, &c.SearchDocVersion, &lockRaw,
		&c.Company, &c.JobTitle, &c.Association, &c.IdentityTag, &c.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	c.IndustryCodes = domain.SplitCodes(industry)
	c.NeedCodes = domain.SplitCodes(need)
	c.OfferCodes = domain.SplitCodes(offer)
	c.Visibility = domain.Visibility{}
	if len(visRaw) > 0 {
		_ = json.Unmarshal(visRaw, &c.Visibility)
	}
	if len(qualRaw) > 0 {
		_ = json.Unmarshal(qualRaw, &c.QualificationIDs)
	}
	if len(lockRaw) > 0 {
		_ = json.Unmarshal(lockRaw, &c.LockedFields)
	}
	return c, nil
}

// GetByUserID 按账号取名片。
func (s *Store) GetByUserID(ctx context.Context, userID int64) (Card, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+cols+` FROM prf_card WHERE user_id=$1`, userID))
}

// CreateShareToken 记录名片分享令牌（同用户可有多条，旧链接到期前继续有效）。
func (s *Store) CreateShareToken(ctx context.Context, id, userID int64, token string, expire time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO prf_card_share (id, user_id, token, expire_at) VALUES ($1,$2,$3,$4)`,
		id, userID, token, expire)
	return err
}

// ShareTokenValid 校验令牌属于该用户、未过期且未被撤销。
func (s *Store) ShareTokenValid(ctx context.Context, userID int64, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(1) FROM prf_card_share
		 WHERE user_id=$1 AND token=$2 AND expire_at > now() AND revoked_at IS NULL`, userID, token).Scan(&n)
	return n > 0, err
}

// RevokeShareTokens 撤销该用户全部未过期令牌（旧分享链接立即失效）。
func (s *Store) RevokeShareTokens(ctx context.Context, userID int64) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE prf_card_share SET revoked_at=now()
		 WHERE user_id=$1 AND revoked_at IS NULL AND expire_at > now()`, userID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// GetByUserIDs 批量取名片（BFF 列表补全作者信息，替代逐条 CardOf）。
func (s *Store) GetByUserIDs(ctx context.Context, userIDs []int64) ([]Card, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT `+cols+` FROM prf_card WHERE user_id = ANY($1)`, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Card, 0, len(userIDs))
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateDefault 注册时建默认名片（第一层：账号ID + 身份类型 + 默认名称）。
func (s *Store) CreateDefault(ctx context.Context, tx db.Tx, userID int64, identityType int16, name string) error {
	// 名称留空：注册即写「猫平方用户」会让所有人同名，姓名应由用户填写（我的→完善资料）
	_, err := tx.Exec(ctx, `
		INSERT INTO prf_card (user_id, identity_type, name, visibility_settings, profile_tier, created_at, updated_at)
		VALUES ($1,$2,$3,'{}'::jsonb,1,now(),now())
		ON CONFLICT (user_id) DO NOTHING`, userID, identityType, name)
	return err
}

// SetLockedFields 写入认证锁定字段（认证通过后由事件订阅调用）。
func (s *Store) SetLockedFields(ctx context.Context, userID int64, fields []string) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`UPDATE prf_card SET locked_fields=$2, version=version+1, updated_at=now() WHERE user_id=$1`,
		userID, raw)
	return err
}

// UpsertIdentityChange 创建/覆盖待审核身份变更（同一用户同一 kind 只保留一条待审）。
func (s *Store) UpsertIdentityChange(ctx context.Context, tx db.Tx, id, userID int64, fromType, toType int16) error {
	if _, err := tx.Exec(ctx, `DELETE FROM prf_identity_change WHERE user_id=$1 AND status=0 AND kind='identity'`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO prf_identity_change (id, user_id, from_type, to_type, kind, status, created_at)
		VALUES ($1,$2,$3,$4,'identity',0,now())`, id, userID, fromType, toType)
	return err
}

// UpsertOrgNameChange 认证企业改名：写入待审记录，名称审核通过前不生效。
// UpsertAvatarChange 已认证主体换 logo：写入待审记录（kind='avatar'，to_name 存文件 ID）。
func (s *Store) UpsertAvatarChange(ctx context.Context, tx db.Tx, id, userID, fileID int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM prf_identity_change WHERE user_id=$1 AND status=0 AND kind='avatar'`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO prf_identity_change (id, user_id, from_type, to_type, status, kind, to_name)
		VALUES ($1,$2,0,0,0,'avatar',$3)`, id, userID, strconv.FormatInt(fileID, 10))
	return err
}

func (s *Store) UpsertOrgNameChange(ctx context.Context, tx db.Tx, id, userID int64, toName string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM prf_identity_change WHERE user_id=$1 AND status=0 AND kind='org_name'`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO prf_identity_change (id, user_id, from_type, to_type, kind, to_name, status, created_at)
		VALUES ($1,$2,2,2,'org_name',$3,0,now())`, id, userID, toName)
	return err
}

// PendingOrgNameChange 当前用户待审的名称变更（没有则 ErrNotFound）。
func (s *Store) PendingOrgNameChange(ctx context.Context, userID int64) (IdentityChange, error) {
	var c IdentityChange
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, '', from_type, to_type, status, reason, kind, to_name, created_at
		FROM prf_identity_change WHERE user_id=$1 AND status=0 AND kind='org_name'
		ORDER BY created_at DESC LIMIT 1`, userID).
		Scan(&c.ID, &c.UserID, &c.UserName, &c.FromType, &c.ToType, &c.Status, &c.Reason, &c.Kind, &c.ToName, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// PendingIdentityChange 当前用户的待审身份变更。
func (s *Store) PendingIdentityChange(ctx context.Context, userID int64) (IdentityChange, error) {
	var c IdentityChange
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, COALESCE((SELECT name FROM prf_card WHERE user_id=prf_identity_change.user_id),''),
		       from_type, to_type, status, reason, kind, to_name, created_at
		FROM prf_identity_change WHERE user_id=$1 AND status=0 AND kind='identity'
		ORDER BY created_at DESC LIMIT 1`, userID).
		Scan(&c.ID, &c.UserID, &c.UserName, &c.FromType, &c.ToType, &c.Status, &c.Reason, &c.Kind, &c.ToName, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// ListIdentityChanges 后台身份变更列表（status<0 全部）。
func (s *Store) ListIdentityChanges(ctx context.Context, status int16, limit int) ([]IdentityChange, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.user_id, COALESCE((SELECT name FROM prf_card WHERE user_id=c.user_id),''),
		       c.from_type, c.to_type, c.status, c.reason, c.kind, c.to_name, c.created_at
		FROM prf_identity_change c
		WHERE ($1 < 0 OR c.status=$1)
		ORDER BY c.status, c.created_at DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IdentityChange
	for rows.Next() {
		var c IdentityChange
		if err := rows.Scan(&c.ID, &c.UserID, &c.UserName, &c.FromType, &c.ToType, &c.Status, &c.Reason, &c.Kind, &c.ToName, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ReviewIdentityChange 标记审核结果（仅待审可处理）。
func (s *Store) ReviewIdentityChange(ctx context.Context, tx db.Tx, id, reviewerID int64, status int16, reason string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE prf_identity_change SET status=$2, reason=$3, reviewer_id=$4, reviewed_at=now()
		WHERE id=$1 AND status=0`, id, status, reason, reviewerID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// GetIdentityChange 读取单条申请。
func (s *Store) GetIdentityChange(ctx context.Context, id int64) (IdentityChange, error) {
	var c IdentityChange
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, COALESCE((SELECT name FROM prf_card WHERE user_id=prf_identity_change.user_id),''),
		       from_type, to_type, status, reason, kind, to_name, created_at
		FROM prf_identity_change WHERE id=$1`, id).
		Scan(&c.ID, &c.UserID, &c.UserName, &c.FromType, &c.ToType, &c.Status, &c.Reason, &c.Kind, &c.ToName, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// Save 保存名片（存在则更新并递增 version/search_doc_version）。
func (s *Store) Save(ctx context.Context, tx db.Tx, c Card) error {
	qual, _ := json.Marshal(c.QualificationIDs)
	vis, _ := json.Marshal(c.Visibility)
	lock, _ := json.Marshal(c.LockedFields)
	_, err := tx.Exec(ctx, `
		INSERT INTO prf_card (user_id, subject_type_code, org_type_code, identity_type, name, avatar_file_id,
			region_code, industry_codes, need_codes, offer_codes, advantage_field, background,
			target_customers, target_channels, qualification_file_ids, core_strength, intro,
			org_honor, org_delivery,
			contact_phone_enc, visibility_settings, profile_tier, search_doc_version, locked_fields,
			company, job_title, association, identity_tag,
			created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,now(),now())
		ON CONFLICT (user_id) DO UPDATE SET
			subject_type_code=EXCLUDED.subject_type_code, org_type_code=EXCLUDED.org_type_code, identity_type=EXCLUDED.identity_type,
			name=EXCLUDED.name, avatar_file_id=EXCLUDED.avatar_file_id, region_code=EXCLUDED.region_code,
			industry_codes=EXCLUDED.industry_codes, need_codes=EXCLUDED.need_codes,
			offer_codes=EXCLUDED.offer_codes, advantage_field=EXCLUDED.advantage_field,
			background=EXCLUDED.background, target_customers=EXCLUDED.target_customers,
			target_channels=EXCLUDED.target_channels, qualification_file_ids=EXCLUDED.qualification_file_ids,
			core_strength=EXCLUDED.core_strength, intro=EXCLUDED.intro,
			org_honor=EXCLUDED.org_honor, org_delivery=EXCLUDED.org_delivery,
			contact_phone_enc=EXCLUDED.contact_phone_enc, visibility_settings=EXCLUDED.visibility_settings,
			profile_tier=EXCLUDED.profile_tier, search_doc_version=EXCLUDED.search_doc_version,
			locked_fields=EXCLUDED.locked_fields, company=EXCLUDED.company, job_title=EXCLUDED.job_title,
			association=EXCLUDED.association, identity_tag=EXCLUDED.identity_tag,
			version=prf_card.version+1, updated_at=now()`,
		c.UserID, c.SubjectTypeCode, c.OrgTypeCode, c.IdentityType, c.Name, c.AvatarFileID,
		c.RegionCode, domain.JoinCodes(c.IndustryCodes), domain.JoinCodes(c.NeedCodes),
		domain.JoinCodes(c.OfferCodes), c.AdvantageField, c.Background,
		c.TargetCustomers, c.TargetChannels, qual, c.CoreStrength, c.Intro, c.OrgHonor, c.OrgDelivery,
		c.ContactPhoneEnc, vis, c.ProfileTier, c.SearchDocVersion, lock,
		c.Company, c.JobTitle, c.Association, c.IdentityTag)
	return err
}
