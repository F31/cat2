// Package infra content 仓储（PG，cnt_ 前缀）：信封表 cnt_item + 四张类型子表。
package infra

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"catcube/internal/kernel/db"
	"catcube/internal/modules/content/contract"
	"catcube/internal/modules/content/internal/domain"
	dictcontract "catcube/internal/shared/dict/contract"
)

// ErrNotFound 记录不存在。
var ErrNotFound = errors.New("infra: 内容不存在")

// Item 内容信封记录。
type Item struct {
	ID               int64
	Kind             string
	OwnerRef         contract.OwnerRef
	Title            string
	Summary          string
	SearchMeta       []byte
	PendingAction    string
	PrevSnapshot     []byte
	CoverFileID      int64
	RegionCode       string
	TagSet           dictcontract.TagSet
	Status           int16
	RejectReason     string
	PublishedAt      *time.Time
	Visibility       int16
	SearchDocVersion int
	DeletedAt        *time.Time
}

// Store content 仓储。
type Store struct{ pool *db.Pool }

func NewStore(pool *db.Pool) *Store { return &Store{pool: pool} }

// InsertItem 写入信封表。
func (s *Store) InsertItem(ctx context.Context, tx db.Tx, it Item) error {
	ts, _ := json.Marshal(it.TagSet)
	_, err := tx.Exec(ctx, `
		INSERT INTO cnt_item (id, kind, owner_type, owner_id, title, cover_file_id, region_code, tagset,
			status, reject_reason, published_at, summary, visibility, owner_space_id, search_doc_version, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,1,1,1,now(),now())`,
		it.ID, it.Kind, it.OwnerRef.Type, it.OwnerRef.ID, it.Title, nullID(it.CoverFileID),
		it.RegionCode, ts, it.Status, nullStr(it.RejectReason), it.PublishedAt, nullStr(it.Summary))
	return err
}

const itemCols = `id, kind, owner_type, owner_id, title, COALESCE(summary,''), COALESCE(search_meta,'{}'::jsonb), COALESCE(pending_action,''), prev_snapshot, COALESCE(cover_file_id,0), COALESCE(region_code,''),
	tagset, status, COALESCE(reject_reason,''), published_at, visibility, search_doc_version, deleted_at`

func scanItem(row pgx.Row) (Item, error) {
	var it Item
	var ts []byte
	err := row.Scan(&it.ID, &it.Kind, &it.OwnerRef.Type, &it.OwnerRef.ID, &it.Title, &it.Summary, &it.SearchMeta, &it.PendingAction, &it.PrevSnapshot, &it.CoverFileID,
		&it.RegionCode, &ts, &it.Status, &it.RejectReason, &it.PublishedAt, &it.Visibility, &it.SearchDocVersion, &it.DeletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return it, ErrNotFound
	}
	if err != nil {
		return it, err
	}
	if len(ts) > 0 {
		_ = json.Unmarshal(ts, &it.TagSet)
	}
	return it, nil
}

// GetItem 取信封。
func (s *Store) GetItem(ctx context.Context, id int64) (Item, error) {
	return scanItem(s.pool.QueryRow(ctx, `SELECT `+itemCols+` FROM cnt_item WHERE id=$1`, id))
}

