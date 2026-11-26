package cube

import "testing"

func TestHoneyLookupRateLimit(t *testing.T) {
	m := New(Deps{})
	for i := 0; i < 10; i++ {
		if !m.allowHoneyLookup(9) {
			t.Fatalf("第 %d 次不应限流", i+1)
		}
	}
	if m.allowHoneyLookup(9) {
		t.Fatal("第 11 次应限流")
	}
	if !m.allowHoneyLookup(10) {
		t.Fatal("不同用户不应互相影响")
	}
}
