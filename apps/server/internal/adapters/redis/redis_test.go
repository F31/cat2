package redis

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServer 最小 RESP 服务端：支持 PING/GET/SET/DEL/INCR/EXPIRE。
type fakeServer struct {
	mu    sync.Mutex
	data  map[string][]byte
	fail  bool
	lines chan string
}

func startFake(t *testing.T) (*fakeServer, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &fakeServer{data: map[string][]byte{}}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s, ln.Addr().String()
}

func (s *fakeServer) serve(conn net.Conn) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	for {
		args, err := readCommand(br)
		if err != nil {
			return
		}
		s.mu.Lock()
		fail := s.fail
		s.mu.Unlock()
		switch strings.ToUpper(args[0]) {
		case "PING":
			if fail {
				_, _ = conn.Write([]byte("-ERR down\r\n"))
			} else {
				_, _ = conn.Write([]byte("+PONG\r\n"))
			}
		case "GET":
			s.mu.Lock()
			v, ok := s.data[args[1]]
			s.mu.Unlock()
			if fail {
				_, _ = conn.Write([]byte("-ERR down\r\n"))
			} else if !ok {
				_, _ = conn.Write([]byte("$-1\r\n"))
			} else {
				_, _ = conn.Write([]byte("$" + strconv.Itoa(len(v)) + "\r\n" + string(v) + "\r\n"))
			}
		case "SET":
			if fail {
				_, _ = conn.Write([]byte("-ERR down\r\n"))
				continue
			}
			s.mu.Lock()
			s.data[args[1]] = []byte(args[2])
			s.mu.Unlock()
			_, _ = conn.Write([]byte("+OK\r\n"))
		case "DEL":
			s.mu.Lock()
			delete(s.data, args[1])
			s.mu.Unlock()
			_, _ = conn.Write([]byte(":1\r\n"))
		case "INCR":
			s.mu.Lock()
			cur := 0
			if v, ok := s.data[args[1]]; ok {
				cur = atoi(string(v))
			}
			cur++
			s.data[args[1]] = []byte(strconv.Itoa(cur))
			s.mu.Unlock()
			_, _ = conn.Write([]byte(":" + strconv.Itoa(cur) + "\r\n"))
		case "EXPIRE":
			_, _ = conn.Write([]byte(":1\r\n"))
		default:
			_, _ = conn.Write([]byte("-ERR unknown\r\n"))
		}
	}
}

func readCommand(br *bufio.Reader) ([]string, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	n := atoi(strings.TrimPrefix(strings.TrimSpace(line), "*"))
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		h, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size := atoi(strings.TrimPrefix(strings.TrimSpace(h), "$"))
		buf := make([]byte, size+2)
		if _, err := br.Read(buf); err != nil {
			return nil, err
		}
		out = append(out, string(buf[:size]))
	}
	return out, nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// 契约：真实 RESP 往返（假服务端）。
func TestClientRoundTrip(t *testing.T) {
	_, addr := startFake(t)
	c := New(addr, "")
	ctx := context.Background()
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if _, ok, _ := c.Get(ctx, "k"); ok {
		t.Fatal("不应存在")
	}
	if err := c.Set(ctx, "k", []byte("v"), time.Minute); err != nil {
		t.Fatal(err)
	}
	v, ok, err := c.Get(ctx, "k")
	if err != nil || !ok || string(v) != "v" {
		t.Fatalf("get: %q %v %v", v, ok, err)
	}
	if n, err := c.Incr(ctx, "cnt"); err != nil || n != 1 {
		t.Fatalf("incr: %d %v", n, err)
	}
	if err := c.Del(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := c.Get(ctx, "k"); ok {
		t.Fatal("应已删除")
	}
}

// 降级：主不可用 → 读写信道回退到备（进程内）。
func TestFallbackDegrade(t *testing.T) {
	s, addr := startFake(t)
	primary := New(addr, "")
	var hits int
	fb := NewFallback(primary, newMemCache(), func(error) { hits++ })
	ctx := context.Background()

	if err := fb.Set(ctx, "a", []byte("1"), time.Minute); err != nil {
		t.Fatal(err)
	}
	v, ok, err := fb.Get(ctx, "a")
	if err != nil || !ok || string(v) != "1" {
		t.Fatalf("正常态读取失败: %q %v %v", v, ok, err)
	}
	if hits != 0 {
		t.Fatalf("不应降级: %d", hits)
	}

	s.mu.Lock()
	s.fail = true
	s.mu.Unlock()
	if err := fb.Set(ctx, "b", []byte("2"), time.Minute); err != nil {
		t.Fatalf("降级写入应成功: %v", err)
	}
	v, ok, err = fb.Get(ctx, "b")
	if err != nil || !ok || string(v) != "2" {
		t.Fatalf("降级读取应命中备: %q %v %v", v, ok, err)
	}
	if hits < 2 {
		t.Fatalf("应触发降级回调（读+写）: %d", hits)
	}
}

type memCache struct {
	mu sync.Mutex
	m  map[string][]byte
}

func newMemCache() *memCache { return &memCache{m: map[string][]byte{}} }

func (c *memCache) Get(_ context.Context, k string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok, nil
}

func (c *memCache) Set(_ context.Context, k string, v []byte, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[k] = v
	return nil
}

func (c *memCache) Del(_ context.Context, k string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, k)
	return nil
}

