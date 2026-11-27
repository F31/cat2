// Package infra 审核模块仓储：HTTP/用例层不再直接拼 SQL。
package infra

import (
	"context"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/modules/trust/contract"
)

type Store struct{ pool *db.Pool }

func NewStore(pool *db.Pool) *Store { return &Store{pool: pool} }

func (s *Store) TaskSuggestion(ctx context.Context, id int64) (string, int64, string, error) {
	var subjectType string
	var subjectID int64
	var reason string
	err := s.pool.QueryRow(ctx,
		`SELECT subject_type, subject_id, COALESCE(reason,'') FROM trs_review_task WHERE id=$1`, id).
		Scan(&subjectType, &subjectID, &reason)
	return subjectType, subjectID, reason, err
}

func (s *Store) ReviewStats(ctx context.Context) (pending, overdue int, avg *float64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT
			count(1) FILTER (WHERE status=0),
			count(1) FILTER (WHERE status=0 AND sla_due_at < now()),
			avg(EXTRACT(EPOCH FROM (reviewed_at - created_at))) FILTER (WHERE reviewed_at IS NOT NULL)
		FROM trs_review_task`).Scan(&pending, &overdue, &avg)
	return
}

func (s *Store) UpsertSensitiveWord(ctx context.Context, word, category string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO trs_sensitive_word (word, category, status) VALUES ($1,$2,1)
		ON CONFLICT (word) DO UPDATE SET category=EXCLUDED.category, status=1`, word, category)
	return err
}

func (s *Store) LoadTask(ctx context.Context, id int64) (contract.ReviewTask, error) {
	var t contract.ReviewTask
	err := s.pool.QueryRow(ctx,
		`SELECT id, source, subject_type, subject_id,
			CASE
				WHEN subject_type LIKE 'content.%' THEN COALESCE((SELECT title FROM cnt_item WHERE id=subject_id), '')
				WHEN subject_type='circle.demand' THEN COALESCE((SELECT title FROM cir_demand WHERE id=subject_id), '')
				WHEN subject_type='profile' THEN COALESCE((SELECT name FROM prf_card WHERE user_id=subject_id), '')
				WHEN subject_type='msg.message' THEN COALESCE((SELECT left(content, 40) FROM msg_message WHERE id=subject_id), '')
				ELSE ''
			END,
			risk_level, status, COALESCE(reason,'') FROM trs_review_task WHERE id=$1`, id).
		Scan(&t.ID, &t.Source, &t.SubjectType, &t.SubjectID, &t.SubjectTitle, &t.RiskLevel, &t.Status, &t.Reason)
	return t, err
}

func (s *Store) RestrictAccount(ctx context.Context, id, userID int64, typ int16, days int, reason string, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO trs_restriction (id, user_id, type, days, reason, expires_at, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,now())`, id, userID, typ, days, reason, expiresAt)
	return err
}

func (s *Store) IsRestricted(ctx context.Context, userID int64) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT count(1) FROM trs_restriction WHERE user_id=$1 AND expires_at>now() AND lifted_at IS NULL`, userID).Scan(&n)
	return n > 0, err
}

func (s *Store) InsertMediaCheck(ctx context.Context, traceID, subjectType string, subjectID int64, mediaID string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO trs_media_check (trace_id, subject_type, subject_id, media_id, status)
		VALUES ($1,$2,$3,$4,0) ON CONFLICT (trace_id) DO NOTHING`, traceID, subjectType, subjectID, mediaID)
	return err
}

func (s *Store) CreateReport(ctx context.Context, id, reporterID int64, targetRef []byte, reasonCode, detail string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO trs_report (id, reporter_id, target_ref, reason_code, detail, status, created_at)
		 VALUES ($1,$2,$3,$4,$5,0,now())`, id, reporterID, targetRef, reasonCode, detail)
	return err
}

func (s *Store) LiftRestrictions(ctx context.Context, userID int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE trs_restriction SET lifted_at=now() WHERE user_id=$1 AND lifted_at IS NULL AND expires_at > now()`, userID)
	return err
}

func (s *Store) MarkReportHandled(ctx context.Context, targetType string, targetID int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE trs_report SET status=1, handled_at=now()
		 WHERE status=0 AND target_ref->>'target_type'=$1 AND (target_ref->>'target_id')::bigint=$2`,
		targetType, targetID)
	return err
}

func (s *Store) AddViolation(ctx context.Context, userID, taskID int64) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO trs_violation_score (user_id, source_task_id, points, created_at) VALUES ($1,$2,1,now())`,
		userID, taskID)
	return err
}

func (s *Store) CreateTask(ctx context.Context, id int64, source int16, subjectType string, subjectID, submitterID int64, risk int16, reason string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO trs_review_task (id, source, subject_type, subject_id, submitter_id, risk_level, status, reason, sla_due_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,0,$7,now()+interval '24 hours',now(),now())`,
		id, source, subjectType, subjectID, submitterID, risk, reason)
	return err
}

func (s *Store) ReviewQueuePage(ctx context.Context, limit, offset int, source, risk int16, overdue bool) ([]contract.ReviewTask, int, error) {
	if limit <= 0 {
		limit = 50
	}
	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(1) FROM trs_review_task
		WHERE status=0 AND ($1=0 OR source=$1) AND ($2=0 OR risk_level=$2) AND (NOT $3 OR sla_due_at < now())`,
		source, risk, overdue).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, source, subject_type, subject_id,
			CASE
				WHEN subject_type LIKE 'content.%' THEN COALESCE((SELECT title FROM cnt_item WHERE id=subject_id), '')
				WHEN subject_type='circle.demand' THEN COALESCE((SELECT title FROM cir_demand WHERE id=subject_id), '')
				WHEN subject_type='profile' THEN COALESCE((SELECT name FROM prf_card WHERE user_id=subject_id), '')
				WHEN subject_type='msg.message' THEN COALESCE((SELECT left(content, 40) FROM msg_message WHERE id=subject_id), '')
				ELSE ''
			END AS subject_title,
			risk_level, status, (sla_due_at < now()) AS overdue
		FROM trs_review_task
		WHERE status=0 AND ($3=0 OR source=$3) AND ($4=0 OR risk_level=$4) AND (NOT $5 OR sla_due_at < now())
		ORDER BY sla_due_at ASC LIMIT $1 OFFSET $2`, limit, offset, source, risk, overdue)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []contract.ReviewTask
	for rows.Next() {
		var t contract.ReviewTask
		if err := rows.Scan(&t.ID, &t.Source, &t.SubjectType, &t.SubjectID, &t.SubjectTitle, &t.RiskLevel, &t.Status, &t.SLAOverdue); err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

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
