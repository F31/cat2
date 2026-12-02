package infra

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"catcube/internal/kernel/db"
)

// SMSMessage 短信发送台账（先落库再发送，失败由补偿任务重试）。
type SMSMessage struct {
	ID          int64
	PhoneHMAC   []byte
	PhoneEnc    []byte
	Scene       string
	TemplateID  string
	Status      int16
	Attempts    int
	ProviderMsg string
	ErrorCode   string
	NextRetryAt time.Time
	CreatedAt   time.Time
}

// CreateSMSCodeAndMessage 同一事务内：作废旧码 → 写入新码 → 写入发送台账。
// 返回台账 ID（发送结果回写用）。验证码带 scene，登录码与重置码互不通用。
func (s *Store) CreateSMSCodeAndMessage(ctx context.Context, phoneHMAC, codeHash, phoneEnc []byte,
	ttl time.Duration, scene, templateID, ip string) (int64, error) {
	var id int64
	err := s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE idn_sms_code SET used_at=now() WHERE phone_hmac=$1 AND used_at IS NULL`, phoneHMAC); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO idn_sms_code (phone_hmac, code_hash, scene, expires_at, created_at)
			VALUES ($1,$2,$3,now()+make_interval(secs => $4),now())`, phoneHMAC, codeHash, scene, ttl.Seconds()); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO idn_sms_message (phone_hmac, phone_enc, scene, template_id, status, attempts, next_retry_at, ip, created_at, updated_at)
			VALUES ($1,$2,$3,$4,0,0,now(),$5,now(),now())
			RETURNING id`, phoneHMAC, phoneEnc, scene, templateID, ipValue(ip)).Scan(&id)
	})
	return id, err
}

// RefreshSMSCode 补偿重试时轮换验证码（不落明文：只存哈希），使新码可校验。
// 只轮换同场景的码，避免重发登录码时把进行中的重置码作废（反之亦然）。
func (s *Store) RefreshSMSCode(ctx context.Context, phoneHMAC, codeHash []byte, scene string, ttl time.Duration) error {
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE idn_sms_code SET used_at=now() WHERE phone_hmac=$1 AND scene=$2 AND used_at IS NULL`,
			phoneHMAC, scene); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO idn_sms_code (phone_hmac, code_hash, scene, expires_at, created_at)
			VALUES ($1,$2,$3,now()+make_interval(secs => $4),now())`, phoneHMAC, codeHash, scene, ttl.Seconds())
		return err
	})
}

// RecentSMSSent 窗口内是否已有同号同场景的发送记录（去重：避免重复计费与刷接口）。
func (s *Store) RecentSMSSent(ctx context.Context, phoneHMAC []byte, scene string, window time.Duration) (time.Time, bool, error) {
	var at time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT created_at FROM idn_sms_message
		 WHERE phone_hmac=$1 AND scene=$2 AND status IN (0,1,2,3)
		   AND created_at > now() - make_interval(secs => $3)
		 ORDER BY created_at DESC LIMIT 1`, phoneHMAC, scene, window.Seconds()).Scan(&at)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, err
	}
	return at, true, nil
}

// CountSMSToday 当日发送量（按号码与按 IP 各一条用于限频）。
func (s *Store) CountSMSToday(ctx context.Context, phoneHMAC []byte, ip string) (phoneN, ipN int, err error) {
	peer := ipValue(ip)
	err = s.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(1) FROM idn_sms_message
			  WHERE phone_hmac=$1 AND created_at >= date_trunc('day', now())),
			(SELECT count(1) FROM idn_sms_message
			  WHERE ip IS NOT NULL AND ip=$2::inet AND created_at >= date_trunc('day', now()))`,
		phoneHMAC, peer).Scan(&phoneN, &ipN)
	return phoneN, ipN, err
}

// ListDueSMS 领取待发/待重试记录（FOR UPDATE SKIP LOCKED，多实例安全）。
func (s *Store) ListDueSMS(ctx context.Context, limit int) ([]SMSMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		WITH due AS (
			SELECT id FROM idn_sms_message
			 WHERE (status IN (0,3) AND next_retry_at <= now())
			    -- 崩溃恢复：领取后进程退出会停在 status=1，超过 2 分钟视为租约过期重新领取
			    OR (status=1 AND updated_at < now() - interval '2 minutes')
			 ORDER BY id LIMIT $1
			 FOR UPDATE SKIP LOCKED
		)
		UPDATE idn_sms_message m
		   SET status=1, attempts=m.attempts+1, updated_at=now()
		  FROM due WHERE m.id=due.id
		RETURNING m.id, m.phone_hmac, m.phone_enc, m.scene, m.template_id, m.status, m.attempts, m.next_retry_at, m.created_at`,
		limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SMSMessage
	for rows.Next() {
		var m SMSMessage
		if err := rows.Scan(&m.ID, &m.PhoneHMAC, &m.PhoneEnc, &m.Scene, &m.TemplateID, &m.Status, &m.Attempts,
			&m.NextRetryAt, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkSMSResult 回写发送结果（状态/供应商流水/错误码/下次重试时间）。
func (s *Store) MarkSMSResult(ctx context.Context, id int64, status int16, providerMsg, errCode string, nextRetry time.Time) error {
	// 显式 ::smallint 固定 $2 的类型，避免与 CASE 中的整数常量推导出不一致类型（42P08）
	_, err := s.pool.Exec(ctx, `
		UPDATE idn_sms_message
		   SET status=$2::smallint, provider_msg=$3, error_code=$4,
		       next_retry_at=CASE WHEN $2::smallint = 3 THEN $5 ELSE next_retry_at END,
		       sent_at=CASE WHEN $2::smallint = 2 THEN now() ELSE sent_at END,
		       updated_at=now()
		 WHERE id=$1`, id, status, providerMsg, errCode, nextRetry)
	return err
}

// ipValue 合法 IP 才写库（非法值写 NULL，避免 ::inet 转换失败）。
func ipValue(ip string) any {
	ip = strings.TrimSpace(ip)
	if ip == "" || net.ParseIP(ip) == nil {
		return nil
	}
	return ip
}
