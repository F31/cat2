import { call } from './http'

export interface NoticeTemplate {
  code: string
  module: string
  title_tpl: string
  content_tpl: string
  channels: string[]
  merge_rule?: string
  closeable: boolean
}

export const noticesApi = {
  noticeTemplates() {
    return call<{ items: NoticeTemplate[] }>('GET', '/admin/v1/notice-templates')
  },
  updateNoticeTemplate(
    code: string,
    body: { title_tpl: string; content_tpl: string; channels: string[]; closeable: boolean },
  ) {
    return call<{ saved: boolean }>('PUT', `/admin/v1/notice-templates/${encodeURIComponent(code)}`, body)
  },
}
