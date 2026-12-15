import Taro from '@tarojs/taro'
import { api, BASE_URL } from './request'
import { CONSENT_VERSION, getAgreed, setAgreed } from '../utils/agreement'
import { getToken, isLoggedOut, setTokens, clearLoggedOut } from '../utils/token'

let inflight: Promise<string> | null = null

// ensureLogin 登录注册一体化：已登录复用；未登录且已勾选协议则静默微信登录；
// 未勾选协议 → 跳登录引导页（协议勾选/注册弹窗/身份选择），由用户确认后登录。
export async function ensureLogin(): Promise<string> {
  const token = getToken()
  if (token) return token
  // 用户主动退出后，不再自动静默登录；需在登录页主动确认。
  if (isLoggedOut()) {
    redirectConsent()
    throw new Error('NEED_LOGIN')
  }
  if (!getAgreed()) {
    redirectConsent()
    throw new Error('NEED_CONSENT')
  }
  if (inflight) return inflight
  inflight = silentLogin()
  try {
    return await inflight
  } finally {
    inflight = null
  }
}

// silentLogin 静默登录（已同意协议的老用户无感续期/换机登录）。
export async function silentLogin(): Promise<string> {
  const { code } = await Taro.login()
  const res = await api.wechatLogin(code)
  setTokens(res.tokens)
  await recordConsent().catch(() => undefined)
  return res.tokens.access_token
}

// recordConsent 服务端留痕（协议版本 + 时间 + IP/UA），失败不阻断静默登录。
async function recordConsent(): Promise<void> {
  const token = getToken()
  if (!token) return
  const res = await Taro.request({
    url: `${BASE_URL}/consents`,
    method: 'POST',
    header: { Authorization: `Bearer ${token}` },
    data: { terms_version: CONSENT_VERSION, privacy_version: CONSENT_VERSION, agreed: true },
  })
  const body = res.data as { code?: number; message?: string }
  if (body.code !== 0) throw new Error(body.message || '协议留痕失败')
}

let redirecting = false

function redirectConsent(): void {
  const pages = Taro.getCurrentPages()
  const top = pages[pages.length - 1]
  if (top && top.route === 'pages/auth/enter') return
  if (redirecting) return
  redirecting = true
  Taro.navigateTo({ url: '/pages/auth/enter', complete: () => (redirecting = false) })
}

// consentLogin 引导页确认后的登录：勾选协议 + 携带注册身份（仅新用户生效）；返回是否新注册。
export async function consentLogin(identityType: 0 | 1 | 2, phoneCode?: string): Promise<boolean> {
  const { code } = await Taro.login()
  const res = await api.wechatLogin(code, phoneCode, undefined, identityType)
  setTokens(res.tokens)
  clearLoggedOut()
  // 留痕失败不应把“已成功登录”判成失败（否则会误报手机号验证失败）
  await recordConsent().catch(() => undefined)
  setAgreed()
  return Boolean(res.new)
}

// sendSMSLoginCode 短信验证码注册通道：发送验证码（60s 内重复请求由服务端拒绝）。
export async function sendSMSLoginCode(phone: string): Promise<void> {
  await api.smsCode(phone)
}

// smsConsentLogin 短信验证码注册/登录：与微信一键同号归并为同一账号；返回是否新注册。
export async function smsConsentLogin(phone: string, code: string, identityType: 0 | 1 | 2): Promise<boolean> {
  const res = await api.smsLogin(phone, code, undefined, identityType)
  setTokens(res.tokens)
  clearLoggedOut()
  await recordConsent().catch(() => undefined)
  setAgreed()
  return Boolean(res.new)
}
