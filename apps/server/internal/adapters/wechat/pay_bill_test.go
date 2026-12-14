package wechat

import (
	"strings"
	"testing"
)

// 微信交易账单解析：金额元→分、非成功交易跳过、退款行计入退款金额。
func TestParseBillCSV(t *testing.T) {
	header := "交易时间,公众账号ID,商户号,特约商户号,设备号,微信订单号,商户订单号,用户标识,交易类型,交易状态,付款银行,货币种类,应结订单金额,代金券金额,微信退款单号,商户退款单号,退款金额,充值券退款金额,退款类型,退款状态,商品名称,商户数据包,手续费,费率,订单金额,申请退款金额,费率备注"
	row := func(outNo, state, refund, order string) string {
		return strings.Join([]string{
			"2026-12-13 10:00:00", "wxapp", "mch", "0", "", "4200001", outNo, "openid", "JSAPI", state,
			"CFT", "CNY", order, "0.00", "", "", refund, "0.00", "", "", "猫平方会员", "", "0.00", "0.60%", order, refund, "",
		}, ",")
	}
	raw := "\ufeff" + header + "\n" +
		row("CC1", "SUCCESS", "0.00", "12.30") + "\n" +
		row("CC1", "SUCCESS", "1.00", "12.30") + "\n" +
		row("CC2", "CLOSED", "0.00", "5.00") + "\n" +
		row("`CC3", "SUCCESS", "0.00", "0.01") + "\n"

	rows, err := parseBillCSV([]byte(raw))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("应解析 3 行成功交易，实际 %d: %+v", len(rows), rows)
	}
	if rows[0].OutTradeNo != "CC1" || rows[0].OrderAmountFen != 1230 {
		t.Fatalf("首行解析错误: %+v", rows[0])
	}
	if rows[1].RefundFen != 100 {
		t.Fatalf("退款金额应为 100 分: %+v", rows[1])
	}
	if rows[2].OutTradeNo != "CC3" || rows[2].OrderAmountFen != 1 {
		t.Fatalf("反引号前缀/小额解析错误: %+v", rows[2])
	}
}

func TestParseYuanFen(t *testing.T) {
	cases := map[string]int64{"": 0, "0": 0, "0.00": 0, "0.01": 1, "12.3": 1230, "5": 500, "999.99": 99999}
	for in, want := range cases {
		got, err := parseYuanFen(in)
		if err != nil || got != want {
			t.Fatalf("parseYuanFen(%q)=%d,%v want %d", in, got, err, want)
		}
	}
}
