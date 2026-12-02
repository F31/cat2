// Package db PostgreSQL 连接与事务管理（pgx）。
// 事务管理器保证业务表 + outbox 同事务写入。
package db

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Tx 事务句柄（pgx.Tx）。
type Tx = pgx.Tx

// Querier 单行只读查询能力：*Pool 与 Tx 都满足，供内核回调（如注销守卫）使用。
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Pool 连接池封装。
type Pool struct {
	*pgxpool.Pool
}

// Options 连接池与连接级参数（零值=沿用 pgx 默认）。
type Options struct {
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
	// StatementTimeout 单条 SQL 上限：防止慢查询长期占用连接（0=不设置）。
	StatementTimeout time.Duration
	// IdleTxTimeout 事务空闲上限：防止忘记提交的事务挂住连接（0=不设置）。
	IdleTxTimeout time.Duration
	// LockTimeout 等锁上限：降低行锁互相等待的雪崩风险（0=不设置）。
	LockTimeout time.Duration
}

// Option 选项构造器。
type Option func(*Options)

// WithPoolSize 设置连接池上下限。
func WithPoolSize(maxConns, minConns int32) Option {
	return func(o *Options) {
		o.MaxConns = maxConns
		o.MinConns = minConns
	}
}

// WithConnLifetime 设置连接最长存活与空闲回收。
func WithConnLifetime(maxLifetime, maxIdle time.Duration) Option {
	return func(o *Options) {
		o.MaxConnLifetime = maxLifetime
		o.MaxConnIdleTime = maxIdle
	}
}

// WithStatementTimeout 设置单条 SQL 超时。
func WithStatementTimeout(d time.Duration) Option { return func(o *Options) { o.StatementTimeout = d } }

// WithIdleTxTimeout 设置事务空闲超时。
func WithIdleTxTimeout(d time.Duration) Option { return func(o *Options) { o.IdleTxTimeout = d } }

// WithLockTimeout 设置等锁超时。
func WithLockTimeout(d time.Duration) Option { return func(o *Options) { o.LockTimeout = d } }

// buildConfig 解析 DSN 并应用选项（不建连，便于单测）。
func buildConfig(url string, opts []Option) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db: 连接串解析失败: %w", err)
	}
	var o Options
	for _, f := range opts {
		if f != nil {
			f(&o)
		}
	}
	// pgx 默认 MaxConns = max(4, NumCPU)，在高并发首屏聚合下会明显排队
	if o.MaxConns > 0 {
		cfg.MaxConns = o.MaxConns
	}
	if o.MinConns > 0 {
		cfg.MinConns = o.MinConns
	}
	if o.MaxConnLifetime > 0 {
		cfg.MaxConnLifetime = o.MaxConnLifetime
	}
	if o.MaxConnIdleTime > 0 {
		cfg.MaxConnIdleTime = o.MaxConnIdleTime
	}
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	setMS := func(key string, d time.Duration) {
		if d > 0 {
			cfg.ConnConfig.RuntimeParams[key] = strconv.FormatInt(d.Milliseconds(), 10)
		}
	}
	setMS("statement_timeout", o.StatementTimeout)
	setMS("idle_in_transaction_session_timeout", o.IdleTxTimeout)
	setMS("lock_timeout", o.LockTimeout)
	return cfg, nil
}

// Connect 建立连接池。
func Connect(ctx context.Context, url string, opts ...Option) (*Pool, error) {
	cfg, err := buildConfig(url, opts)
	if err != nil {
		return nil, err
	}
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: 连接失败: %w", err)
	}
	if err := p.Ping(ctx); err != nil {
		p.Close()
		return nil, fmt.Errorf("db: ping 失败: %w", err)
	}
	return &Pool{p}, nil
}

// InTx 在事务中执行 fn；fn 返回 error 则回滚。
// 业务表与 outbox 事件在同一 tx 内写入，保证「业务已改但事件丢失」不存在。
func (p *Pool) InTx(ctx context.Context, fn func(tx Tx) error) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // 已提交时 Rollback 为 no-op
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// CloneWithSearchPath 创建独立连接池并设置 search_path（影子表重建用）。
func (p *Pool) CloneWithSearchPath(ctx context.Context, path string) (*Pool, error) {
	cfg := p.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] = path
	np, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := np.Ping(ctx); err != nil {
		np.Close()
		return nil, err
	}
	return &Pool{np}, nil
}

// AdvisoryLock 尝试获取 PG 咨询锁（scheduler 全局单活）。
func (p *Pool) AdvisoryLock(ctx context.Context, key int64) (bool, error) {
	var ok bool
	err := p.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&ok)
	return ok, err
}

// AdvisoryUnlock 释放咨询锁。
func (p *Pool) AdvisoryUnlock(ctx context.Context, key int64) error {
	_, err := p.Exec(ctx, `SELECT pg_advisory_unlock($1)`, key)
	return err
}

// LockConn 在专用物理连接上持有咨询锁；调用方负责 Release（连接关闭即释放锁）。
// 避免锁随连接池健康检查/连接回收而静默丢失。
func (p *Pool) LockConn(ctx context.Context, key int64) (*pgxpool.Conn, bool, error) {
	conn, err := p.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&ok); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !ok {
		conn.Release()
		return nil, false, nil
	}
	return conn, true, nil
}
