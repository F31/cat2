import Taro from '@tarojs/taro'
import type { Tokens } from '@catcube/api-client'

const KEY = 'catcube.tokens'
const LOGOUT_KEY = 'catcube.logged_out'

export function getTokens(): Tokens | null {
  const t = Taro.getStorageSync<Tokens | ''>(KEY)
  return t && t.access_token ? t : null
}

export function getToken(): string | null {
  return getTokens()?.access_token ?? null
}

export function setTokens(t: Tokens): void {
  Taro.setStorageSync(KEY, t)
}

export function clearTokens(): void {
  Taro.removeStorageSync(KEY)
}

// 显式退出登录标记：阻止 ensureLogin 再次静默登录；用户主动登录后清除。
export function markLoggedOut(): void {
  Taro.setStorageSync(LOGOUT_KEY, '1')
}

export function isLoggedOut(): boolean {
  return Taro.getStorageSync(LOGOUT_KEY) === '1'
}

export function clearLoggedOut(): void {
  Taro.removeStorageSync(LOGOUT_KEY)
}
