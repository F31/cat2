import Taro from '@tarojs/taro'
import { api } from './request'
import { ensureLogin } from './auth'
import { onboardedState } from './onboardGate'

/**
 * 打开名片编辑前的统一入口校验：
 * 未入驻（或未选择身份）时直接进入入驻页，避免先打开编辑页再异步重定向造成闪现。
 */
export async function openCardEditor(mode: 'edit' | 'mine' = 'edit'): Promise<void> {
  try {
    await ensureLogin()
    if ((await onboardedState()) !== true) {
      await Taro.redirectTo({ url: '/pages/onboarding/index' })
      return
    }
    const card = await api.getMyCard()
    if (card.identity_type !== 1 && card.identity_type !== 2) {
      await Taro.redirectTo({ url: '/pages/onboarding/index' })
      return
    }
    const url = card.identity_type === 2
      ? '/pages/card/org'
      : mode === 'mine'
        ? '/pages/card/mine'
        : '/pages/card/edit'
    await Taro.navigateTo({ url })
  } catch {
    // 查询失败同样不进编辑页，按未入驻引导
    await Taro.redirectTo({ url: '/pages/onboarding/index' }).catch(() => undefined)
  }
}
