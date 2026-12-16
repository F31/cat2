import { useMemo, useState } from 'react'
import Taro, { useDidShow, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Switch, Picker, Canvas } from '@tarojs/components'
import type { Card } from '@catcube/api-client'
import { fontClass } from '../../services/font'
import { api, uploadMedia } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import FormField from '../../components/FormField'
import TagPicker from '../../components/TagPicker'
import Uploader from '../../components/Uploader'
import StateView from '../../components/StateView'
import { useMediaURL } from '../../hooks/useMediaURL'
import { useShareCover } from '../../hooks/useShareCover'
import { simplifyOrgRelationMark } from '../../services/certBadges'

interface Visibility {
  realname: boolean
  tags: boolean
  follow: boolean
}

const DEFAULT_VISIBILITY: Visibility = { realname: true, tags: true, follow: true }
const NO_BADGES: string[] = []
const VERIFIED_BADGES: string[] = ['已认证']
const ORG_TYPES = ['企业', '商协会', '校友会', '高校', '科研机构', '服务机构', '其他']
const ORG_TYPE_LABELS: Record<string, string> = {
  company: '企业', institution: '机构', association: '商协会', alumni: '校友会',
  research: '科研机构', service_org: '服务机构', gov_service: '服务机构', other: '其他',
}
const orgTypeLabel = (raw?: string) => (raw ? ORG_TYPE_LABELS[raw] ?? raw : '')

