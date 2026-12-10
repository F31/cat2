import { useEffect, useState } from 'react'
import Taro, { useRouter } from '@tarojs/taro'
import { requireOnboarded } from '../../services/onboardGate'
import { View } from '@tarojs/components'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'
import { fontClass } from '../../services/font'

// 圈子邀请码/小程序码入口：兼容 pages/circle/index?scene=c%3Dxxx 与 ?code=xxx。
// 加入后直接进入圈子详情；旧入口不再白屏。
export default function CircleEntry() {
  const router = useRouter()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  useEffect(() => {
    void (async () => {
      const rawScene = decodeURIComponent(router.params.scene ?? '')
      const rawCode = router.params.code ?? ''
      const code = rawCode || rawScene.replace(/^c=/, '') || rawScene
      if (!code) {
        setLoading(false)
        void Taro.switchTab({ url: '/pages/home-circle/index' }).catch(() => undefined)
        return
      }
      try {
        await ensureLogin()
        const c = await api.joinCircle(code)
        await Taro.redirectTo({ url: `/pages/circle/detail?id=${c.id}` })
      } catch {
        setLoading(false)
        setError(true)
      }
    })()
  }, [])

  return (
    <View className={`page ${fontClass()}`}>
      <StateView loading={loading} error={error} errorText="邀请已失效，请让圈主重新发送" onRetry={() => Taro.switchTab({ url: '/pages/home-circle/index' })}>
        <View />
      </StateView>
    </View>
  )
}