// TestFallbackBreakerOpens 连续失败达阈值后应短路主库，避免每个请求都等一次超时。
func TestFallbackBreakerOpens(t *testing.T) {
	s, addr := startFake(t)
	s.mu.Lock()
	s.fail = true // 主库从一开始就不可用
	s.mu.Unlock()

	primary := NewPool(addr, "", Options{PoolSize: 1, OpTimeout: 200 * time.Millisecond})
	defer primary.Close()
	fb := NewFallback(primary, newMemCache(), nil)
	fb.SetBreaker(2, time.Minute)
	ctx := context.Background()

	// 前两次允许打主库（失败），之后熔断打开
	for i := 0; i < 2; i++ {
		if err := fb.Set(ctx, "a", []byte("1"), time.Minute); err != nil {
			t.Fatalf("降级写入应成功: %v", err)
		}
	}
	// 熔断打开后直接走备，不再产生主库调用（用计数验证：让假服务器恢复也不应被读到）
	s.mu.Lock()
	s.fail = false
	s.mu.Unlock()
	if _, ok, err := fb.Get(ctx, "a"); err != nil || !ok {
		t.Fatalf("熔断期间应命中备缓存: %v %v", ok, err)
	}
	if err := fb.Set(ctx, "b", []byte("2"), time.Minute); err != nil {
		t.Fatalf("熔断期间写入备应成功: %v", err)
	}
	s.mu.Lock()
	_, inPrimary := s.data["b"]
	s.mu.Unlock()
	if inPrimary {
		t.Fatal("熔断期间不应再写主库")
	}

	// 冷却结束后恢复尝试主库
	fb.SetBreaker(2, time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	if err := fb.Set(ctx, "c", []byte("3"), time.Minute); err != nil {
		t.Fatalf("恢复后写入失败: %v", err)
	}
	s.mu.Lock()
	_, okPrimary := s.data["c"]
	s.mu.Unlock()
	if !okPrimary {
		t.Fatal("冷却结束后应恢复写入主库")
	}
}

var _ = errors.Is

// TestPoolConcurrentCommands 连接池并发复用：32 个 goroutine 共用 4 条连接，
// 所有命令都应成功，且 INCR 计数精确（说明每条命令都完整往返、没有串包）。
func TestPoolConcurrentCommands(t *testing.T) {
	_, addr := startFake(t)
	c := NewPool(addr, "", Options{PoolSize: 4, OpTimeout: time.Second})
	defer c.Close()
	ctx := context.Background()

	const workers, rounds = 32, 20
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := fmt.Sprintf("k%d", i%8)
			for j := 0; j < rounds; j++ {
				if err := c.Set(ctx, key, []byte("v"), time.Minute); err != nil {
					t.Errorf("set: %v", err)
					return
				}
				if v, ok, err := c.Get(ctx, key); err != nil || !ok || string(v) != "v" {
					t.Errorf("get: %q %v %v", v, ok, err)
					return
				}
				if _, err := c.Incr(ctx, "cnt"); err != nil {
					t.Errorf("incr: %v", err)
					return
				}
			}
		}(i)
	}
	wg.Wait()

	v, ok, err := c.Get(ctx, "cnt")
	if err != nil || !ok {
		t.Fatalf("计数读取失败: %v %v", ok, err)
	}
	if got := string(v); got != strconv.Itoa(workers*rounds) {
		t.Fatalf("INCR 计数 = %s，期望 %d（可能出现请求串包）", got, workers*rounds)
	}
	if c.PoolSize() != 4 {
		t.Fatalf("PoolSize = %d", c.PoolSize())
	}
}

// TestCommandTimeout 服务端一直不回复时，命令必须在默认操作超时内失败。
// 旧实现（单连接 + 全局锁）会让后续所有缓存调用排在一条慢连接后面。
func TestCommandTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(io.Discard, c) // 只读不回，模拟 Redis 假死
			}(conn)
		}
	}()

	c := NewPool(ln.Addr().String(), "", Options{PoolSize: 2, OpTimeout: 100 * time.Millisecond})
	defer c.Close()

	start := time.Now()
	if _, _, err := c.Get(context.Background(), "k"); err == nil {
		t.Fatal("服务端不回复时应超时失败")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("操作超时未生效，耗时 %v", elapsed)
	}
}

// TestServerErrorKeepsConnection -ERR 属于命令层错误，连接应可继续复用。
func TestServerErrorKeepsConnection(t *testing.T) {
	_, addr := startFake(t)
	c := New(addr, "")
	defer c.Close()

	_, err := c.do(context.Background(), "BADCMD")
	if err == nil {
		t.Fatal("未知命令应返回服务端错误")
	}
	var se *ServerError
	if !errors.As(err, &se) {
		t.Fatalf("应为 ServerError，实际 %T: %v", err, err)
	}
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("服务端错误后连接应可复用: %v", err)
	}
}

// TestCloseRejectsCommands 关闭后不再接受命令。
func TestCloseRejectsCommands(t *testing.T) {
	_, addr := startFake(t)
	c := New(addr, "")
	if err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if err := c.Ping(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("关闭后应返回 ErrClosed，实际 %v", err)
	}
}