// Briefs 批量取内容摘要（标题/类型/发布人）；供其他模块列表展示，替代跨表 JOIN。
func (s *Store) Briefs(ctx context.Context, ids []int64) (map[int64]contract.Brief, error) {
	out := make(map[int64]contract.Brief, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, title, kind, owner_id FROM cnt_item WHERE id = ANY($1)`, ids)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var b contract.Brief
		if err := rows.Scan(&b.ID, &b.Title, &b.Kind, &b.OwnerID); err != nil {
			return out, err
		}
		out[b.ID] = b
	}
	return out, rows.Err()
}

// SessionAttendee 即将开始的会议/活动 × 报名人。
type SessionAttendee struct {
	ItemID  int64
	Title   string
	StartAt time.Time
	UserID  int64
}

// SessionsStartingSoon 窗口内开始的会议/活动及其报名人（通知模块扫描；只读投影）。
// 会议与活动分别落在 cnt_meeting / cnt_event 子表，这里 UNION 后统一返回。
func (s *Store) SessionsStartingSoon(ctx context.Context, within time.Duration, limit int) ([]SessionAttendee, error) {
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	rows, err := s.pool.Query(ctx, `
		SELECT m.item_id, i.title, m.start_at, su.user_id
		FROM cnt_meeting m JOIN cnt_item i ON i.id=m.item_id
		JOIN cnt_signup su ON su.item_id=m.item_id AND su.status=1
		WHERE i.status=1 AND m.start_at > now() AND m.start_at <= now() + $1::interval
		UNION ALL
		SELECT e.item_id, i.title, e.start_at, su.user_id
		FROM cnt_event e JOIN cnt_item i ON i.id=e.item_id
		JOIN cnt_signup su ON su.item_id=e.item_id AND su.status=1
		WHERE i.status=1 AND e.start_at > now() AND e.start_at <= now() + $1::interval
		LIMIT $2`, within.String(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SessionAttendee, 0, limit)
	for rows.Next() {
		var a SessionAttendee
		if err := rows.Scan(&a.ItemID, &a.Title, &a.StartAt, &a.UserID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// CardMetas 批量取列表卡片投影（发布人 + 封面），只返回展示中的内容。
// 一次查询替代"每条一次 GetItem"，供 BFF 列表聚合使用。
func (s *Store) CardMetas(ctx context.Context, ids []int64) (map[int64]contract.CardMeta, error) {
	out := make(map[int64]contract.CardMeta, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, owner_id, COALESCE(cover_file_id,0)
		FROM cnt_item WHERE id = ANY($1) AND status = $2`, ids, contract.StatusPublished)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var m contract.CardMeta
		if err := rows.Scan(&id, &m.OwnerID, &m.CoverFileID); err != nil {
			return out, err
		}
		out[id] = m
	}
	return out, rows.Err()
}

// ListByOwner 某账号发布列表（可按 kind 过滤，新→旧）。
func (s *Store) ListByOwner(ctx context.Context, ownerID int64, kind string) ([]Item, error) {
	q := `SELECT ` + itemCols + ` FROM cnt_item WHERE owner_id=$1`
	args := []any{ownerID}
	if kind != "" {
		q += ` AND kind=$2`
		args = append(args, kind)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SignupRecord 报名记录（内容 + 报名时间）。
type SignupRecord struct {
	Item       Item
	SignedUpAt time.Time
}

// SignupUser 报名名单行。
type SignupUser struct {
	UserID     int64
	SignedUpAt time.Time
}

// SignupActive 当前用户是否已报名。
func (s *Store) SignupActive(ctx context.Context, itemID, userID int64) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM cnt_signup WHERE item_id=$1 AND user_id=$2 AND status=1)`, itemID, userID).Scan(&ok)
	return ok, err
}

// SetSignup 报名/取消报名；返回是否发生状态变更（重复报名返回 false）。
func (s *Store) SetSignup(ctx context.Context, tx db.Tx, itemID, userID int64, active bool) (bool, error) {
	var tag interface{ RowsAffected() int64 }
	var err error
	if active {
		tag, err = tx.Exec(ctx, `INSERT INTO cnt_signup (item_id, user_id, status, created_at)
			VALUES ($1,$2,1,now())
			ON CONFLICT (item_id, user_id) DO UPDATE
			SET status=1, canceled_at=NULL, created_at=now()
			WHERE cnt_signup.status=0`, itemID, userID)
	} else {
		tag, err = tx.Exec(ctx, `UPDATE cnt_signup SET status=0, canceled_at=now()
			WHERE item_id=$1 AND user_id=$2 AND status=1`, itemID, userID)
	}
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// LockSignup 同内容报名串行化锁（事务级 advisory lock，随事务结束释放）。
func (s *Store) LockSignup(ctx context.Context, tx db.Tx, itemID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, itemID)
	return err
}

// CountActive 内容有效报名数（会议等无冗余计数字段时使用）。
func (s *Store) CountActive(ctx context.Context, itemID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM cnt_signup WHERE item_id=$1 AND status=1`, itemID).Scan(&n)
	return n, err
}

