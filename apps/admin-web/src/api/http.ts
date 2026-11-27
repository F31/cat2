import { getToken, clearToken } from '../auth'

export interface Envelope<T> {
  code: number
  message: string
  request_id: string
  data?: T | null
}

export class ApiError extends Error {
  constructor(
    public code: number,
    message: string,
  ) {
    super(message)
  }
}

export async function call<T>(
  method: string,
  path: string,
  body?: unknown,
  extra?: Record<string, string>,
  signal?: AbortSignal,
): Promise<T> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json', ...extra }
  const token = getToken()
  // 后台经 Nginx Basic Auth 时 Authorization 被占用，令牌走独立头；后端兼容两者。
  if (token) headers['X-Admin-Token'] = token
  const res = await fetch('/api' + path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    signal,
  })
  const env = (await res.json()) as Envelope<T>
  if (env.code !== 0) {
    // 登录态失效：任何后台接口返回 401 / code=2，直接回登录页，避免只弹错误。
    if ((res.status === 401 || env.code === 2) && !path.startsWith('/auth/password')) {
      clearToken()
      if (window.location.pathname !== '/login') {
        window.location.replace('/login')
      }
    }
    throw new ApiError(env.code, env.message)
  }
  return env.data as T
}
