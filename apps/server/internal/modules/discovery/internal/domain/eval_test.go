package domain

import "testing"

func TestNDCGAndRecall(t *testing.T) {
	ranked := []string{"a", "b", "c", "d"}
	rel := map[string]float64{"a": 3, "b": 0, "c": 2, "d": 0}
	if got := NDCGAtK(ranked, rel, 4); got <= 0 || got > 1 {
		t.Fatalf("NDCG 应在 (0,1]，实际 %v", got)
	}
	if got := RecallAtK(ranked, rel, 2); got != 0.5 {
		t.Fatalf("Recall@2 期望 0.5，实际 %v", got)
	}
	if got := NDCGAtK(ranked, rel, 0); got <= 0 {
		t.Fatal("k=0 应按全量计算")
	}
}

func TestABBucketStable(t *testing.T) {
	if ABBucket(42, "exp-v1") != ABBucket(42, "exp-v1") {
		t.Fatal("同用户同盐必须稳定")
	}
	if ABBucket(42, "exp-v1") < 0 || ABBucket(42, "exp-v1") >= 100 {
		t.Fatal("分桶必须在 0~99")
	}
}
