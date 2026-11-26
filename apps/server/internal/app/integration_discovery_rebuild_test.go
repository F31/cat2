//go:build integration

package app

import (
	"context"
	"testing"

	"catcube/internal/modules/discovery"
)

// 影子重建回归：测试库触发 Rebuild，切换后投影可查询且数量不为 0。
func TestIntegrationDiscoveryRebuildShadow(t *testing.T) {
	h := newTestApp(t)
	ctx := context.Background()
	if _, err := h.app.Pool.Exec(ctx, `
		INSERT INTO sys_outbox(event_id, topic, payload, occurred_at, status)
		VALUES ('test-rebuild-profile', 'profile.ProfileUpdated.v1', $1, now(), 3)
		ON CONFLICT (event_id) DO NOTHING`,
		`{"user_id":"999000001","name":"重建测试用户","search_doc_version":1,"match_profile":{"region":"310000","industry":["A01"],"need":["N01"],"offer":["O01"]}}`); err != nil {
		t.Fatalf("写入事件失败: %v", err)
	}
	var dm *discovery.Module
	for _, m := range h.app.Modules {
		if v, ok := m.(*discovery.Module); ok {
			dm = v
		}
	}
	if dm == nil {
		t.Fatal("discovery 模块未装配")
	}
	n, err := dm.Rebuild(context.Background())
	if err != nil {
		t.Fatalf("影子重建失败: %v", err)
	}
	t.Logf("回放事件数: %d", n)
	var docs int
	if err := h.app.Pool.QueryRow(context.Background(), `SELECT count(1) FROM dsc_search_doc`).Scan(&docs); err != nil {
		t.Fatal(err)
	}
	if docs == 0 {
		t.Fatal("重建后投影为空")
	}
}
