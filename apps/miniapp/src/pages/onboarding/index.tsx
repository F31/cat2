import { fontClass } from '../../services/font'
import { useCallback, useEffect, useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import type { Onboarding } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import FormField from '../../components/FormField'
import Uploader from '../../components/Uploader'
import StateView from '../../components/StateView'

// 身份核验（入驻）：先明显的个人/组织二选一，再按身份填写不同资料。
// 个人只核姓名与头像；组织核全称 + 营业执照（已通过企业/机构认证的组织免传）。
export default function OnboardingPage() {
  const [step, setStep] = useState<'choose' | 'form'>('choose')
  const [identityType, setIdentityType] = useState(1)
  const [name, setName] = useState('')
  const [avatar, setAvatar] = useState('')
  const [orgName, setOrgName] = useState('')
  const [licenses, setLicenses] = useState<string[]>([])
  const [current, setCurrent] = useState<Onboarding | null>(null)
  const [orgCertified, setOrgCertified] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      await ensureLogin()
      const res = await api.myOnboarding()
      setCurrent(res && res.id ? res : null)
      const certs = await api.myCerts().catch(() => ({ items: [] }))
      setOrgCertified(
        (certs.items ?? []).some((c) => (c.cert_type === 4 || c.cert_type === 5) && c.status === 1),
      )
      setError(false)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }, [])

  useDidShow(() => {
    void load()
  })

  useEffect(() => {
    if (current) {
      setIdentityType(current.identity_type || 1)
      setName(current.name || '')
      setAvatar(current.avatar_file_id || '')
      setOrgName(current.org_name || '')
      setLicenses(current.license_file_ids ?? [])
    }
  }, [current])

  const pick = (t: number) => {
    setIdentityType(t)
    setStep('form')
  }

  const submit = async () => {
    if (!name.trim()) {
      Taro.showToast({ title: identityType === 2 ? '请填写联系人姓名' : '请填写姓名/昵称', icon: 'none' })
      return
    }
    if (identityType === 2) {
      if (!orgName.trim()) {
        Taro.showToast({ title: '请填写企业/机构全称', icon: 'none' })
        return
      }
      if (!orgCertified && licenses.length === 0) {
        Taro.showToast({ title: '请上传营业执照或相关资质', icon: 'none' })
        return
      }
    }
    setSubmitting(true)
    try {
      await api.submitOnboarding({
        identity_type: identityType,
        name: name.trim(),
        avatar_file_id: identityType === 1 && avatar ? avatar : undefined,
        org_name: identityType === 2 ? orgName.trim() : undefined,
        license_file_ids: identityType === 2 ? licenses : undefined,
      })
      Taro.showToast({ title: '已提交，等待审核', icon: 'success' })
      setStep('choose')
      void load()
    } catch (e) {
      const msg = e instanceof Error ? e.message.replace(/^profile:\s*/i, '') : ''
      Taro.showToast({ title: msg || '提交失败', icon: 'none' })
    } finally {
      setSubmitting(false)
    }
  }

  const statusCard = () => {
    if (!current) return null
    if (current.status === 0) {
      return (
        <View className="detail-block">
          <Text className="detail-block__title">审核中</Text>
          <Text className="detail-block__body">已提交身份核验，平台会在 1-3 个工作日内完成。</Text>
        </View>
      )
    }
    if (current.status === 1) {
      return (
        <View className="detail-block">
          <Text className="detail-block__title">已完成身份核验</Text>
          <Text className="detail-block__body">可关注/收藏、查看完整名片并使用消息与圈子。</Text>
        </View>
      )
    }
    return (
      <View className="detail-block">
        <Text className="detail-block__title">未通过</Text>
        <Text className="detail-block__body">{current.reject_reason || '资料不足，请核对后重新提交。'}</Text>
      </View>
    )
  }

  // 第一步：明显的二选一
  if (step === 'choose') {
    return (
      <View className={`page ${fontClass()}`}>
        <StateView loading={loading} error={error} onRetry={() => void load()}>
          {statusCard()}
          <View className="detail-block">
            <Text className="detail-block__title">请选择你的身份</Text>
            <Text className="detail-block__body">
              身份核验用于确认「你以什么身份使用平台」，是实名认证之前的必要环节；提交后由平台审核。
            </Text>
          </View>

          <View className="verify-card" onClick={() => pick(1)}>
            <View className="verify-card__icon">人</View>
            <View className="verify-card__body">
              <View className="verify-card__head">
                <Text className="verify-card__title">个人</Text>
                <Text className="verify-card__status">去核验</Text>
              </View>
              <Text className="verify-card__desc">填写姓名（昵称）+ 头像即可；适合以个人身份浏览、关注与合作。</Text>
            </View>
            <Text className="verify-card__arrow">›</Text>
          </View>

          <View className="verify-card" onClick={() => pick(2)}>
            <View className="verify-card__icon">企</View>
            <View className="verify-card__body">
              <View className="verify-card__head">
                <Text className="verify-card__title">企业 / 机构</Text>
                <Text className="verify-card__status">去核验</Text>
              </View>
              <Text className="verify-card__desc">
                填写全称 + 营业执照（已通过企业/机构认证的免传），用于组织名片与组织认证。
              </Text>
            </View>
            <Text className="verify-card__arrow">›</Text>
          </View>
        </StateView>
      </View>
    )
  }

  // 第二步：按身份填写不同资料
  return (
    <View className={`page ${fontClass()}`}>
      <StateView loading={loading} error={error} onRetry={() => void load()}>
        <View className="detail-block">
          <Text className="detail-block__title">{identityType === 2 ? '企业 / 机构资料' : '个人资料'}</Text>
          <Text className="detail-block__body" onClick={() => setStep('choose')}>
            当前选择：{identityType === 2 ? '企业 / 机构' : '个人'}　重选 ›
          </Text>
        </View>

        {identityType === 2 ? (
          <>
            <FormField label="企业 / 机构全称" required value={orgName} onChange={setOrgName} placeholder="与营业执照一致" />
            <FormField label="联系人姓名" required value={name} onChange={setName} placeholder="负责对接的人" />
            {orgCertified ? (
              <Text className="form-field__hint">已通过企业/机构认证：免传营业执照，提交后直接通过。</Text>
            ) : (
              <Uploader
                label="营业执照 / 资质文件（必传）"
                required
                max={3}
                value={licenses}
                onChange={setLicenses}
              />
            )}
          </>
        ) : (
          <>
            <FormField label="姓名 / 昵称" required value={name} onChange={setName} placeholder="真实姓名更易获得信任" />
            <Uploader
              label="头像（建议真实照片，非必填）"
              square
              max={1}
              value={avatar ? [avatar] : []}
              onChange={(v) => setAvatar(v[0] ?? '')}
            />
          </>
        )}

        <Button className="btn-primary" loading={submitting} onClick={() => void submit()}>
          提交审核
        </Button>
        <Text className="form-field__label">
          审核通过后才能关注/收藏、查看完整名片并使用消息；实名认证需在身份核验之后进行。
        </Text>
      </StateView>
    </View>
  )
}
