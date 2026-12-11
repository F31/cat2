package contract

import (
	"encoding/json"
	"testing"
)

// 前端以字符串传媒体 ID（雪花 ID 超出 JS 安全整数），必须能解析；
// 同时兼容数字形式，避免旧的调用方 400。
func TestOnboardingInputFileIDs(t *testing.T) {
	raw := `{"identity_type":1,"name":"张三","avatar_file_id":"251639813021634560","license_file_ids":["1","2"]}`
	var in OnboardingInput
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatalf("字符串 ID 解析失败: %v", err)
	}
	if int64(in.AvatarFileID) != 251639813021634560 {
		t.Fatalf("avatar=%d", in.AvatarFileID)
	}
	if len(in.LicenseFileIDs) != 2 || in.LicenseFileIDs[0] != 1 {
		t.Fatalf("license=%v", in.LicenseFileIDs)
	}

	rawNum := `{"identity_type":1,"name":"张三","avatar_file_id":123,"license_file_ids":[4]}`
	var in2 OnboardingInput
	if err := json.Unmarshal([]byte(rawNum), &in2); err != nil {
		t.Fatalf("数字 ID 解析失败: %v", err)
	}
	if int64(in2.AvatarFileID) != 123 || len(in2.LicenseFileIDs) != 1 {
		t.Fatalf("数字 ID 解析错误: %+v", in2)
	}
}
