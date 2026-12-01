import Taro from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import NavBar from './NavBar'
import { fontClass } from '../services/font'

// 未登录静态页：不自动跳转，提供登录入口和“先逛逛”。
export default function LoginGate({ title, description }: { title: string; description: string }) {
  return (
    <>
      <NavBar title={title} />
      <View className={`page ${fontClass()}`}>
        <View className="detail-block" style={{ marginTop: '80px' }}>
          <Text className="detail-block__title">{title}需要登录</Text>
          <Text className="detail-block__body">{description}</Text>
          <Button
            className="btn-primary"
            style={{ marginTop: '28px' }}
            onClick={() => Taro.navigateTo({ url: '/pages/auth/enter' })}
          >
            登录 / 注册
          </Button>
          <Button
            className="btn-secondary"
            style={{ marginTop: '16px' }}
            onClick={() => Taro.switchTab({ url: '/pages/discover/index' }).catch(() => undefined)}
          >
            先逛逛广场
          </Button>
        </View>
      </View>
    </>
  )
}
