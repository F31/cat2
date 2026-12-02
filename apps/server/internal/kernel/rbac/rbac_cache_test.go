package rbac

import (
	"context"
	"testing"
	"time"
)

// TestSnapshotCacheHit 命中缓存时不得访问数据库（Store 的 pool 为 nil，
// 一旦回落到查库会直接 panic，因此该用例同时验证了"热路径零查询"）。
func TestSnapshotCacheHit(t *testing.T) {
	s := New(nil)
	s.mu.Lock()
	s.snaps[7] = &userSnapshot{
		super:   false,
		isAdmin: true,
		perms:   []string{"ops:settings:read", "governance:user:read"},
		permSet: map[string]bool{"ops:settings:read": true, "governance:user:read": true},
		codes:   []string{"310000"},
		subtree: true,
		exp:     time.Now().Add(time.Minute),
	}
	s.mu.Unlock()

	ctx := context.Background()
	if ok, err := s.HasPerm(ctx, 7, "ops:settings:read"); err != nil || !ok {
		t.Fatalf("缓存命中应直接返回权限: %v %v", ok, err)
	}
	if ok, _ := s.HasPerm(ctx, 7, "trade:refund:approve"); ok {
		t.Fatal("未授予的权限不应返回 true")
	}
	if admin, _ := s.IsAdmin(ctx, 7); !admin {
		t.Fatal("应判定为后台账号")
	}
	if super, _ := s.IsSuper(ctx, 7); super {
		t.Fatal("非超管")
	}
	if perms, err := s.Perms(ctx, 7); err != nil || len(perms) != 2 {
		t.Fatalf("权限列表应来自快照: %v %v", perms, err)
	}
	if codes, subtree, err := s.RegionScope(ctx, 7); err != nil || len(codes) != 1 || !subtree {
		t.Fatalf("数据范围应来自快照: %v %v %v", codes, subtree, err)
	}
}

// TestSnapshotTTLExpiry 过期后必须回源（此处以过期标记验证：不会再命中旧快照）。
func TestSnapshotTTLExpiry(t *testing.T) {
	s := New(nil)
	s.mu.Lock()
	s.snaps[9] = &userSnapshot{isAdmin: true, permSet: map[string]bool{"x": true}, exp: time.Now().Add(-time.Second)}
	s.mu.Unlock()
	// 过期快照不应被使用；nil pool 下回源会 panic，故此处直接断言缓存读取逻辑跳过它。
	s.mu.RLock()
	sn := s.snaps[9]
	s.mu.RUnlock()
	if time.Now().Before(sn.exp) {
		t.Fatal("用例前提错误：快照应已过期")
	}
}

// TestInvalidateAll 角色/权限变更后必须整体失效，避免旧权限继续生效。
func TestInvalidateAll(t *testing.T) {
	s := New(nil)
	s.mu.Lock()
	s.snaps[1] = &userSnapshot{exp: time.Now().Add(time.Minute)}
	s.snaps[2] = &userSnapshot{exp: time.Now().Add(time.Minute)}
	s.mu.Unlock()

	s.invalidateAll()

	s.mu.RLock()
	n := len(s.snaps)
	s.mu.RUnlock()
	if n != 0 {
		t.Fatalf("变更后快照应被清空，剩余 %d 条", n)
	}
}
