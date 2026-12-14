//go:build integration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// 关单后到账的支付回调：必须落账支付成功 + 自动原路退回，且接口返回成功让微信停止重试。
func TestLateNotifyAfterCloseAutoRefunds(t *testing.T) {
	h := newTestApp(t)
	_, tok := loginUser(t, h)
	_, env := h.doH(http.MethodPost, "/api/mp/v1/orders", tok, map[string]any{
		"biz_type": "member", "amount_fen": 9900,
		"price_snapshot": map[string]any{"price_fen": 9900, "years": 1},
	}, map[string]string{"Idempotency-Key": fmt.Sprintf("late-notify-%d", time.Now().UnixNano())})
	var order struct {
		ID int64 `json:"id,string"`
	}
	_ = json.Unmarshal(env.Data, &order)
	if order.ID == 0 {
		t.Fatalf("下单失败: %+v", env)
	}
	_, env = h.do(http.MethodPost, fmt.Sprintf("/api/mp/v1/orders/%d/pay", order.ID), tok, nil)
	var pp struct {
		OutTradeNo string `json:"out_trade_no"`
		AmountFen  int64  `json:"amount_fen"`
	}
	_ = json.Unmarshal(env.Data, &pp)
	if pp.OutTradeNo == "" {
		t.Fatalf("取支付参数失败: %+v", env)
	}
	// 同一订单再次发起支付应复用同一支付单号（避免重复扣款）
	_, env = h.do(http.MethodPost, fmt.Sprintf("/api/mp/v1/orders/%d/pay", order.ID), tok, nil)
	var ppAgain struct {
		OutTradeNo string `json:"out_trade_no"`
	}
	_ = json.Unmarshal(env.Data, &ppAgain)
	if ppAgain.OutTradeNo != pp.OutTradeNo {
		t.Fatalf("重复发起支付应复用同一支付单号: 首次=%s 再次=%s", pp.OutTradeNo, ppAgain.OutTradeNo)
	}
	// 模拟超时关单后用户才完成支付
	if _, err := h.app.Pool.Exec(context.Background(),
		`UPDATE trd_order SET status=2, closed_at=now() WHERE id=$1`, order.ID); err != nil {
		t.Fatal(err)
	}
	status, env2 := h.do(http.MethodPost, "/api/mp/v1/pay/notify", "", map[string]any{
		"out_trade_no": pp.OutTradeNo, "amount_fen": pp.AmountFen, "sign": "ok",
	})
	if status != http.StatusOK || env2.Code != 0 {
		t.Fatalf("乱序回调应返回成功（停止微信重试）: %d %+v", status, env2)
	}
	var payStatus int16
	if err := h.app.Pool.QueryRow(context.Background(),
		`SELECT status FROM trd_payment WHERE out_trade_no=$1`, pp.OutTradeNo).Scan(&payStatus); err != nil {
		t.Fatalf("查询支付单失败: %v", err)
	}
	if payStatus != 1 {
		t.Fatalf("关单后到账的支付单必须落账 paid=1，实际 %d", payStatus)
	}
	var refundStatus int16
	var refundReason string
	if err := h.app.Pool.QueryRow(context.Background(),
		`SELECT r.status, r.reason FROM trd_refund r JOIN trd_payment p ON p.id=r.payment_id WHERE p.out_trade_no=$1`,
		pp.OutTradeNo).Scan(&refundStatus, &refundReason); err != nil {
		t.Fatalf("应自动生成退款单: %v", err)
	}
	if refundStatus != 1 {
		t.Fatalf("自动退款应为成功，实际 %d（原因 %s）", refundStatus, refundReason)
	}
	var n int
	_ = h.app.Pool.QueryRow(context.Background(),
		`SELECT count(1) FROM sys_audit WHERE action='trade:pay:notify:out_of_order'`).Scan(&n)
	if n == 0 {
		t.Fatal("乱序回调应记审计")
	}
}
