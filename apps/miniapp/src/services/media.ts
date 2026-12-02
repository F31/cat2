import { api, BASE_URL } from './request'

// 图片访问地址解析：<Image> 不能自定义请求头，所以先换短时签名 URL（约 10 分钟）再加载。
// 同一 file_id 在有效期内复用，避免列表滚动时反复请求。
const cache = new Map<string, { url: string; exp: number }>()
const pending = new Map<string, Promise<string>>()

const absolute = (url: string): string => (url.startsWith('http') ? url : `${BASE_URL}${url}`)

function remember(id: string, res: { url: string; expires_in: number }): string {
  const url = absolute(res.url)
  const ttl = Math.max(60, (res.expires_in || 600) - 60)
  cache.set(id, { url, exp: Date.now() + ttl * 1000 })
  return url
}

export async function mediaURL(id: string): Promise<string> {
  const now = Date.now()
  const hit = cache.get(id)
  if (hit && hit.exp > now) return hit.url
  const inFlight = pending.get(id)
  if (inFlight) return inFlight
  const p = api
    .mediaURL(id)
    .then((res) => remember(id, res))
    .finally(() => pending.delete(id))
  pending.set(id, p)
  return p
}

/**
 * 批量解析；单个失败返回 undefined，不阻塞整块渲染。
 * 未命中缓存的 id 合并成一次 POST /media/urls（详情 6 张图原本是 6 次往返）。
 */
export async function mediaURLs(ids: string[]): Promise<Array<string | undefined>> {
  const now = Date.now()
  const out: Array<string | undefined> = new Array(ids.length)
  const missing = new Set<string>()
  ids.forEach((id, i) => {
    const hit = cache.get(id)
    if (hit && hit.exp > now) out[i] = hit.url
    else missing.add(id)
  })
  const pendingIDs = [...missing]
  if (pendingIDs.length === 0) return out
  try {
    const res = await api.mediaURLs(pendingIDs)
    const got = new Map<string, string>()
    for (const item of res.items ?? []) {
      got.set(item.file_id, remember(item.file_id, item))
    }
    ids.forEach((id, i) => {
      if (out[i] === undefined) {
        const u = got.get(id)
        if (u) out[i] = u
      }
    })
  } catch {
    // 批量失败退回逐张：可用性优先于往返次数
    return Promise.all(ids.map((id) => mediaURL(id).catch(() => undefined)))
  }
  return out
}
