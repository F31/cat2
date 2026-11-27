// Package infra discovery 仓储（PG，dsc_ 前缀；投影只读模型）。
package infra

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"catcube/internal/kernel/db"
	"catcube/internal/modules/discovery/internal/domain"
)

// refsOf 用户个人/组织两个文档引用（避免 SQL 内 `'user:'||$1` 参数类型歧义）。
func refsOf(userID int64) (string, string) {
	s := strconv.FormatInt(userID, 10)
	return "user:" + s, "org:" + s
}

// ErrNotFound 记录不存在。
var ErrNotFound = errors.New("infra: 记录不存在")

// Doc 搜索文档（投影）。
type Doc struct {
	Ref         string
	Type        string
	SubjectID   int64
	Owner       string
	Title       string
	Summary     string
	Meta        map[string]any
	SearchText  string
	Cover       string
	Region      string
	Industry    []string
	Need        []string
	Offer       []string
	MemberLevel int16
	Verified    bool
	Active      bool
	Version     int
	LastActive  time.Time
	Score       float64
}

// Candidate 匹配候选（含回填展示信息）。
type Candidate struct {
	Ref         string
	Score       float64
	Reason      []domain.ReasonItem
	Rank        int
	Type        string
	Title       string
	Cover       string
	Region      string
	MemberLevel int16
	Verified    bool
}

// Filter 搜索过滤条件。
type Filter struct {
	Keyword string
	Type    string
	// TypePrefix 按类型前缀过滤（如 "content." 取全部内容类目；与 Type 互斥使用）。
	TypePrefix string
	// ExcludeTypes 排除的类型（如广场排除 circle/demand）。
	ExcludeTypes []string
	Region       string
	Industry     []string
	Need         []string
	Offer        []string
	Limit        int
	Offset       int
	Cursor       *SearchCursor
}

// SearchCursor 搜索 keyset 游标：相关度 + 活跃时间 + ref，三者共同保证稳定翻页。
type SearchCursor struct {
	Score      float64
	LastActive time.Time
	Ref        string
}

// Store discovery 仓储。
type Store struct{ pool *db.Pool }

func NewStore(pool *db.Pool) *Store { return &Store{pool: pool} }

const docCols = `doc_ref, doc_type, subject_id, COALESCE(owner_ref,''), title, COALESCE(summary,''), COALESCE(meta,'{}'::jsonb), COALESCE(search_text,''), COALESCE(cover,''), COALESCE(region_code,''),
	COALESCE(industry,'{}'::text[]), COALESCE(need,'{}'::text[]), COALESCE(offer,'{}'::text[]), member_level, verified, active, search_doc_version, last_active_at`

func scanDoc(row pgx.Row) (Doc, error) {
	var d Doc
	err := row.Scan(&d.Ref, &d.Type, &d.SubjectID, &d.Owner, &d.Title, &d.Summary, &d.Meta, &d.SearchText, &d.Cover, &d.Region,
		&d.Industry, &d.Need, &d.Offer, &d.MemberLevel, &d.Verified, &d.Active, &d.Version, &d.LastActive)
	return d, err
}