// EventCount 活动人数（沿用 cnt_event.participant_count 作为对外展示总数）。
func (s *Store) EventCount(ctx context.Context, itemID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(participant_count,0) FROM cnt_event WHERE item_id=$1`, itemID).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// BumpEventCount 活动人数增减；与报名记录同事务。
func (s *Store) BumpEventCount(ctx context.Context, tx db.Tx, itemID int64, delta int) error {
	_, err := tx.Exec(ctx, `UPDATE cnt_event
		SET participant_count=GREATEST(COALESCE(participant_count,0)+$2,0) WHERE item_id=$1`, itemID, delta)
	return err
}

// ListSignupUsers 某内容的有效报名用户（主办方查看）。
func (s *Store) ListSignupUsers(ctx context.Context, itemID int64) ([]SignupUser, error) {
	rows, err := s.pool.Query(ctx, `SELECT user_id, created_at FROM cnt_signup
		WHERE item_id=$1 AND status=1 ORDER BY created_at, user_id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SignupUser
	for rows.Next() {
		var u SignupUser
		if err := rows.Scan(&u.UserID, &u.SignedUpAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ListSignups 当前用户已报名的活动/会议（新报名在前）。
func (s *Store) ListSignups(ctx context.Context, userID int64) ([]SignupRecord, error) {
	const cols = `i.id, i.kind, i.owner_type, i.owner_id, i.title, COALESCE(i.cover_file_id,0),
		COALESCE(i.region_code,''), i.tagset, i.status, COALESCE(i.reject_reason,''),
		i.published_at, i.visibility, i.search_doc_version`
	rows, err := s.pool.Query(ctx, `SELECT `+cols+`, s.created_at
		FROM cnt_signup s JOIN cnt_item i ON i.id=s.item_id
		WHERE s.user_id=$1 AND s.status=1
		ORDER BY s.created_at DESC, i.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SignupRecord
	for rows.Next() {
		var it Item
		var ts []byte
		var signedAt time.Time
		if err := rows.Scan(&it.ID, &it.Kind, &it.OwnerRef.Type, &it.OwnerRef.ID, &it.Title, &it.CoverFileID,
			&it.RegionCode, &ts, &it.Status, &it.RejectReason, &it.PublishedAt, &it.Visibility,
			&it.SearchDocVersion, &signedAt); err != nil {
			return nil, err
		}
		if len(ts) > 0 {
			_ = json.Unmarshal(ts, &it.TagSet)
		}
		out = append(out, SignupRecord{Item: it, SignedUpAt: signedAt})
	}
	return out, rows.Err()
}

// AdminTrashList 回收站列表。
func (s *Store) AdminTrashList(ctx context.Context, kind string, limit int) ([]Item, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+itemCols+` FROM cnt_item
		WHERE ($1='' OR kind=$1) AND deleted_at IS NOT NULL
		ORDER BY deleted_at DESC LIMIT $2`, kind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetDeleted 移入/移出回收站。
func (s *Store) SetDeleted(ctx context.Context, itemID int64, deleted bool) error {
	if deleted {
		_, err := s.pool.Exec(ctx, `UPDATE cnt_item SET deleted_at=now(), updated_at=now() WHERE id=$1`, itemID)
		return err
	}
	_, err := s.pool.Exec(ctx, `UPDATE cnt_item SET deleted_at=NULL, updated_at=now() WHERE id=$1`, itemID)
	return err
}

// AdminList 后台内容列表（kind 空=全部；status<0=全部）。
func (s *Store) AdminList(ctx context.Context, kind string, status int16, limit, offset int) ([]Item, int, error) {
	return s.AdminListPage(ctx, kind, status, limit, offset)
}

// AdminListPage 后台列表分页：返回当前页与总数。
func (s *Store) AdminListPage(ctx context.Context, kind string, status int16, limit, offset int) ([]Item, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(1) FROM cnt_item
		WHERE ($1='' OR kind=$1) AND ($2 < 0 OR status=$2) AND deleted_at IS NULL`, kind, status).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+itemCols+` FROM cnt_item
		 WHERE ($1='' OR kind=$1) AND ($2 < 0 OR status=$2) AND deleted_at IS NULL
		 ORDER BY created_at DESC, id DESC LIMIT $3 OFFSET $4`, kind, status, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	return out, total, rows.Err()
}

// UpdateStatus 状态流转（含驳回原因/发布时间）。
func (s *Store) UpdateStatus(ctx context.Context, tx db.Tx, id int64, status int16, reason string, publishedAt *time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE cnt_item SET status=$2, reject_reason=$3, published_at=$4,
			search_doc_version=search_doc_version+1, version=version+1, updated_at=now()
		WHERE id=$1`, id, status, nullStr(reason), publishedAt)
	return err
}

// DeleteItem 物理删除内容信封（子表由调用方先删）。
func (s *Store) DeleteItem(ctx context.Context, tx db.Tx, itemID int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM cnt_item WHERE id=$1`, itemID)
	return err
}

// SetPendingAction 设置待审核动作。
func (s *Store) SetPendingAction(ctx context.Context, itemID int64, action string) error {
	_, err := s.pool.Exec(ctx, `UPDATE cnt_item SET pending_action=$2, updated_at=now() WHERE id=$1`, itemID, action)
	return err
}

// ClearPending 清除待审核动作与编辑前快照。
func (s *Store) ClearPending(ctx context.Context, itemID int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE cnt_item SET pending_action='', prev_snapshot=NULL, updated_at=now() WHERE id=$1`, itemID)
	return err
}

// UpdateItem 本人修改内容主体字段（状态迁移由调用方经 UpdateStatus 负责）。
func (s *Store) UpdateItem(ctx context.Context, tx db.Tx, it Item) error {
	ts, _ := json.Marshal(it.TagSet)
	_, err := tx.Exec(ctx, `
		UPDATE cnt_item SET title=$2, cover_file_id=$3, region_code=$4, tagset=$5, summary=$6,
			pending_action=$7, prev_snapshot=$8, search_meta=$9,
			version=version+1, updated_at=now()
		WHERE id=$1`, it.ID, it.Title, nullID(it.CoverFileID), it.RegionCode, ts, nullStr(it.Summary), it.PendingAction, it.PrevSnapshot, it.SearchMeta)
	return err
}

// DeleteSub 删除类型子表行（修改时先删后插，避免字段残留）。
func (s *Store) DeleteSub(ctx context.Context, tx db.Tx, kind string, itemID int64) error {
	var table string
	switch kind {
	case contract.KindProject:
		table = "cnt_project"
	case contract.KindProduct:
		table = "cnt_product"
	case contract.KindMeeting:
		table = "cnt_meeting"
	case contract.KindEvent:
		table = "cnt_event"
	default:
		return domain.ErrKindUnknown
	}
	_, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE item_id=$1`, itemID)
	return err
}

// SaveSub 写类型子表（按 kind 落类型化列；联系方式密文由服务层预置 contact_phone_enc）。
func (s *Store) SaveSub(ctx context.Context, tx db.Tx, kind string, itemID int64, f map[string]any) error {
	switch kind {
	case contract.KindProject:
		images, _ := json.Marshal(strs(f, "image_file_ids"))
		_, err := tx.Exec(ctx, `
			INSERT INTO cnt_project (item_id, project_type, cooperation_mode, budget_text, demander, undertaker,
				image_file_ids, cooperation_demand, amount_wan, stage, core_strength, key_points, intro, target_customers, target_channels, contact_phone_enc)
			VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			itemID, text(f, "project_type"), text(f, "cooperation_mode"), text(f, "budget_text"),
			text(f, "demander"), text(f, "undertaker"), images, text(f, "cooperation_demand"),
			numF(f, "amount_wan"), text(f, "stage"), text(f, "core_strength"), text(f, "key_points"),
			text(f, "intro"), text(f, "target_customers"), text(f, "target_channels"), bytes(f, "contact_phone_enc"))
		return err
	case contract.KindProduct:
		carousel, _ := json.Marshal(strs(f, "carousel_file_ids"))
		_, err := tx.Exec(ctx, `
			INSERT INTO cnt_product (item_id, category, brand, spec, unit_price_text, supply_cycle, carousel_file_ids,
				application_scenario, agency_policy, target_customers, target_channels, core_strength, key_points, intro, contact_phone_enc, warehouse_status)
			VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			itemID, text(f, "category"), text(f, "brand"), text(f, "spec"), text(f, "unit_price_text"),
			text(f, "supply_cycle"), carousel, text(f, "application_scenario"), text(f, "agency_policy"),
			text(f, "target_customers"), text(f, "target_channels"), text(f, "core_strength"),
			text(f, "key_points"), text(f, "intro"), bytes(f, "contact_phone_enc"), numI(f, "warehouse_status"))
		return err
	case contract.KindMeeting:
		_, err := tx.Exec(ctx, `
			INSERT INTO cnt_meeting (item_id, theme, host, cover_file_id, start_at, end_at, location, venue_point,
				participant_limit, signup_method, attendee_target, agenda, intro)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			itemID, text(f, "theme"), text(f, "host"), numI(f, "cover_file_id"), tm(f, "start_at"), tm(f, "end_at"),
			text(f, "location"), text(f, "venue_point"), numI(f, "participant_limit"), text(f, "signup_method"),
			text(f, "attendee_target"), text(f, "agenda"), text(f, "intro"))
		return err
	case contract.KindEvent:
		_, err := tx.Exec(ctx, `
			INSERT INTO cnt_event (item_id, event_type, host, poster_file_id, start_at, end_at, location,
				participant_limit, participant_count, signup_method, ticketing_plan, intro)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			itemID, text(f, "event_type"), text(f, "host"), numI(f, "poster_file_id"), tm(f, "start_at"), tm(f, "end_at"),
			text(f, "location"), numI(f, "participant_limit"), numI(f, "participant_count"),
			text(f, "signup_method"), text(f, "ticketing_plan"), text(f, "intro"))
		return err
	}
	return errors.New("content: 未知 kind")
}

// GetSub 读类型子表（time 以 RFC3339 字符串返回）。
func (s *Store) GetSub(ctx context.Context, kind string, itemID int64) (map[string]any, error) {
	out := map[string]any{}
	switch kind {
	case contract.KindProject:
		rows, err := s.pool.Query(ctx, `SELECT item_id, project_type, cooperation_mode, budget_text, demander, undertaker,
			image_file_ids, cooperation_demand, amount_wan, stage, core_strength, key_points, intro, target_customers, target_channels, contact_phone_enc
			FROM cnt_project WHERE item_id=$1`, itemID)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		if !rows.Next() {
			return out, rows.Err()
		}
		var itemID2 int64
		var amount *float64
		var projectType, cooperationMode, budgetText, demander, undertaker, cooperationDemand *string
		var images []byte
		var stage, core, kp, intro, tc, tch *string
		var phone []byte
		if err := rows.Scan(&itemID2, &projectType, &cooperationMode, &budgetText, &demander, &undertaker,
			&images, &cooperationDemand, &amount, &stage, &core, &kp, &intro, &tc, &tch, &phone); err != nil {
			return out, err
		}
		var imageIDs []string
		_ = json.Unmarshal(images, &imageIDs)
		out["image_file_ids"] = imageIDs
		putS(out, "project_type", projectType)
		putS(out, "cooperation_mode", cooperationMode)
		putS(out, "budget_text", budgetText)
		putS(out, "demander", demander)
		putS(out, "undertaker", undertaker)
		putS(out, "cooperation_demand", cooperationDemand)
		putF(out, "amount_wan", amount)
		putS(out, "stage", stage)
		putS(out, "core_strength", core)
		putS(out, "key_points", kp)
		putS(out, "intro", intro)
		putS(out, "target_customers", tc)
		putS(out, "target_channels", tch)
		if len(phone) > 0 {
			out["contact_phone_enc"] = phone
		}
		return out, nil
	case contract.KindProduct:
		rows, err := s.pool.Query(ctx, `SELECT item_id, category, brand, spec, unit_price_text, supply_cycle, carousel_file_ids,
			application_scenario, agency_policy, target_customers, target_channels, core_strength, key_points, intro, contact_phone_enc, warehouse_status
			FROM cnt_product WHERE item_id=$1`, itemID)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		if !rows.Next() {
			return out, rows.Err()
		}
		var itemID2, warehouse int64
		var carousel []byte
		var category, brand, spec, unitPrice, supplyCycle, applicationScenario, agencyPolicy *string
		var tc, tch, core, kp, intro *string
		var phone []byte
		if err := rows.Scan(&itemID2, &category, &brand, &spec, &unitPrice, &supplyCycle, &carousel,
			&applicationScenario, &agencyPolicy, &tc, &tch, &core, &kp, &intro, &phone, &warehouse); err != nil {
			return out, err
		}
		var codes []string
		_ = json.Unmarshal(carousel, &codes)
		out["carousel_file_ids"] = codes
		putS(out, "category", category)
		putS(out, "brand", brand)
		putS(out, "spec", spec)
		putS(out, "unit_price_text", unitPrice)
		putS(out, "supply_cycle", supplyCycle)
		putS(out, "application_scenario", applicationScenario)
		putS(out, "agency_policy", agencyPolicy)
		putS(out, "target_customers", tc)
		putS(out, "target_channels", tch)
		putS(out, "core_strength", core)
		putS(out, "key_points", kp)
		putS(out, "intro", intro)
		out["warehouse_status"] = warehouse
		if len(phone) > 0 {
			out["contact_phone_enc"] = phone
		}
		return out, nil
	case contract.KindMeeting, contract.KindEvent:
		return s.getTimed(ctx, kind, itemID)
	}
	return out, errors.New("content: 未知 kind")
}

func (s *Store) getTimed(ctx context.Context, kind string, itemID int64) (map[string]any, error) {
	out := map[string]any{}
	var (
		itemID2                                    int64
		start, end                                 *time.Time
		location, venue, signup, intro             *string
		participantLimit, participantCount, poster *int64
	)
	var err error
	if kind == contract.KindMeeting {
		var theme, host, attendeeTarget, agenda *string
		var cover *int64
		err = s.pool.QueryRow(ctx, `SELECT item_id, theme, host, cover_file_id, start_at, end_at, location, venue_point,
			participant_limit, signup_method, attendee_target, agenda, intro FROM cnt_meeting WHERE item_id=$1`, itemID).
			Scan(&itemID2, &theme, &host, &cover, &start, &end, &location, &venue, &participantLimit, &signup,
				&attendeeTarget, &agenda, &intro)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return out, nil
			}
			return out, err
		}
		putS(out, "theme", theme)
		putS(out, "host", host)
		putI(out, "cover_file_id", cover)
		putT(out, "start_at", start)
		putT(out, "end_at", end)
		putS(out, "location", location)
		putS(out, "venue_point", venue)
		putI(out, "participant_limit", participantLimit)
		putS(out, "signup_method", signup)
		putS(out, "attendee_target", attendeeTarget)
		putS(out, "agenda", agenda)
		putS(out, "intro", intro)
		return out, nil
	}
	var eventType, host, ticketing *string
	err = s.pool.QueryRow(ctx, `SELECT item_id, event_type, host, poster_file_id, start_at, end_at, location,
		participant_limit, participant_count, signup_method, ticketing_plan, intro FROM cnt_event WHERE item_id=$1`, itemID).
		Scan(&itemID2, &eventType, &host, &poster, &start, &end, &location, &participantLimit, &participantCount,
			&signup, &ticketing, &intro)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, nil
		}
		return out, err
	}
	putS(out, "event_type", eventType)
	putS(out, "host", host)
	putI(out, "poster_file_id", poster)
	putT(out, "start_at", start)
	putT(out, "end_at", end)
	putS(out, "location", location)
	putI(out, "participant_limit", participantLimit)
	putI(out, "participant_count", participantCount)
	putS(out, "signup_method", signup)
	putS(out, "ticketing_plan", ticketing)
	putS(out, "intro", intro)
	return out, nil
}

