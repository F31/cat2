import type { adminComponents } from '@catcube/api-client'
import { call } from './http'

type Schemas = adminComponents['schemas']
type Req<K extends keyof Schemas, F extends keyof Schemas[K]> = Required<Pick<Schemas[K], F>>

export type ReviewTask = Req<
  'ReviewTask',
  'id' | 'source' | 'subject_type' | 'subject_id' | 'risk_level' | 'status' | 'sla_overdue'
> & { reason?: string; subject_title?: string }

export interface ReviewDetail {
  task: ReviewTask
  text?: string
  image_file_ids?: string[]
  owner_id?: string
}

export type ReviewMetrics = Req<'SLAMetric', 'pending' | 'overdue' | 'avg_review_seconds'>

export interface ReviewSuggestion {
  available: boolean
  category?: string
  risk?: number
  summary?: string
}

export const reviewsApi = {
  reviewTasks(page = 1, pageSize = 20, filters: { source?: number; risk?: number; overdue?: boolean } = {}) {
    const qs = new URLSearchParams()
    qs.set('limit', String(pageSize))
    qs.set('offset', String((page - 1) * pageSize))
    if (filters.source) qs.set('source', String(filters.source))
    if (filters.risk) qs.set('risk', String(filters.risk))
    if (filters.overdue) qs.set('overdue', '1')
    return call<{ items: ReviewTask[]; total?: number }>('GET', `/admin/v1/review-tasks?${qs.toString()}`)
  },
  reviewTaskDetail(id: string) {
    return call<ReviewDetail>('GET', `/admin/v1/review-tasks/${id}`)
  },
  batchResolveReviews(ids: string[], confirmed: boolean, reason: string) {
    return call<{ items: Array<{ id: string; ok: boolean; error?: string }>; succeeded: number; failed: number }>(
      'POST',
      '/admin/v1/review-tasks/batch-resolve',
      { ids, confirmed, reason },
    )
  },
  resolveReview(id: string, confirmed: boolean, reason: string) {
    return call<unknown>('POST', `/admin/v1/review-tasks/${id}/resolve`, { confirmed, reason })
  },
  reviewMetrics() {
    return call<ReviewMetrics>('GET', '/admin/v1/review-metrics')
  },
  reviewSuggestion(id: string) {
    return call<ReviewSuggestion>('GET', `/admin/v1/review-tasks/${id}/suggestion`)
  },
}
