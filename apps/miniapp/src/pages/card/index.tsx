import { fontClass } from '../../services/font'
import { useEffect, useMemo, useState } from 'react'
import Taro, { useRouter, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Image, Canvas } from '@tarojs/components'
import { ApiError, type Card, type PersonalOrgEntry } from '@catcube/api-client'
import { api } from '../../services/request'
import { isOnboardRequiredError, promptOnboardRequired } from '../../services/onboardGate'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'
import { useMediaURL } from '../../hooks/useMediaURL'
import { useRegionName } from '../../hooks/useRegionName'
import { useShareCover } from '../../hooks/useShareCover'
import { simplifyOrgRelationMark, simplifyPersonalCertMark } from '../../services/certBadges'
import { useLoginState } from '../../hooks/useLoginState'
import PersonalOrgList from '../../components/PersonalOrgList'
import { openCardEditor } from '../../services/cardEntry'

const IDENTITY: Record<number, string> = { 1: '个人', 2: '企业/机构' }
// 组织主体类型（详情页"组织信息"差异化展示用）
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
const KIND_LABEL: Record<string, string> = { project: '项目', product: '产品', meeting: '会议', event: '活动' }
const DEFAULT_AVATAR = require('../../assets/default-avatar.png')
const NO_BADGES: string[] = []
const VERIFIED_BADGES: string[] = ['已认证']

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
  const [personalOrgs, setPersonalOrgs] = useState<PersonalOrgEntry[]>([])
  const [realnameVerified, setRealnameVerified] = useState(false)
  // 已通过认证展示内容（名称 + 明细）
  const [certMarks, setCertMarks] = useState<string[]>([])
  // VIP 等级（公开展示；0=非会员）
  const [vipLevel, setVipLevel] = useState(0)
  const avatarURL = useMediaURL(card?.avatar_file_id || '')
  const regionName = useRegionName(card?.region_code)
  // 分享封面：姓名 + 认证标识 + 组织与职务（不再前置"个人/企业"）
  const primaryOrg = personalOrgs[0]
  const shareIdentity =
    card?.visibility_settings?.realname === false
      ? ''
      : card?.identity_type === 2
        ? [card?.company, card?.job_title].filter(Boolean).join(' · ')
        : [primaryOrg?.org_name, primaryOrg?.position].filter(Boolean).join(' · ')
  const shareBadges = useMemo(() => {
    const out: string[] = []
    if (card?.identity_type === 2) out.push('已认证')
    else if (realnameVerified) out.push('已实名')
    if (vipLevel > 0) out.push('VIP')
    return out.length > 0 ? out : NO_BADGES
  }, [card?.identity_type, realnameVerified, vipLevel])
  const shareCertLine = useMemo(() => {
    if (!card) return ''
    if (card.identity_type === 2) {
      const relations = certMarks
        .filter((m) => m.startsWith('组织关系认证'))
        .map((m) => simplifyOrgRelationMark(m, card.name))
        .join(' ｜ ')
      return relations ? `组织关系：${relations}` : ''
    }
    const personal = certMarks
      .filter((m) => m.startsWith('个人认证'))
      .map(simplifyPersonalCertMark)
      .join(' ｜ ')
    return personal ? `个人认证：${personal}` : ''
  }, [card, certMarks])
  const shareCover = useShareCover('cardShowShareCover', {
    avatarURL,
    name: card?.name || '猫平方名片',
    identity: shareIdentity,
    badges: shareBadges,
    certLine: shareCertLine,
    phone: '',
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
      setRealnameVerified((d.badges ?? []).some((b) => b.code === 'realname' || b.label === '实名' || b.label === '已实名'))
      setCertLabels(d.cert_labels ?? [])
      // 个人组织信息由下方「组织与职务」列表展示，认证信息里不再重复个人组织认证
      setCertMarks((d.cert_marks ?? []).filter((m) => !m.startsWith('个人组织认证')))
      setPersonalOrgs(d.personal_orgs ?? [])
      setVipLevel(Number(d.vip_level) || 0)
      setError(false)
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
                {/* 实名仅小字提示；组织用户统一展示已认证；VIP 用独立标识 */}
                {realnameVerified && !isOrg ? (
                  <Text style={{ fontSize: '11px', color: '#9CA3AF', marginLeft: '6px' }}>已实名</Text>
                ) : null}
                {isOrg ? (
                  <Text style={{ marginLeft: '6px', padding: '1px 6px', borderRadius: '999px', fontSize: '11px', color: '#1D4ED8', background: '#DBEAFE', border: '1px solid #BFDBFE' }}>已认证</Text>
                ) : null}
                {vipLevel > 0 ? <Text className="card-hero__vip">VIP</Text> : null}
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

            {isOrg && certMarks.some((m) => m.startsWith('组织关系认证')) ? (
              <View className="detail-block">
                <Text className="detail-block__title">组织关系</Text>
                {certMarks
                  .filter((m) => m.startsWith('组织关系认证'))
                  .map((m) => (
                    <Text key={m} className="detail-block__body" style={{ color: '#1D4ED8' }}>
                      {simplifyOrgRelationMark(m, card.name)}
                    </Text>
                  ))}
              </View>
            ) : null}

            {isOrg ? (
              <View className="detail-block">
                <Text className="detail-block__title">组织信息</Text>
                <Text className="detail-block__body">
                  主体类型：{ORG_KIND[card.org_type_code ?? ''] ?? '企业/机构'}
                  {card.region_code && regionName ? `　地区：${regionName}` : ''}
                </Text>
              </View>
            ) : personalOrgs.length > 0 ? (
              <PersonalOrgList entries={personalOrgs} title="组织与职务" showStatus publicView onOrgClick={(e) => { if (e.org_id) void Taro.navigateTo({ url: `/pages/card/index?ref=${encodeURIComponent('org:' + e.org_id)}` }) }} />
            ) : null}

            {!isOrg && certMarks.some((m) => m.startsWith('个人认证')) ? (
              <View className="detail-block">
                <Text className="detail-block__title">个人认证</Text>
                {certMarks
                  .filter((m) => m.startsWith('个人认证'))
                  .map((m) => (
                    <Text key={m} className="detail-block__body" style={{ color: '#1D4ED8' }}>
                      {simplifyPersonalCertMark(m)}
                    </Text>
                  ))}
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

            {!isOrg && (card.target_customers || card.target_channels || card.advantage_field) ? (
              <View className="detail-block">
                <Text className="detail-block__title">专长与合作</Text>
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

            {!isOrg && card.background ? (
              <View className="detail-block">
                <Text className="detail-block__title">个人背景</Text>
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
              {isOwner ? (
                <Button className="btn-secondary" onClick={() => void openCardEditor('mine')}>
                  编辑资料
                </Button>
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
