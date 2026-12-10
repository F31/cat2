import { fontClass } from '../../services/font'
import { View } from '@tarojs/components'
import Taro from '@tarojs/taro'
import { useEffect } from 'react'
import { requireOnboarded } from '../../services/onboardGate'
import CircleChannel from '../../components/CircleChannel'
import NavBar from '../../components/NavBar'
import LoginGate from '../../components/LoginGate'
import { useAuthGate } from '../../hooks/useAuthGate'

// 圈子 Tab：推荐 / 推人 / 推活动会议 + 我的圈子。
export default function HomeCircle() {
  const authed = useAuthGate()
  useEffect(() => {
    if (authed) void requireOnboarded()
  }, [authed])
  if (!authed) {
    return <LoginGate title="圈子" description="登录后查看圈子广场、成员、动态与需求。" />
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
