package app

import (
	"encoding/json"
	"testing"
)

// 小程序名片保存的请求体（file_id 全部是字符串），必须能完整解析。
func TestUpdateInputDecodesMiniProgramPayload(t *testing.T) {
	raw := `{
		"subject_type_code": "person",
		"name": "高某某",
		"avatar_file_id": "1234567890123456789",
		"region_code": "310000",
		"industry_codes": ["A01"],
		"need_codes": ["N1"],
		"offer_codes": ["O1"],
		"advantage_field": "",
		"background": "",
		"target_customers": "",
		"target_channels": "",
		"core_strength": "",
		"intro": "简介",
		"contact_phone": "13800000000"
	}`
	var in UpdateInput
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatalf("名片请求体应可解析: %v", err)
	}
	if int64(in.AvatarFileID) != 1234567890123456789 {
		t.Fatalf("头像 file_id 解析错误: %d", in.AvatarFileID)
	}
	if in.Name != "高某某" || len(in.IndustryCodes) != 1 {
		t.Fatalf("字段解析错误: %+v", in)
	}
}

// 兼容数字形式（后台/旧客户端）与资质数组字符串。
func TestUpdateInputDecodesNumberIDs(t *testing.T) {
	raw := `{"name":"x","avatar_file_id":42,"qualification_file_ids":["7","8"]}`
	var in UpdateInput
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatalf("数字 ID 应可解析: %v", err)
	}
	if int64(in.AvatarFileID) != 42 || in.QualificationFileIDs == nil || len(in.QualificationFileIDs.Int64s()) != 2 {
		t.Fatalf("数字/数组解析错误: %+v", in)
	}
}
