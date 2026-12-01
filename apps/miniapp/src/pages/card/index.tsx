import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro, { useRouter, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Image, Canvas } from '@tarojs/components'
import { ApiError, type Card } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'
import { useMediaURL } from '../../hooks/useMediaURL'
import { useShareCover } from '../../hooks/useShareCover'
import { getToken } from '../../utils/token'

const IDENTITY: Record<number, string> = { 1: '个人', 2: '企业/机构' }
const KIND_LABEL: Record<string, string> = { project: '项目', product: '产品', meeting: '会议', event: '活动' }
const DEFAULT_AVATAR = require('../../assets/default-avatar.png')

// 名片分享页：/pages/card/index?ref=user:<id>（游客可看公开字段；手机号按会员权益/本人可见）
export default function CardShow() {
  const router = useRouter()
  const ref = decodeURIComponent(router.params.ref ?? '')
  const [card, setCard] = useState<Card | null>(null)
  const [names, setNames] = useState<Record<string, string>>({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [isOwner, setIsOwner] = useState(false)
  const [myPhone, setMyPhone] = useState('')
  const [revealed, setRevealed] = useState('')
  const [contactBusy, setContactBusy] = useState(false)
  const [following, setFollowing] = useState(false)
  const [followBusy, setFollowBusy] = useState(false)
  const [messageBusy, setMessageBusy] = useState(false)
  const [favorited, setFavorited] = useState(false)
  const [favoriteBusy, setFavoriteBusy] = useState(false)
  const [works, setWorks] = useState<Array<{ id: string; kind: string; title: string }>>([])
  const avatarURL = useMediaURL(card?.avatar_file_id || '')
  const shareCover = useShareCover('cardShowShareCover', avatarURL, card?.name || '猫平方名片')
  const [avatarFailed, setAvatarFailed] = useState(false)
  useEffect(() => setAvatarFailed(false), [avatarURL])
  const loggedIn = Boolean(getToken())

  useEffect(() => {
    if (loggedIn) {
      void Taro.showShareMenu({ withShareTicket: true }).catch(() => undefined)
    } else {
      void Taro.hideShareMenu().catch(() => undefined)
    }
  }, [loggedIn])

  useEffect(() => {
    if (!card?.user_id || !loggedIn || isOwner) {
      setFavorited(false)
      return
    }
    let alive = true
    const kind = card.identity_type === 2 ? 'company' : 'person'
    const targetType = card.identity_type === 2 ? 'org' : 'user'
    void api
      .favorites(kind)
      .then((res) => {
        if (alive) setFavorited((res.items ?? []).some((it) => it.target.type === targetType && it.target.id === card.user_id))
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [card?.user_id, card?.identity_type, isOwner, loggedIn])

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
    setNames((prev) => {
      const next = { ...prev }
      for (const e of entries) if (e) next[e[0]] = e[1]
      return next
    })
  }

  const load = async () => {
    if (!ref) {
      setError(true)
      setLoading(false)
      return
    }
    setLoading(true)
    try {
      // 统一走聚合详情：一次返回名片、认证与已发布内容，避免 /cards 与聚合接口不一致。
      const d = await api.getDetail(ref)
      const c = d.card
      if (!c) throw new Error('card not found')
      setCard(c)
      setFollowing(Boolean(d.following))
      setWorks((d.works ?? []).map((w) => ({ id: w.id, kind: w.kind, title: w.title })))
      setError(false)
      void resolveNames('region', c.region_code ? [c.region_code] : [])
      void resolveNames('industry', c.industry_codes)
      void resolveNames('cooperation_demand', c.need_codes)
      void resolveNames('cooperation_supply', c.offer_codes)
      // 本人查看：显示自己的手机号（他人仍按会员权益查看）
      try {
        const me = await api.me()
        if (me.id === c.user_id) {
          setIsOwner(true)
          const mc = await api.myContact()
          setMyPhone(mc.phone || '')
        }
      } catch {
        /* 游客/未登录 */
      }
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ref])

  useShareAppMessage(() => ({
    title: card?.name ? `${card.name}的名片` : '猫平方名片',
    path: `/pages/card/index?ref=${encodeURIComponent(ref)}`,
    imageUrl: shareCover || avatarURL || DEFAULT_AVATAR,
  }))

  const toggleFollow = async () => {
    if (!loggedIn) {
      void Taro.navigateTo({ url: '/pages/auth/enter' })
      return
    }
    if (!card?.user_id || followBusy) return
    setFollowBusy(true)
    try {
      await ensureLogin()
      const target = card.identity_type === 2 ? `org:${card.user_id}` : `user:${card.user_id}`
      if (following) {
        await api.unfollow(target)
        setFollowing(false)
        Taro.showToast({ title: '已取消关注', icon: 'none' })
      } else {
        await api.follow(target)
        setFollowing(true)
        Taro.showToast({ title: '关注成功，新发布内容会通知你', icon: 'none' })
      }
    } catch {
      Taro.showToast({ title: '操作失败，请重试', icon: 'none' })
    } finally {
      setFollowBusy(false)
    }
  }

  const openChat = async () => {
    if (!loggedIn) {
      void Taro.navigateTo({ url: '/pages/auth/enter' })
      return
    }
    if (!card?.user_id || messageBusy) return
    setMessageBusy(true)
    try {
      await ensureLogin()
      // 企业/机构名片也联系其账号主体：单聊目标统一为 user:<user_id>。
      const res = await api.ensureSession(`user:${card.user_id}`)
      Taro.navigateTo({
        url: `/pages/msg/chat?session=${encodeURIComponent(res.session.id)}&peer=${encodeURIComponent(card.name || '会话')}`,
      })
    } catch (e) {
      if (e instanceof ApiError && e.code === 70004) {
        Taro.showModal({
          title: '发消息需要会员权益',
          content: '开通 VIP 后可向个人/企业账号发送消息。',
          confirmText: '去开通',
          success: (r) => {
            if (r.confirm) void Taro.navigateTo({ url: '/pages/member/open' })
          },
        })
      } else {
        Taro.showToast({ title: '发起会话失败，请稍后重试', icon: 'none' })
      }
    } finally {
      setMessageBusy(false)
    }
  }

  const toggleFavorite = async () => {
    if (!loggedIn) {
      void Taro.navigateTo({ url: '/pages/auth/enter' })
      return
    }
    if (!card?.user_id || favoriteBusy) return
    setFavoriteBusy(true)
    const target = card.identity_type === 2 ? `org:${card.user_id}` : `user:${card.user_id}`
    try {
      if (favorited) {
        await api.unfavorite(target)
        setFavorited(false)
        Taro.showToast({ title: '已取消收藏', icon: 'none' })
      } else {
        await api.favorite(target)
        setFavorited(true)
        Taro.showToast({ title: '已收藏', icon: 'success' })
      }
    } catch {
      Taro.showToast({ title: '操作失败，请重试', icon: 'none' })
    } finally {
      setFavoriteBusy(false)
    }
  }

  const revealContact = async () => {
    if (contactBusy) return
    setContactBusy(true)
    try {
      const res = await api.contactOf(ref)
      setRevealed(res.phone || '')
    } catch (e) {
      const code = (e as { code?: number }).code
      if (code === 120007) {
        Taro.showModal({
          title: '查看手机号需要会员权益',
          content: '开通会员后可查看对方联系方式。',
          confirmText: '去开通',
          success: (r) => {
            if (r.confirm) void Taro.navigateTo({ url: '/pages/member/open' })
          },
        })
      } else if (code === 2) {
        void Taro.navigateTo({ url: '/pages/auth/enter' })
      } else {
        Taro.showToast({ title: '获取失败，请稍后重试', icon: 'none' })
      }
    } finally {
      setContactBusy(false)
    }
  }

  const name = card?.name || '未命名'
  const tags = [...(card?.industry_codes ?? [])]
  const regionName = card?.region_code ? names[card.region_code] ?? card.region_code : ''
  const heroPhone = isOwner ? myPhone : revealed || card?.contact_phone || ''

  return (
    <View className={`page ${fontClass()}`}>
      <Canvas canvasId="cardShowShareCover" style={{ position: 'fixed', left: '-2000px', top: 0, width: '500px', height: '400px' }} />
      <StateView loading={loading} error={error} empty={!card} onRetry={() => void load()}>
        {card ? (
          <>
            <View className="card-hero">
              <View className="card-hero__avatar">
                <Image
                  className="card-hero__avatar-img"
                  src={avatarFailed || !avatarURL ? DEFAULT_AVATAR : avatarURL}
                  mode="aspectFill"
                  onError={() => setAvatarFailed(true)}
                />
              </View>
              <View className="card-hero__title">
                <Text className="card-hero__name">{name}</Text>
                {heroPhone ? <Text className="card-hero__phone">{heroPhone}</Text> : null}
              </View>
              <Text className="card-hero__sub">
                {IDENTITY[card.identity_type] ?? '用户'}
                {regionName ? ` · ${regionName}` : ''}
              </Text>
              {tags.length > 0 ? (
                <View className="card-hero__tags">
                  {tags.map((c) => (
                    <Text key={c} className="card-hero__tag">
                      {names[c] ?? c}
                    </Text>
                  ))}
                </View>
              ) : null}
            </View>

            {card.company || card.job_title || card.association || card.identity_tag ? (
              <View className="detail-block">
                <Text className="detail-block__title">身份信息</Text>
                {card.company || card.job_title ? (
                  <Text className="detail-block__body">
                    {[card.company, card.job_title].filter(Boolean).join(' · ')}
                  </Text>
                ) : null}
                {card.association ? <Text className="detail-block__body">协会 / 社会身份：{card.association}</Text> : null}
                {card.identity_tag ? <Text className="detail-block__body">身份：{card.identity_tag}</Text> : null}
              </View>
            ) : null}

            {card.intro ? (
              <View className="detail-block">
                <Text className="detail-block__title">简介</Text>
                <Text className="detail-block__body">{card.intro}</Text>
              </View>
            ) : null}

            {!loggedIn ? (
              <View className="detail-lock">
                <Text className="detail-lock__title">登录后查看完整资料</Text>
                <Text className="detail-lock__desc">合作需求、合作供给、优势领域、背景与核心能力仅登录用户可见。</Text>
                <Button className="btn-primary detail-lock__btn" onClick={() => void Taro.navigateTo({ url: '/pages/auth/enter' })}>
                  去登录
                </Button>
              </View>
            ) : null}

            {card.core_strength ? (
              <View className="detail-block">
                <Text className="detail-block__title">核心优势</Text>
                <Text className="detail-block__body">{card.core_strength}</Text>
              </View>
            ) : null}

            {card.org_delivery || card.org_honor ? (
              <View className="detail-block">
                <Text className="detail-block__title">组织能力</Text>
                {card.org_delivery ? <Text className="detail-block__body">主要交付：{card.org_delivery}</Text> : null}
                {card.org_honor ? <Text className="detail-block__body">品牌荣誉：{card.org_honor}</Text> : null}
              </View>
            ) : null}

            {card.target_customers || card.target_channels || card.advantage_field ? (
              <View className="detail-block">
                <Text className="detail-block__title">合作信息</Text>
                {card.advantage_field ? (
                  <Text className="detail-block__body">优势领域：{card.advantage_field}</Text>
                ) : null}
                {card.target_customers ? (
                  <Text className="detail-block__body">目标客户：{card.target_customers}</Text>
                ) : null}
                {card.target_channels ? (
                  <Text className="detail-block__body">目标渠道：{card.target_channels}</Text>
                ) : null}
              </View>
            ) : null}

            {card.background ? (
              <View className="detail-block">
                <Text className="detail-block__title">背景</Text>
                <Text className="detail-block__body">{card.background}</Text>
              </View>
            ) : null}

            {card.need_codes && card.need_codes.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">找合作</Text>
                <View className="chips">
                  {card.need_codes.map((c) => (
                    <Text key={c} className="chip chip--tag">
                      {names[c] ?? c}
                    </Text>
                  ))}
                </View>
              </View>
            ) : null}

            {card.offer_codes && card.offer_codes.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">能提供</Text>
                <View className="chips">
                  {card.offer_codes.map((c) => (
                    <Text key={c} className="chip chip--tag">
                      {names[c] ?? c}
                    </Text>
                  ))}
                </View>
              </View>
            ) : null}

            {works.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">发布的内容</Text>
                {works.map((w) => (
                  <View
                    key={w.id}
                    className="card-work"
                    onClick={() => void Taro.navigateTo({ url: `/pages/content/detail?ref=${encodeURIComponent(`content.${w.kind}:${w.id}`)}` })}
                  >
                    <View className="card-work__main">
                      <Text className="card-work__title">{w.title || '未命名内容'}</Text>
                      <Text className="card-work__kind">{KIND_LABEL[w.kind] ?? w.kind}</Text>
                    </View>
                    <Text className="card-work__arrow">›</Text>
                  </View>
                ))}
              </View>
            ) : null}

            <View className="detail-block">
              <Text className="detail-block__title">联系方式</Text>
              {isOwner ? (
                <Text className="detail-block__body">{myPhone || '尚未配置手机号'}</Text>
              ) : revealed || card.contact_phone ? (
                <Text className="detail-block__body">{revealed || card.contact_phone}</Text>
              ) : card.has_contact ? (
                <Button className="btn-secondary" loading={contactBusy} onClick={() => void revealContact()}>
                  查看手机号（会员权益）
                </Button>
              ) : (
                <Text className="detail-block__body">对方暂未公开联系方式</Text>
              )}
            </View>

            {loggedIn ? (
              <View className="detail-actions">
                {!isOwner ? (
                  <>
                    <Button className="btn-secondary" loading={followBusy} onClick={() => void toggleFollow()}>
                      {following ? '取消关注' : '关注'}
                    </Button>
                    <Button className="btn-secondary" loading={messageBusy} onClick={() => void openChat()}>
                      发消息
                    </Button>
                    <Button className="btn-secondary" loading={favoriteBusy} onClick={() => void toggleFavorite()}>
                      {favorited ? '已收藏' : '收藏'}
                    </Button>
                  </>
                ) : null}
                <Button className="btn-primary" openType="share">
                  分享名片
                </Button>
              </View>
            ) : null}
          </>
        ) : null}
      </StateView>
    </View>
  )
}
