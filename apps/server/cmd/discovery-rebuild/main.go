// discovery-rebuild 生产影子重建入口：走与 API 相同的装配根，直接调用 discovery.Rebuild。
// 用法：CATCUBE_DATABASE_URL=... go run ./cmd/discovery-rebuild
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"catcube/internal/app"
	"catcube/internal/kernel/config"
	"catcube/internal/modules/discovery"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	cfg := config.FromEnv()
	cfg.Roles = []string{"api"}
	cfg.HTTPAddr = ":0"
	a, err := app.Wire(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "装配失败:", err)
		os.Exit(1)
	}
	defer a.Pool.Close()
	var dm *discovery.Module
	for _, m := range a.Modules {
		if v, ok := m.(*discovery.Module); ok {
			dm = v
		}
	}
	if dm == nil {
		fmt.Fprintln(os.Stderr, "discovery 模块未装载")
		os.Exit(1)
	}
	n, err := dm.Rebuild(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "重建失败:", err)
		os.Exit(1)
	}
	var docs, active int
	if err := a.Pool.QueryRow(ctx, `SELECT count(1), count(1) FILTER (WHERE active) FROM dsc_search_doc`).Scan(&docs, &active); err != nil {
		fmt.Fprintln(os.Stderr, "对账失败:", err)
		os.Exit(1)
	}
	fmt.Printf("rebuild_ok replayed=%d docs=%d active=%d\n", n, docs, active)
}
