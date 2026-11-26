import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import { clearTokens, getToken, isLoggedOut, markLoggedOut } from '../../utils/token'
import { api } from '../../services/request'

// 设置：编辑资料、使用须知、隐私协议、退出登录、注销账户。
export default function Settings() {
  const [loggedIn, setLoggedIn] = useState(false)
  const [deactivating, setDeactivating] = useState(false)

  useDidShow(() => {
    setLoggedIn(Boolean(getToken()) && !isLoggedOut())
  })

  const logout = async () => {
    const r = await Taro.showModal({ title: '退出登录', content: '退出后仍可浏览公开内容，发布和互动需重新登录。' })
    if (!r.confirm) return
    markLoggedOut()
    clearTokens()
    setLoggedIn(false)
    try {
      await Taro.switchTab({ url: '/pages/discover/index' })
    } catch {
      await Taro.reLaunch({ url: '/pages/discover/index' })
    }
  }

  const deactivate = async () => {
    const r = await Taro.showModal({
      title: '注销账户',
      content: '注销后账号将匿名化，发布内容/名片/互动记录不可恢复，且无法使用同一微信重新注册。确定注销吗？',
      confirmText: '确认注销',
      confirmColor: '#e54d42',
    })
    if (!r.confirm) return
    setDeactivating(true)
    try {
      await api.deactivate()
      markLoggedOut()
      clearTokens()
      setLoggedIn(false)
      Taro.showToast({ title: '账户已注销', icon: 'success' })
      setTimeout(() => {
        void Taro.switchTab({ url: '/pages/discover/index' }).catch(() => {
          void Taro.reLaunch({ url: '/pages/discover/index' })
        })
      }, 800)
    } catch (e) {
      Taro.showToast({ title: e instanceof Error ? e.message : '注销失败，请稍后重试', icon: 'none' })
    } finally {
      setDeactivating(false)
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="menu">
        <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/card/edit' })}>
          <Text>编辑资料</Text>
        </View>
        <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/settings/font' })}>
          <Text>字号设置</Text>
        </View>
        <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/settings/agreement?type=terms' })}>
          <Text>使用须知</Text>
        </View>
        <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/settings/agreement?type=privacy' })}>
          <Text>隐私协议</Text>
        </View>
      </View>
      {loggedIn ? (
        <>
          <Button className="btn-danger" style={{ marginTop: '32px' }} onClick={() => void logout()}>
            退出登录
          </Button>
          <Text className="settings-danger-hint">注销账户会匿名化账号数据，且不可恢复</Text>
          <Button
            className="btn-secondary settings-deactivate"
            loading={deactivating}
            disabled={deactivating}
            onClick={() => void deactivate()}
          >
            注销账户
          </Button>
        </>
      ) : (
        <Button
          className="btn-primary"
          style={{ marginTop: '32px' }}
          onClick={() => Taro.navigateTo({ url: '/pages/auth/enter' })}
        >
          去登录
        </Button>
      )}
    </View>
  )
}
