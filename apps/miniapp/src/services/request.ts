import Taro from '@tarojs/taro'
import { createClient } from '@catcube/api-client'
import { clearTokens, getToken } from '../utils/token'

declare const process: { env: { NODE_ENV?: string; TARO_APP_API_BASE?: string } }

// 后端 MP 网关：默认开发直连本机、生产走 bjmpf.com；
// 可用构建环境变量 TARO_APP_API_BASE 覆盖（切换域名/预发环境无需改代码）。
const DEFAULT_BASE_URL =
  process.env.NODE_ENV === 'development'
    ? 'http://127.0.0.1:18090/api/mp/v1'
    : 'https://bjmpf.com/api/mp/v1'

// 注意：小程序运行时没有全局 process，未替换的 process.env.* 会在模块初始化时报错，
// 因此必须用 typeof 保护后再读取构建变量。
const ENV_BASE_URL =
  typeof process !== 'undefined' && process.env ? process.env.TARO_APP_API_BASE : undefined

export const BASE_URL = (ENV_BASE_URL || DEFAULT_BASE_URL).replace(/\/+$/, '')

interface FetchInit {
  method?: string
  headers?: Record<string, string>
  body?: string
}

// 令牌被服务端判定无效时的恢复钩子（由 app 入口注册：静默重新登录）。
// 没有它时，一次 401 会清掉本地令牌，但没有任何页面负责补登录，
// 用户就会卡在"未登录"（详情页显示去登录、我的页空白）直到手动切换页面。
let onUnauthorized: (() => void) | null = null

export function setUnauthorizedHandler(fn: (() => void) | null): void {
  onUnauthorized = fn
}

// fetch 适配器：小程序无 fetch，桥接 Taro.request。
async function taroFetch(input: string, init?: FetchInit): Promise<{ json: () => Promise<unknown> }> {
  const res = await Taro.request({
    url: input,
    method: (init?.method ?? 'GET') as never,
    header: init?.headers,
    data: init?.body ? JSON.parse(init.body) : undefined,
  })
  // 令牌失效（如服务端轮换签名密钥/会话被吊销）：清掉本地令牌，并通知入口补一次静默登录
  const data = res.data as { code?: number } | undefined
  if (res.statusCode === 401 || data?.code === 2) {
    const had = getToken()
    clearTokens()
    if (had) onUnauthorized?.()
  }
  return { json: async () => res.data }
}

export const api = createClient({
  baseUrl: BASE_URL,
  getToken,
  fetchImpl: taroFetch as unknown as typeof fetch,
})


// 小程序统一图片上传：走服务端 multipart 落库（未配置 OSS 时也可用）。
export async function uploadMedia(filePath: string): Promise<string> {
  const token = getToken()
  const res = await Taro.uploadFile({
    url: `${BASE_URL}/media/upload`,
    filePath,
    name: 'file',
    header: token ? { Authorization: `Bearer ${token}` } : {},
  })
  const env = JSON.parse(res.data) as { code: number; message: string; data?: { file_id: string } }
  if (env.code !== 0 || !env.data?.file_id) throw new Error(env.message || '上传失败')
  return env.data.file_id
}
