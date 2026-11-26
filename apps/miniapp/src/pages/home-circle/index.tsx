import { fontClass } from '../../services/font'
import { View } from '@tarojs/components'
import Taro from '@tarojs/taro'
import CircleChannel from '../../components/CircleChannel'
import NavBar from '../../components/NavBar'

// 圈子 Tab：推荐 / 推人 / 推活动会议 + 我的圈子。
export default function HomeCircle() {
  return (
    <>
      <NavBar title="圈子" actions={[{ label: '＋ 创建', onClick: () => Taro.navigateTo({ url: '/pages/circle/create' }) }]} />
      <View className={`page ${fontClass()}`}>
        <CircleChannel />
      </View>
    </>
  )
}
