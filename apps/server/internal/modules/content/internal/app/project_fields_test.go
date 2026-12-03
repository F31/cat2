package app

import (
	"testing"

	contentcontract "catcube/internal/modules/content/contract"
	"catcube/internal/modules/content/internal/domain"
)

func TestValidateProjectFields(t *testing.T) {
	kind := contentcontract.KindProject
	cases := []struct {
		name   string
		fields map[string]any
		want   error
	}{
		{"金额为负", map[string]any{"amount_wan": -1.0}, domain.ErrInvalidAmount},
		{"金额三位小数", map[string]any{"amount_wan": 1.234}, domain.ErrInvalidAmount},
		{"金额超上限", map[string]any{"amount_wan": 2_000_000.0}, domain.ErrInvalidAmount},
		{"金额非数字", map[string]any{"amount_wan": "abc"}, domain.ErrInvalidAmount},
		{"金额两位小数可接受", map[string]any{"amount_wan": 12.34}, nil},
		{"金额字符串数字可接受", map[string]any{"amount_wan": "100"}, nil},
		{"金额为零可接受", map[string]any{"amount_wan": 0.0}, nil},
		{"预算文案超长", map[string]any{"budget_text": "预算预算预算预算预算预算预算预算预算预算预算预算预算预算预算预算预算预算预算预算预算"},
			domain.ErrInvalidBudget},
		{"预算文案含负号", map[string]any{"budget_text": "-100万"}, domain.ErrInvalidBudget},
		{"预算文案面议可接受", map[string]any{"budget_text": "面议"}, nil},
		{"手机号位数不足", map[string]any{"contact_phone": "1380013800"}, domain.ErrInvalidPhone},
		{"手机号含字母", map[string]any{"contact_phone": "1380013800a"}, domain.ErrInvalidPhone},
		{"手机号可接受", map[string]any{"contact_phone": "13800138000"}, nil},
		{"手机号留空可接受", map[string]any{"contact_phone": ""}, nil},
	}
	for _, c := range cases {
		got := validateProjectFields(kind, c.fields)
		if c.want == nil {
			if got != nil {
				t.Fatalf("%s: 期望通过，实际 %v", c.name, got)
			}
			continue
		}
		if got == nil || got != c.want {
			t.Fatalf("%s: 期望 %v，实际 %v", c.name, c.want, got)
		}
	}
}

// 非项目类型不受项目字段校验影响（产品/会议/活动的同名字段不误伤）。
func TestValidateProjectFieldsIgnoresOtherKinds(t *testing.T) {
	if err := validateProjectFields(contentcontract.KindProduct, map[string]any{"amount_wan": -5.0}); err != nil {
		t.Fatalf("产品类型不应被项目金额规则拦截: %v", err)
	}
}
