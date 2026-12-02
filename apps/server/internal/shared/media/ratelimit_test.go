package media

import (
	"context"
	"testing"

	"catcube/internal/kernel/ratelimit"
)

func TestAllowURLRateLimit(t *testing.T) {
	m := &Module{counter: ratelimit.NewMemoryCounter()}
	for i := 0; i < 120; i++ {
		if !m.allowURL(context.Background(), 7) {
			t.Fatalf("第 %d 次不应被限流", i+1)
		}
	}
	if m.allowURL(context.Background(), 7) {
		t.Fatal("第 121 次应被限流")
	}
	if !m.allowURL(context.Background(), 8) {
		t.Fatal("不同用户不应互相影响")
	}
}

func TestAllowUploadRateLimit(t *testing.T) {
	m := &Module{counter: ratelimit.NewMemoryCounter()}
	for i := 0; i < 30; i++ {
		if !m.allowUpload(context.Background(), 7) {
			t.Fatalf("第 %d 次不应被限流", i+1)
		}
	}
	if m.allowUpload(context.Background(), 7) {
		t.Fatal("第 31 次应被限流")
	}
}

// TestAllowUploadWithoutCounter 未注入计数器时放行（构造异常不应阻断上传）。
func TestAllowUploadWithoutCounter(t *testing.T) {
	m := &Module{}
	for i := 0; i < 100; i++ {
		if !m.allowUpload(context.Background(), 7) {
			t.Fatal("无计数器时应放行")
		}
	}
}
