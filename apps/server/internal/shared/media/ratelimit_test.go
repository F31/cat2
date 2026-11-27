package media

import (
	"context"
	"testing"
)

func TestAllowURLRateLimit(t *testing.T) {
	m := &Module{urlLimit: make(map[int64]*urlWindow)}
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
	m := &Module{uploadLimit: make(map[int64]*urlWindow)}
	for i := 0; i < 30; i++ {
		if !m.allowUpload(context.Background(), 7) {
			t.Fatalf("第 %d 次不应被限流", i+1)
		}
	}
	if m.allowUpload(context.Background(), 7) {
		t.Fatal("第 31 次应被限流")
	}
}
