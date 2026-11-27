import { call } from './http'

export interface AdminCert {
  id: string
  user_id: string
  cert_type: number
  status: number
  reject_reason?: string
  material_file_ids?: string[]
  extra?: Record<string, string>
  submitted_at: string
}

export interface RealnameDetail {
  cert_id: string
  user_id: string
  real_name: string
  id_card_no: string
  material_file_ids?: string[]
  status: number
  submitted_at: string
  extra?: Record<string, string>
}

export const verifyApi = {
  pendingCerts(reviewerType = 1) {
    return call<{ items: AdminCert[] }>('GET', `/admin/v1/certs/pending?reviewer_type=${reviewerType}&limit=100`)
  },
  adminCerts(certType = 0, status = -1) {
    return call<{ items: AdminCert[] }>('GET', `/admin/v1/certs?type=${certType}&status=${status}&limit=200`)
  },
  reviewCert(id: string, pass: boolean, reason: string) {
    return call<{ reviewed: boolean }>('POST', `/admin/v1/certs/${id}/review`, { pass, reason })
  },
  realnameDetail(certId: string) {
    return call<RealnameDetail>('GET', `/admin/v1/certs/${certId}/realname`)
  },
}