// UpsertDoc 写入/更新投影（版本防旧事件覆盖：仅当版本不低于现存才生效）。
func (s *Store) UpsertDoc(ctx context.Context, d Doc) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO dsc_search_doc
			(doc_ref, doc_type, subject_id, owner_ref, title, cover, region_code, industry, need, offer,
			 member_level, verified, active, search_doc_version, last_active_at, updated_at, search_text, summary, meta)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,now(),now(),$15,$16,$17)
		ON CONFLICT (doc_ref) DO UPDATE SET
			doc_type=EXCLUDED.doc_type, subject_id=EXCLUDED.subject_id, title=EXCLUDED.title,
			owner_ref=COALESCE(NULLIF(EXCLUDED.owner_ref,''), dsc_search_doc.owner_ref),
			cover=EXCLUDED.cover, region_code=EXCLUDED.region_code, industry=EXCLUDED.industry,
			need=EXCLUDED.need, offer=EXCLUDED.offer, active=EXCLUDED.active,
			search_text=EXCLUDED.search_text,
			summary=CASE WHEN EXCLUDED.summary='' THEN dsc_search_doc.summary ELSE EXCLUDED.summary END,
			meta=COALESCE(EXCLUDED.meta, dsc_search_doc.meta),
			search_doc_version=EXCLUDED.search_doc_version, last_active_at=now(), updated_at=now()
		WHERE EXCLUDED.search_doc_version >= dsc_search_doc.search_doc_version`,
		d.Ref, d.Type, d.SubjectID, d.Owner, d.Title, d.Cover, d.Region,
		arr(d.Industry), arr(d.Need), arr(d.Offer), d.MemberLevel, d.Verified, d.Active, d.Version, d.SearchText, d.Summary, d.Meta)
	return tag.RowsAffected() > 0, err
}

// SetActive 置灰/恢复（下架、关闭）。
func (s *Store) SetActive(ctx context.Context, ref string, active bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE dsc_search_doc SET active=$2, updated_at=now() WHERE doc_ref=$1`, ref, active)
	return err
}

// SetVerified 更新实名/认证标识（user 与 org 文档）。
func (s *Store) SetVerified(ctx context.Context, userID int64) error {
	u, o := refsOf(userID)
	_, err := s.pool.Exec(ctx,
		`UPDATE dsc_search_doc SET verified=true, updated_at=now() WHERE doc_ref IN ($1,$2)`, u, o)
	return err
}

// SetMemberLevel 更新会员等级（同分排序依据）。
func (s *Store) SetMemberLevel(ctx context.Context, userID int64, level int16) error {
	u, o := refsOf(userID)
	_, err := s.pool.Exec(ctx,
		`UPDATE dsc_search_doc SET member_level=$3, updated_at=now() WHERE doc_ref IN ($1,$2)`, u, o, level)
	return err
}

// TouchActive 刷新活跃时间。
func (s *Store) TouchActive(ctx context.Context, userID int64) error {
	u, o := refsOf(userID)
	_, err := s.pool.Exec(ctx,
		`UPDATE dsc_search_doc SET last_active_at=now() WHERE doc_ref IN ($1,$2)`, u, o)
	return err
}

// GetDoc 取文档。
func (s *Store) GetDoc(ctx context.Context, ref string) (Doc, error) {
	d, err := scanDoc(s.pool.QueryRow(ctx, `SELECT `+docCols+` FROM dsc_search_doc WHERE doc_ref=$1`, ref))
	if errors.Is(err, pgx.ErrNoRows) {
		return Doc{}, ErrNotFound
	}
	return d, err
}

