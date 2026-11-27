import { call } from './http'

export interface DictSubjectType {
  code: string
  name: string
  can_publish: boolean
  home_visible: boolean
  sort: number
  enabled: boolean
}

export interface DictOption {
  dimension: string
  code: string
  label: string
  parent_code?: string
  sort: number
  enabled: boolean
}

export const dictApi = {
  dictSubjectTypes() {
    return call<DictSubjectType[]>('GET', '/mp/v1/dict/subject-types')
  },
  dictOptions(dimension: string) {
    return call<DictOption[]>('GET', `/mp/v1/dict/options?dimension=${encodeURIComponent(dimension)}`)
  },
  updateDictOption(code: string, body: { label: string; sort: number; enabled: boolean }) {
    return call<{ saved: boolean }>('PUT', `/admin/v1/dict/options/${encodeURIComponent(code)}`, body)
  },
}
