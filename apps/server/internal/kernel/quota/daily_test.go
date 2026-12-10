package quota

import (
	"context"
	"testing"
)

// V2.6 配额语义：-1 不限、0 不可用；未配置时取默认值。
func TestLimitAndTakeSemantics(t *testing.T) {
	if ok, lim := Take(context.Background(), nil, "quota.publish.daily", "free", 0, -1); !ok || lim != -1 {
		t.Fatalf("limit=-1 应放行: ok=%v lim=%d", ok, lim)
	}
	if ok, _ := Take(context.Background(), nil, "quota.publish.daily", "free", 0, 0); ok {
		t.Fatal("limit=0 应拒绝")
	}
}

func TestLimitDefault(t *testing.T) {
	if got := Limit(context.Background(), nil, "quota.publish.daily", "vip", 20); got != 20 {
		t.Fatalf("settings 为空应取默认值: %d", got)
	}
}
