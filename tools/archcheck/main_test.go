// archcheck 自检测试：故意违规的样例必须被检出。
package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSQLPrefixViolation(t *testing.T) {
	// cube 模块 SQL 访问了 content 的 cnt_ 表 → 违规
	sql := `INSERT INTO cub_task (id) VALUES ($1); SELECT * FROM cnt_item WHERE id=$2;`
	vs := checkSQLText("fixture.sql", "cube", sql)
	if len(vs) != 1 {
		t.Fatalf("期望 1 条违规，实际 %d: %v", len(vs), vs)
	}
}

func TestSQLPrefixOK(t *testing.T) {
	sql := `INSERT INTO cub_task (id, cube_id) VALUES ($1,$2); UPDATE cub_member SET status=1;`
	if vs := checkSQLText("fixture.sql", "cube", sql); len(vs) != 0 {
		t.Fatalf("不应违规: %v", vs)
	}
}

func TestSQLSysTableViolation(t *testing.T) {
	sql := `UPDATE sys_settings SET value='x'`
	if vs := checkSQLText("fixture.sql", "content", sql); len(vs) == 0 {
		t.Fatal("业务模块访问 sys_ 内核表必须违规")
	}
}

func TestRankTableComplete(t *testing.T) {
	// 依赖阶梯表与表前缀表必须覆盖同一批模块；shared 轻量包没有独立表。
	sharedNoTables := map[string]bool{"entityref": true, "blobstore": true}
	for m := range rank {
		if sharedNoTables[m] {
			continue
		}
		if _, ok := tablePrefix[m]; !ok {
			t.Fatalf("模块 %s 缺表前缀登记", m)
		}
	}
}

// TestTableAllowlistSuppressesAndRecords 白名单命中的跨模块访问不报错，且被记为已使用。
// 用 ops 对内核表 sys_audit 的写操作：只读访问对 ops 本就放行，测不到白名单。
func TestTableAllowlistSuppressesAndRecords(t *testing.T) {
	usedAllow = map[string]bool{}
	path := filepath.Join("..", "..", "apps", "server", "internal", "modules",
		"ops", "internal", "infra", "store.go")
	vs := checkSQLText(path, "ops", `UPDATE sys_audit SET archived_at=now() WHERE id=$1`)
	if len(vs) != 0 {
		t.Fatalf("白名单内的访问不应违规: %v", vs)
	}
	if !usedAllow["ops|internal/infra/store.go|sys_audit"] {
		t.Fatal("应记录白名单命中（否则会被判为过期条目）")
	}
}

// TestTableAllowlistScopedByFile 白名单只对登记的文件生效：同模块其它文件仍必须违规。
func TestTableAllowlistScopedByFile(t *testing.T) {
	usedAllow = map[string]bool{}
	path := filepath.Join("..", "..", "apps", "server", "internal", "modules",
		"notice", "internal", "app", "other.go")
	vs := checkSQLText(path, "notice", `SELECT id FROM cnt_item`)
	if len(vs) == 0 {
		t.Fatal("未登记的文件访问外部表必须违规")
	}
}

// TestTableAllowlistCovered 清单里每一条都必须能在代码中命中（防腐烂）。
func TestTableAllowlistCovered(t *testing.T) {
	usedAllow = map[string]bool{}
	root := filepath.Join("..", "..", "apps", "server")
	for _, base := range []string{
		filepath.Join(root, "internal", "modules"),
		filepath.Join(root, "internal", "shared"),
	} {
		entries, err := os.ReadDir(base)
		if err != nil {
			t.Fatalf("读取 %s: %v", base, err)
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			checkModule(filepath.Join(base, e.Name()), e.Name())
		}
	}
	for key := range tableAllowlist {
		if !usedAllow[key] {
			t.Fatalf("白名单条目已失效（代码中不再出现该访问），请删除: %s", key)
		}
	}
}
