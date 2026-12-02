package infra

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Feedback ops_feedback 一行（反馈/工单）。
type Feedback struct {
	ID           int64
	UserID       int64
	Category     string
	Content      string
	Contact      string
	ImageFileIDs []string
	Status       int16
	Reply        string
	HandledBy    int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const feedbackCols = `id, user_id, category, content, COALESCE(contact,''),
	COALESCE(image_file_ids,'[]'::jsonb), status, COALESCE(reply,''), COALESCE(handled_by,0),
	created_at, updated_at`

func scanFeedbackRows(rows pgx.Rows) ([]Feedback, error) {
	out := make([]Feedback, 0)
	for rows.Next() {
		var f Feedback
		var images []byte
		if err := rows.Scan(&f.ID, &f.UserID, &f.Category, &f.Content, &f.Contact, &images,
			&f.Status, &f.Reply, &f.HandledBy, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, err
		}
		if len(images) > 0 {
			_ = json.Unmarshal(images, &f.ImageFileIDs)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// CountFeedbackToday 当日反馈数（限流用）。
func (s *Store) CountFeedbackToday(ctx context.Context, uid int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(1) FROM ops_feedback
		 WHERE user_id=$1 AND created_at >= date_trunc('day', now())`, uid).Scan(&n)
	return n, err
}

// InsertFeedback 新建反馈（handled_by=0 表示用户自助提交）。
func (s *Store) InsertFeedback(ctx context.Context, f Feedback) (time.Time, time.Time, error) {
	images, _ := json.Marshal(f.ImageFileIDs)
	var created, updated time.Time
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ops_feedback (id, user_id, category, content, contact, image_file_ids, status, reply, handled_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,NULLIF($9,0),now(),now())
		RETURNING created_at, updated_at`,
		f.ID, f.UserID, f.Category, f.Content, f.Contact, string(images), f.Status, f.Reply, f.HandledBy).
		Scan(&created, &updated)
	return created, updated, err
}

// ListFeedbackByUser 我的反馈（新→旧）。
func (s *Store) ListFeedbackByUser(ctx context.Context, uid int64, limit int) ([]Feedback, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+feedbackCols+`
		  FROM ops_feedback WHERE user_id=$1 ORDER BY created_at DESC LIMIT $2`, uid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFeedbackRows(rows)
}

// ListFeedbackAdmin 后台反馈列表；status<0 表示不按状态过滤，category 为空表示不按分类过滤。
func (s *Store) ListFeedbackAdmin(ctx context.Context, status int, category string, limit int) ([]Feedback, error) {
	args := make([]any, 0, 3)
	where := "WHERE 1=1"
	if status >= 0 {
		args = append(args, status)
		where += " AND status=$" + strconv.Itoa(len(args))
	}
	if category != "" {
		args = append(args, category)
		where += " AND category=$" + strconv.Itoa(len(args))
	}
	args = append(args, limit)
	rows, err := s.pool.Query(ctx, `SELECT `+feedbackCols+` FROM ops_feedback `+where+
		` ORDER BY created_at DESC LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFeedbackRows(rows)
}

// GetFeedback 单条反馈。
func (s *Store) GetFeedback(ctx context.Context, id int64) (Feedback, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+feedbackCols+` FROM ops_feedback WHERE id=$1`, id)
	if err != nil {
		return Feedback{}, err
	}
	defer rows.Close()
	list, err := scanFeedbackRows(rows)
	if err != nil {
		return Feedback{}, err
	}
	if len(list) == 0 {
		return Feedback{}, pgx.ErrNoRows
	}
	return list[0], nil
}

// UpdateFeedback 更新反馈处理结果（状态/回复/内容）。
func (s *Store) UpdateFeedback(ctx context.Context, f Feedback) error {
	images, _ := json.Marshal(f.ImageFileIDs)
	_, err := s.pool.Exec(ctx, `
		UPDATE ops_feedback SET status=$2, reply=$3, category=$4, content=$5, contact=$6,
		       image_file_ids=$7::jsonb, handled_by=$8, updated_at=now() WHERE id=$1`,
		f.ID, f.Status, f.Reply, f.Category, f.Content, f.Contact, string(images), f.HandledBy)
	return err
}
