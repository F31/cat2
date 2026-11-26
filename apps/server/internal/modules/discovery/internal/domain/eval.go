package domain

import "math"

// NDCGAtK 离线排序指标：ranked 为模型排序的 ref，relevant 为人工/行为相关性（0~3）。
// k<=0 表示全量。只用于离线评估，不参与线上打分。
func NDCGAtK(ranked []string, relevant map[string]float64, k int) float64 {
	if k <= 0 || k > len(ranked) {
		k = len(ranked)
	}
	if k == 0 {
		return 0
	}
	dcg := 0.0
	for i := 0; i < k; i++ {
		if rel := relevant[ranked[i]]; rel > 0 {
			dcg += (math.Pow(2, rel) - 1) / math.Log2(float64(i+2))
		}
	}
	ideal := make([]float64, 0, len(relevant))
	for _, rel := range relevant {
		if rel > 0 {
			ideal = append(ideal, rel)
		}
	}
	// 理想排序只需前 k 个最大相关性，避免引入额外排序依赖。
	for i := 0; i < len(ideal); i++ {
		for j := i + 1; j < len(ideal); j++ {
			if ideal[j] > ideal[i] {
				ideal[i], ideal[j] = ideal[j], ideal[i]
			}
		}
	}
	idcg := 0.0
	for i := 0; i < k && i < len(ideal); i++ {
		idcg += (math.Pow(2, ideal[i]) - 1) / math.Log2(float64(i+2))
	}
	if idcg == 0 {
		return 0
	}
	return dcg / idcg
}

// RecallAtK 前 k 个结果覆盖了多少相关对象。
func RecallAtK(ranked []string, relevant map[string]float64, k int) float64 {
	if k <= 0 || k > len(ranked) {
		k = len(ranked)
	}
	total := 0
	for _, rel := range relevant {
		if rel > 0 {
			total++
		}
	}
	if total == 0 {
		return 0
	}
	hit := 0
	for i := 0; i < k; i++ {
		if relevant[ranked[i]] > 0 {
			hit++
		}
	}
	return float64(hit) / float64(total)
}

// ABBucket 按用户 ID + 实验盐做稳定分桶（0~99），用于离线/在线 A/B 归因。
func ABBucket(userID int64, salt string) int {
	h := uint32(2166136261)
	for i := 0; i < len(salt); i++ {
		h ^= uint32(salt[i])
		h *= 16777619
	}
	v := uint64(userID)
	for i := 0; i < 8; i++ {
		h ^= uint32(v & 0xff)
		h *= 16777619
		v >>= 8
	}
	return int(h % 100)
}
