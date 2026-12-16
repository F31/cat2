import { useMemo, useState } from 'react'
import Taro, { useDidShow, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Switch, Canvas } from '@tarojs/components'
import type { Card, Cert, PersonalOrgEntry } from '@catcube/api-client'
import { fontClass } from '../../services/font'
import { api, uploadMedia } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { certLabels } from '../../services/certBadges'
import { useMediaURL } from '../../hooks/useMediaURL'
import FormField from '../../components/FormField'
import TagPicker from '../../components/TagPicker'
import Uploader from '../../components/Uploader'
import StateView from '../../components/StateView'
import { useShareCover } from '../../hooks/useShareCover'
import PersonalOrgList from '../../components/PersonalOrgList'

interface Visibility {
  realname: boolean
  tags: boolean
  follow: boolean
}

const DEFAULT_VISIBILITY: Visibility = { realname: true, tags: true, follow: true }
const DEFAULT_AVATAR = require('../../assets/default-avatar.png')
const NO_BADGES: string[] = []
const VERIFIED_BADGES: string[] = ['已认证']

// 我的名片·个人：入驻资料保存后展示/编辑，含对外展示开关与分享。
export default function MyPersonCard() {
  const [card, setCard] = useState<Card | null>(null)
  // 分享路径（带令牌）
  const [sharePath, setSharePath] = useState('')
  // 认证标识（已实名/企业认证…），分享封面优先展示
  const [badges, setBadges] = useState<string[]>([])
  const [shareCertLine, setShareCertLine] = useState('')
  const [memberActive, setMemberActive] = useState(false)
  const [personalOrgs, setPersonalOrgs] = useState<PersonalOrgEntry[]>([])
  // 企业/机构认证主体换 logo 需后台审核（后端保持旧头像，这里给提示）
  const [orgCertified, setOrgCertified] = useState(false)
  const [avatar, setAvatar] = useState('')
  const [avatarBusy, setAvatarBusy] = useState(false)
  const avatarURL = useMediaURL(avatar)
  const [name, setName] = useState('')
  const [phone, setPhone] = useState('')
  const [region, setRegion] = useState('')
  const [industry, setIndustry] = useState<string[]>([])
  const [need, setNeed] = useState<string[]>([])
  const [offer, setOffer] = useState<string[]>([])
  const [advantage, setAdvantage] = useState('')
  const [background, setBackground] = useState('')
  const [intro, setIntro] = useState('')
  const [visibility, setVisibility] = useState<Visibility>(DEFAULT_VISIBILITY)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [saving, setSaving] = useState(false)

  // 分享封面：姓名 + 认证标识 + 身份信息 + 手机号（不再单独写"个人/企业"，由认证标识表达）
  const primaryOrg = personalOrgs[0]
  const shareIdentity = visibility.realname ? [primaryOrg?.org_name, primaryOrg?.position].filter(Boolean).join(' · ') : ''
  const shareBadges = useMemo(() => {
    const out: string[] = []
    if (badges.includes('已实名')) out.push('已实名')
    if (memberActive) out.push('VIP')
    return out.length > 0 ? out : NO_BADGES
  }, [badges, memberActive])
  const shareCover = useShareCover('cardShareCover', {
    avatarURL,
    name: card?.name || '猫平方名片',
    badges: shareBadges,
    identity: shareIdentity,
    certLine: visibility.realname ? shareCertLine : '',
    phone: '',
  })

  const load = async () => {
    setLoading(true)
    setError(false)
    try {
      await ensureLogin()
      const c = await api.getMyCard()
      if (c.identity_type !== 1 && c.identity_type !== 2) {
        await Taro.redirectTo({ url: '/pages/onboarding/index' })
        return
      }
      if (c.subject_type_code === 'organ' || c.identity_type === 2) {
        await Taro.redirectTo({ url: '/pages/card/org' })
        return
      }
      const contact = await api.myContact().then((r) => r.phone || '').catch(() => '')
      // 认证标识：分享封面优先展示（已实名/企业认证…）
      const [certs, orgsRes, mem] = await Promise.all([
        api.myCerts().catch(() => ({ items: [] as Cert[] })),
        api.personalOrgs().catch(() => ({ items: [] as PersonalOrgEntry[] })),
        api.myMembership().catch(() => null),
      ])
      setBadges(certLabels(certs.items ?? []))
      setMemberActive(Boolean(mem?.active && (mem?.member?.level ?? 0) > 0))
      const type2Cert = (certs.items ?? []).find((x) => x.cert_type === 2 && x.status === 1)
      const certText = type2Cert
        ? [type2Cert.extra?.industry, type2Cert.extra?.identity_label].filter(Boolean).join('·')
        : ''
      setShareCertLine(c.visibility_settings?.realname !== false && certText ? `个人认证：${certText}` : '')
      setPersonalOrgs(orgsRes.items ?? [])
      setOrgCertified(
        (certs.items ?? []).some((c) => (c.cert_type === 4 || c.cert_type === 5) && c.status === 1),
      )
      // 预签分享令牌（失败不阻塞页面）
      void api
        .myShareLink()
        .then((r) => setSharePath(r.share_path || ''))
        .catch(() => undefined)
      setCard(c)
      setAvatar(c.avatar_file_id ?? '')
      setName(c.name ?? '')
      setPhone(contact)
      setRegion(c.region_code ?? '')
      setIndustry(c.industry_codes ?? [])
      setNeed(c.need_codes ?? [])
      setOffer(c.offer_codes ?? [])
      setAdvantage(c.advantage_field ?? '')
      setBackground(c.background ?? '')
      setIntro(c.intro ?? '')
      const vis = c.visibility_settings
      if (vis) {
        setVisibility({
          realname: vis.realname ?? true,
          tags: (vis.need ?? true) && (vis.offer ?? true) && (vis.industry ?? true),
          follow: vis.follow ?? true,
        })
      }
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useDidShow(() => {
    void load()
  })

  useShareAppMessage(() => ({
    title: `${card?.name || '我的'}的名片`,
    // 带分享令牌：只有拿到链接的人能看完整资料
    path: sharePath || `/pages/card/index?ref=${encodeURIComponent(`user:${card?.user_id ?? ''}`)}`,
    imageUrl: shareCover || avatarURL || DEFAULT_AVATAR,
  }))

  const chooseWechatAvatar = async (e: { detail?: { avatarUrl?: string } }) => {
    const url = e.detail?.avatarUrl
    if (!url) return
    setAvatarBusy(true)
    try {
      const fileID = await uploadMedia(url)
      await api.setMyAvatar(fileID)
      if (orgCertified) {
        // 已认证主体：后台审核通过后才替换 logo
        Taro.showToast({ title: '已提交审核，通过后生效', icon: 'none' })
        return
      }
      setAvatar(fileID)
      Taro.showToast({ title: '微信头像已保存', icon: 'success' })
    } catch {
      Taro.showToast({ title: '头像保存失败，请重试', icon: 'none' })
    } finally {
      setAvatarBusy(false)
    }
  }

  const save = async () => {
    if (!card) return
    if (!name.trim()) {
      Taro.showToast({ title: '请填写姓名', icon: 'none' })
      return
    }
    if (offer.length === 0 || need.length === 0 || !intro.trim()) {
      Taro.showToast({ title: '请填写合作需求、合作提供与个人简介', icon: 'none' })
      return
    }
    setSaving(true)
    try {
      const updated = await api.updateMyCard({
        subject_type_code: 'person',
        name: name.trim(),
        avatar_file_id: avatar || undefined,
        region_code: region || undefined,
        industry_codes: industry,
        need_codes: need,
        offer_codes: offer,
        advantage_field: advantage || undefined,
        background,
        target_customers: card.target_customers,
        target_channels: card.target_channels,
        core_strength: card.core_strength,
        intro,
        contact_phone: phone || undefined,
        visibility_settings: {
          realname: visibility.realname,
          need: visibility.tags,
          offer: visibility.tags,
          industry: visibility.tags,
          follow: visibility.follow,
        },
      })
      if (personalOrgs.length > 0) {
        await api.orderPersonalOrgs(personalOrgs.map((o) => o.id))
      }
      setCard(updated)
      Taro.showToast({ title: '名片已保存', icon: 'success' })
      setTimeout(() => void Taro.navigateBack().catch(() => undefined), 600)
    } catch (e) {
      Taro.showToast({ title: e instanceof Error && e.message ? e.message : '保存失败', icon: 'none' })
    } finally {
      setSaving(false)
    }
  }

  const certifyOrg = (entry: PersonalOrgEntry) => {
    if (!entry.id) return
    void Taro.navigateTo({ url: `/pages/verify/person-enterprise?id=${encodeURIComponent(entry.id)}` })
  }
  const moveOrg = (from: number, to: number) => {
    if (to < 0 || to >= personalOrgs.length) return
    setPersonalOrgs((list) => {
      const next = [...list]
      ;[next[from], next[to]] = [next[to], next[from]]
      return next
    })
  }

  return (
    <View className={`card-mine ${fontClass()}`}>
      <Canvas canvasId="cardShareCover" style={{ position: 'fixed', left: '-2000px', top: 0, width: '500px', height: '400px' }} />
      <StateView loading={loading} error={error} onRetry={() => void load()}>
      <View className="card-mine__head">
        <Text className="card-mine__title">我的名片 · 个人</Text>
        <Text className="card-mine__badge">个人身份</Text>
      </View>

      {visibility.realname && shareCertLine ? (
        <View className="detail-block">
          <Text className="detail-block__title">个人认证</Text>
          <Text className="detail-block__body" style={{ color: '#1D4ED8' }}>{shareCertLine.replace(/^个人认证：/, '')}</Text>
        </View>
      ) : null}

        <Uploader label="头像（上传后展示在广场卡片与名片详情）" square max={1} value={avatar ? [avatar] : []} onChange={(v) => setAvatar(v[0] ?? '')} />
      <Button
        className="btn-secondary"
        openType="chooseAvatar"
        loading={avatarBusy}
        onChooseAvatar={chooseWechatAvatar as never}
        style={{ marginBottom: '16px' }}
      >
        使用微信头像
      </Button>
        <FormField label="姓名" required value={name} onChange={setName} placeholder="真实姓名或常用称呼" />
        <FormField label="手机号" value={phone} onChange={setPhone} placeholder="联系方式，仅会员可查看" />
        <TagPicker label="所在区域" dimension="region" multiple={false} value={region ? [region] : []} onChange={(v) => setRegion(v[0] ?? '')} />
        <TagPicker label="所属行业" dimension="industry" value={industry} onChange={setIndustry} />
        <TagPicker label="合作需求" dimension="cooperation_demand" required value={need} onChange={setNeed} />
        <TagPicker label="合作提供" dimension="cooperation_supply" required value={offer} onChange={setOffer} />
        <PersonalOrgList
          entries={personalOrgs}
          title="组织信息"
          hint="在「我的认证 · 个人组织认证」填写与认证；这里只调整展示顺序，不改文字。"
          showStatus
          onReorder={moveOrg}
          onCertifyEntry={certifyOrg}
        />
        <FormField label="个人优势领域" value={advantage} onChange={setAdvantage} placeholder="如：产业基金 / 园区落地" />
        <FormField label="个人背景（选填）" value={background} onChange={setBackground} placeholder="如：某公司创始人" />

        <FormField
          label="个人简介"
          required
          value={intro}
          onChange={setIntro}
          multiline
          maxLength={500}
          placeholder="介绍一下你自己"
        />
        <Text className="card-mine__counter">{intro.length}/500</Text>

        <Text className="card-mine__section">对外展示设置</Text>
        <View className="card-mine__switch-card">
          <View className="card-mine__switch-row">
            <Text>展示认证项</Text>
            <Switch checked={visibility.realname} color="#2563EB" onChange={(e) => setVisibility({ ...visibility, realname: e.detail.value })} />
          </View>
          <View className="card-mine__switch-row">
            <Text>展示供需标签</Text>
            <Switch checked={visibility.tags} color="#2563EB" onChange={(e) => setVisibility({ ...visibility, tags: e.detail.value })} />
          </View>
          <View className="card-mine__switch-row">
            <Text>允许别人关注我</Text>
            <Switch checked={visibility.follow} color="#2563EB" onChange={(e) => setVisibility({ ...visibility, follow: e.detail.value })} />
          </View>
        </View>

        <Button className="btn-primary card-mine__save" loading={saving} onClick={() => void save()}>
          保存名片
        </Button>
        <Button
          className="btn-secondary"
          style={{ marginTop: '16px' }}
          onClick={() => {
            if (!card?.user_id) return
            void Taro.navigateTo({ url: `/pages/card/index?ref=${encodeURIComponent(`user:${card.user_id}`)}` })
          }}
        >
          查看名片预览
        </Button>
        <Button className="card-mine__share" openType="share">
          分享我的名片到微信
        </Button>
      </StateView>
    </View>
  )
}
