import { useEffect } from 'react'
import Taro from '@tarojs/taro'
import { View } from '@tarojs/components'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'

// 我的名片预览：统一复用名片详情页，避免“我看到的/别人分享看到的”样式与内容不一致。
export default function MyCardPreview() {
  useEffect(() => {
    void (async () => {
      try {
        await ensureLogin()
        const c = await api.getMyCard()
        if (c.identity_type !== 1 && c.identity_type !== 2) {
          await Taro.redirectTo({ url: '/pages/onboarding/index' })
          return
        }
        const typ = c.identity_type === 2 ? 'org' : 'user'
        await Taro.redirectTo({ url: `/pages/card/index?ref=${encodeURIComponent(`${typ}:${c.user_id}`)}` })
      } catch {
        await Taro.redirectTo({ url: '/pages/mine/index' }).catch(() => undefined)
      }
    })()
  }, [])
  return <View />
}
