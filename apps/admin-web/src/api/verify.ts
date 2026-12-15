import { call } from './http'

export interface AdminCert {
  id: string
  user_id: string
  cert_type: number
  target_org_id?: string
  target_org_name?: string
  applicant_name?: string
  anchor_org_name?: string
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

export interface AdminAffiliation {
  id: string
  user_id: string
  user_name?: string
  org_id: string
  org_name?: string
  role?: string
  status: number
  reject_reason?: string
  created_at?: string
  proof_file_ids?: string[]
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
  revokeCert(id: string, reason: string) {
    return call<{ revoked: boolean }>('POST', `/admin/v1/certs/${id}/revoke`, { reason })
  },
  realnameDetail(certId: string) {
    return call<RealnameDetail>('GET', `/admin/v1/certs/${certId}/realname`)
  },
  pendingAffiliations(limit = 100) {
    return call<{ items: AdminAffiliation[] }>('GET', `/admin/v1/affiliations/pending?limit=${limit}`)
  },
  resolveAffiliation(id: string, pass: boolean, reason = '') {
    return call<{ resolved: boolean }>('POST', `/admin/v1/affiliations/${id}/resolve`, { pass, reason })
  },
}
