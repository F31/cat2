package app

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
)

// TestArchitectureHTTPSQLBaseline 防止 HTTP 层直接访问数据库继续扩散。
// 现有存量为待下沉债务；只允许减少，不允许新增或增加。
func TestArchitectureHTTPSQLBaseline(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	serverRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	baseline := map[string]int{
		"internal/modules/channel/module.go":    18,
		"internal/modules/trust/module.go":      16,
		"internal/modules/circle/module.go":     14,
		"internal/modules/discovery/module.go":  7,
		"internal/modules/ops/module.go":        7,
		"internal/modules/identity/module.go":   6,
		"internal/modules/ai/module.go":         4,
		"internal/modules/cube/collab_http.go":  2,
		"internal/modules/msg/module.go":        2,
		"internal/modules/membership/module.go": 1,
	}
	re := regexp.MustCompile(`\.Pool\.(Query|QueryRow|Exec)\(`)
	var files []string
	for _, pattern := range []string{"internal/modules/*/module.go", "internal/modules/*/*_http.go"} {
		m, err := filepath.Glob(filepath.Join(serverRoot, pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(serverRoot, path)
		rel = filepath.ToSlash(rel)
		got := len(re.FindAll(raw, -1))
		limit, known := baseline[rel]
		if !known && got > 0 {
			t.Errorf("%s 新增 HTTP 层 SQL %d 处；请下沉到 infra", rel, got)
			continue
		}
		if got > limit {
			t.Errorf("%s HTTP 层 SQL 从 %d 增至 %d；只允许减少", rel, limit, got)
		}
	}
}
