// Package redis 最小 RESP 客户端 + 缓存适配器（S1 用；无外部依赖，仅标准库）。
// 仅实现本项目需要的命令：PING/GET/SET(PX)/DEL/INCR/EXPIRE。
// 连接不可用时由上层 Fallback 回退到进程内缓存（降级不中断业务）。
package redis

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"catcube/internal/ports"
)

// ErrClosed 连接池已关闭。
var ErrClosed = errors.New("redis: 连接不可用")

// 默认参数：小连接池即可（缓存类命令极轻），单命令超时防止 Redis 抖动时拖住请求。
const (
	defaultPoolSize = 8
	defaultOpTO     = 500 * time.Millisecond
	defaultDialTO   = 3 * time.Second
)

// Options 连接池参数（零值使用默认）。
type Options struct {
	PoolSize    int           // 并发连接上限
	OpTimeout   time.Duration // 单次命令默认超时（ctx 有更早 deadline 时以 ctx 为准）
	DialTimeout time.Duration // 建连超时
}

// ServerError Redis 返回的错误回复（-ERR ...）。连接本身仍然可用，不应丢弃。
type ServerError struct{ Msg string }

func (e *ServerError) Error() string { return "redis: " + e.Msg }

// conn 一条连接及其读缓冲。
type conn struct {
	net.Conn
	br *bufio.Reader
}

// Client 连接池版 RESP 客户端：
//   - tokens 限制并发连接总数，idle 缓存空闲连接（两者容量相同，release 不会阻塞）；
//   - 单次命令失败（网络/协议）即丢弃该连接，下次按需重建；
//   - 服务端错误回复（-ERR）不丢弃连接。
//
// 这替代了早期"单连接 + 全局互斥锁"的实现：那种实现下所有缓存命令串行，
// Redis 抖动时持锁最长 3s，会把整条链路拖慢。
type Client struct {
	addr     string
	password string
	dialTO   time.Duration
	opTO     time.Duration

	tokens chan struct{}
	idle   chan *conn
	closed atomic.Bool
}

// New 创建默认参数的客户端（addr 形如 127.0.0.1:6379）。
func New(addr, password string) *Client {
	return NewPool(addr, password, Options{})
}

// NewPool 创建连接池客户端。
func NewPool(addr, password string, opt Options) *Client {
	if opt.PoolSize <= 0 {
		opt.PoolSize = defaultPoolSize
	}
	if opt.OpTimeout <= 0 {
		opt.OpTimeout = defaultOpTO
	}
	if opt.DialTimeout <= 0 {
		opt.DialTimeout = defaultDialTO
	}
	c := &Client{
		addr: addr, password: password,
		dialTO: opt.DialTimeout, opTO: opt.OpTimeout,
		tokens: make(chan struct{}, opt.PoolSize),
		idle:   make(chan *conn, opt.PoolSize),
	}
	// 信号量预填：acquire 先取 token，release 归还，容量即并发连接上限
	for i := 0; i < opt.PoolSize; i++ {
		c.tokens <- struct{}{}
	}
	return c
}

// PoolSize 并发连接上限（诊断用）。
func (c *Client) PoolSize() int { return cap(c.tokens) }

// Ping 连通性探测。
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.do(ctx, "PING")
	return err
}

// Get 读取（不存在返回 ok=false）。
func (c *Client) Get(ctx context.Context, key string) ([]byte, bool, error) {
	v, err := c.do(ctx, "GET", key)
	if err != nil {
		return nil, false, err
	}
	if v == nil {
		return nil, false, nil
	}
	b, _ := v.([]byte)
	return b, true, nil
}

// Set 写入，ttl>0 时带过期。
func (c *Client) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	args := []string{"SET", key, string(val)}
	if ttl > 0 {
		args = append(args, "PX", strconv.FormatInt(ttl.Milliseconds(), 10))
	}
	_, err := c.do(ctx, args...)
	return err
}

// Del 删除。
func (c *Client) Del(ctx context.Context, key string) error {
	_, err := c.do(ctx, "DEL", key)
	return err
}

