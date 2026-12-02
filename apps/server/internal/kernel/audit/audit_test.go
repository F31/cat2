package audit

import (
	"context"
	"errors"
	"sync"
	"testing"
)

type fakeStore struct {
	entries []Entry
}

func (s *fakeStore) LastHash(context.Context) (string, error) {
	if len(s.entries) == 0 {
		return "", nil
	}
	return s.entries[len(s.entries)-1].Hash, nil
}

func (s *fakeStore) Append(_ context.Context, _ any, e Entry) error {
	s.entries = append(s.entries, e)
	return nil
}

// chainedFakeStore 模拟实现了链锁的存储：AppendChained 内串行取链尾 + 写入。
type chainedFakeStore struct {
	mu      sync.Mutex
	entries []Entry
}

func (s *chainedFakeStore) LastHash(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) == 0 {
		return "", nil
	}
	return s.entries[len(s.entries)-1].Hash, nil
}

func (s *chainedFakeStore) Append(context.Context, any, Entry) error {
	return errors.New("实现 ChainedStore 时不应走非链式写入")
}

func (s *chainedFakeStore) AppendChained(_ context.Context, _ any, build func(prev string) Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := ""
	if n := len(s.entries); n > 0 {
		prev = s.entries[n-1].Hash
	}
	s.entries = append(s.entries, build(prev))
	return nil
}

func TestHashChain(t *testing.T) {
	store := &fakeStore{}
	rec := NewRecorder(store)
	ctx := context.Background()

	acts := []string{"trade:refund:execute", "trust:ban", "sys:settings:price"}
	for i, action := range acts {
		err := rec.Record(ctx, nil, Entry{
			ActorID: 1, ActorType: ActorAdmin, Channel: "admin",
			Action: action, Result: ResultOK, CreatedAt: int64(1000 + i),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(store.entries) != 3 {
		t.Fatal("条数不对")
	}
	// 链式校验
	prev := ""
	for _, e := range store.entries {
		if e.PrevHash != prev {
			t.Fatal("prev_hash 断链")
		}
		if e.Hash != Hash(prev, e) {
			t.Fatal("hash 校验失败")
		}
		prev = e.Hash
	}
}

func TestHashTamperDetect(t *testing.T) {
	e := Entry{ActorID: 1, Action: "trust:ban", Result: ResultOK, CreatedAt: 1000}
	h1 := Hash("", e)
	e.Detail = map[string]any{"before": "x"}
	if Hash("", e) == h1 {
		t.Fatal("篡改 detail 必须改变 hash")
	}
}

// TestRecordSerializedByChainedStore 并发写入时，链锁由存储保证串行，链不得分叉。
func TestRecordSerializedByChainedStore(t *testing.T) {
	store := &chainedFakeStore{}
	rec := NewRecorder(store)
	const n = 32
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			err := rec.Record(context.Background(), nil, Entry{
				ActorID: int64(i), ActorType: ActorAdmin, Channel: "admin",
				Action: "test:concurrent", Result: ResultOK,
			})
			if err != nil {
				t.Errorf("Record: %v", err)
			}
		}(i)
	}
	wg.Wait()

	if len(store.entries) != n {
		t.Fatalf("条数 = %d，期望 %d", len(store.entries), n)
	}
	chain := make([]ChainEntry, len(store.entries))
	for i, e := range store.entries {
		chain[i] = ChainEntry{ID: int64(i + 1), Entry: e, PrevHash: e.PrevHash, Hash: e.Hash}
	}
	if idx, msg := VerifyChain(chain); idx != 0 {
		t.Fatalf("并发写入后链应完整，实际第 %d 条：%s", idx, msg)
	}
}
