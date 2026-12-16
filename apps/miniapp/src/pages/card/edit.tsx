import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button, Switch } from '@tarojs/components'
import type { Card, PersonalOrgEntry } from '@catcube/api-client'
import { api, uploadMedia } from '../../services/request'
import { draftOnboard, AI_ONBOARD } from '../../services/ai'
import { ensureLogin } from '../../services/auth'
import AiEntry from '../../ai-entry'
import FormField from '../../components/FormField'
import TagPicker from '../../components/TagPicker'
import Uploader from '../../components/Uploader'
import StateView from '../../components/StateView'
import PersonalOrgList from '../../components/PersonalOrgList'

interface Visibility {
  realname: boolean
  tags: boolean
  follow: boolean
}

const DEFAULT_VISIBILITY: Visibility = { realname: true, tags: true, follow: true }

interface FormState {
  subject_type_code: string
  name: string
  avatar_file_id: string
  region_code: string
  industry_codes: string[]
  need_codes: string[]
  offer_codes: string[]
  advantage_field: string
  background: string
  target_customers: string
  target_channels: string
  core_strength: string
  org_honor: string
  org_delivery: string
  intro: string
  contact_phone: string
}

const EMPTY: FormState = {
  subject_type_code: 'person',
  name: '',
  avatar_file_id: '',
  region_code: '',
  industry_codes: [],
  need_codes: [],
  offer_codes: [],
  advantage_field: '',
  background: '',
  target_customers: '',
  target_channels: '',
  core_strength: '',
  org_honor: '',
  org_delivery: '',
  intro: '',
  contact_phone: '',
}

