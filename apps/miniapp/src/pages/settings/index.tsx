import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import { clearTokens, getToken, isLoggedOut, markLoggedOut } from '../../utils/token'
import { api } from '../../services/request'
import { openCardEditor } from '../../services/cardEntry'

function formatAt(v?: string | null): string {
  if (!v) return ''
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return v
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

// 设置：编辑资料、使用须知、隐私协议、退出登录、注销账户。
export default function Settings() {
  const [loggedIn, setLoggedIn] = useState(false)
  const [deactivating, setDeactivating] = useState(false)
  const [pendingAt, setPendingAt] = useState('')

  useDidShow(() => {
    const ok = Boolean(getToken()) && !isLoggedOut()
    setLoggedIn(ok)
    if (ok) {
      void api
        .deactivationStatus()
        .then((r) => setPendingAt(r.status === 0 && r.effective_at ? r.effective_at : ''))
        .catch(() => undefined)
    } else {
      setPendingAt('')
    }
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
      content: '提交后进入 7 天冷静期，期间可撤销；冷静期结束后账号与内容才会匿名化/清理。确定提交吗？',
      confirmText: '提交注销',
      confirmColor: '#e54d42',
    })
    if (!r.confirm) return
    setDeactivating(true)
    try {
      const res = await api.deactivate()
      setPendingAt(res.effective_at ?? '')
      Taro.showModal({
        title: '已进入注销冷静期',
        content: `冷静期至 ${formatAt(res.effective_at)}，期间可在本页撤销。`,
        showCancel: false,
      })
    } catch (e) {
      Taro.showToast({ title: e instanceof Error ? e.message : '提交失败，请稍后重试', icon: 'none' })
    } finally {
      setDeactivating(false)
    }
  }

  const cancelDeactivate = async () => {
    const r = await Taro.showModal({ title: '撤销注销', content: '撤销后账号恢复正常使用。', confirmText: '撤销' })
    if (!r.confirm) return
    try {
      await api.cancelDeactivation()
      setPendingAt('')
      Taro.showToast({ title: '已撤销注销', icon: 'success' })
    } catch (e) {
      Taro.showToast({ title: e instanceof Error ? e.message : '撤销失败', icon: 'none' })
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="menu">
        <View className="menu__item" onClick={() => void openCardEditor('edit')}>
          <Text>编辑资料</Text>
        </View>
        <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/settings/font' })}>
          <Text>字号设置</Text>
        </View>
        <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/settings/agreement?type=terms' })}>
          <Text>使用须知</Text>
        </View>
        <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/about/index' })}>
          <Text>关于</Text>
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
          {pendingAt ? (
            <View className="detail-block" style={{ marginTop: '16px' }}>
              <Text className="detail-block__title">注销冷静期</Text>
              <Text className="detail-block__body">
                账号将于 {formatAt(pendingAt)} 注销；期间可撤销，撤销后恢复正常使用。
              </Text>
              <Button className="btn-secondary" style={{ marginTop: '12px' }} onClick={() => void cancelDeactivate()}>
                撤销注销
              </Button>
            </View>
          ) : (
            <>
              <Text className="settings-danger-hint">注销账户有 7 天冷静期，期间可撤销；到期后匿名化且不可恢复</Text>
              <Button
                className="btn-secondary settings-deactivate"
                loading={deactivating}
                disabled={deactivating}
                onClick={() => void deactivate()}
              >
                注销账户
              </Button>
            </>
          )}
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