// 我的名片·组织：组织入驻保存后展示/编辑。
export default function MyOrgCard() {
  const [card, setCard] = useState<Card | null>(null)
  const [avatar, setAvatar] = useState('')
  const [avatarBusy, setAvatarBusy] = useState(false)
  const [name, setName] = useState('')
  const [phone, setPhone] = useState('')
  const [region, setRegion] = useState('')
  const [industry, setIndustry] = useState<string[]>([])
  const [need, setNeed] = useState<string[]>([])
  const [orgType, setOrgType] = useState('')
  const [quals, setQuals] = useState<string[]>([])
  const [delivery, setDelivery] = useState('')
  const [honor, setHonor] = useState('')
  const [core, setCore] = useState('')
  const [intro, setIntro] = useState('')
  const [visibility, setVisibility] = useState<Visibility>(DEFAULT_VISIBILITY)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [saving, setSaving] = useState(false)
  const [sharePath, setSharePath] = useState('')
  const [shareCertLine, setShareCertLine] = useState('')
  const [memberActive, setMemberActive] = useState(false)
  const avatarURL = useMediaURL(avatar)
  const shareBadges = useMemo(() => {
    const out: string[] = ['已认证']
    if (memberActive) out.push('VIP')
    return out
  }, [memberActive])
  const shareCover = useShareCover('cardOrgShareCover', {
    avatarURL,
    name: card?.name || '我的组织',
    badges: shareBadges,
    identity: '',
    certLine: shareCertLine,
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
      if (c.subject_type_code === 'person' || c.identity_type === 1) {
        await Taro.redirectTo({ url: '/pages/card/mine' })
        return
      }
      const [contact, mem] = await Promise.all([
        api.myContact().then((r) => r.phone || '').catch(() => ''),
        api.myMembership().catch(() => null),
      ])
      setMemberActive(Boolean(mem?.active && (mem?.member?.level ?? 0) > 0))
      try {
        const selfDetail = await api.getDetail(`org:${c.user_id}`)
        const relations = (selfDetail.cert_marks ?? [])
          .filter((m) => m.startsWith('组织关系认证'))
          .map((m) => simplifyOrgRelationMark(m, c.name))
        setShareCertLine(relations.length > 0 ? `组织关系：${relations.join(' ｜ ')}` : '')
      } catch {
        setShareCertLine('')
      }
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
      setOrgType(orgTypeLabel(c.org_type_code))
      setQuals(c.qualification_file_ids ?? [])
      setDelivery(c.org_delivery ?? '')
      setHonor(c.org_honor ?? '')
      setCore(c.core_strength ?? '')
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
    path: sharePath || `/pages/card/index?ref=${encodeURIComponent(`org:${card?.user_id ?? ''}`)}`,
    imageUrl: shareCover || avatarURL || undefined,
  }))

  const chooseWechatAvatar = async (e: { detail?: { avatarUrl?: string } }) => {
    const url = e.detail?.avatarUrl
    if (!url) return
    setAvatarBusy(true)
    try {
      const fileID = await uploadMedia(url)
      await api.setMyAvatar(fileID)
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
    if (!name.trim() || !delivery.trim() || !intro.trim()) {
      Taro.showToast({ title: '请填写组织名称、主要交付与组织简介', icon: 'none' })
      return
    }
    setSaving(true)
    try {
      const updated = await api.updateMyCard({
        subject_type_code: 'organ',
        org_type_code: orgType || undefined,
        name: name.trim(),
        avatar_file_id: avatar || undefined,
        region_code: region || undefined,
        industry_codes: industry,
        need_codes: need,
        offer_codes: card.offer_codes,
        org_delivery: delivery,
        org_honor: honor,
        core_strength: core,
        intro,
        qualification_file_ids: quals,
        contact_phone: phone || undefined,
        visibility_settings: {
          realname: visibility.realname,
          need: visibility.tags,
          offer: visibility.tags,
          industry: visibility.tags,
          follow: visibility.follow,
        },
      })
      setCard(updated)
      Taro.showToast({ title: '名片已保存', icon: 'success' })
      setTimeout(() => void Taro.navigateBack().catch(() => undefined), 600)
    } catch (e) {
      Taro.showToast({ title: e instanceof Error && e.message ? e.message : '保存失败', icon: 'none' })
    } finally {
      setSaving(false)
    }
  }

  return (
    <View className={`card-mine ${fontClass()}`}>
      <Canvas canvasId="cardOrgShareCover" style={{ position: 'fixed', left: '-2000px', top: 0, width: '500px', height: '400px' }} />
      <View className="card-mine__head">
        <Text className="card-mine__title">我的名片 · 组织</Text>
        <Text className="card-mine__badge">组织身份</Text>
      </View>

      <StateView loading={loading} error={error} onRetry={() => void load()}>
        {visibility.realname && shareCertLine ? (
          <View className="detail-block">
            <Text className="detail-block__title">组织关系</Text>
            <Text className="detail-block__body" style={{ color: '#1D4ED8' }}>{shareCertLine.replace(/^组织关系：/, '')}</Text>
          </View>
        ) : null}
        <Uploader label="组织 Logo（上传后展示在广场卡片与名片详情）" square max={1} value={avatar ? [avatar] : []} onChange={(v) => setAvatar(v[0] ?? '')} />
      <Button
        className="btn-secondary"
        openType="chooseAvatar"
        loading={avatarBusy}
        onChooseAvatar={chooseWechatAvatar as never}
        style={{ marginBottom: '16px' }}
      >
        使用微信头像作为 Logo
      </Button>
        <FormField label="组织名称" required value={name} onChange={setName} placeholder="与营业执照或官方资质文件一致" />
        <FormField label="手机号" value={phone} onChange={setPhone} placeholder="联系方式，仅会员可查看" />
        <TagPicker label="所在区域" dimension="region" multiple={false} value={region ? [region] : []} onChange={(v) => setRegion(v[0] ?? '')} />
        <TagPicker label="所属行业" dimension="industry" value={industry} onChange={setIndustry} />
        <View className="form-field">
          <View className="form-field__head"><Text className="form-field__label">组织类型</Text></View>
          <Picker mode="selector" range={ORG_TYPES} value={Math.max(0, ORG_TYPES.indexOf(orgType))} onChange={(e) => setOrgType(ORG_TYPES[Number(e.detail.value)] ?? '')}>
            <View className={orgType ? 'org-picker' : 'org-picker org-picker--placeholder'}>
              <Text>{orgType || '请选择组织类型'}</Text>
              <Text className="org-picker__arrow">›</Text>
            </View>
          </Picker>
        </View>
        <TagPicker label="合作需求" dimension="cooperation_demand" value={need} onChange={setNeed} />
        <FormField label="主要交付" required value={delivery} onChange={setDelivery} placeholder="组织可交付的核心成果" />
        <FormField label="品牌荣誉（选填）" value={honor} onChange={setHonor} placeholder="如：国家级专精特新" />
        <FormField label="核心业务优势（选填）" value={core} onChange={setCore} multiline maxLength={2000} placeholder="组织的核心差异化能力" />
        <Uploader label="资质证明" max={3} value={quals} onChange={setQuals} />

        <FormField
          label="组织简介"
          required
          value={intro}
          onChange={setIntro}
          multiline
          maxLength={5000}
          placeholder="组织介绍（≤5000 字）"
        />
        <Text className="card-mine__counter">{intro.length}/5000</Text>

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
            void Taro.navigateTo({ url: `/pages/card/index?ref=${encodeURIComponent(`org:${card.user_id}`)}` })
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
