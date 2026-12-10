import Taro from '@tarojs/taro'
import { api } from './request'

// 身份门槛：入驻核验（个人/组织）先于实名；用于内容详情、消息、圈子等入口。
export async function isOnboarded(): Promise<boolean> {
  try {
    const o = await api.myOnboarding()
    return Boolean(o && o.id && o.status === 1)
  } catch {
    return true // 查询失败不阻断用户
  }
}

/** 未入驻时弹窗引导，返回是否已入驻 */
export async function requireOnboarded(): Promise<boolean> {
  if (await isOnboarded()) return true
  const r = await Taro.showModal({
    title: '请先完成身份核验',
    content: '查看完整内容、使用消息与圈子前，需要先确认你的身份（个人 或 企业/机构）。',
    confirmText: '去核验',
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

/** 发布等内容动作：先入驻、再实名；未通过时给浮窗引导，返回是否可继续 */
export async function requirePublishReady(): Promise<boolean> {
  if (!(await isOnboarded())) {
    const r = await Taro.showModal({
      title: '请先完成身份核验',
      content: '发布内容前，需要先确认你的身份（个人 或 企业/机构）。',
      confirmText: '去核验',
      cancelText: '稍后',
    })
    if (r.confirm) void Taro.navigateTo({ url: '/pages/onboarding/index' })
    return false
  }
  if (await isRealnamed()) return true
  const r = await Taro.showModal({
    title: '请先完成实名认证',
    content: '发布内容需要先完成实名认证，认证后即可正常发布并参与互动。',
    confirmText: '去认证',
    cancelText: '稍后',
  })
  if (r.confirm) void Taro.navigateTo({ url: '/pages/verify/person' })
  return false
}
