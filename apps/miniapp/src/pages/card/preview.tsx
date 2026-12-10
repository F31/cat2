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
const ORG_KIND: Record<string, string> = {
  company: '企业',
  institution: '机构',
  association: '商协会',
  alumni: '校友会',
}

// 我的名片（预览态）：完整展示已填写的资料，先看样式再编辑；分享路径带令牌。
export default function MyCardPreview() {
  const [card, setCard] = useState<Card | null>(null)
  const [certs, setCerts] = useState<Cert[]>([])
  const [phone, setPhone] = useState('')
  const [sharePath, setSharePath] = useState('')
  const [names, setNames] = useState<Record<string, string>>({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  const avatarURL = useMediaURL(card?.avatar_file_id)

  const resolveNames = async (dimension: string, codes: string[] | undefined) => {
    if (!codes || codes.length === 0) return
    const entries = await Promise.all(
      codes.slice(0, 12).map(async (code) => {
        try {
          const res = await api.listDict(dimension, undefined, code)
          const hit = (res.items ?? []).find((x) => x.code === code)
          return hit ? ([code, hit.name] as const) : null
        } catch {
          return null
        }
      }),
    )
    const pairs = entries.filter(Boolean) as Array<readonly [string, string]>
    if (pairs.length === 0) return
    setNames((prev) => ({ ...prev, ...Object.fromEntries(pairs) }))
  }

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
      void resolveNames('region', c.region_code ? [c.region_code] : [])
      void resolveNames('industry', c.industry_codes)
      void resolveNames('cooperation_demand', c.need_codes)
      void resolveNames('cooperation_supply', c.offer_codes)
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
  const badgeText = (t: number) =>
    t === 1 ? '已实名' : t === 2 ? '个人认证' : t === 3 ? '个人组织认证' : t === 4 ? '企业认证' : t === 5 ? '机构认证' : t === 6 ? '组织关系' : '认证'
  const isOrg = card?.identity_type === 2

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
              <Text className="card-hero__sub">
                {isOrg ? '企业/机构' : '个人'}
                {card.region_code && names[card.region_code] ? ` · ${names[card.region_code]}` : ''}
              </Text>
              {badges.length > 0 ? (
                <View className="card-hero__tags">
                  {badges.map((t) => (
                    <Text key={t} className="card-hero__tag">
                      {badgeText(t)}
                    </Text>
                  ))}
                </View>
              ) : null}
            </View>

            <Text className="form-field__hint">这是他人看到的你的名片样式；如需修改资料，点下方「编辑资料」。</Text>

            {isOrg || card.company || card.job_title || card.association || card.identity_tag ? (
              <View className="detail-block">
                <Text className="detail-block__title">{isOrg ? '组织信息' : '身份信息'}</Text>
                {isOrg ? (
                  <Text className="detail-block__body">
                    主体类型：{ORG_KIND[card.org_type_code ?? ''] ?? '企业/机构'}
                  </Text>
                ) : null}
                {card.company || card.job_title ? (
                  <Text className="detail-block__body">
                    {[card.company, card.job_title].filter(Boolean).join(' · ')}
                  </Text>
                ) : null}
                {card.association ? <Text className="detail-block__body">协会 / 社会身份：{card.association}</Text> : null}
                {card.identity_tag ? <Text className="detail-block__body">身份：{card.identity_tag}</Text> : null}
              </View>
            ) : null}

            {card.industry_codes && card.industry_codes.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">所属行业</Text>
                <Text className="detail-block__body">
                  {card.industry_codes.map((c) => names[c] ?? c).join('、')}
                </Text>
              </View>
            ) : null}

            {card.need_codes && card.need_codes.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">合作需求</Text>
                <Text className="detail-block__body">
                  {card.need_codes.map((c) => names[c] ?? c).join('、')}
                </Text>
              </View>
            ) : null}

            {card.offer_codes && card.offer_codes.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">合作提供</Text>
                <Text className="detail-block__body">
                  {card.offer_codes.map((c) => names[c] ?? c).join('、')}
                </Text>
              </View>
            ) : null}

            {card.advantage_field ? (
              <View className="detail-block">
                <Text className="detail-block__title">优势领域</Text>
                <Text className="detail-block__body">{card.advantage_field}</Text>
              </View>
            ) : null}

            {card.core_strength ? (
              <View className="detail-block">
                <Text className="detail-block__title">核心优势</Text>
                <Text className="detail-block__body">{card.core_strength}</Text>
              </View>
            ) : null}

            {card.background ? (
              <View className="detail-block">
                <Text className="detail-block__title">{isOrg ? '背景' : '个人背景'}</Text>
                <Text className="detail-block__body">{card.background}</Text>
              </View>
            ) : null}

            {isOrg && (card.target_customers || card.target_channels) ? (
              <View className="detail-block">
                <Text className="detail-block__title">合作信息</Text>
                {card.target_customers ? (
                  <Text className="detail-block__body">目标客户：{card.target_customers}</Text>
                ) : null}
                {card.target_channels ? (
                  <Text className="detail-block__body">目标渠道：{card.target_channels}</Text>
                ) : null}
              </View>
            ) : null}

            {isOrg && (card.org_honor || card.org_delivery) ? (
              <View className="detail-block">
                <Text className="detail-block__title">组织能力</Text>
                {card.org_delivery ? <Text className="detail-block__body">主要交付：{card.org_delivery}</Text> : null}
                {card.org_honor ? <Text className="detail-block__body">品牌荣誉：{card.org_honor}</Text> : null}
              </View>
            ) : null}

            {card.intro ? (
              <View className="detail-block">
                <Text className="detail-block__title">简介</Text>
                <Text className="detail-block__body">{card.intro}</Text>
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
