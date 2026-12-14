//go:build integration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"catcube/internal/kernel/config"
	"catcube/pkg/ids"
)

// 支付 → 开通会员 → 退款 → 会员收回 → 订单已退款：验证退款闭环。
func TestRefundClosesLoop(t *testing.T) {
	h := newTestAppCfg(t, func(c *config.Config) {
		// worker 负责事件分发（退款成功 → 会员收回）
		c.Roles = []string{"api", "worker"}
	})
	ctx := context.Background()

	uid, tok := loginUser(t, h)
	if _, err := h.app.Pool.Exec(ctx, `
		INSERT INTO prf_onboarding (id, user_id, identity_type, name, status, created_at)
		VALUES ($1,$2,1,'退款测试',1,now())`, int64(ids.New()), uid); err != nil {
		t.Fatalf("seed onboarding: %v", err)
	}
	if _, err := h.app.Pool.Exec(ctx, `
		INSERT INTO vfy_certification (id, user_id, cert_type, status, reviewed_at)
		VALUES ($1,$2,1,1,now())`, int64(ids.New()), uid); err != nil {
		t.Fatalf("seed realname: %v", err)
	}

	// 开通会员（开发态支付）
	status, env := h.do(http.MethodPost, "/api/mp/v1/membership/orders", tok, map[string]any{"level": 1, "years": 1})
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("下单失败: %d %+v", status, env)
	}
	var opened struct {
		OrderID int64 `json:"order_id,string"`
	}
	_ = json.Unmarshal(env.Data, &opened)
	if opened.OrderID == 0 {
		t.Fatalf("无订单号: %+v", env)
	}
	status, env = h.do(http.MethodPost, fmt.Sprintf("/api/mp/v1/orders/%d/pay", opened.OrderID), tok, nil)
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("支付失败: %d %+v", status, env)
	}
	var pp struct {
		OutTradeNo string `json:"out_trade_no"`
	}
	_ = json.Unmarshal(env.Data, &pp)
	if status, env := h.do(http.MethodPost, "/api/mp/v1/pay/notify", "", map[string]any{
		"out_trade_no": pp.OutTradeNo, "amount_fen": 79900, "sign": "ok",
	}); status != http.StatusOK || env.Code != 0 {
		t.Fatalf("支付回调失败: %d %+v", status, env)
	}
	fulfillMemberOrder(t, h, opened.OrderID)
	_, env = h.do(http.MethodGet, "/api/mp/v1/membership/me", tok, nil)
	var me struct {
		Active bool `json:"active"`
	}
	_ = json.Unmarshal(env.Data, &me)
	if !me.Active {
		t.Fatalf("支付后应为会员: %+v", env)
	}

	_, adminTok := loginAdmin(t, h)
	// 退款金额试算：一年期全额购买，剩余完整年数应可退全年（79900）
	_, env = h.do(http.MethodGet, fmt.Sprintf("/api/admin/v1/membership/refund-quote?order_id=%d", opened.OrderID), adminTok, nil)
	var quote struct {
		AmountFen int64 `json:"amount_fen"`
	}
	_ = json.Unmarshal(env.Data, &quote)
	if quote.AmountFen <= 0 {
		t.Fatalf("退款试算金额异常: %+v", env)
	}

	// 后台退款（金额传 0 = 全额）
	reviewerID, reviewerTok := loginAdmin(t, h) // 复核人：另一个管理员
	if status, env := h.doH(http.MethodPost, "/api/admin/v1/refunds", adminTok, map[string]any{
		"order_id": fmt.Sprintf("%d", opened.OrderID), "amount_fen": 0, "reason": "退款闭环测试",
	}, map[string]string{"X-Review-Token": reviewerTok}); status != http.StatusOK || env.Code != 0 {
		t.Fatalf("退款失败: %d %+v", status, env)
	}
	// 复核人应落库留痕
	var gotReviewer int64
	if err := h.app.Pool.QueryRow(ctx,
		`SELECT reviewer_id FROM trd_refund WHERE reason='退款闭环测试' ORDER BY created_at DESC LIMIT 1`).Scan(&gotReviewer); err != nil {
		t.Fatalf("查询退款复核人失败: %v", err)
	}
	if gotReviewer != reviewerID {
		t.Fatalf("退款复核人应记录为 %d，实际 %d", reviewerID, gotReviewer)
	}
	// 已退款订单再次退款（不同原因）必须拒绝
	if status, env := h.doH(http.MethodPost, "/api/admin/v1/refunds", adminTok, map[string]any{
		"order_id": fmt.Sprintf("%d", opened.OrderID), "amount_fen": 0, "reason": "再次退款",
	}, map[string]string{"X-Review-Token": reviewerTok}); status == http.StatusOK && env.Code == 0 {
		t.Fatal("已退款订单不应再次退款成功")
	}

	// 等事件分发后：会员应失效（最多 5 秒）
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, env = h.do(http.MethodGet, "/api/mp/v1/membership/me", tok, nil)
		var cur struct {
			Active bool `json:"active"`
		}
		_ = json.Unmarshal(env.Data, &cur)
		if !cur.Active {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("退款后会员仍有效: %+v", env)
		}
		time.Sleep(200 * time.Millisecond)
	}

	// 订单状态应为已退款（3）
	_, env = h.do(http.MethodGet, "/api/admin/v1/orders?limit=50", adminTok, nil)
	var list struct {
		Items []struct {
			ID     int64 `json:"id,string"`
			Status int16 `json:"status"`
		} `json:"items"`
	}
	_ = json.Unmarshal(env.Data, &list)
	found := int16(-1)
	for _, it := range list.Items {
		if it.ID == opened.OrderID {
			found = it.Status
		}
	}
	if found != 3 {
		t.Fatalf("退款后订单状态应为 3(已退款)，实际 %d", found)
	}
}
