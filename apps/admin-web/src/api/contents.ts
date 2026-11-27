import type { adminComponents } from '@catcube/api-client'
import { call } from './http'

type Schemas = adminComponents['schemas']
type Req<K extends keyof Schemas, F extends keyof Schemas[K]> = Required<Pick<Schemas[K], F>>

export type AdminContent = Req<'ContentItem', 'id' | 'kind' | 'title' | 'status'> & {
  pending_action?: string
  reject_reason?: string
  created_at?: string
  owner_ref?: { type: string; id: string }
  owner_name?: string
  owner_phone?: string
  region_code?: string
}

export const contentsApi = {
  contents(params: { kind?: string; status?: number; trashed?: boolean; page?: number; pageSize?: number } = {}) {
    const qs = new URLSearchParams()
    if (params.kind) qs.set('kind', params.kind)
    if (params.status !== undefined) qs.set('status', String(params.status))
    if (params.trashed) qs.set('trashed', '1')
    const size = params.pageSize ?? 100
    qs.set('limit', String(size))
    qs.set('offset', String(((params.page ?? 1) - 1) * size))
    return call<{ items: AdminContent[]; total?: number }>('GET', `/admin/v1/contents?${qs.toString()}`)
  },
  contentDetail(id: string) {
    return call<AdminContent & { fields?: Record<string, unknown> }>('GET', `/admin/v1/contents/${id}`)
  },
  contentPrevious(id: string) {
    return call<{ title?: string; summary?: string; region_code?: string; fields?: Record<string, unknown> } | null>(
      'GET',
      `/admin/v1/contents/${id}/previous`,
    )
  },
  contentSignups(id: string) {
    return call<{ items: Array<{ user_id: string; nickname?: string; signed_up_at: string }> }>(
      'GET',
      `/admin/v1/contents/${id}/signups`,
    )
  },
  batchContents(ids: string[], action: 'review' | 'takedown' | 'trash', approve = false, reason = '') {
    return call<{ items: Array<{ id: string; ok: boolean; error?: string }>; succeeded: number; failed: number }>(
      'POST',
      '/admin/v1/contents/batch',
      { ids, action, approve, reason },
    )
  },
  reviewContent(id: string, approve: boolean, reason: string) {
    return call<AdminContent>('POST', `/admin/v1/contents/${id}/review`, { approve, reason })
  },
  takedownContent(id: string, reason: string) {
    return call<{ id: string }>('POST', `/admin/v1/contents/${id}/takedown`, { reason })
  },
  restoreContent(id: string, reason: string) {
    return call<AdminContent>('POST', `/admin/v1/contents/${id}/restore`, { reason })
  },
  requestRestore(id: string) {
    return call<AdminContent>('POST', `/admin/v1/contents/${id}/restore/request`, {})
  },
  rejectRestore(id: string) {
    return call<AdminContent>('POST', `/admin/v1/contents/${id}/restore/reject`, {})
  },
  deleteContent(id: string) {
    return call<{ id: string }>('DELETE', `/admin/v1/contents/${id}`)
  },
  purgeContent(id: string) {
    return call<{ id: string }>('DELETE', `/admin/v1/contents/${id}/purge`)
  },
  undeleteContent(id: string) {
    return call<{ id: string }>('POST', `/admin/v1/contents/${id}/undelete`, {})
  },
}
