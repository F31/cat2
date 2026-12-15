import { fontClass } from '../../services/font'
import { View } from '@tarojs/components'
import Taro from '@tarojs/taro'
import CircleChannel from '../../components/CircleChannel'
import NavBar from '../../components/NavBar'
import LoginGate from '../../components/LoginGate'
import OnboardGateView from '../../components/OnboardGateView'
import { useAuthGate } from '../../hooks/useAuthGate'
import { useOnboardGate } from '../../hooks/useOnboardGate'

// 圈子 Tab：推荐 / 推荐活动约会 + 我的圈子。
// 未入驻时不渲染圈子内容；提示框关闭后也会离开本页，不能继续操作。
export default function HomeCircle() {
  const authed = useAuthGate()
  const { state, recheck } = useOnboardGate(authed, '圈子')
  if (!authed) {
    return <LoginGate title="圈子" description="登录后查看圈子广场、成员、动态与需求。" />
  }
  if (state !== 'ok') {
    return (
      <>
        <NavBar title="圈子" />
        <View className={`page ${fontClass()}`}>
          <OnboardGateView state={state} onRetry={recheck} />
        </View>
      </>
    )
  }
  return (
    <>
      <NavBar title="圈子" actions={[{ label: '＋ 创建', onClick: () => Taro.navigateTo({ url: '/pages/circle/create' }) }]} />
      <View className={`page ${fontClass()}`}>
        <CircleChannel />
      </View>
    </>
  )
}
