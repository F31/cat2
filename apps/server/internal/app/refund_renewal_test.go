//go:build integration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"catcube/pkg/ids"
)

// 续费后对旧订单退款：只应撤销被退订单对应的权益，不能误伤已续费的新会员期。
func TestRefundOldOrderKeepsRenewal(t *testing.T) {
	h := newTestApp(t)
	ctx := context.Background()
	uid, tok := loginUser(t, h)
	if _, err := h.app.Pool.Exec(ctx, `
		INSERT INTO prf_onboarding (id, user_id, identity_type, name, status, created_at)
		VALUES ($1,$2,1,'续费测试',1,now())`, int64(ids.New()), uid); err != nil {
		t.Fatalf("seed onboarding: %v", err)
	}
	if _, err := h.app.Pool.Exec(ctx, `
		INSERT INTO vfy_certification (id, user_id, cert_type, status, reviewed_at)
		VALUES ($1,$2,1,1,now())`, int64(ids.New()), uid); err != nil {
		t.Fatalf("seed realname: %v", err)
	}
	buy := func() int64 {
		_, env := h.do(http.MethodPost, "/api/mp/v1/membership/orders", tok, map[string]any{"level": 1, "years": 1})
		var opened struct {
			OrderID int64 `json:"order_id,string"`
		}
		_ = json.Unmarshal(env.Data, &opened)
		if opened.OrderID == 0 {
			t.Fatalf("下单失败: %+v", env)
		}
		_, env = h.do(http.MethodPost, fmt.Sprintf("/api/mp/v1/orders/%d/pay", opened.OrderID), tok, nil)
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
		return opened.OrderID
	}
	oldOrder := buy()
	_ = buy() // 续费新订单

	_, adminTok := loginAdmin(t, h)
	_, reviewerTok := loginAdmin(t, h)
	if status, env := h.doH(http.MethodPost, "/api/admin/v1/refunds", adminTok, map[string]any{
		"order_id": fmt.Sprintf("%d", oldOrder), "amount_fen": 0, "reason": "旧订单退款",
	}, map[string]string{"X-Review-Token": reviewerTok}); status != http.StatusOK || env.Code != 0 {
		t.Fatalf("旧订单退款失败: %d %+v", status, env)
	}
	// 新会员期不应被旧订单退款误伤
	_, env := h.do(http.MethodGet, "/api/mp/v1/membership/me", tok, nil)
	var me struct {
		Active bool `json:"active"`
	}
	_ = json.Unmarshal(env.Data, &me)
	if !me.Active {
		t.Fatalf("旧订单退款不应撤销已续费的会员期: %+v", env)
	}
	// 确认旧订单已退款
	var st int16
	if err := h.app.Pool.QueryRow(ctx, `SELECT status FROM trd_order WHERE id=$1`, oldOrder).Scan(&st); err != nil {
		t.Fatal(err)
	}
	if st != 3 {
		t.Fatalf("旧订单应为已退款(3)，实际 %d", st)
	}
	_ = time.Now()
}
