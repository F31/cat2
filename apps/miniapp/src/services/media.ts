import { api, BASE_URL } from './request'

// 图片访问地址解析：<Image> 不能自定义请求头，所以先换短时签名 URL（10 分钟）再加载。
// 同一 file_id 在有效期内复用，避免列表滚动时反复请求。
const cache = new Map<string, { url: string; exp: number }>()
const pending = new Map<string, Promise<string>>()

export async function mediaURL(id: string): Promise<string> {
  const now = Date.now()
  const hit = cache.get(id)
  if (hit && hit.exp > now) return hit.url
  const inFlight = pending.get(id)
  if (inFlight) return inFlight
  const p = api.mediaURL(id).then((res) => {
    const url = res.url.startsWith('http') ? res.url : `${BASE_URL}${res.url}`
    const ttl = Math.max(60, (res.expires_in || 600) - 60)
    cache.set(id, { url, exp: Date.now() + ttl * 1000 })
    return url
  }).finally(() => pending.delete(id))
  pending.set(id, p)
  return p
}

/** 批量解析；单个失败返回 undefined，不阻塞整块渲染。 */
export async function mediaURLs(ids: string[]): Promise<Array<string | undefined>> {
  return Promise.all(ids.map((id) => mediaURL(id).catch(() => undefined)))
}
