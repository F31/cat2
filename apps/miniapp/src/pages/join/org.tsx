import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'
import { View, Text, Button, Picker } from '@tarojs/components'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import FormField from '../../components/FormField'
import TagPicker from '../../components/TagPicker'
import Uploader from '../../components/Uploader'

const ORG_TYPES = ['企业', '商协会', '校友会', '高校科研', '服务机构']
const HONORS = ['专精特新', '高新技术企业', '国家级', '省级', '市级', '行业标杆', '其他']

// 组织入驻：分三步渐进采集，任意步骤可暂存或跳过。
export default function JoinOrg() {
  const [name, setName] = useState('')
  const [region, setRegion] = useState('')
  const [industry, setIndustry] = useState<string[]>([])
  const [delivery, setDelivery] = useState<string[]>([])
  const [need, setNeed] = useState<string[]>([])
  const [honor, setHonor] = useState('')
  const [orgType, setOrgType] = useState('')
  const [core, setCore] = useState('')
  const [intro, setIntro] = useState('')
  const [quals, setQuals] = useState<string[]>([])
  const [step, setStep] = useState(1)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    void (async () => {
      try {
        await ensureLogin()
        const card = await api.getMyCard().catch(() => null)
        if (!card || card.subject_type_code !== 'organ') return
        setName(card.name ?? '')
        setRegion(card.region_code ?? '')
        setIndustry(card.industry_codes ?? [])
        setNeed(card.need_codes ?? [])
        setDelivery(card.offer_codes ?? [])
        setHonor(card.org_honor ?? '')
        setOrgType(card.org_type_code ?? '')
        setCore(card.core_strength ?? '')
        setIntro(card.intro ?? '')
        setQuals(card.qualification_file_ids ?? [])
        if (!card.name || !card.region_code || !(card.industry_codes ?? []).length || !card.org_type_code) setStep(1)
        else if (!(card.offer_codes ?? []).length || !(card.need_codes ?? []).length) setStep(2)
        else setStep(3)
      } catch {
        /* 提交时再提示 */
      }
    })()
  }, [])

  const validateStep = (s: number) => {
    if (s === 1 && (!name.trim() || !region || industry.length === 0 || !orgType)) return '请填写组织名称、区域、行业和组织类型'
    if (s === 2 && (delivery.length === 0 || need.length === 0)) return '请选择主要交付与合作需求'
    if (s === 3 && (quals.length === 0 || !intro.trim())) return '请上传资质证明并填写组织简介'
    return ''
  }

  const persist = async () => {
    if (!name.trim()) {
      Taro.showToast({ title: '请先填写组织名称', icon: 'none' })
      return false
    }
    await ensureLogin()
    await api.updateMyCard({
      subject_type_code: 'organ',
      org_type_code: orgType || undefined,
      name: name.trim(),
      region_code: region || undefined,
      industry_codes: industry,
      need_codes: need,
      offer_codes: delivery,
      org_delivery: delivery.join('、') || undefined,
      org_honor: honor || undefined,
      core_strength: core || undefined,
      intro: intro || undefined,
      qualification_file_ids: quals,
    })
    return true
  }

  const next = () => {
    const msg = validateStep(step)
    if (msg) {
      Taro.showToast({ title: msg, icon: 'none' })
      return
    }
    setStep((s) => Math.min(3, s + 1))
  }

  const finish = async () => {
    const msg = validateStep(1) || validateStep(2) || validateStep(3)
    if (msg) {
      Taro.showToast({ title: msg, icon: 'none' })
      return
    }
    setSaving(true)
    try {
      if (!(await persist())) return
      Taro.showToast({ title: '组织入驻已提交', icon: 'success' })
      setTimeout(() => Taro.redirectTo({ url: '/pages/card/org' }), 600)
    } catch (e) {
      Taro.showToast({ title: e instanceof Error && e.message ? e.message : '保存失败，请重试', icon: 'none' })
    } finally {
      setSaving(false)
    }
  }

  const skip = async () => {
    setSaving(true)
    try {
      await persist().catch(() => false)
    } finally {
      setSaving(false)
      void Taro.switchTab({ url: '/pages/discover/index' }).catch(() => {
        void Taro.reLaunch({ url: '/pages/discover/index' })
      })
    }
  }

  return (
    <View className={`join-person join-org ${fontClass()}`}>
      <Text className="join-person__title">组织入驻</Text>
      <View className="join-progress">
        <View className="join-progress__bar"><View className="join-progress__fill" style={{ width: `${(step / 3) * 100}%` }} /></View>
        <Text className="join-progress__text">第 {step}/3 步 · 画像完成度 {Math.round((step / 3) * 100)}%</Text>
      </View>

      {step === 1 ? (
        <>
          <FormField label="组织名称" required value={name} onChange={setName} placeholder="与营业执照或官方资质文件一致" />
          <TagPicker label="所属区域" dimension="region" multiple={false} required value={region ? [region] : []} onChange={(v) => setRegion(v[0] ?? '')} />
          <TagPicker label="所属行业" dimension="industry" required value={industry} onChange={setIndustry} />
          <View className="form-field">
            <View className="form-field__head">
              <Text className="form-field__label">组织类型<Text className="form-field__req">*</Text></Text>
            </View>
            <Picker mode="selector" range={ORG_TYPES} value={Math.max(0, ORG_TYPES.indexOf(orgType))} onChange={(e) => setOrgType(ORG_TYPES[Number(e.detail.value)] ?? '')}>
              <View className={orgType ? 'org-picker' : 'org-picker org-picker--placeholder'}>
                <Text>{orgType || '请选择组织类型'}</Text>
                <Text className="org-picker__arrow">›</Text>
              </View>
            </Picker>
          </View>
        </>
      ) : null}

      {step === 2 ? (
        <>
          <TagPicker label="主要交付" dimension="cooperation_supply" required value={delivery} onChange={setDelivery} />
          <TagPicker label="合作需求" dimension="cooperation_demand" required value={need} onChange={setNeed} />
        </>
      ) : null}

      {step === 3 ? (
        <>
          <View className="form-field">
            <View className="form-field__head">
              <Text className="form-field__label">品牌荣誉（选填）</Text>
            </View>
            <Picker mode="selector" range={HONORS} value={Math.max(0, HONORS.indexOf(honor))} onChange={(e) => setHonor(HONORS[Number(e.detail.value)] ?? '')}>
              <View className={honor ? 'org-picker' : 'org-picker org-picker--placeholder'}>
                <Text>{honor || '请选择品牌荣誉'}</Text>
                <Text className="org-picker__arrow">›</Text>
              </View>
            </Picker>
          </View>
          <View className="form-field">
            <View className="form-field__head">
              <Text className="form-field__label">资质证明<Text className="form-field__req">*</Text></Text>
            </View>
            <Uploader label="" max={3} value={quals} onChange={setQuals} />
            <Text className="org-hint">企业传营业执照；商协会 / 校友会 / 高校科研 / 服务机构传登记证书或批准文件。</Text>
          </View>
          <FormField label="核心业务优势（选填）" value={core} onChange={setCore} multiline maxLength={2000} placeholder="组织的核心差异化能力，最多 2000 字" />
          <FormField label="组织简介" required value={intro} onChange={setIntro} multiline maxLength={5000} placeholder="组织介绍（≤5000 字）" />
          <Text className="join-person__counter">{intro.length}/5000</Text>
        </>
      ) : null}

      <View className="join-steps">
        {step > 1 ? <Button className="btn-secondary join-steps__btn" onClick={() => setStep((s) => s - 1)}>上一步</Button> : null}
        {step < 3 ? (
          <Button className="btn-primary join-steps__btn" onClick={next}>下一步</Button>
        ) : (
          <Button className="btn-primary join-steps__btn" loading={saving} onClick={() => void finish()}>完成入驻</Button>
        )}
      </View>
      <Button className="join-skip" loading={saving} onClick={() => void skip()}>跳过，稍后完善</Button>
    </View>
  )
}