// Incr 自增（限流计数）。
func (c *Client) Incr(ctx context.Context, key string) (int64, error) {
	v, err := c.do(ctx, "INCR", key)
	if err != nil {
		return 0, err
	}
	n, _ := v.(int64)
	return n, nil
}

// Expire 设置过期。
func (c *Client) Expire(ctx context.Context, key string, ttl time.Duration) error {
	_, err := c.do(ctx, "EXPIRE", key, strconv.FormatInt(int64(ttl.Seconds()), 10))
	return err
}

var _ ports.Cache = (*Client)(nil)

func (c *Client) do(ctx context.Context, args ...string) (any, error) {
	if c.closed.Load() {
		return nil, ErrClosed
	}
	cn, err := c.acquire(ctx)
	if err != nil {
		return nil, err
	}
	reusable := false
	defer func() { c.release(cn, reusable) }()

	c.applyDeadline(ctx, cn)
	if err := writeCommand(cn, args); err != nil {
		return nil, err
	}
	v, err := readReply(cn.br)
	if err != nil {
		var se *ServerError
		reusable = errors.As(err, &se) // -ERR 只代表命令被拒，连接可继续用
		return nil, err
	}
	reusable = true
	return v, nil
}

// applyDeadline 设置本次读写超时：ctx deadline 更早时以 ctx 为准，否则用默认操作超时。
func (c *Client) applyDeadline(ctx context.Context, cn *conn) {
	dl := time.Now().Add(c.opTO)
	if d, ok := ctx.Deadline(); ok && d.Before(dl) {
		dl = d
	}
	_ = cn.SetDeadline(dl)
}

// acquire 借一条连接：优先复用空闲连接，否则新建（受 tokens 限流）。
func (c *Client) acquire(ctx context.Context) (*conn, error) {
	select {
	case <-c.tokens:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case cn := <-c.idle:
		return cn, nil
	default:
	}
	cn, err := c.dial(ctx)
	if err != nil {
		c.tokens <- struct{}{} // 归还槽位
		return nil, err
	}
	return cn, nil
}

// release 归还连接：可复用的放回空闲队列，否则关闭；槽位始终归还。
func (c *Client) release(cn *conn, reuse bool) {
	if reuse && !c.closed.Load() {
		select {
		case c.idle <- cn:
		default:
			_ = cn.Close() // 空闲队列已满（不应发生）：直接关闭
		}
	} else {
		_ = cn.Close()
	}
	c.tokens <- struct{}{}
}

func (c *Client) dial(ctx context.Context) (*conn, error) {
	d := net.Dialer{Timeout: c.dialTO}
	raw, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return nil, err
	}
	cn := &conn{Conn: raw, br: bufio.NewReader(raw)}
	if c.password != "" {
		c.applyDeadline(ctx, cn)
		if err := writeCommand(cn, []string{"AUTH", c.password}); err != nil {
			_ = cn.Close()
			return nil, err
		}
		if _, err := readReply(cn.br); err != nil {
			_ = cn.Close()
			return nil, err
		}
	}
	return cn, nil
}

// Close 关闭全部空闲连接并拒绝后续命令。
func (c *Client) Close() error {
	if c.closed.Swap(true) {
		return nil
	}
	var firstErr error
	for {
		select {
		case cn := <-c.idle:
			if err := cn.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		default:
			return firstErr
		}
	}
}

func writeCommand(w interface{ Write([]byte) (int, error) }, args []string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	_, err := w.Write([]byte(b.String()))
	return err
}

func readReply(br *bufio.Reader) (any, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 {
		return nil, ErrClosed
	}
	body := strings.TrimSuffix(line[1:], "\r\n")
	switch line[0] {
	case '+':
		return body, nil
	case '-':
		return nil, &ServerError{Msg: body}
	case ':':
		n, err := strconv.ParseInt(body, 10, 64)
		return n, err
	case '$':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := readFull(br, buf); err != nil {
			return nil, err
		}
		return buf[:n], nil
	case '*':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			v, err := readReply(br)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	}
	return nil, fmt.Errorf("redis: 未知响应类型 %q", line[0])
}

func readFull(br *bufio.Reader, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := br.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}
