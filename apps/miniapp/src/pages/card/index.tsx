import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro, { useRouter, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Image, Canvas } from '@tarojs/components'
import { ApiError, type Card } from '@catcube/api-client'
import { api } from '../../services/request'
import { isOnboardRequiredError, promptOnboardRequired } from '../../services/onboardGate'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'
import { useMediaURL } from '../../hooks/useMediaURL'
import { useShareCover } from '../../hooks/useShareCover'
import { useLoginState } from '../../hooks/useLoginState'

const IDENTITY: Record<number, string> = { 1: '个人', 2: '企业/机构' }
// 组织主体类型（详情页"组织信息"差异化展示用）
const ORG_KIND: Record<string, string> = {
  company: '企业',
  institution: '机构',
  association: '商协会',
  alumni: '校友会',
}
const KIND_LABEL: Record<string, string> = { project: '项目', product: '产品', meeting: '会议', event: '活动' }
const DEFAULT_AVATAR = require('../../assets/default-avatar.png')

// 名片分享页：/pages/card/index?ref=user:<id>（游客可看公开字段；手机号按会员权益/本人可见）
export default function CardShow() {
  const router = useRouter()
  const ref = decodeURIComponent(router.params.ref ?? '')
  // 分享令牌：只有通过分享链接进入才会带，带上才返回完整公开资料
  const shareToken = decodeURIComponent(router.params.share ?? '')
  const [card, setCard] = useState<Card | null>(null)
  // 分享路径（带令牌）：本人现签、转发沿用收到的令牌
  const [sharePath, setSharePath] = useState('')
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
  const [works, setWorks] = useState<Array<{ id: string; kind: string; title: string }>>([])
  // 认证标识（已实名/企业认证…），分享封面优先展示
  const [badges, setBadges] = useState<string[]>([])
  // 已通过认证标签（个人认证/个人组织认证/企业认证…）
  const [certLabels, setCertLabels] = useState<string[]>([])
  // 已通过认证展示内容（名称 + 明细）
  const [certMarks, setCertMarks] = useState<string[]>([])
  // VIP 等级（公开展示；0=非会员）
  const [vipLevel, setVipLevel] = useState(0)
  const avatarURL = useMediaURL(card?.avatar_file_id || '')
  // 分享封面：姓名 + 认证标识 + 身份信息（不再前置"个人/企业"）
  const shareIdentity = [
    card?.identity_tag || '',
    card?.company && card?.job_title ? `${card.company} · ${card.job_title}` : card?.company || card?.job_title || '',
  ]
    .filter(Boolean)
    .join(' · ')
  const shareCover = useShareCover('cardShowShareCover', {
    avatarURL,
    name: card?.name || '猫平方名片',
    badges,
    identity: shareIdentity,
    // 只有已揭示时（会员）或本人名片才把号码放进封面，避免把他人联系方式画进可转发的图里
    phone: revealed || myPhone,
  })
  const [avatarFailed, setAvatarFailed] = useState(false)
  useEffect(() => setAvatarFailed(false), [avatarURL])
  // 登录态可响应：冷启动/令牌失效恢复后，关注、私信、联系方式等立即跟着变
  const { logged: loggedIn, settling: authSettling } = useLoginState()

  useEffect(() => {
    if (loggedIn) {
      void Taro.showShareMenu({ withShareTicket: true }).catch(() => undefined)
    } else {
      void Taro.hideShareMenu().catch(() => undefined)
    }
  }, [loggedIn])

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
      const d = await api.getDetail(ref, shareToken || undefined)
      const c = d.card
      if (!c) throw new Error('card not found')
      setCard(c)
      setFollowing(Boolean(d.following))
      setWorks((d.works ?? []).map((w) => ({ id: w.id, kind: w.kind, title: w.title })))
      setBadges((d.badges ?? []).map((b) => b.label))
      setCertLabels(d.cert_labels ?? [])
      setCertMarks(d.cert_marks ?? [])
      setVipLevel(Number(d.vip_level) || 0)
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
          // 本人分享：现签一个令牌，带上它别人才能看完整资料
          const link = await api.myShareLink().catch(() => null)
          if (link?.share_path) setSharePath(link.share_path)
        } else if (shareToken) {
          // 转发他人名片：沿用收到的令牌
          setSharePath(`/pages/card/index?ref=${encodeURIComponent(ref)}&share=${encodeURIComponent(shareToken)}`)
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
    // 分享必须带令牌：只有拿到这条链接的人，才能看到完整公开资料
    path: sharePath || `/pages/card/index?ref=${encodeURIComponent(ref)}`,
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
    } catch (e) {
      if (isOnboardRequiredError(e)) {
        await promptOnboardRequired()
        return
      }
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
  const heroPhone = card?.identity_type === 1
    ? isOwner
      ? myPhone
      : revealed || card?.contact_phone || ''
    : ''

  // 详情页差异：组织主体（企业/机构）与个人展示不同区块
  const isOrg = card?.identity_type === 2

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
                {/* VIP 展示：名片页公开展示会员标识 */}
                {vipLevel > 0 ? <Text className="card-hero__vip">VIP</Text> : null}
                {heroPhone ? <Text className="card-hero__phone">{heroPhone}</Text> : null}
              </View>
              <Text className="card-hero__sub">
                {IDENTITY[card.identity_type] ?? '用户'}
                {regionName ? ` · ${regionName}` : ''}
              </Text>
              {certLabels.length > 0 ? (
                <View className="card-hero__tags">
                  {certLabels.map((l) => (
                    <Text key={`cert-${l}`} className="card-hero__tag card-hero__tag--cert">
                      {l}
                    </Text>
                  ))}
                </View>
              ) : null}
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

            {certMarks.length > 0 ? (
              <View className="detail-block">
                <Text className="detail-block__title">认证信息</Text>
                {certMarks.map((m) => (
                  <Text key={`mark-${m}`} className="detail-block__body">
                    {m}
                  </Text>
                ))}
              </View>
            ) : null}

            {card.company || card.job_title || card.association || card.identity_tag || isOrg ? (
              <View className="detail-block">
                <Text className="detail-block__title">{isOrg ? '组织信息' : '身份信息'}</Text>
                {isOrg ? (
                  <Text className="detail-block__body">
                    主体类型：{ORG_KIND[card.org_type_code ?? ''] ?? '企业/机构'}
                    {card.region_code && regionName ? `　地区：${regionName}` : ''}
                  </Text>
                ) : null}
                {card.company || card.job_title ? (
                  <Text className="detail-block__body">
                    {isOrg ? '联系人：' : ''}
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

            {/* 游客直接看完整公开资料（姓名/头像/地区/行业/需求/供给/单位/职务/认证），不再挡登录 */}

            {card.core_strength ? (
              <View className="detail-block">
                <Text className="detail-block__title">核心优势</Text>
                <Text className="detail-block__body">{card.core_strength}</Text>
              </View>
            ) : null}

            {/* 组织能力 / 目标客户与渠道：仅组织主体展示；个人展示优势领域与合作需求 */}
            {isOrg && (card.org_delivery || card.org_honor) ? (
              <View className="detail-block">
                <Text className="detail-block__title">组织能力</Text>
                {card.org_delivery ? <Text className="detail-block__body">主要交付：{card.org_delivery}</Text> : null}
                {card.org_honor ? <Text className="detail-block__body">品牌荣誉：{card.org_honor}</Text> : null}
              </View>
            ) : null}

            {(isOrg ? card.target_customers || card.target_channels || card.advantage_field : card.advantage_field) ? (
              <View className="detail-block">
                <Text className="detail-block__title">{isOrg ? '合作信息' : '专长与合作'}</Text>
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

            {card.identity_type === 1 ? (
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
            ) : null}

            {/* 游客也能看完整公开资料，不再提示登录；需要账号的操作（关注/发消息）点击时再引导 */}
            <View className="detail-actions">
              {!isOwner ? (
                <>
                  <Button className="btn-secondary" loading={followBusy} onClick={() => void toggleFollow()}>
                    {following ? '取消关注' : '关注'}
                  </Button>
                  <Button className="btn-secondary" loading={messageBusy} onClick={() => void openChat()}>
                    发消息
                  </Button>
                </>
              ) : null}
              <Button className="btn-primary" openType="share">
                分享名片
              </Button>
            </View>
          </>
        ) : null}
      </StateView>
    </View>
  )
}
