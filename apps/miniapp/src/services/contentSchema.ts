import type { ContentKindSchema } from '@catcube/api-client'
import { api } from './request'

let cache: Record<string, ContentKindSchema> | null = null
let pending: Promise<Record<string, ContentKindSchema>> | null = null

export function getCachedContentSchemas(): Record<string, ContentKindSchema> {
  return cache ?? {}
}

// 内容 schema 是跨页面共享的只读元数据：同一时间只发一次请求，成功后进程内复用，
// 失败则清空 pending 以便调用方重试。发布、详情、我的发布都通过这里取 schema。
export function fetchContentSchemas(force = false): Promise<Record<string, ContentKindSchema>> {
  if (!force && cache) return Promise.resolve(cache)
  if (!force && pending) return pending
  const request = api
    .contentKinds()
    .then((res) => {
      const next = Object.fromEntries(res.items.map((it) => [it.kind, it]))
      cache = next
      pending = null
      return next
    })
    .catch((err) => {
      pending = null
      throw err
    })
  pending = request
  return request
}

export function resetContentSchemas(): void {
  cache = null
  pending = null
}
