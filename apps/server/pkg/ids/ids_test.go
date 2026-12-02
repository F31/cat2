package ids

import (
	"encoding/json"
	"testing"
)

func TestNewMonotonic(t *testing.T) {
	const n = 10000
	prev := New()
	for i := 0; i < n; i++ {
		cur := New()
		if cur <= prev {
			t.Fatalf("ID 非递增: prev=%d cur=%d", prev, cur)
		}
		prev = cur
	}
}

func TestJSONString(t *testing.T) {
	id := New()
	b, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}
	if b[0] != '"' {
		t.Fatalf("ID 必须以字符串输出 JSON: %s", b)
	}
	var back ID
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back != id {
		t.Fatalf("往返不一致: %d != %d", back, id)
	}
}

func TestTimeRoundtrip(t *testing.T) {
	id := New()
	if d := id.Time(); d.Unix() <= 0 {
		t.Fatalf("还原时间非法: %v", d)
	}
}

// TestNodeEncoded 节点号必须编码进 ID：多副本不同 node 时同毫秒序列也不会撞号。
func TestNodeEncoded(t *testing.T) {
	defer SetNode(1)
	SetNode(7)
	if got := Node(); got != 7 {
		t.Fatalf("Node() = %d，期望 7", got)
	}
	id := New()
	if got := int64(id) >> seqBits & MaxNode; got != 7 {
		t.Fatalf("ID 中节点位 = %d，期望 7", got)
	}
	// 超出范围的节点号按位截断，不得 panic
	SetNode(1 << 20)
	if Node() != 0 {
		t.Fatalf("超范围节点号应截断为 0，实际 %d", Node())
	}
}

func TestNodeFromHostnameInRange(t *testing.T) {
	n := NodeFromHostname()
	if n < 0 || n > MaxNode {
		t.Fatalf("主机名派生节点号越界: %d", n)
	}
	if again := NodeFromHostname(); again != n {
		t.Fatalf("同一主机名应稳定派生: %d != %d", n, again)
	}
}
