package pg

import (
	"context"
	"time"

	"catcube/internal/kernel/db"
)

// Retention 保留期清理：sys_outbox / sys_event_processed / ops_tlm_event / sys_job_queue
// 都是"只写不删"的运维表，长期增长会拖慢 Claim/Stats 等关键查询并占用磁盘。
// 按批删除（每批 batch 条、最多 maxRounds 批），避免一次大 DELETE 长时间持锁。
type Retention struct {
	pool *db.Pool
	pol  Policy
}

// Policy 保留期策略（0 表示跳过该表）。
type Policy struct {
	OutboxDelivered  time.Duration // 已投递事件（status=3）
	EventProcessed   time.Duration // 订阅方幂等去重记录
	Telemetry        time.Duration // 埋点事件
	JobQueueDone     time.Duration // 已锁定且不再回队的历史任务
	Batch            int
	MaxRoundsPerScan int
}

// DefaultPolicy 默认保留期：已投递事件 7 天、幂等记录 30 天、埋点 180 天、任务队列 1 天。
func DefaultPolicy() Policy {
	return Policy{
		OutboxDelivered:  7 * 24 * time.Hour,
		EventProcessed:   30 * 24 * time.Hour,
		Telemetry:        180 * 24 * time.Hour,
		JobQueueDone:     24 * time.Hour,
		Batch:            2000,
		MaxRoundsPerScan: 50,
	}
}

// NewRetention 构造保留期清理器。
func NewRetention(pool *db.Pool) *Retention { return &Retention{pool: pool, pol: DefaultPolicy()} }

// SetPolicy 覆盖保留期策略（测试/运维）。
func (r *Retention) SetPolicy(p Policy) { r.pol = p }

// Run 执行一次清理，返回各表删除行数（用于日志/指标）。
func (r *Retention) Run(ctx context.Context) (map[string]int64, error) {
	now := time.Now()
	out := map[string]int64{}
	type job struct {
		name   string
		policy time.Duration
		sql    string // 参数: $1 截止时间, $2 批量
	}
	jobs := []job{
		{"sys_outbox", r.pol.OutboxDelivered,
			`DELETE FROM sys_outbox WHERE event_id IN (
				SELECT event_id FROM sys_outbox WHERE status=3 AND delivered_at < $1 ORDER BY delivered_at LIMIT $2)`},
		{"sys_event_processed", r.pol.EventProcessed,
			`DELETE FROM sys_event_processed WHERE (consumer, event_id) IN (
				SELECT consumer, event_id FROM sys_event_processed WHERE processed_at < $1
				ORDER BY processed_at LIMIT $2)`},
		{"ops_tlm_event", r.pol.Telemetry,
			`DELETE FROM ops_tlm_event WHERE id IN (
				SELECT id FROM ops_tlm_event WHERE occurred_at < $1 ORDER BY occurred_at LIMIT $2)`},
		{"sys_job_queue", r.pol.JobQueueDone,
			`DELETE FROM sys_job_queue WHERE id IN (
				SELECT id FROM sys_job_queue WHERE status<>0 AND locked_at IS NOT NULL AND locked_at < $1
				ORDER BY id LIMIT $2)`},
	}
	for _, j := range jobs {
		if j.policy <= 0 {
			continue
		}
		cutoff := now.Add(-j.policy)
		n, err := r.purge(ctx, j.sql, cutoff, r.pol.Batch, r.pol.MaxRoundsPerScan)
		if err != nil {
			return out, err
		}
		out[j.name] = n
	}
	return out, nil
}

// purge 分批删除直到不足一批或达到轮次上限。
func (r *Retention) purge(ctx context.Context, sql string, cutoff time.Time, batch, maxRounds int) (int64, error) {
	if batch <= 0 {
		batch = 1000
	}
	if maxRounds <= 0 {
		maxRounds = 20
	}
	var total int64
	for round := 0; round < maxRounds; round++ {
		tag, err := r.pool.Exec(ctx, sql, cutoff, batch)
		if err != nil {
			return total, err
		}
		n := tag.RowsAffected()
		total += n
		if n < int64(batch) {
			break
		}
	}
	return total, nil
}