// CandidatePool 召回候选：供给∩我需求 / 需求∩我供给 / 行业 / 区域。
func (s *Store) CandidatePool(ctx context.Context, my domain.Profile, excludeRefs []string, limit int) ([]Doc, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+docCols+` FROM dsc_search_doc
		 WHERE active=true AND NOT (doc_ref = ANY($1))
		   AND (COALESCE(owner_ref,'')='' OR NOT (owner_ref = ANY($1)))
		   AND (offer && $2 OR need && $3 OR industry && $4 OR (region_code<>'' AND $5<>'' AND left(region_code, 2)=left($5, 2)))
		 ORDER BY last_active_at DESC
		 LIMIT $6`,
		arr(excludeRefs), arr(my.Need), arr(my.Offer), arr(my.Industry), my.Region, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Doc
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// AllProfiles 全量人/组织画像文档（候选周期刷新用）。
func (s *Store) AllProfiles(ctx context.Context, limit int) ([]Doc, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+docCols+` FROM dsc_search_doc WHERE active=true AND doc_type IN ('user','org') ORDER BY last_active_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Doc
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// AllActiveDocs 全量活跃文档（重建/回放用）。
func (s *Store) AllActiveDocs(ctx context.Context, limit int) ([]Doc, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+docCols+` FROM dsc_search_doc WHERE active=true ORDER BY last_active_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Doc
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ReplaceCandidates 覆盖某用户的候选（预计算写模型）。
func (s *Store) ReplaceCandidates(ctx context.Context, userID int64, list []domain.Ranked) error {
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM dsc_match_candidates WHERE user_id=$1`, userID); err != nil {
			return err
		}
		for i, c := range list {
			reason, _ := json.Marshal(c.Reason)
			if _, err := tx.Exec(ctx, `
				INSERT INTO dsc_match_candidates (user_id, candidate_ref, score, reason, rank, computed_at)
				VALUES ($1,$2,$3,$4,$5,now())
				ON CONFLICT (user_id, candidate_ref) DO UPDATE
				SET score=EXCLUDED.score, reason=EXCLUDED.reason, rank=EXCLUDED.rank, computed_at=now()`,
				userID, c.Ref, c.Score, reason, i+1); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListCandidates 读预计算候选（首页只读此表；offset 用于换一批）。
func (s *Store) ListCandidates(ctx context.Context, userID int64, limit, offset int) ([]Candidate, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.candidate_ref, c.score, c.reason, c.rank,
		       d.doc_type, d.title, COALESCE(d.cover,''), COALESCE(d.region_code,''), d.member_level, d.verified
		  FROM dsc_match_candidates c
		  JOIN dsc_search_doc d ON d.doc_ref=c.candidate_ref
		 WHERE c.user_id=$1 AND d.active=true
		 ORDER BY c.score DESC, c.rank ASC, c.candidate_ref ASC
		 LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Candidate
	for rows.Next() {
		var c Candidate
		var reason []byte
		if err := rows.Scan(&c.Ref, &c.Score, &reason, &c.Rank, &c.Type, &c.Title, &c.Cover, &c.Region, &c.MemberLevel, &c.Verified); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(reason, &c.Reason)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListCandidatesFiltered 按内容类型过滤的候选（首页类型筛选）。
func (s *Store) ListCandidatesFiltered(ctx context.Context, userID int64, typ string, limit, offset int) ([]Candidate, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.candidate_ref, c.score, c.reason, c.rank,
		       d.doc_type, d.title, COALESCE(d.cover,''), COALESCE(d.region_code,''), d.member_level, d.verified
		  FROM dsc_match_candidates c
		  JOIN dsc_search_doc d ON d.doc_ref=c.candidate_ref
		 WHERE c.user_id=$1 AND d.active=true AND ($4='' OR d.doc_type=$4)
		 ORDER BY c.score DESC, c.rank ASC, c.candidate_ref ASC
		 LIMIT $2 OFFSET $3`, userID, limit, offset, typ)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Candidate
	for rows.Next() {
		var c Candidate
		var reason []byte
		if err := rows.Scan(&c.Ref, &c.Score, &reason, &c.Rank, &c.Type, &c.Title, &c.Cover, &c.Region, &c.MemberLevel, &c.Verified); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(reason, &c.Reason)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Search 关键词 + 标签检索（pg_trgm；标签与关键词独立可用）。
// 关键词只查投影列，避免查询期对内容子表做 EXISTS 全表扫描。
func (s *Store) Search(ctx context.Context, f Filter) ([]Doc, error) {
	kw := escapeLike(f.Keyword)
	var cScore *float64
	var cTime *time.Time
	cRef := ""
	if f.Cursor != nil {
		cScore = &f.Cursor.Score
		cTime = &f.Cursor.LastActive
		cRef = f.Cursor.Ref
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+docCols+`, similarity(title || ' ' || search_text,$2) AS rank_score FROM dsc_search_doc
		 WHERE active=true
		   AND ($1='' OR doc_type=$1)
		   AND ($2='' OR title ILIKE '%'||$2||'%' ESCAPE '\' OR search_text ILIKE '%'||$2||'%' ESCAPE '\')
		   AND ($3='' OR $3='0' OR left(region_code, 2)=left($3, 2))
		   AND (cardinality($4::text[])=0 OR industry && $4)
		   AND (cardinality($5::text[])=0 OR need && $5)
		   AND (cardinality($6::text[])=0 OR offer && $6)
		   AND ($9='' OR left(doc_type, length($9))=$9)
		   AND (cardinality($10::text[])=0 OR NOT (doc_type = ANY($10)))
		   AND ($11::float8 IS NULL OR
		        (similarity(title || ' ' || search_text,$2), last_active_at, doc_ref) <
		        ($11::float8, $12::timestamptz, $13::text))
		 ORDER BY rank_score DESC, last_active_at DESC, doc_ref DESC
		 LIMIT $7 OFFSET $8`,
		f.Type, kw, f.Region, arr(f.Industry), arr(f.Need), arr(f.Offer), f.Limit, f.Offset, f.TypePrefix, arr(f.ExcludeTypes),
		cScore, cTime, cRef)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Doc
	for rows.Next() {
		var d Doc
		if err := rows.Scan(&d.Ref, &d.Type, &d.SubjectID, &d.Owner, &d.Title, &d.Summary, &d.Meta, &d.SearchText,
			&d.Cover, &d.Region, &d.Industry, &d.Need, &d.Offer, &d.MemberLevel, &d.Verified, &d.Active, &d.Version,
			&d.LastActive, &d.Score); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// escapeLike 转义 LIKE 元字符，防止用户输入 %/_ 变成全表匹配。
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// HiddenRefs 返回最近 7 天已曝光过的 ref（按输入过滤）。
func (s *Store) HiddenRefs(ctx context.Context, userID int64, refs []string) (map[string]bool, error) {
	out := make(map[string]bool, len(refs))
	if userID == 0 || len(refs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT doc_ref FROM dsc_exposure
		WHERE user_id=$1 AND doc_ref = ANY($2) AND shown_at > now() - interval '7 days'`, userID, refs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		out[ref] = true
	}
	return out, rows.Err()
}

// ShownSince 返回指定时间后已曝光 ref 及最近曝光时间（分级曝光用）。
func (s *Store) ShownSince(ctx context.Context, userID int64, refs []string, since time.Time) (map[string]time.Time, error) {
	out := make(map[string]time.Time, len(refs))
	if userID == 0 || len(refs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT doc_ref, shown_at FROM dsc_exposure
		WHERE user_id=$1 AND doc_ref = ANY($2) AND shown_at > $3`, userID, refs, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref string
		var at time.Time
		if err := rows.Scan(&ref, &at); err != nil {
			return nil, err
		}
		out[ref] = at
	}
	return out, rows.Err()
}

// MarkExposed 记录本次曝光（7 天冷却由读取侧过滤）。
func (s *Store) MarkExposed(ctx context.Context, userID int64, refs []string, bucket int16) error {
	if userID == 0 || len(refs) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO dsc_exposure(user_id, doc_ref, bucket)
		SELECT $1, unnest($2::text[]), $3
		ON CONFLICT (user_id, doc_ref) DO UPDATE SET shown_at=now(), bucket=EXCLUDED.bucket`, userID, refs, bucket)
	return err
}

// DeleteUser 注销：删除该用户的文档与候选。
func (s *Store) DeleteUser(ctx context.Context, userID int64) error {
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM dsc_match_candidates WHERE user_id=$1`, userID); err != nil {
			return err
		}
		u, o := refsOf(userID)
		_, err := tx.Exec(ctx, `DELETE FROM dsc_search_doc WHERE doc_ref IN ($1,$2)`, u, o)
		return err
	})
}

// Reset 清空投影（回放重建前调用）。
func (s *Store) Reset(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM dsc_match_candidates`); err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM dsc_search_doc`); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO dsc_projection_meta(name, last_rebuilt_at) VALUES('search', now())
		ON CONFLICT (name) DO UPDATE SET last_rebuilt_at=now()`)
	return err
}

// ListObjects 统一对象列表（obj_object 视图）。
func (s *Store) ListObjects(ctx context.Context, typ string, limit, offset int) ([]Doc, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT ref, object_type, subject_id, title, COALESCE(summary,''), COALESCE(meta,'{}'::jsonb), COALESCE(cover,''), COALESCE(region,''),
			COALESCE(industry,'{}'::text[]), COALESCE(need,'{}'::text[]), COALESCE(offer,'{}'::text[]), member_level, verified, active, search_doc_version, last_active_at
		FROM obj_object
		WHERE active=true AND ($1='' OR object_type=$1)
		ORDER BY last_active_at DESC
		LIMIT $2 OFFSET $3`, typ, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Doc, 0, limit)
	for rows.Next() {
		var d Doc
		if err := rows.Scan(&d.Ref, &d.Type, &d.SubjectID, &d.Title, &d.Summary, &d.Meta, &d.Cover, &d.Region,
			&d.Industry, &d.Need, &d.Offer, &d.MemberLevel, &d.Verified, &d.Active, &d.Version, &d.LastActive); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type RefCount struct {
	Ref   string
	Count int64
}

type BucketExposure struct {
	Bucket      int16
	Impressions int64
	Users       int64
}

func (s *Store) TopExposed24h(ctx context.Context, limit int) ([]RefCount, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT doc_ref, count(1) FROM dsc_exposure
		WHERE shown_at >= now() - interval '24 hours'
		GROUP BY doc_ref ORDER BY 2 DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RefCount{}
	for rows.Next() {
		var r RefCount
		if err := rows.Scan(&r.Ref, &r.Count); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) BucketExposure24h(ctx context.Context) ([]BucketExposure, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT bucket, count(1), count(DISTINCT user_id)
		FROM dsc_exposure WHERE shown_at >= now() - interval '24 hours'
		GROUP BY bucket ORDER BY bucket`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BucketExposure{}
	for rows.Next() {
		var r BucketExposure
		if err := rows.Scan(&r.Bucket, &r.Impressions, &r.Users); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) BucketClicks24h(ctx context.Context) (map[int16]int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT bucket, count(1) FROM dsc_click
		WHERE clicked_at >= now() - interval '24 hours' GROUP BY bucket`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int16]int64{}
	for rows.Next() {
		var b int16
		var n int64
		if err := rows.Scan(&b, &n); err != nil {
			return nil, err
		}
		out[b] = n
	}
	return out, rows.Err()
}

func (s *Store) RecordClick(ctx context.Context, userID int64, ref string, bucket int16) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO dsc_click(user_id, doc_ref, bucket) VALUES ($1,$2,$3)`, userID, ref, bucket)
	return err
}

func (s *Store) ReconcileCounts(ctx context.Context) (docs, active, profiles, contents, circles, demands int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(1) FROM dsc_search_doc),
			(SELECT count(1) FROM dsc_search_doc WHERE active=true),
			(SELECT count(1) FROM dsc_search_doc WHERE doc_type IN ('user','org')),
			(SELECT count(1) FROM dsc_search_doc WHERE doc_type LIKE 'content.%'),
			(SELECT count(1) FROM dsc_search_doc WHERE doc_type='circle'),
			(SELECT count(1) FROM dsc_search_doc WHERE doc_type='circle.demand')`).
		Scan(&docs, &active, &profiles, &contents, &circles, &demands)
	return
}

func (s *Store) ExposureMetrics24h(ctx context.Context) (impressions, users, refs int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT count(1), count(DISTINCT user_id), count(DISTINCT doc_ref)
		FROM dsc_exposure WHERE shown_at >= now() - interval '24 hours'`).Scan(&impressions, &users, &refs)
	return
}

func (s *Store) ClickCount24h(ctx context.Context) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `SELECT count(1) FROM dsc_click WHERE clicked_at >= now() - interval '24 hours'`).Scan(&n)
	return n, err
}

func arr(a []string) []string {
	if a == nil {
		return []string{}
	}
	return a
}
