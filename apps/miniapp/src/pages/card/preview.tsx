import { fontClass } from '../../services/font'
import { useCallback, useState } from 'react'
import Taro, { useDidShow, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Image } from '@tarojs/components'
import type { Card, Cert, PersonalOrgEntry } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { useMediaURL } from '../../hooks/useMediaURL'
import { useRegionName } from '../../hooks/useRegionName'
import StateView from '../../components/StateView'
import PersonalOrgList from '../../components/PersonalOrgList'
import { openCardEditor } from '../../services/cardEntry'

const DEFAULT_AVATAR = require('../../assets/default-avatar.png')
const ORG_KIND: Record<string, string> = {
  company: '企业',
  institution: '机构',
  association: '商协会',
  alumni: '校友会',
  research: '科研机构',
  service_org: '服务机构',
  gov_service: '服务机构',
  other: '其他',
  企业: '企业',
  商协会: '商协会',
  校友会: '校友会',
  高校: '高校',
  科研机构: '科研机构',
  服务机构: '服务机构',
  其他: '其他',
}

// 我的名片（预览态）：完整展示已填写的资料，先看样式再编辑；分享路径带令牌。
export default function MyCardPreview() {
  const [card, setCard] = useState<Card | null>(null)
  const [certs, setCerts] = useState<Cert[]>([])
  const [personalOrgs, setPersonalOrgs] = useState<PersonalOrgEntry[]>([])
  const [visibility, setVisibility] = useState<Record<string, boolean>>({})
  const [vip, setVip] = useState(false)
  const [phone, setPhone] = useState('')
  const [sharePath, setSharePath] = useState('')
  const [names, setNames] = useState<Record<string, string>>({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  const avatarURL = useMediaURL(card?.avatar_file_id)
  const regionName = useRegionName(card?.region_code)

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
      if (c.identity_type !== 1 && c.identity_type !== 2) {
        await Taro.redirectTo({ url: '/pages/onboarding/index' })
        return
      }
      setCard(c)
      setVisibility(c.visibility_settings ?? {})
      const [mc, cs, orgsRes, membership] = await Promise.all([
        api.myContact().catch(() => ({ phone: '' })),
        api.myCerts(),
        api.personalOrgs().catch(() => ({ items: [] as PersonalOrgEntry[] })),
        api.myMembership().catch(() => null),
      ])
      setPhone(mc.phone || '')
      setCerts(cs.items ?? [])
      setPersonalOrgs(orgsRes.items ?? [])
      setVip(Boolean(membership?.active && (membership?.member?.level ?? 0) > 0))
      const link = await api.myShareLink().catch(() => null)
      if (link?.share_path) setSharePath(link.share_path)
      setError(false)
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
  const showCert = visibility.realname !== false
  const realnameVerified = certs.some((c) => c.cert_type === 1 && c.status === 1)
  const type2Cert = certs.find((c) => c.cert_type === 2 && c.status === 1)
  const personalCertDetail = type2Cert
    ? [
        type2Cert.extra?.identity_label ? `身份：${type2Cert.extra.identity_label}` : '',
        type2Cert.extra?.industry ? `行业：${type2Cert.extra.industry}` : '',
        type2Cert.extra?.intro ? `简介：${type2Cert.extra.intro}` : '',
      ].filter(Boolean).join(' · ')
    : ''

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
                {realnameVerified && !isOrg ? (
                  <Text style={{ fontSize: '11px', color: '#9CA3AF', marginLeft: '6px' }}>已实名</Text>
                ) : null}
                {vip ? <Text className="card-hero__vip">VIP</Text> : null}
              </View>
              <Text className="card-hero__sub">
                {isOrg ? '企业/机构' : '个人'}
                {card.region_code && regionName ? ` · ${regionName}` : ''}
              </Text>
            </View>

            <Text className="form-field__hint">这是他人看到的你的名片样式；如需修改资料，点下方「编辑资料」。</Text>

            {isOrg ? (
              <View className="detail-block">
                <Text className="detail-block__title">组织信息</Text>
                <Text className="detail-block__body">
                  主体类型：{ORG_KIND[card.org_type_code ?? ''] ?? '企业/机构'}
                </Text>
              </View>
            ) : showCert && personalOrgs.length > 0 ? (
              <PersonalOrgList entries={personalOrgs} title="组织与职务" showStatus publicView onOrgClick={(e) => { if (e.org_id) void Taro.navigateTo({ url: `/pages/card/index?ref=${encodeURIComponent('org:' + e.org_id)}` }) }} />
            ) : null}

            {!isOrg && showCert && personalCertDetail ? (
              <View className="detail-block">
                <Text className="detail-block__title">个人认证</Text>
                <Text className="detail-block__body">{personalCertDetail}</Text>
              </View>
            ) : null}

            {visibility.industry !== false && card.industry_codes && card.industry_codes.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">所属行业</Text>
                <Text className="detail-block__body">
                  {card.industry_codes.map((c) => names[c] ?? c).join('、')}
                </Text>
              </View>
            ) : null}

            {visibility.need !== false && card.need_codes && card.need_codes.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">合作需求</Text>
                <Text className="detail-block__body">
                  {card.need_codes.map((c) => names[c] ?? c).join('、')}
                </Text>
              </View>
            ) : null}

            {visibility.offer !== false && card.offer_codes && card.offer_codes.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">合作提供</Text>
                <Text className="detail-block__body">
                  {card.offer_codes.map((c) => names[c] ?? c).join('、')}
                </Text>
              </View>
            ) : null}

            {!isOrg && card.advantage_field ? (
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

            {!isOrg && card.background ? (
              <View className="detail-block">
                <Text className="detail-block__title">个人背景</Text>
                <Text className="detail-block__body">{card.background}</Text>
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
              <Button className="btn-primary" onClick={() => void openCardEditor('mine')}>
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
