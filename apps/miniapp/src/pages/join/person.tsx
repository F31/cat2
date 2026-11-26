import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'
import { View, Text, Button, Picker } from '@tarojs/components'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import FormField from '../../components/FormField'
import TagPicker from '../../components/TagPicker'

const ADVANTAGES = ['产业基金', '园区落地', '技术开发', '市场渠道', '政府资源', '供应链', '品牌营销', '企业服务', '其他']
const BACKGROUNDS = ['商业经营', '技术研发', '投资', '园区招商', '企业服务', '学术科研', '其他']

// 个人入驻：分三步渐进采集，任意步骤可暂存或跳过。
export default function JoinPerson() {
  const [name, setName] = useState('')
  const [region, setRegion] = useState('')
  const [industry, setIndustry] = useState<string[]>([])
  const [advantage, setAdvantage] = useState('')
  const [need, setNeed] = useState<string[]>([])
  const [offer, setOffer] = useState<string[]>([])
  const [background, setBackground] = useState('')
  const [intro, setIntro] = useState('')
  const [step, setStep] = useState(1)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    void (async () => {
      try {
        await ensureLogin()
        const [me, card] = await Promise.all([api.me(), api.getMyCard().catch(() => null)])
        setName(card?.name || me.nickname || '')
        if (card) {
          setRegion(card.region_code ?? '')
          setIndustry(card.industry_codes ?? [])
          setAdvantage(card.advantage_field ?? '')
          setNeed(card.need_codes ?? [])
          setOffer(card.offer_codes ?? [])
          setBackground(card.background ?? '')
          setIntro(card.intro ?? '')
          if (!card.region_code || !(card.industry_codes ?? []).length) setStep(1)
          else if (!(card.need_codes ?? []).length || !(card.offer_codes ?? []).length) setStep(2)
          else setStep(3)
        }
      } catch {
        /* 提交时再提示 */
      }
    })()
  }, [])

  const validateStep = (s: number) => {
    if (s === 1 && (!region || industry.length === 0)) return '请选择所在区域与所属行业'
    if (s === 2 && (need.length === 0 || offer.length === 0)) return '请选择合作需求与合作提供'
    if (s === 3 && (!advantage || !intro.trim())) return '请填写个人优势领域与个人简介'
    return ''
  }

  const persist = async () => {
    if (!name.trim()) {
      Taro.showToast({ title: '请先完善账号昵称或实名信息', icon: 'none' })
      return false
    }
    await ensureLogin()
    await api.updateMyCard({
      subject_type_code: 'person',
      name: name.trim(),
      region_code: region || undefined,
      industry_codes: industry,
      advantage_field: advantage || undefined,
      need_codes: need,
      offer_codes: offer,
      background: background || undefined,
      intro: intro || undefined,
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
      Taro.showToast({ title: '入驻资料已保存', icon: 'success' })
      setTimeout(() => Taro.redirectTo({ url: '/pages/card/mine' }), 600)
    } catch {
      Taro.showToast({ title: '保存失败，请重试', icon: 'none' })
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
    <View className={`join-person ${fontClass()}`}>
      <Text className="join-person__title">个人入驻</Text>
      <View className="join-progress">
        <View className="join-progress__bar"><View className="join-progress__fill" style={{ width: `${(step / 3) * 100}%` }} /></View>
        <Text className="join-progress__text">第 {step}/3 步 · 画像完成度 {Math.round((step / 3) * 100)}%</Text>
      </View>

      {step === 1 ? (
        <>
          <TagPicker label="所在区域" dimension="region" multiple={false} required value={region ? [region] : []} onChange={(v) => setRegion(v[0] ?? '')} />
          <TagPicker label="所属行业" dimension="industry" required value={industry} onChange={setIndustry} />
        </>
      ) : null}

      {step === 2 ? (
        <>
          <TagPicker label="合作需求" dimension="cooperation_demand" required value={need} onChange={setNeed} />
          <TagPicker label="合作提供" dimension="cooperation_supply" required value={offer} onChange={setOffer} />
        </>
      ) : null}

      {step === 3 ? (
        <>
          <View className="form-field">
            <View className="form-field__head">
              <Text className="form-field__label">
                个人优势领域<Text className="form-field__req">*</Text>
              </Text>
            </View>
            <Picker mode="selector" range={ADVANTAGES} value={Math.max(0, ADVANTAGES.indexOf(advantage))} onChange={(e) => setAdvantage(ADVANTAGES[Number(e.detail.value)] ?? '')}>
              <View className={advantage ? 'org-picker' : 'org-picker org-picker--placeholder'}>
                <Text>{advantage || '请选择个人优势领域'}</Text>
                <Text className="org-picker__arrow">›</Text>
              </View>
            </Picker>
          </View>
          <View className="form-field">
            <View className="form-field__head">
              <Text className="form-field__label">背景身份（选填）</Text>
            </View>
            <Picker mode="selector" range={BACKGROUNDS} value={Math.max(0, BACKGROUNDS.indexOf(background))} onChange={(e) => setBackground(BACKGROUNDS[Number(e.detail.value)] ?? '')}>
              <View className={background ? 'org-picker' : 'org-picker org-picker--placeholder'}>
                <Text>{background || '请选择背景身份'}</Text>
                <Text className="org-picker__arrow">›</Text>
              </View>
            </Picker>
          </View>
          <FormField label="个人简介" required value={intro} onChange={setIntro} multiline maxLength={500} placeholder="介绍一下你自己（≤500 字）" />
          <Text className="join-person__counter">{intro.length}/500</Text>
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
