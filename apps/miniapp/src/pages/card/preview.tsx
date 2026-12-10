import { fontClass } from '../../services/font'
import { useCallback, useState } from 'react'
import Taro, { useDidShow, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Image } from '@tarojs/components'
import type { Card, Cert } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { useMediaURL } from '../../hooks/useMediaURL'
import StateView from '../../components/StateView'

const DEFAULT_AVATAR = require('../../assets/default-avatar.png')

// 我的名片（预览态）：先看样式，再决定是否编辑；分享路径带令牌。
export default function MyCardPreview() {
  const [card, setCard] = useState<Card | null>(null)
  const [certs, setCerts] = useState<Cert[]>([])
  const [phone, setPhone] = useState('')
  const [sharePath, setSharePath] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  const avatarURL = useMediaURL(card?.avatar_file_id)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      await ensureLogin()
      const c = await api.getMyCard()
      setCard(c)
      const [mc, cs] = await Promise.all([api.myContact().catch(() => ({ phone: '' })), api.myCerts()])
      setPhone(mc.phone || '')
      setCerts(cs.items ?? [])
      const link = await api.myShareLink().catch(() => null)
      if (link?.share_path) setSharePath(link.share_path)
      setError(false)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }, [])

  useDidShow(() => {
    void load()
  })

  useShareAppMessage(() => ({
    title: card?.name ? `${card.name}的名片` : '猫平方名片',
    path: sharePath || `/pages/card/index?ref=${encodeURIComponent(`user:${card?.user_id ?? ''}`)}`,
    imageUrl: avatarURL || DEFAULT_AVATAR,
  }))

  // 同一认证类型可能有多条通过记录（如改名后重新实名），按类型去重展示
  const badges = Array.from(new Set(certs.filter((c) => c.status === 1).map((c) => c.cert_type)))

  return (
    <View className={`page ${fontClass()}`}>
      <StateView loading={loading} error={error} onRetry={() => void load()}>
        {card ? (
          <>
            <View className="card-hero">
              <View className="card-hero__avatar">
                <Image className="card-hero__avatar-img" src={avatarURL || DEFAULT_AVATAR} mode="aspectFill" />
              </View>
              <View className="card-hero__title">
                <Text className="card-hero__name">{card.name || '未命名'}</Text>
                {phone ? <Text className="card-hero__phone">{phone}</Text> : null}
              </View>
              <Text className="card-hero__sub">{card.identity_type === 2 ? '企业/机构' : '个人'}</Text>
              {badges.length > 0 ? (
                <View className="card-hero__tags">
                  {badges.map((t) => (
                    <Text key={t} className="card-hero__tag">
                      {t === 1 ? '已实名' : t === 2 ? '个人认证' : t === 3 ? '个人组织认证' : t === 4 ? '企业认证' : t === 5 ? '机构认证' : t === 6 ? '组织关系' : '认证'}
                    </Text>
                  ))}
                </View>
              ) : null}
            </View>

            <Text className="form-field__hint">这是他人看到的你的名片样式；如需修改资料，点下方「编辑」。</Text>

            {card.identity_tag ? (
              <View className="detail-block">
                <Text className="detail-block__title">身份信息</Text>
                <Text className="detail-block__body">{card.identity_tag}</Text>
              </View>
            ) : null}
            {card.intro ? (
              <View className="detail-block">
                <Text className="detail-block__title">简介</Text>
                <Text className="detail-block__body">{card.intro}</Text>
              </View>
            ) : null}
            {card.core_strength ? (
              <View className="detail-block">
                <Text className="detail-block__title">核心优势</Text>
                <Text className="detail-block__body">{card.core_strength}</Text>
              </View>
            ) : null}

            <View className="detail-actions">
              <Button className="btn-primary" onClick={() => void Taro.navigateTo({ url: '/pages/card/mine' })}>
                编辑资料
              </Button>
              <Button className="btn-secondary" openType="share">
                分享名片
              </Button>
            </View>
          </>
        ) : null}
      </StateView>
    </View>
  )
}
