import { useState } from 'react'
import Taro from '@tarojs/taro'
import { View, Text, Button, Image } from '@tarojs/components'
import { fontClass } from '../../services/font'
import { api, uploadMedia } from '../../services/request'

const CAT = require('../../assets/default-avatar.png')

// 注册/登录成功后选择入驻身份。一个账号一张名片，二选一。
export default function IdentityChoose() {
  const [busy, setBusy] = useState<0 | 1 | 2>(0)
  const [avatarUrl, setAvatarUrl] = useState('')
  const [avatarBusy, setAvatarBusy] = useState(false)

  const chooseAvatar = async (e: { detail?: { avatarUrl?: string } }) => {
    const url = e.detail?.avatarUrl
    if (!url) return
    setAvatarUrl(url)
    setAvatarBusy(true)
    try {
      const fileID = await uploadMedia(url)
      await api.setMyAvatar(fileID)
      Taro.showToast({ title: '头像已保存', icon: 'success' })
    } catch {
      Taro.showToast({ title: '头像保存失败，请重试', icon: 'none' })
    } finally {
      setAvatarBusy(false)
    }
  }

  const choose = async (type: 1 | 2) => {
    if (busy) return
    setBusy(type)
    try {
      await api.setIdentity(type)
      await Taro.redirectTo({ url: type === 1 ? '/pages/join/person' : '/pages/join/org' })
    } catch (e) {
      Taro.showToast({ title: e instanceof Error ? e.message || '操作失败' : '操作失败', icon: 'none' })
      setBusy(0)
    }
  }

  const skip = () => {
    void Taro.switchTab({ url: '/pages/discover/index' }).catch(() => {
      void Taro.reLaunch({ url: '/pages/discover/index' })
    })
  }

  return (
    <View className={`identity-page ${fontClass()}`}>
      <Text className="identity-page__title">选择入驻身份</Text>

      <View className="identity-welcome">
        <View className="identity-welcome__head">
          <Button
            className="identity-welcome__avatar"
            openType="chooseAvatar"
            loading={avatarBusy}
            onChooseAvatar={chooseAvatar as never}
          >
            <Image className="identity-welcome__cat" src={avatarUrl || CAT} mode="aspectFill" />
          </Button>
          <View className="identity-welcome__body">
            <Text className="identity-welcome__title">欢迎加入猫平方</Text>
            <Text className="identity-welcome__sub">点击头像，选择你的微信头像</Text>
          </View>
        </View>
        <Text className="identity-welcome__note">
          身份决定你的名片类型与可见字段。一个账号只有一张名片，二选一，本期不可自行变更。
        </Text>
      </View>

      <Text className="identity-page__label">我是</Text>

      <View className={`identity-option ${busy === 1 ? 'identity-option--busy' : ''}`} onClick={() => void choose(1)}>
        <View className="identity-option__icon identity-option__icon--person">
          <Text>人</Text>
        </View>
        <View className="identity-option__body">
          <Text className="identity-option__title">个人</Text>
          <Text className="identity-option__desc">个人名片：背景身份、合作需求 / 提供、个人简介</Text>
        </View>
        <Text className="identity-option__arrow">›</Text>
      </View>

      <View className={`identity-option ${busy === 2 ? 'identity-option--busy' : ''}`} onClick={() => void choose(2)}>
        <View className="identity-option__icon identity-option__icon--org">
          <Text>企</Text>
        </View>
        <View className="identity-option__body">
          <Text className="identity-option__title">组织</Text>
          <Text className="identity-option__desc">组织名片：组织名称 / 类型、资质证明、主要交付、组织简介</Text>
        </View>
        <Text className="identity-option__arrow">›</Text>
      </View>

      <Button className="identity-skip" onClick={skip}>跳过，先逛逛</Button>

      <View className="identity-footnote">
        <Text className="identity-footnote__strong">产品口径：</Text>
        <Text>跳过也可浏览；未入驻时关键动作（发布 / 承接）会被引导回此处。</Text>
      </View>
    </View>
  )
}
