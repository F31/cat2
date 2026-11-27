// Package infra AI 模块仓储：提示词、配额、调用日志不再直接写在 HTTP/用例层。
package infra

import (
	"context"

	"catcube/internal/kernel/db"
)

type Store struct{ pool *db.Pool }

func NewStore(pool *db.Pool) *Store { return &Store{pool: pool} }

func (s *Store) ApprovedPrompt(ctx context.Context, feature string) (string, string, error) {
	var body, version string
	err := s.pool.QueryRow(ctx, `
		SELECT body, version FROM ai_prompt WHERE feature=$1 AND approved=true
		ORDER BY version DESC LIMIT 1`, feature).Scan(&body, &version)
	return body, version, err
}

func (s *Store) TodayUsage(ctx context.Context, userID int64) (calls, tokens int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT count(1), COALESCE(sum(tokens),0) FROM ai_call_log
		WHERE user_id=$1 AND created_at >= date_trunc('day', now())`, userID).Scan(&calls, &tokens)
	return
}

func (s *Store) MarkAdopted(ctx context.Context, callID, userID int64, adopted bool) (bool, error) {
	v := int16(0)
	if adopted {
		v = 1
	}
	tag, err := s.pool.Exec(ctx, `UPDATE ai_call_log SET adopted=$3 WHERE id=$1 AND user_id=$2`, callID, userID, v)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) InsertCallLog(ctx context.Context, id int64, feature string, userID, tokens, latency int64, outcome string, inputLen int, promptVersion string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ai_call_log (id, feature, user_id, tokens, latency_ms, outcome, input_len, prompt_version, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now())`, id, feature, userID, tokens, latency, outcome, inputLen, promptVersion)
	return err
}