// ---- 值转换辅助 ----

func text(f map[string]any, key string) any {
	if s, ok := f[key].(string); ok && s != "" {
		return s
	}
	return nil
}
func bytes(f map[string]any, key string) any {
	if b, ok := f[key].([]byte); ok && len(b) > 0 {
		return b
	}
	return nil
}
func numI(f map[string]any, key string) any {
	switch t := f[key].(type) {
	case int:
		return t
	case int64:
		return t
	case float64:
		return int64(t)
	}
	return nil
}
func numF(f map[string]any, key string) any {
	switch t := f[key].(type) {
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case float64:
		return t
	}
	return nil
}
func tm(f map[string]any, key string) any {
	if s, ok := f[key].(string); ok && s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t
		}
	}
	return nil
}
func strs(f map[string]any, key string) []string {
	switch t := f[key].(type) {
	case []string:
		return t
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return []string{}
}

func putS(m map[string]any, key string, v *string) {
	if v != nil && *v != "" {
		m[key] = *v
	}
}
func putI(m map[string]any, key string, v *int64) {
	if v != nil {
		m[key] = *v
	}
}
func putF(m map[string]any, key string, v *float64) {
	if v != nil {
		m[key] = *v
	}
}
func putT(m map[string]any, key string, v *time.Time) {
	if v != nil {
		m[key] = v.Format(time.RFC3339)
	}
}

func nullID(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}
func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
