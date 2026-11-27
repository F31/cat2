import { call } from './http'

export interface ChannelOperatorRow {
  id: string
  user_id: string
  region_code: string
  region_name?: string
  name: string
  status: number
  referrer_operator_id: string
  opened_at?: number
}

export interface ChannelGuaranteeRow {
  id: number
  amount_fen: number
  paid_at: number
  refunded_at: number
  refund_reason: string
}

export interface ChannelFees {
  agency_fee_paid_fen: number
  agency_fee_year: number
  guarantee_fen: number
  guarantees: ChannelGuaranteeRow[]
}

export interface ChannelSettlementRow {
  id: number
  operator_id: number
  month: string
  commission_fen: number
  adjust_fen: number
  payable_fen: number
  status: number
  reviewed_by: number
  paid_by: number
  voucher_ref: string
}

export const channelsApi = {
  channelOperators(status?: number) {
    return call<{ items: ChannelOperatorRow[] }>(
      'GET',
      `/admin/v1/channel/operators${status != null ? `?status=${status}` : ''}`,
    )
  },
  channelCreateOperator(body: { user_id: string; region_code: string; name: string; referrer_operator_id?: number }) {
    return call<{ id: string }>('POST', '/admin/v1/channel/operators', body)
  },
  channelOperatorDetail(id: string) {
    return call<Record<string, unknown>>('GET', `/admin/v1/channel/operators/${id}`)
  },
  channelTargets(year?: number) {
    return call<{ year: number; items: Array<Record<string, unknown>> }>(
      'GET',
      `/admin/v1/channel/targets${year ? `?year=${year}` : ''}`,
    )
  },
  channelReconciliation(month?: string) {
    return call<{ month: string; items: Array<Record<string, unknown>> }>(
      'GET',
      `/admin/v1/channel/reconciliation${month ? `?month=${month}` : ''}`,
    )
  },
  channelReconciliationExportURL(month?: string) {
    return `/api/admin/v1/channel/reconciliation/export${month ? `?month=${month}` : ''}`
  },
  channelOpenOperator(id: string) {
    return call<{ ok: boolean }>('POST', `/admin/v1/channel/operators/${id}/open`)
  },
  channelSuspendOperator(id: string) {
    return call<{ ok: boolean }>('POST', `/admin/v1/channel/operators/${id}/suspend`)
  },
  channelOperatorFees(id: string) {
    return call<ChannelFees>('GET', `/admin/v1/channel/operators/${id}/fees`)
  },
  channelRecordFees(id: string, body: { agency_fee_fen: number; agency_fee_year: number; guarantee_fen: number }) {
    return call<{ ok: boolean }>('POST', `/admin/v1/channel/operators/${id}/fees`, body)
  },
  channelRefundGuarantee(id: string, reason: string) {
    return call<{ ok: boolean }>('POST', `/admin/v1/channel/operators/${id}/guarantee/refund`, { reason })
  },
  channelSettlements(status?: number) {
    return call<{ items: ChannelSettlementRow[] }>(
      'GET',
      `/admin/v1/channel/settlements${status != null ? `?status=${status}` : ''}`,
    )
  },
  channelGenerateSettlement(operatorId: string, month?: string) {
    return call<{ settlement_id: string }>('POST', '/admin/v1/channel/settlements/generate', {
      operator_id: operatorId,
      month,
    })
  },
  channelReviewSettlement(id: string) {
    return call<{ ok: boolean }>('POST', `/admin/v1/channel/settlements/${id}/review`)
  },
  channelRejectSettlement(id: string, reason: string) {
    return call<{ ok: boolean }>('POST', `/admin/v1/channel/settlements/${id}/reject`, { reason })
  },
  channelPaySettlement(id: string, voucherRef: string) {
    return call<{ ok: boolean }>('POST', `/admin/v1/channel/settlements/${id}/pay`, { voucher_ref: voucherRef })
  },
}
