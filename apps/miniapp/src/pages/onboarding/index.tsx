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

// 入驻（身份真实性）审核：个人只核"姓名+头像"，组织必须核营业执照/资质。
// 通过后才有 关注/收藏、加入圈子、查看完整名片的权益；驳回退回注册用户权限。
export default function OnboardingPage() {
  const [identityType, setIdentityType] = useState(1)
  const [name, setName] = useState('')
  const [avatar, setAvatar] = useState('')
  const [orgName, setOrgName] = useState('')
  const [licenses, setLicenses] = useState<string[]>([])
  const [current, setCurrent] = useState<Onboarding | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  // 企业/机构认证通过的组织：入驻免执照（复用认证结果）
  const [orgCertified, setOrgCertified] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      await ensureLogin()
      const res = await api.myOnboarding()
      setCurrent(res && res.id ? res : null)
      // 已通过企业/机构认证的组织：入驻直接通过，不再重复上传执照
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

  const submit = async () => {
    if (!name.trim()) {
      Taro.showToast({ title: '请填写姓名/昵称', icon: 'none' })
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
        avatar_file_id: avatar || undefined,
        org_name: identityType === 2 ? orgName.trim() : undefined,
        license_file_ids: identityType === 2 ? licenses : undefined,
      })
      Taro.showToast({ title: '已提交，等待审核', icon: 'success' })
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
          <Text className="detail-block__body">已提交入驻申请，平台会在 1-3 个工作日内完成核验。</Text>
        </View>
      )
    }
    if (current.status === 1) {
      return (
        <View className="detail-block">
          <Text className="detail-block__title">已入驻</Text>
          <Text className="detail-block__body">身份核验已通过，可关注、收藏、加入圈子并查看完整名片。</Text>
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

  return (
    <View className={`page ${fontClass()}`}>
      <StateView loading={loading} error={error} onRetry={() => void load()}>
        {statusCard()}
        <View className="detail-block">
          <Text className="detail-block__title">身份选择</Text>
          <View className="circle-seg">
            <Text
              className={identityType === 1 ? 'circle-seg__item circle-seg__item--active' : 'circle-seg__item'}
              onClick={() => setIdentityType(1)}
            >
              个人
            </Text>
            <Text
              className={identityType === 2 ? 'circle-seg__item circle-seg__item--active' : 'circle-seg__item'}
              onClick={() => setIdentityType(2)}
            >
              企业 / 机构
            </Text>
          </View>
          <Text className="form-field__label">
            个人仅核验姓名与头像是否真实；组织必须核验营业执照或相关资质。
          </Text>
        </View>

        <FormField label={identityType === 2 ? '联系人姓名' : '姓名 / 昵称'} required value={name} onChange={setName} />
        <Uploader label="头像（建议真实照片，非必填）" square max={1} value={avatar ? [avatar] : []} onChange={(v) => setAvatar(v[0] ?? '')} />

        {identityType === 2 ? (
          <>
            <FormField label="企业 / 机构全称" required={!orgCertified} value={orgName} onChange={setOrgName} placeholder="与营业执照一致" />
            {orgCertified ? (
              <Text className="form-field__hint">
                已通过企业/机构认证：入驻将直接通过，无需重复上传营业执照。
              </Text>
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
        ) : null}

        <Button className="btn-primary" loading={submitting} onClick={() => void submit()}>
          提交入驻审核
        </Button>
        <Text className="form-field__label">
          审核通过后才有"关注 / 收藏、加入圈子、查看完整名片"等权益；驳回将退回注册用户权限。
        </Text>
      </StateView>
    </View>
  )
}
