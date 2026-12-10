package settings

import "testing"

// 后台配置界面按 Schemas() 顺序渲染；必须是声明顺序、且多次调用稳定。
func TestSchemasOrderStable(t *testing.T) {
	r := NewRegistry(nil)
	r.Register([]Schema{
		{Key: "ocr.region", Default: "ap-beijing"},
		{Key: "ocr.enabled", Default: "false"},
		{Key: "ocr.biz_license_enabled", Default: "false"},
		{Key: "ocr.secret_id"},
		{Key: "ocr.secret_key"},
	})
	want := []string{"ocr.region", "ocr.enabled", "ocr.biz_license_enabled", "ocr.secret_id", "ocr.secret_key"}

	for round := 0; round < 5; round++ {
		got := r.Schemas()
		if len(got) != len(want) {
			t.Fatalf("round %d: 数量=%d want %d", round, len(got), len(want))
		}
		for i, k := range want {
			if got[i].Key != k {
				t.Fatalf("round %d: 位置 %d=%s want %s（顺序应稳定）", round, i, got[i].Key, k)
			}
		}
	}

	// 重复注册不应改变顺序或产生重复项
	r.Register([]Schema{{Key: "ocr.region", Default: "ap-guangzhou"}})
	got := r.Schemas()
	if len(got) != len(want) || got[0].Key != want[0] {
		t.Fatalf("重复注册后顺序/数量异常: %+v", got)
	}
}
