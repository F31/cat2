import { fontClass } from '../../services/font'
import { useCallback, useEffect, useRef, useState } from 'react'
import Taro, { useDidShow, useRouter } from '@tarojs/taro'
import { View, Text, Button, Picker } from '@tarojs/components'
import type { Onboarding } from '@catcube/api-client'
import { api, uploadMedia } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import FormField from '../../components/FormField'
import Uploader from '../../components/Uploader'
import TagPicker from '../../components/TagPicker'
import StateView from '../../components/StateView'

// 组织类型固定 7 类（下拉选择，不允许自定义）
const ORG_TYPES = ['企业', '商协会', '校友会', '高校', '科研机构', '服务机构', '其他']

// 身份核验（入驻）：先明显的个人/组织二选一，再按身份填写不同资料。
// 个人只核姓名与头像；组织核全称 + 营业执照或官方资质文件（已通过企业/机构认证的组织免传）。
export default function OnboardingPage() {
  const router = useRouter()
  const typeParam = Number(router.params.type || 0)
  const [step, setStep] = useState<'choose' | 'form'>(typeParam ? 'form' : 'choose')
  const [identityType, setIdentityType] = useState(typeParam === 2 ? 2 : 1)
  const [name, setName] = useState('')
  const [avatar, setAvatar] = useState('')
  const [avatarBusy, setAvatarBusy] = useState(false)
  const [orgName, setOrgName] = useState('')
  const [licenses, setLicenses] = useState<string[]>([])
  const [region, setRegion] = useState('')
  const [industry, setIndustry] = useState<string[]>([])
  const [need, setNeed] = useState<string[]>([])
  const [offer, setOffer] = useState<string[]>([])
  const [identityTag, setIdentityTag] = useState('')
  const [orgType, setOrgType] = useState('')
  const [creditCode, setCreditCode] = useState('')
  // 实名认证（选填，随入驻一并提交）
  const [realName, setRealName] = useState('')
  const [idNo, setIdNo] = useState('')
  const [idFront, setIdFront] = useState('')
  const [idBack, setIdBack] = useState('')
  const [realnameDone, setRealnameDone] = useState(false)
  const [mainDelivery, setMainDelivery] = useState('')
  const [intro, setIntro] = useState('')
  const [current, setCurrent] = useState<Onboarding | null>(null)
  const [orgCertified, setOrgCertified] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  // 提交成功页（V2.6：入驻成功页，引导继续实名）
  const [submitted, setSubmitted] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      await ensureLogin()
      const res = await api.myOnboarding()
      setCurrent(res && res.id && res.id !== '0' ? res : null)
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

  // 只在水合到「另一条入驻记录」时回填；否则保留用户正在编辑的内容
  //（此前 useDidShow 每次都会重新 load，current 变新对象后把已填内容全部重置）
  const hydratedID = useRef<string>('')
  useEffect(() => {
    const id = current?.id ?? ''
    if (!current || hydratedID.current === id) return
    hydratedID.current = id
    {
      setIdentityType(typeParam === 2 ? 2 : typeParam === 1 ? 1 : current.identity_type || 1)
      setName(current.name || '')
      setAvatar(current.avatar_file_id || '')
      setOrgName(current.org_name || '')
      setLicenses(current.license_file_ids ?? [])
      setRegion(current.region_code ?? '')
      setIndustry(current.industry_codes ?? [])
      setNeed(current.need_codes ?? [])
      setOffer(current.offer_codes ?? [])
      setIdentityTag(current.identity_tag ?? '')
      setOrgType(current.org_type_code ?? '')
      setCreditCode(current.credit_code ?? '')
      setMainDelivery(current.main_delivery ?? '')
      setIntro(current.intro ?? '')
    }
  }, [current])

  // 用带参数的页面跳转进入表单：每次选择都拿到干净状态，避免停留在选择页无响应
  const pick = (t: number) => {
    void Taro.redirectTo({ url: '/pages/onboarding/index?type=' + String(t) })
  }

  const chooseWechatAvatar = async (e: { detail?: { avatarUrl?: string } }) => {
    const url = e.detail?.avatarUrl
    if (!url) return
    setAvatarBusy(true)
    try {
      const fileID = await uploadMedia(url)
      setAvatar(fileID)
      Taro.showToast({ title: '微信头像已选择', icon: 'success' })
    } catch {
      Taro.showToast({ title: '头像上传失败，请重试', icon: 'none' })
    } finally {
      setAvatarBusy(false)
    }
  }

  const submit = async () => {
    if (!name.trim()) {
      Taro.showToast({ title: identityType === 2 ? '请填写联系人姓名' : '请填写姓名', icon: 'none' })
      return
    }
    if (!region) {
      Taro.showToast({ title: '请选择所属区域', icon: 'none' })
      return
    }
    if (industry.length === 0) {
      Taro.showToast({ title: '请选择所属行业', icon: 'none' })
      return
    }
    if (need.length === 0) {
      Taro.showToast({ title: '请选择合作需求', icon: 'none' })
      return
    }
    if (identityType === 1 && offer.length === 0) {
      Taro.showToast({ title: '请选择合作提供', icon: 'none' })
      return
    }
    if (!intro.trim()) {
      Taro.showToast({ title: '请填写简介', icon: 'none' })
      return
    }
    if (identityType === 1 && !identityTag.trim()) {
      Taro.showToast({ title: '请填写身份标签', icon: 'none' })
      return
    }
    if (identityType === 2 && (!orgType.trim() || !mainDelivery.trim())) {
      Taro.showToast({ title: '请填写组织类型与主要交付', icon: 'none' })
      return
    }
    if (identityType === 2) {
      if (!orgName.trim()) {
        Taro.showToast({ title: '请填写企业/机构全称', icon: 'none' })
        return
      }
      if (!orgCertified && licenses.length === 0) {
        Taro.showToast({ title: '请上传营业执照或官方资质文件', icon: 'none' })
        return
      }
    }
    const hasRealnameInput = Boolean(realName.trim() || idNo.trim() || idFront || idBack)
    if (hasRealnameInput && (!realName.trim() || !idNo.trim() || !idFront || !idBack)) {
      Taro.showToast({ title: '请完整填写实名认证信息：真实姓名、身份证号及正反面照片', icon: 'none' })
      return
    }
    setSubmitting(true)
    try {
      await api.submitOnboarding({
        identity_type: identityType,
        name: name.trim(),
        avatar_file_id: identityType === 1 && avatar ? avatar : undefined,
        org_name: identityType === 2 ? orgName.trim() : undefined,
        license_file_ids: identityType === 2 ? licenses : undefined,
        region_code: region,
        industry_codes: industry,
        need_codes: need,
        offer_codes: identityType === 1 ? offer : undefined,
        identity_tag: identityType === 1 ? identityTag.trim() : undefined,
        org_type_code: identityType === 2 ? orgType.trim() : undefined,
        credit_code: identityType === 2 ? creditCode.trim() : undefined,
        main_delivery: identityType === 2 ? mainDelivery.trim() : undefined,
        intro: intro.trim(),
      })
      // 实名材料选填：填了就与入驻一并提交（失败不阻断入驻，只提示后续补交）
      let rnDone = false
      if (realName.trim() && idNo.trim() && idFront && idBack) {
        try {
          await api.submitCert({
            cert_type: 1,
            real_name: realName.trim(),
            id_card_no: idNo.trim().toUpperCase(),
            agreed: true,
            material_file_ids: [idFront, idBack],
          })
          rnDone = true
        } catch {
          Taro.showToast({ title: '实名认证提交失败，可稍后在认证页补交', icon: 'none' })
        }
      }
      setRealnameDone(rnDone)
      Taro.showToast({ title: '已提交，等待审核', icon: 'success' })
      setSubmitted(true)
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

  // 提交成功页
  if (submitted) {
    return (
      <View className={`page ${fontClass()}`}>
        <View className="detail-block">
          <Text className="detail-block__title">提交成功</Text>
          <Text className="detail-block__body">
            身份核验已提交{current?.status === 1 ? '并已通过' : '，平台会在 1-3 个工作日内完成审核'}。
          </Text>
          <Text className="detail-block__body">
            {realnameDone
              ? '实名认证已一并提交，审核通过后即可发布内容。'
              : '通过后可关注/收藏、查看完整名片、使用消息与圈子；如需发布内容，可在「猫平方认证」补交实名。'}
          </Text>
        </View>
        <Button className="btn-primary" onClick={() => void Taro.switchTab({ url: '/pages/mine/index' })}>
          返回个人中心
        </Button>
      </View>
    )
  }

  // 审核中：不再展示表单，避免反复提交
  if (current?.status === 0) {
    return (
      <View className={`page ${fontClass()}`}>
        <View className="detail-block">
          <Text className="detail-block__title">审核中</Text>
          <Text className="detail-block__body">
            身份核验已提交，平台会在 1-3 个工作日内完成审核；审核结果会通过消息通知你。
          </Text>
          <Button className="btn-primary" onClick={() => void Taro.switchTab({ url: '/pages/mine/index' })}>
            返回个人中心
          </Button>
        </View>
      </View>
    )
  }

  // 第一步：明显的二选一
  // 已通过：只展示完成状态，不再展示身份选择（避免误以为还可以重新选择/重复提交）
  if (current?.status === 1) {
    return (
      <View className={`page ${fontClass()}`}>
        <StateView loading={loading} error={error} onRetry={() => void load()}>
          <View className="detail-block">
            <Text className="detail-block__title">已完成身份核验</Text>
            <Text className="detail-block__body">
              当前入驻身份：
              {current.identity_type === 2
                ? `企业 / 机构${current.org_name ? ` · ${current.org_name}` : ''}`
                : `个人${current.name ? ` · ${current.name}` : ''}`}
            </Text>
            <Text className="detail-block__body">
              可使用关注、收藏、消息、圈子和猫立方；发布内容前请完成实名认证。
            </Text>
          </View>
          <Button className="btn-primary" onClick={() => void Taro.switchTab({ url: '/pages/discover/index' })}>
            先去逛逛
          </Button>
          <Button className="btn-secondary" onClick={() => void Taro.navigateTo({ url: '/pages/verify/index' })}>
            去实名认证
          </Button>
        </StateView>
      </View>
    )
  }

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
              <Text className="verify-card__desc">填写姓名 + 头像即可；适合以个人身份浏览、关注与合作。</Text>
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
                填写全称 + 营业执照或官方资质文件（已通过企业/机构认证的免传），用于组织名片与组织认证。
              </Text>
            </View>
            <Text className="verify-card__arrow">›</Text>
          </View>
          <Button className="identity-skip" onClick={() => void Taro.switchTab({ url: '/pages/discover/index' })}>
            跳过，先逛逛
          </Button>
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
            <FormField label="组织名称" required value={orgName} onChange={setOrgName} placeholder="与营业执照或官方资质文件一致" />
            <FormField label="联系人姓名" required value={name} onChange={setName} placeholder="负责对接的人" />
            <TagPicker label="所属区域 *" dimension="region" multiple={false} value={region ? [region] : []} onChange={(v) => setRegion(v[0] ?? '')} />
            <TagPicker label="所属行业 *" dimension="industry" value={industry} onChange={setIndustry} />
            <View className="form-field">
              <View className="form-field__head">
                <Text className="form-field__label">组织类型 *</Text>
              </View>
              <Picker
                mode="selector"
                range={ORG_TYPES}
                value={Math.max(0, ORG_TYPES.indexOf(orgType))}
                onChange={(e) => setOrgType(ORG_TYPES[Number(e.detail.value)] ?? '')}
              >
                <View className={orgType ? 'org-picker' : 'org-picker org-picker--placeholder'}>
                  <Text>{orgType || '请选择组织类型'}</Text>
                  <Text className="org-picker__arrow">›</Text>
                </View>
              </Picker>
            </View>
            <FormField label="统一社会信用代码" value={creditCode} onChange={setCreditCode} placeholder="选填；填了会与营业执照识别结果比对" />
            <FormField label="主要交付" required value={mainDelivery} onChange={setMainDelivery} placeholder="对外提供的核心产品或服务" />
            <TagPicker label="合作需求 *" dimension="cooperation_demand" value={need} onChange={setNeed} />
            <FormField
              label="组织简介"
              required
              multiline
              maxLength={5000}
              value={intro}
              onChange={setIntro}
              placeholder="组织介绍（≤5000 字）"
            />
            <Text className="card-mine__counter">{intro.length}/5000</Text>
            {orgCertified ? (
              <Text className="form-field__hint">已通过企业/机构认证：免传营业执照，提交后直接通过。</Text>
            ) : (
              <Uploader
                label="资质证明（营业执照或官方资质文件，必传）"
                required
                max={3}
                value={licenses}
                onChange={setLicenses}
              />
            )}
          </>
        ) : (
          <>
            <FormField label="姓名" required value={name} onChange={setName} placeholder="真实姓名更易获得信任" />
            <Uploader
              label="头像（建议真实照片，非必填）"
              square
              max={1}
              value={avatar ? [avatar] : []}
              onChange={(v) => setAvatar(v[0] ?? '')}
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
            <TagPicker label="所属区域 *" dimension="region" multiple={false} value={region ? [region] : []} onChange={(v) => setRegion(v[0] ?? '')} />
            <TagPicker label="所属行业 *" dimension="industry" value={industry} onChange={setIndustry} />
            <FormField label="身份标签" required value={identityTag} onChange={setIdentityTag} placeholder="如：产业投资人 / 园区招商" />
            <TagPicker label="合作需求 *" dimension="cooperation_demand" value={need} onChange={setNeed} />
            <TagPicker label="合作提供 *" dimension="cooperation_supply" value={offer} onChange={setOffer} />
            <FormField
              label="个人简介"
              required
              multiline
              maxLength={500}
              value={intro}
              onChange={setIntro}
              placeholder="一段话介绍自己（≤500 字）"
            />
            <Text className="card-mine__counter">{intro.length}/500</Text>
          </>
        )}

        <View className="detail-block">
          <Text className="detail-block__title">实名认证（选填）</Text>
          <Text className="form-field__label">
            现在填写可与入驻一并提交，审核通过后即可发布内容；不填也可，之后在「猫平方认证」补交。
          </Text>
          <FormField label="真实姓名" value={realName} onChange={setRealName} placeholder="选填；与身份证一致" />
          <FormField label="身份证号" value={idNo} onChange={setIdNo} placeholder="选填；与证件一致" />
          <Uploader
            label="身份证正面（人像面）"
            max={1}
            value={idFront ? [idFront] : []}
            onChange={(v) => setIdFront(v[0] ?? '')}
          />
          <Uploader
            label="身份证反面（国徽面）"
            max={1}
            value={idBack ? [idBack] : []}
            onChange={(v) => setIdBack(v[0] ?? '')}
          />
        </View>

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