// AI 一句话入驻入口的提示文案（开关关闭时入口不展示）
// 名片编辑：第二层五项（区域/行业/合作需求/合作供给/简介）+ 增值画像与联系方式。
export default function CardEdit() {
  const [form, setForm] = useState<FormState>(EMPTY)
  const [saving, setSaving] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [avatarBusy, setAvatarBusy] = useState(false)
  const [pendingIdentity, setPendingIdentity] = useState('')
  const [personalOrgs, setPersonalOrgs] = useState<PersonalOrgEntry[]>([])
  const [visibility, setVisibility] = useState<Visibility>(DEFAULT_VISIBILITY)
  // 认证企业改名：待审中的新名称（审核通过后生效）
  const [pendingName, setPendingName] = useState('')
  const [cardName, setCardName] = useState('')
  const set = <K extends keyof FormState>(key: K, v: FormState[K]) => setForm((f) => ({ ...f, [key]: v }))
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

  const load = () => {
    setLoading(true)
    setError(false)
    void (async () => {
      try {
        await ensureLogin()
        const c: Card = await api.getMyCard()
        if (c.identity_type !== 1 && c.identity_type !== 2) {
          await Taro.redirectTo({ url: '/pages/onboarding/index' })
          return
        }
        // 组织身份统一走组织名片编辑页（字段与个人不同，不能混用个人表单）
        if (c.subject_type_code === 'organ' || c.identity_type === 2) {
          await Taro.redirectTo({ url: '/pages/card/org' })
          return
        }
        setPendingName(c.pending_name ?? '')
        setCardName(c.name ?? '')
        // 本人可查看并编辑自己的手机号（接口仅本人可取；不回显给他人）
        const [phone, orgsRes] = await Promise.all([
          api.myContact().then((r) => r.phone || '').catch(() => ''),
          api.personalOrgs().catch(() => ({ items: [] as PersonalOrgEntry[] })),
        ])
        setPersonalOrgs(orgsRes.items ?? [])
        const vis = c.visibility_settings
        if (vis) {
          setVisibility({
            realname: vis.realname ?? true,
            tags: (vis.need ?? true) && (vis.offer ?? true) && (vis.industry ?? true),
            follow: vis.follow ?? true,
          })
        }
        setForm({
          ...EMPTY,
          subject_type_code: c.subject_type_code || 'person',
          name: c.name || '',
          avatar_file_id: c.avatar_file_id || '',
          region_code: c.region_code || '',
          industry_codes: c.industry_codes ?? [],
          need_codes: c.need_codes ?? [],
          offer_codes: c.offer_codes ?? [],
          advantage_field: c.advantage_field ?? '',
          background: c.background ?? '',
          target_customers: c.target_customers ?? '',
          target_channels: c.target_channels ?? '',
          core_strength: c.core_strength ?? '',
          org_honor: c.org_honor ?? '',
          org_delivery: c.org_delivery ?? '',
          intro: c.intro ?? '',
          contact_phone: phone,
        })
        setPendingIdentity(c.pending_identity_status === 1 ? (c.pending_identity_type === 2 ? '企业/机构' : '个人') : '')
      } catch {
        setError(true)
      } finally {
        setLoading(false)
      }
    })()
  }

  useDidShow(() => load())

  const chooseWechatAvatar = async (e: { detail?: { avatarUrl?: string } }) => {
    const url = e.detail?.avatarUrl
    if (!url) return
    setAvatarBusy(true)
    try {
      const fileID = await uploadMedia(url)
      await api.setMyAvatar(fileID)
      set('avatar_file_id', fileID)
      Taro.showToast({ title: '微信头像已保存', icon: 'success' })
    } catch {
      Taro.showToast({ title: '头像保存失败，请重试', icon: 'none' })
    } finally {
      setAvatarBusy(false)
    }
  }

  const save = async () => {
    if (!form.name.trim()) {
      Taro.showToast({ title: '请填写姓名', icon: 'none' })
      return
    }
    if (!form.region_code) {
      Taro.showToast({ title: '请选择所在区域', icon: 'none' })
      return
    }
    if (form.industry_codes.length === 0) {
      Taro.showToast({ title: '请至少选择一个行业', icon: 'none' })
      return
    }
    if (form.need_codes.length === 0) {
      Taro.showToast({ title: '请至少选择一项合作需求', icon: 'none' })
      return
    }
    if (form.offer_codes.length === 0) {
      Taro.showToast({ title: '请至少选择一项合作供给', icon: 'none' })
      return
    }
    setSaving(true)
    try {
      await ensureLogin()
      const updated = await api.updateMyCard({
        subject_type_code: form.subject_type_code,
        name: form.name.trim(),
        avatar_file_id: form.avatar_file_id || undefined,
        region_code: form.region_code || undefined,
        industry_codes: form.industry_codes,
        need_codes: form.need_codes,
        offer_codes: form.offer_codes,
        advantage_field: form.advantage_field || undefined,
        background: form.background || undefined,
        target_customers: form.target_customers || undefined,
        target_channels: form.target_channels || undefined,
        core_strength: form.core_strength || undefined,
        org_honor: form.org_honor || undefined,
        org_delivery: form.org_delivery || undefined,
        intro: form.intro || undefined,
        contact_phone: form.contact_phone || undefined,
        visibility_settings: {
          realname: visibility.realname,
          need: visibility.tags,
          offer: visibility.tags,
          industry: visibility.tags,
          follow: visibility.follow,
        },
      })
      if (((updated.name ?? '').trim()) !== form.name.trim()) {
        Taro.showToast({ title: '姓名未保存，请重试', icon: 'none' })
        return
      }
      if (personalOrgs.length > 0) {
        await api.orderPersonalOrgs(personalOrgs.map((o) => o.id))
      }
      if (updated.pending_identity_status === 1) {
        await Taro.showModal({
          title: '身份变更已提交审核',
          content: `当前身份保持不变；审核通过后将切换为${updated.pending_identity_type === 2 ? '企业/机构' : '个人'}。`,
          showCancel: false,
          confirmText: '知道了',
        })
        void Taro.navigateBack()
        return
      }
      if (updated.realname_required) {
        const r = await Taro.showModal({
          title: '姓名已保存',
          content: '姓名变更需要重新实名认证，认证通过后正式生效。',
          confirmText: '去认证',
          cancelText: '稍后',
        })
        if (r.confirm) void Taro.navigateTo({ url: '/pages/verify/index' })
        else void Taro.navigateBack().catch(() => undefined)
        return
      }
      Taro.showToast({ title: '已保存', icon: 'success' })
      setTimeout(() => Taro.navigateBack(), 600)
    } catch (e) {
      const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      if (code === 60003) {
        const r = await Taro.showModal({
          title: '姓名已实名认证',
          content: '姓名需与身份证信息一致。如需修改，请先重新完成实名认证。',
          confirmText: '去认证',
          cancelText: '取消',
        })
        if (r.confirm) void Taro.navigateTo({ url: '/pages/verify/index' })
      } else {
        Taro.showToast({ title: e instanceof Error && e.message ? e.message : '保存失败', icon: 'none' })
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <StateView loading={loading} error={error} onRetry={() => load()} />
      {!loading && !error ? (
        <>

      {pendingIdentity ? (
        <View className="detail-block">
          <Text className="detail-block__title">身份变更审核中</Text>
          <Text className="detail-block__body">申请切换为{pendingIdentity}，审核通过前仍按当前身份展示。</Text>
        </View>
      ) : null}

      <AiEntry
        flag={AI_ONBOARD}
        hint="一句话介绍，自动生成名片草稿（保存前请确认）"
        placeholder="例如：我是华东重工采购总监，寻找钣金供应商"
        buttonLabel="AI 生成名片草稿"
        unavailableHint="AI 暂不可用，请手动填写"
        run={async (aiText) => {
          const d = await draftOnboard(aiText)
          const patch: Partial<FormState> = {}
          for (const x of d.fields ?? []) {
            if (x.field === 'real_name') patch.name = x.value
            if (x.field === 'intro') patch.intro = x.value
            if (x.field === 'core_strength') patch.core_strength = x.value
            if (x.field === 'background') patch.background = x.value
          }
          if (d.title && !patch.name) patch.name = d.title
          setForm((f) => ({ ...f, ...patch }))
          Taro.showToast({ title: '草稿已生成，请确认后保存', icon: 'none' })
        }}
      />

      <FormField label="姓名" required value={form.name} onChange={(v) => set('name', v)} />
      <Text className="form-field__hint">姓名需与实名认证信息一致；修改姓名需重新认证</Text>
      {/* 已认证企业（组织身份）：改名需后台审核，审核期间仍显示旧名称 */}
      <Text className="form-field__hint">
        {pendingName
          ? `企业名称变更审核中：${pendingName}（通过后生效，当前仍显示「${cardName}」）`
          : '已认证企业的名称变更需后台审核，提交后审核通过才生效'}
      </Text>
      <Uploader label="头像 / Logo" square
        max={1}
        value={form.avatar_file_id ? [form.avatar_file_id] : []}
        onChange={(v) => set('avatar_file_id', v[0] ?? '')}
      />
      <Button
        className="btn-secondary"
        openType="chooseAvatar"
        loading={avatarBusy}
        onChooseAvatar={chooseWechatAvatar as never}
        style={{ marginBottom: '16px' }}
      >
        使用微信头像
      </Button>
      <TagPicker label="区域" required dimension="region" multiple={false} value={form.region_code ? [form.region_code] : []} onChange={(v) => set('region_code', v[0] ?? '')} />
      <TagPicker label="行业" required dimension="industry" value={form.industry_codes} onChange={(v) => set('industry_codes', v)} />
      <TagPicker label="合作需求" required dimension="cooperation_demand" value={form.need_codes} onChange={(v) => set('need_codes', v)} />
      <TagPicker label="合作供给" required dimension="cooperation_supply" value={form.offer_codes} onChange={(v) => set('offer_codes', v)} />
      <Text className="form-field__hint">带 * 的项为必填：区域、行业、合作需求、合作供给至少各选一项。</Text>
      <PersonalOrgList
        entries={personalOrgs}
        title="组织信息"
        hint="在「我的认证 · 个人组织认证」填写与认证；这里只调整展示顺序，不改文字。"
        showStatus
        onReorder={moveOrg}
        onCertifyEntry={certifyOrg}
      />
      {form.subject_type_code === 'organ' ? (
        <>
          <FormField label="主要交付" value={form.org_delivery} onChange={(v) => set('org_delivery', v)} />
          <FormField label="品牌荣誉" value={form.org_honor} onChange={(v) => set('org_honor', v)} />
        </>
      ) : null}
      <FormField label="简介" value={form.intro} multiline onChange={(v) => set('intro', v)} />
      <FormField label="核心优势" value={form.core_strength} multiline onChange={(v) => set('core_strength', v)} />
      <FormField label="优势领域" value={form.advantage_field} onChange={(v) => set('advantage_field', v)} />
      <FormField label="个人背景" value={form.background} onChange={(v) => set('background', v)} />
      <FormField label="目标客户" value={form.target_customers} onChange={(v) => set('target_customers', v)} />
      <FormField label="目标渠道" value={form.target_channels} onChange={(v) => set('target_channels', v)} />
      <FormField label="联系方式" value={form.contact_phone} placeholder="手机号（自己可见，会员可查看）" onChange={(v) => set('contact_phone', v)} />

      <View className="detail-block">
        <Text className="detail-block__title">对外展示设置</Text>
        <View style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '8px 0' }}>
          <Text>展示认证项</Text>
          <Switch checked={visibility.realname} color="#2563EB" onChange={(e) => setVisibility({ ...visibility, realname: e.detail.value })} />
        </View>
        <View style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '8px 0' }}>
          <Text>展示供需标签</Text>
          <Switch checked={visibility.tags} color="#2563EB" onChange={(e) => setVisibility({ ...visibility, tags: e.detail.value })} />
        </View>
        <View style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '8px 0' }}>
          <Text>允许别人关注我</Text>
          <Switch checked={visibility.follow} color="#2563EB" onChange={(e) => setVisibility({ ...visibility, follow: e.detail.value })} />
        </View>
        <Text className="form-field__hint">关闭「展示供需标签」后，广场不再展示行业、合作需求与合作供给。</Text>
      </View>

      <Button className="btn-primary" loading={saving} onClick={() => void save()}>
        保存
      </Button>
        </>
      ) : null}
    </View>
  )
}
