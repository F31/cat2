import { fontClass } from '../../services/font'
import { useEffect, useMemo, useRef, useState } from 'react'
import Taro, { useDidShow, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Input, Canvas, Image } from '@tarojs/components'
import type { Card, Completion, Member, Me, PersonalOrgEntry } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { consumeAuthBack } from '../../utils/authBack'
import { getToken } from '../../utils/token'
import StateView from '../../components/StateView'
import NavBar from '../../components/NavBar'
import LoginGate from '../../components/LoginGate'
import { useRegionName } from '../../hooks/useRegionName'
import { useMediaURL } from '../../hooks/useMediaURL'
import { useShareCover } from '../../hooks/useShareCover'
import { simplifyOrgRelationMark, simplifyPersonalCertMark } from '../../services/certBadges'
import { useAuthGate } from '../../hooks/useAuthGate'

const LEVEL_LABEL: Record<number, string> = { 1: 'VIP 会员', 2: 'SVIP 会员', 3: 'SVIP 会员' }
const NO_BADGES: string[] = []
const VERIFIED_BADGES: string[] = ['已认证']

// 我的 Tab：名片摘要 + 会员状态 + 完善资料 + 收藏/发布/关注入口。
export default function Mine() {
  const authed = useAuthGate()
  const [card, setCard] = useState<Card | null>(null)
  // 分享路径（带令牌）
  const [sharePath, setSharePath] = useState('')
  // 认证标识（已实名/企业认证…）：分享封面优先展示
  const [personalOrgs, setPersonalOrgs] = useState<PersonalOrgEntry[]>([])
  const [member, setMember] = useState<{ member: Member; active: boolean } | null>(null)
  const [shareCertLine, setShareCertLine] = useState('')
  const [completion, setCompletion] = useState<Completion | null>(null)
  const [userId, setUserId] = useState('')
  const [me, setMe] = useState<Me | null>(null)
  const [contactPhone, setContactPhone] = useState('')
  const [onboardingAvatar, setOnboardingAvatar] = useState('')
  const [avatarFailed, setAvatarFailed] = useState(false)
  const [editingNick, setEditingNick] = useState(false)
  const [nickInput, setNickInput] = useState('')
  const nickRef = useRef('')
  const [savingNick, setSavingNick] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  // 历史数据里昵称/姓名被写成平台占位名，展示时视为「未设置」
  const PLACEHOLDER_NAME = '猫平方用户'
  const cardName = (card?.name ?? '').trim()
  const displayName = cardName && cardName !== PLACEHOLDER_NAME ? cardName : ''
  const nickName = (me?.nickname ?? '').trim()
  const displayNick = nickName && nickName !== PLACEHOLDER_NAME ? nickName : ''
  const phoneMasked = me?.phone_masked ?? ''
  const maskPhone = (p: string) => p.replace(/^(\d{3})\d{4}(\d{4})$/, '$1****$2')
  const phoneDisplay = contactPhone ? maskPhone(contactPhone) : phoneMasked
  const regionName = useRegionName(card?.region_code)
  const avatarID = card?.avatar_file_id || me?.avatar_file_id || onboardingAvatar
  const avatarURL = useMediaURL(avatarID)
  useEffect(() => setAvatarFailed(false), [avatarURL])
  const primaryOrg = personalOrgs[0]
  const showCertShare = card?.visibility_settings?.realname !== false
  const shareIdentity = useMemo(
    () =>
      !showCertShare
        ? ''
        : card?.identity_type === 2
          ? [card?.company, card?.job_title].filter(Boolean).join(' · ')
          : [primaryOrg?.org_name, primaryOrg?.position].filter(Boolean).join(' · '),
    [showCertShare, card?.identity_type, card?.company, card?.job_title, primaryOrg?.org_name, primaryOrg?.position],
  )
  const shareBadges = useMemo(() => {
    const out: string[] = []
    if (card?.identity_type === 2) out.push('已认证')
    else if (me?.realname_status === 1) out.push('已实名')
    if (member?.active) out.push('VIP')
    return out.length > 0 ? out : NO_BADGES
  }, [card?.identity_type, me?.realname_status, member?.active])
  const shareCover = useShareCover('mineShareCover', {
    avatarURL,
    name: displayName || '猫平方名片',
    badges: shareBadges,
    identity: shareIdentity,
    certLine: shareCertLine,
    phone: '',
  })

  const load = async () => {
    setLoading(true)
    try {
      await ensureLogin()
      const [c, m, comp, info, phone, orgsRes, onboarding] = await Promise.all([
        api.getMyCard(),
        api.myMembership(),
        api.getCompletion(),
        api.me(),
        api.myContact().then((r) => r.phone || '').catch(() => ''),
        api.personalOrgs().catch(() => ({ items: [] as PersonalOrgEntry[] })),
        api.myOnboarding().catch(() => null),
      ])
      setCard(c)
      setMember(m)
      setCompletion(comp)
      setMe(info)
      setContactPhone(phone)
      setOnboardingAvatar(onboarding?.avatar_file_id || '')
      // 认证标识（只在已通过时展示），分享封面优先用它们表达身份
      setPersonalOrgs(orgsRes.items ?? [])
      // 预签分享令牌（失败不阻塞页面）
      void api
        .myShareLink()
        .then((r) => setSharePath(r.share_path || ''))
        .catch(() => undefined)
      setUserId(info.id)
      try {
        const selfDetail = await api.getDetail(`${c.identity_type === 2 ? 'org' : 'user'}:${c.user_id}`)
        const marks = selfDetail.cert_marks ?? []
        const line =
          c.identity_type === 2
            ? marks
                .filter((m) => m.startsWith('组织关系认证'))
                .map((m) => simplifyOrgRelationMark(m, c.name))
                .join(' ｜ ')
            : marks
                .filter((m) => m.startsWith('个人认证'))
                .map(simplifyPersonalCertMark)
                .join(' ｜ ')
        setShareCertLine(line ? `${c.identity_type === 2 ? '组织关系' : '个人认证'}：${line}` : '')
      } catch {
        setShareCertLine('')
      }
      setError(false)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  const startEditNick = () => {
    nickRef.current = displayNick
    setNickInput(displayNick)
    setEditingNick(true)
  }

  // 双击顶部昵称进入编辑；单击不响应，避免误触。
  const lastNickTap = useRef(0)
  const onNickTap = () => {
    const now = Date.now()
    if (now - lastNickTap.current < 350) {
      lastNickTap.current = 0
      startEditNick()
      return
    }
    lastNickTap.current = now
  }

  const saveNick = async (raw?: string) => {
    if (savingNick) return
    const value = (raw ?? nickRef.current ?? nickInput).trim()
    if (!value) {
      setEditingNick(false)
      Taro.showToast({ title: '昵称不能为空', icon: 'none' })
      return
    }
    if (Array.from(value).length > 20) {
      Taro.showToast({ title: '昵称最多 20 个字符', icon: 'none' })
      setEditingNick(false)
      return
    }
    setSavingNick(true)
    try {
      const updated = await api.updateMe(value)
      setMe((prev) => (prev ? { ...prev, ...updated } : updated))
      setEditingNick(false)
      Taro.showToast({ title: '昵称已更新', icon: 'success' })
    } catch (e) {
      setEditingNick(false)
      Taro.showToast({ title: e instanceof Error ? e.message : '保存失败', icon: 'none' })
    } finally {
      setSavingNick(false)
    }
  }

  useDidShow(() => {
    consumeAuthBack()
    if (!getToken()) return
    void load()
    void Taro.showShareMenu({ withShareTicket: true }).catch(() => undefined)
  })

  // 静默登录可能在 useDidShow 之后才完成：登录态一变就要补加载，
  // 否则页面会停在"已登录但没有任何数据"的空白态，直到再次切入。
  // 初值取当前登录态，避免首次挂载与 useDidShow 各拉一次。
  const lastAuthed = useRef<boolean>(Boolean(authed))
  useEffect(() => {
    if (lastAuthed.current === authed) return
    lastAuthed.current = authed
    if (authed) void load()
  }, [authed])

  useShareAppMessage(() => {
    const uid = card?.user_id || userId
    return {
      title: displayName ? `${displayName}的名片` : '猫平方名片',
      // 带分享令牌：只有拿到链接的人能看完整资料
      path: sharePath || (uid ? `/pages/card/index?ref=${encodeURIComponent(`user:${uid}`)}` : '/pages/discover/index'),
      imageUrl: shareCover || avatarURL || undefined,
    }
  })

  const memberActive = member?.active ?? false



  if (!authed) {
    return <LoginGate title="我的" description="登录后管理名片、会员、收藏、发布与认证。" />
  }

  return (
    <>
      <Canvas canvasId="mineShareCover" style={{ position: 'fixed', left: '-2000px', top: 0, width: '500px', height: '400px' }} />
      <NavBar
        title="我的"
        actions={[{ label: '设置', onClick: () => Taro.navigateTo({ url: '/pages/settings/index' }) }]}
      />
      <View className={`page ${fontClass()}`}>
      <StateView loading={loading} error={error} onRetry={() => void load()}>
        <View className="profile-head">
          <View className="profile-head__top">
            <View className="profile-head__avatar">
              {avatarURL && !avatarFailed ? (
                <Image
                  className="profile-head__avatar-img"
                  src={avatarURL}
                  mode="aspectFill"
                  onError={() => setAvatarFailed(true)}
                />
              ) : (
                <Text>{(displayName || '猫').slice(0, 1)}</Text>
              )}
            </View>
            <View className="profile-head__main">
              <Text className="profile-head__name">{displayName || '未设置姓名'}</Text>
              <Text className="profile-head__sub">
                {regionName || card?.region_code || '未设置区域'}
                {completion ? ` · 资料完成度 ${completion.tier}/3` : ''}
              </Text>
            </View>
          </View>

          <View className="profile-head__rows">
            <View className="profile-head__row">
              <Text className="profile-head__label">手机号</Text>
              <Text className="profile-head__value">{phoneDisplay || '未绑定'}</Text>
            </View>
            <View className="profile-head__row">
              <Text className="profile-head__label">姓名</Text>
              <Text className="profile-head__value">{displayName || '未设置'}</Text>
            </View>
          </View>

          <View className="profile-head__actions">
            <Text
              className="profile-head__card-link"
              onClick={() => {
                const uid = card?.user_id || userId
                if (!uid) return
                const typ = card?.identity_type === 2 ? 'org' : 'user'
                void Taro.navigateTo({ url: `/pages/card/index?ref=${encodeURIComponent(`${typ}:${uid}`)}` })
              }}
            >
              我的名片 ›
            </Text>
            <Button className="profile-share" openType="share">
              <Text className="profile-share__icon">↗</Text>
            </Button>
          </View>
        </View>

        <View className="member-card">
          <View className="member-card__info">
            <Text className="member-card__title">
              {memberActive ? LEVEL_LABEL[member!.member.level] ?? '会员' : '普通用户'}
            </Text>
            {memberActive ? (
              <Text className="member-card__sub">有效期至 {member!.member.expires_at.slice(0, 10)}</Text>
            ) : (
              <Text className="member-card__sub">开通会员，查看联系方式与核心优势</Text>
            )}
          </View>
          <Text
            className="member-card__action"
            onClick={() => Taro.navigateTo({ url: '/pages/member/open' })}
          >
            {memberActive ? '续费' : '去开通'}
          </Text>
        </View>

        <Text className="menu-section__title">账号与认证</Text>
        <View className="menu">
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/verify/index' })}>
            <Text>猫平方认证</Text>
          </View>
          {memberActive && member?.member.level === 3 ? (
            <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/subaccounts/index' })}>
              <Text>子账号管理</Text>
            </View>
          ) : null}
        </View>

        <Text className="menu-section__title">内容与社交</Text>
        <View className="menu">
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/mine/activities' })}>
            <Text>我的活动</Text>
          </View>
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/content/mine' })}>
            <Text>我的发布</Text>
          </View>
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/circle/mounts' })}>
            <Text>挂载申请</Text>
          </View>
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/social/favorites' })}>
            <Text>我的收藏</Text>
          </View>
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/social/follows' })}>
            <Text>关注与粉丝</Text>
          </View>
        </View>

        <Text className="menu-section__title">服务与设置</Text>
        <View className="menu">
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/feedback/index' })}>
            <Text>用户反馈</Text>
          </View>
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/support/index' })}>
            <Text>客服</Text>
          </View>
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/settings/index' })}>
            <Text>设置</Text>
          </View>
          <View className="menu__item" onClick={() => Taro.navigateTo({ url: '/pages/channel/index' })}>
            <Text>运营商中心</Text>
          </View>
        </View>
      </StateView>
      </View>
    </>
  )
}
