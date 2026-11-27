import { call } from './http'

export interface FeedbackItem {
  id: string
  user_id: string
  category: string
  content: string
  contact?: string
  image_file_ids?: string[]
  status: number
  reply?: string
  created_at: string
  updated_at: string
}

export const feedbackApi = {
  feedback(params?: { status?: string; category?: string; limit?: number }) {
    const q = new URLSearchParams()
    if (params?.status) q.set('status', params.status)
    if (params?.category) q.set('category', params.category)
    if (params?.limit) q.set('limit', String(params.limit))
    const qs = q.toString()
    return call<{ items: FeedbackItem[] }>('GET', `/admin/v1/feedback${qs ? `?${qs}` : ''}`)
  },
  createFeedback(body: {
    user_id: string
    category: string
    content: string
    contact?: string
    status: number
    reply?: string
    image_file_ids?: string[]
  }) {
    return call<FeedbackItem>('POST', '/admin/v1/feedback', body)
  },
  updateFeedback(
    id: string,
    body: {
      status: number
      reply: string
      category?: string
      content?: string
      contact?: string
      image_file_ids?: string[]
    },
  ) {
    return call<{ saved: boolean }>('PUT', `/admin/v1/feedback/${id}`, body)
  },
}
