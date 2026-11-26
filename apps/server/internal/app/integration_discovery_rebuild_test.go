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
	if n == 0 {
		t.Fatal("应至少回放一条事件")
	}
	var docs int
	if err := h.app.Pool.QueryRow(context.Background(), `SELECT count(1) FROM dsc_search_doc`).Scan(&docs); err != nil {
		t.Fatal(err)
	}
	if docs == 0 {
		t.Fatal("重建后投影为空")
	}
}
