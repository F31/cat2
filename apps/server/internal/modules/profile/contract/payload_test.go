package contract

import (
	"encoding/json"
	"testing"
)

// 与小程序 submitOnboarding 实际发送的字段一致（字符串 ID、字符串枚举）。
func TestOnboardingInputFullPayload(t *testing.T) {
	raw := `{
		"identity_type": 2,
		"name": "张三",
		"org_name": "某某科技有限公司",
		"license_file_ids": ["251639813021634560"],
		"region_code": "310000",
		"industry_codes": ["A01","A02"],
		"need_codes": ["N1"],
		"org_type_code": "企业",
		"credit_code": "91310000MA1FL0000X",
		"main_delivery": "软件交付",
		"intro": "一段简介"
	}`
	var in OnboardingInput
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatalf("完整入驻 payload 解析失败: %v", err)
	}
	if int16(in.IdentityType) != 2 {
		t.Fatalf("identity_type=%d", in.IdentityType)
	}
	if len(in.LicenseFileIDs) != 1 || in.LicenseFileIDs[0] != 251639813021634560 {
		t.Fatalf("license=%v", in.LicenseFileIDs)
	}
	if in.OrgTypeCode != "企业" || in.CreditCode == "" {
		t.Fatalf("字段丢失: %+v", in)
	}

	// 个人入驻：不带头像时也应可解析
	rawPersonal := `{"identity_type":1,"name":"李四","region_code":"310000","industry_codes":["A01"],"need_codes":["N1"],"identity_tag":"投资人","intro":"简介"}`
	var in2 OnboardingInput
	if err := json.Unmarshal([]byte(rawPersonal), &in2); err != nil {
		t.Fatalf("个人入驻 payload 解析失败: %v", err)
	}
}
