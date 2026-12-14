import type { adminComponents } from '@catcube/api-client'
import { call } from './http'

type Schemas = adminComponents['schemas']
type Req<K extends keyof Schemas, F extends keyof Schemas[K]> = Required<Pick<Schemas[K], F>>

export type AdminOrder = Req<'Order', 'id' | 'biz_type' | 'buyer_id' | 'amount_fen' | 'status' | 'pay_expire_at'>

export const ordersApi = {
  orders(params: { status?: number; page?: number; pageSize?: number } = {}) {
    const qs = new URLSearchParams()
    if (params.status !== undefined) qs.set('status', String(params.status))
    const size = params.pageSize ?? 100
    qs.set('limit', String(size))
    qs.set('offset', String(((params.page ?? 1) - 1) * size))
    return call<{ items: AdminOrder[]; total?: number }>('GET', `/admin/v1/orders?${qs.toString()}`)
  },
  batchDeleteOrders(ids: string[]) {
    return call<{ items: Array<{ id: string; ok: boolean; error?: string }>; succeeded: number; failed: number }>(
      'POST',
      '/admin/v1/orders/batch-delete',
      { ids },
    )
  },
  deleteOrder(id: string) {
    return call<{ deleted: boolean }>('DELETE', `/admin/v1/orders/${id}`)
  },
  /** 会员退款金额试算（剩余完整年数×年费×折扣） */
  membershipRefundQuote(orderId: string) {
    return call<{ amount_fen: number }>('GET', `/admin/v1/membership/refund-quote?order_id=${orderId}`)
  },
  refund(orderId: string, amountFen: number, reason: string, reviewToken?: string) {
    return call<{ id: string }>(
      'POST',
      '/admin/v1/refunds',
      { order_id: orderId, amount_fen: amountFen, reason },
      reviewToken ? { 'X-Review-Token': reviewToken } : undefined,
    )
  },
  retryFulfillment(orderId: string) {
    return call<{ reset: boolean }>('POST', `/admin/v1/fulfillments/${orderId}/retry`)
  },
}
