import { getToken } from '../auth'
import { ApiError, call, type Envelope } from './http'

export const mediaApi = {
  async uploadAdminMedia(file: File) {
    const form = new FormData()
    form.append('file', file)
    const headers: Record<string, string> = {}
    const token = getToken()
    if (token) headers['X-Admin-Token'] = token
    const res = await fetch('/api/admin/v1/media/upload', { method: 'POST', headers, body: form })
    const env = (await res.json()) as Envelope<{ file_id: string }>
    if (env.code !== 0) throw new ApiError(env.code, env.message || '上传失败')
    return env.data?.file_id ?? ''
  },
  adminMediaURL(id: string) {
    return call<{ url: string }>('GET', `/admin/v1/media/${id}`)
  },
  async adminMediaObjectURL(id: string) {
    const meta = await call<{ url: string }>('GET', `/admin/v1/media/${id}`)
    if (!meta.url.startsWith('/api/')) return meta.url
    const headers: Record<string, string> = {}
    const token = getToken()
    if (token) headers['X-Admin-Token'] = token
    const res = await fetch(meta.url, { headers })
    if (!res.ok) throw new ApiError(9, '加载材料失败')
    return URL.createObjectURL(await res.blob())
  },
}
