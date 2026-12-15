import Taro from '@tarojs/taro'
import { api } from './request'

// 身份门槛：入驻核验（个人/组织）先于实名；用于内容详情、消息、圈子等入口。
export async function onboardedState(): Promise<boolean | null> {
  try {
    const o = await api.myOnboarding()
    return Boolean(o && o.id && o.id !== '0' && o.status === 1)
  } catch {
    // 查询失败返回 null：调用方必须按「未确认入驻」处理，不得默认已入驻
    return null
  }
}

export async function isOnboarded(): Promise<boolean> {
  return (await onboardedState()) === true
}

/** 未入驻时弹窗引导，返回是否已入驻 */
export async function requireOnboarded(): Promise<boolean> {
  if (await isOnboarded()) return true
  const r = await Taro.showModal({
    title: '请先完成入驻',
    content: '查看完整内容、使用消息与圈子前，需要先完成入驻（个人 或 企业/机构）。',
    confirmText: '去入驻',
    cancelText: '稍后',
  })
  if (r.confirm) void Taro.navigateTo({ url: '/pages/onboarding/index' })
  return false
}

/** 是否已实名（type=1 且通过） */
export async function isRealnamed(): Promise<boolean> {
  try {
    const res = await api.myCerts()
    return (res.items ?? []).some((c) => c.cert_type === 1 && c.status === 1)
  } catch {
    return true
  }
}

/** 是否已提交实名、等待审核（资质核验中） */
export async function isRealnamePending(): Promise<boolean> {
  try {
    const res = await api.myCerts()
    return (res.items ?? []).some((c) => c.cert_type === 1 && c.status === 0)
  } catch {
    return false
  }
}

/**
 * 写操作门槛（V2.6）：已入驻 + 已实名，两个条件并列、只补第一个。
 * 三种拦截文案不能混用：未入驻 / 已入驻未实名 / 资质核验中（不给按钮）。
 */
export async function requireActionReady(action: string): Promise<boolean> {
  if (!(await isOnboarded())) {
    const r = await Taro.showModal({
      title: '请先完成入驻',
      content: `完成入驻后即可${action}。`,
      confirmText: '去入驻',
      cancelText: '稍后',
    })
    if (r.confirm) void Taro.navigateTo({ url: '/pages/onboarding/index' })
    return false
  }
  if (await isRealnamed()) return true
  if (await isRealnamePending()) {
    await Taro.showModal({
      title: '资质核验中',
      content: '资质核验中，通过后即可使用。',
      showCancel: false,
      confirmText: '知道了',
    })
    return false
  }
  const r = await Taro.showModal({
    title: '请先完成实名认证',
    content: `完成实名后即可${action}。`,
    confirmText: '去实名',
    cancelText: '稍后',
  })
  if (r.confirm) void Taro.navigateTo({ url: '/pages/verify/person' })
  return false
}

/** 兼容旧调用：发布内容 */
export async function requirePublishReady(): Promise<boolean> {
  return requireActionReady('发布内容')
}
/** 后端“关注/收藏需先入驻”错误码（90003）。 */
export function isOnboardRequiredError(e: unknown): boolean {
  const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
  return code === 90003
}

/** 统一提示“请先完成身份核验”，并提供去入驻入口。 */
export async function promptOnboardRequired(): Promise<void> {
  const r = await Taro.showModal({
    title: '请先完成入驻',
    content: '完成入驻后即可关注、收藏并查看完整名片。',
    confirmText: '去入驻',
    cancelText: '稍后',
  })
  if (r.confirm) void Taro.navigateTo({ url: '/pages/onboarding/index' })
}