import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import type { Cert, Affiliation } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { mediaURLs } from '../../services/media'
import FormField from '../../components/FormField'
import EntityPicker from '../../components/EntityPicker'
import Uploader from '../../components/Uploader'
import StateView from '../../components/StateView'
import OrgReview from './OrgReview'
import {
  certDefinition,
  certErrorText,
  certFields,
  certHint,
  certLabel,
  certSections,
} from '../../services/certRegistry'
import { errText, isOrgID, latestCertOf, normalizeOrgID, orgTypeLabel } from './helpers'

// 猫平方认证：
// 1) 实名认证与各认证类型的入口、字段、错误文案由 certRegistry 统一驱动；
// 2) 认证申报按注册表渲染目标组织、动态字段和审核方；
// 3) 组织管理员可查看并处理待审核的认证/归属。

export default function Verify({ initialKind = 0 }: { initialKind?: number }) {
  const [certs, setCerts] = useState<Cert[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [realnameStatus, setRealnameStatus] = useState(0)
  // 已实名后点「修改认证信息」进入编辑态（提交后重新审核）
  const [editRealname, setEditRealname] = useState(false)

  // 实名表单
  const [name, setName] = useState('')
  const [idNo, setIdNo] = useState('')
  const [idFiles, setIdFiles] = useState<string[]>([])
  const [agreed, setAgreed] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  // 入驻状态（门槛类，展示在认证卡片顶部）
  const [onboardingText, setOnboardingText] = useState('未入驻')
  const [identityType, setIdentityType] = useState(0) // 0=未选择身份
  const [identityName, setIdentityName] = useState('')
  const [identityOrg, setIdentityOrg] = useState('')
  const [identityOrgType, setIdentityOrgType] = useState('')
  const [onboardingTone, setOnboardingTone] = useState('')

  // 其他认证表单（当前选中类型）
  const [kind, setKind] = useState<number>(initialKind > 1 ? initialKind : 0)
  const [focusedKind, setFocusedKind] = useState(initialKind)
  const [materials, setMaterials] = useState<string[]>([])
  const [extra, setExtra] = useState('')
  const [details, setDetails] = useState<Record<string, string>>({})
  const [targetOrg, setTargetOrg] = useState('')
  const [targetOrgName, setTargetOrgName] = useState('')
  const [myUserId, setMyUserId] = useState('')

  // 单位归属表单
  // 组织管理员视角：待核验归属
  const [pending, setPending] = useState<Affiliation[]>([])
  // 企业管理员：待审的「个人组织认证」（cert_type=3）
  const [pendingCerts, setPendingCerts] = useState<Cert[]>([])
  const [managedLoading, setManagedLoading] = useState(false)

  const load = async () => {
    setLoading(true)
    setError(false)
    try {
      await ensureLogin()
      const res = await api.myCerts()
      setCerts(res.items ?? [])
      // 编辑/重新提交实名时回填真实姓名、证件号和正反面材料
      try {
        const rn = await api.myRealname()
        if (rn?.real_name) setName(rn.real_name)
        if (rn?.id_card_no) setIdNo(rn.id_card_no)
        if (rn?.material_file_ids?.length) setIdFiles(rn.material_file_ids)
      } catch {
        /* 忽略回填失败，不影响认证列表 */
      }
      // 入驻状态：0 待审 / 1 已入驻 / 2 已驳回 / 无记录=去核验
      try {
        const ob = await api.myOnboarding()
        if (ob && ob.id && ob.id !== '0') {
          setIdentityType(ob.identity_type || 1)
          setIdentityName(ob.name || '')
          setIdentityOrg(ob.org_name || '')
          setIdentityOrgType(ob.org_type_code || '')
          if (ob.status === 1) {
            setOnboardingText('已入驻')
            setOnboardingTone('ok')
          } else if (ob.status === 0) {
            setOnboardingText('审核中')
            setOnboardingTone('pending')
          } else {
            setOnboardingText('未通过')
            setOnboardingTone('bad')
          }
        } else {
          // 空入驻记录（id=0 或缺失）是「未入驻」，不是「审核中」
          setOnboardingText('未入驻')
          setOnboardingTone('')
        }
      } catch {
        // 不能静默当成“未入驻”：加载失败时明确提示并允许重试
        setOnboardingText('加载失败，点击重新加载')
        setOnboardingTone('bad')
      }
      try {
        const [meRes, cardRes] = await Promise.all([api.me(), api.getMyCard()])
        // 名片身份为准（含未选择=0），避免未选身份时页面默认显示成个人
        // 入驻审核期间名片身份仍为 0，不能用 0 覆盖入驻申请已选择的身份
        if (cardRes.identity_type === 1 || cardRes.identity_type === 2) {
          setIdentityType(cardRes.identity_type)
        }
        setMyUserId(String(meRes.id || cardRes.user_id || ''))
        setRealnameStatus(meRes.realname_status ?? 0)
        // 姓名变更后重新认证：用名片中的新姓名预填
        if (!name.trim() && cardRes.name && cardRes.name !== '猫平方用户') {
          setName(cardRes.name)
        }
      } catch {
        /* 忽略：不影响认证列表 */
      }
      void loadPending(true)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useDidShow(() => {
    void load()
  })

  // 个人身份不提供组织关系认证；组织身份不提供个人组织认证申请（含旧链接/深链入口）。
  useEffect(() => {
    if (loading) return
    const active = focusedKind > 0 ? focusedKind : kind
    const def = certDefinition(active)
    if (!def) return
    if (!def.enabled) {
      setKind(0)
      setFocusedKind(0)
      return
    }
    if (identityType > 0 && !def.identityTypes.includes(identityType)) {
      const fallback = identityType === 2 ? 6 : 3
      setKind((v) => (v === active ? fallback : v))
      setFocusedKind((v) => (v === active ? fallback : v))
    }
  }, [loading, identityType, focusedKind, kind])

  const realname = latestCertOf(certs, 1)
  const realnamePending = realname?.status === 0
  // 实名是否通过：以最新实名认证记录为准（identity.realname_status 可能因历史数据不同步）
  const passed = realname ? realname.status === 1 : realnameStatus === 1
  const rejected = realname?.status === 2

  const submitRealname = async () => {
    if (!name.trim() || !idNo.trim()) {
      Taro.showToast({ title: '请填写姓名与身份证号', icon: 'none' })
      return
    }
    if (idFiles.length !== 2) {
      Taro.showToast({ title: '请上传身份证正反面两张图片', icon: 'none' })
      return
    }
    if (!agreed) {
      Taro.showToast({ title: '请先勾选实名认证服务协议', icon: 'none' })
      return
    }
    setSubmitting(true)
    try {
      await ensureLogin()
      const res = await api.submitCert({
        cert_type: 1,
        real_name: name.trim(),
        id_card_no: idNo.trim(),
        agreed,
        material_file_ids: idFiles,
      })
      const ocr = res.extra?.ocr_status
      const title =
        ocr === 'match'
          ? '已提交，身份证 OCR 预检通过'
          : ocr === 'error'
            ? '已提交，OCR 未识别，转人工审核'
            : res.status === 1
              ? '实名认证通过'
              : '已提交，等待运营审核'
      Taro.showToast({ title, icon: 'success' })
      setIdFiles([])
      setTimeout(() => void Taro.navigateBack().catch(() => undefined), 600)
      void load()
    } catch (e) {
      Taro.showToast({ title: errText(e, '认证失败，请核对信息并上传身份证正反面'), icon: 'none' })
    } finally {
      setSubmitting(false)
    }
  }

  const startEditRealname = async () => {
    try {
      const rn = await api.myRealname()
      if (rn?.real_name) setName(rn.real_name)
      if (rn?.id_card_no) setIdNo(rn.id_card_no)
      if (rn?.material_file_ids) setIdFiles(rn.material_file_ids)
    } catch {
      /* 保留当前表单内容 */
    }
    setEditRealname(true)
  }

  const submitMaterialCert = async () => {
    if (materials.length === 0) {
      Taro.showToast({ title: '请上传材料（每类最多 3 项）', icon: 'none' })
      return
    }
    const def = certDefinition(kind)
    if (!def || !def.enabled) {
      Taro.showToast({ title: '该认证类型已下线', icon: 'none' })
      return
    }
    if (def.requiresTarget) {
      if (!normalizeOrgID(targetOrg)) {
        Taro.showToast({ title: `请选择${def.targetLabel || '目标组织'}`, icon: 'none' })
        return
      }
      if (!isOrgID(targetOrg)) {
        Taro.showToast({ title: '目标组织数据异常，请重新选择', icon: 'none' })
        return
      }
    }
    if (def.excludeSelfTarget && myUserId && normalizeOrgID(targetOrg) === myUserId) {
      Taro.showToast({ title: '关联组织不能是当前组织', icon: 'none' })
      return
    }
    const missing = certFields(kind).find((f) => f.required && !(details[f.key] ?? '').trim())
    if (missing) {
      Taro.showToast({ title: `请填写${missing.label}`, icon: 'none' })
      return
    }
    setSubmitting(true)
    try {
      await ensureLogin()
      await api.submitCert({
        cert_type: kind,
        agreed: true,
        material_file_ids: materials,
        target_org_id: def.requiresTarget ? normalizeOrgID(targetOrg) : undefined,
        extra: { ...details, ...(def.carriesRealName && name ? { real_name: name } : {}), ...(extra ? { note: extra } : {}) },
      })
      Taro.showToast({ title: '已提交，等待审核', icon: 'success' })
      setTimeout(() => void Taro.navigateBack().catch(() => undefined), 600)
      setKind(0)
      setMaterials([])
      setExtra('')
      setDetails({})
      setTargetOrg('')
      void load()
    } catch (e) {
      Taro.showToast({ title: errText(e, '提交失败'), icon: 'none' })
    } finally {
      setSubmitting(false)
    }
  }

  const resetForm = () => {
    setMaterials([])
    setExtra('')
    setDetails({})
    setTargetOrg('')
    setTargetOrgName('')
  }

  const loadPending = async (silent = false) => {
    setManagedLoading(true)
    try {
      const res = await api.managedPendingAffiliations()
      setPending(res.items ?? [])
      if (!silent) {
        Taro.showToast({ title: `待核验 ${(res.items ?? []).length} 条`, icon: 'none' })
      }
    } catch (e) {
      if (!silent) Taro.showToast({ title: errText(e, '无权限或加载失败'), icon: 'none' })
    } finally {
      setManagedLoading(false)
    }
    // 企业管理员：待审的"个人组织认证"（此前入口只查归属关系，认证申请永远不显示）
    try {
      const pc = await api.pendingOrgCerts()
      setPendingCerts(pc.items ?? [])
    } catch {
      setPendingCerts([])
    }
  }

  // 预览认证材料（企业管理员审核时要能看到图，而不是只知道"有几份"）
  const previewMaterials = async (fileIds: string[]) => {
    if (fileIds.length === 0) return
    try {
      const urls = (await mediaURLs(fileIds)).filter((u): u is string => Boolean(u))
      if (urls.length === 0) {
        Taro.showToast({ title: '材料加载失败', icon: 'none' })
        return
      }
      void Taro.previewImage({ urls, current: urls[0] })
    } catch {
      Taro.showToast({ title: '材料加载失败', icon: 'none' })
    }
  }

  // 企业管理员审核个人组织认证
  const decideOrgCert = async (id: string, pass: boolean) => {
    try {
      await api.reviewCertByOrg(id, pass, pass ? '' : '材料不足')
      Taro.showToast({ title: pass ? '已通过' : '已驳回', icon: 'success' })
      void load()
    } catch (e) {
      Taro.showToast({ title: errText(e, '操作失败'), icon: 'none' })
    }
  }

  const verifyAff = async (id: string, pass: boolean) => {
    try {
      await api.verifyAffiliation(id, pass, pass ? '' : '材料不足')
      Taro.showToast({ title: pass ? '已核验' : '已驳回', icon: 'success' })
      void loadPending()
    } catch (e) {
      Taro.showToast({ title: errText(e, '处理失败'), icon: 'none' })
    }
  }

  const mergedStatus = (types: number[]) => {
    const list = types.map((x) => statusOf(x))
    if (list.some((s) => s.text === '已通过')) return list.find((s) => s.text === '已通过')!
    if (list.some((s) => s.text === '审核中')) return list.find((s) => s.text === '审核中')!
    return list[0]
  }
  const statusOf = (type: number) => {
    if (type === 1) {
      const c = latestCertOf(certs, 1)
      if (c?.status === 1 || passed) return { text: '已通过', tone: 'ok' }
      if (c?.status === 0) return { text: '审核中', tone: 'pending' }
      if (c?.status === 2) return { text: '已驳回', tone: 'bad' }
      return { text: '去认证', tone: '' }
    }
    const c = latestCertOf(certs, type)
    if (c?.status === 1) return { text: '已通过', tone: 'ok' }
    if (c?.status === 0) return { text: '审核中', tone: 'pending' }
    if (c?.status === 2) return { text: '已驳回', tone: 'bad' }
    return { text: '去认证', tone: '' }
  }

  // 认证记录中的目标组织/关联组织/所属组织名称（个人组织认证记录展示所属组织）
  const targetOrgNameOf = (type: number) => latestCertOf(certs, type)?.target_org_name || ''
  const reasonOf = (types: number[]) => {
    for (const t of types) {
      const c = latestCertOf(certs, t)
      if (c?.status === 2 && c.reject_reason) return c.reject_reason
    }
    return ''
  }

  const openCert = (path: string, type: number) => {
    if (type !== 1 && !passed) {
      Taro.showToast({ title: '请先完成实名认证', icon: 'none' })
      void Taro.navigateTo({ url: '/pages/verify/person' })
      return
    }
    void Taro.navigateTo({ url: path })
  }

  if (focusedKind > 1 && !loading && !passed) {
    return (
      <View className={`verify-page ${fontClass()}`}>
        <View className="detail-block">
          <Text className="detail-block__title">请先完成实名认证</Text>
          <Text className="detail-block__body">
            各项认证均以实名认证为前提。完成实名认证后再提交对应材料。
          </Text>
          <Button className="btn-primary" onClick={() => Taro.redirectTo({ url: '/pages/verify/person' })}>
            去实名认证
          </Button>
        </View>
      </View>
    )
  }

  if (focusedKind === 0) {
    const sections = certSections(identityType)
    const rows = sections.flatMap((section) => section.rows)

    const renderRow = (r: (typeof rows)[number]) => (
      <View key={r.type} className="verify-card" onClick={() => (r.path ? openCert(r.path, r.type) : setKind(r.type))}>
        <View className="verify-card__icon">{r.icon}</View>
        <View className="verify-card__body">
          <View className="verify-card__head">
            <Text className="verify-card__title">{r.title}</Text>
            <Text className={`verify-card__status verify-card__status--${statusOf(r.type).tone}`}>{statusOf(r.type).text}</Text>
          </View>
          <Text className="verify-card__desc">{r.desc}</Text>
          {targetOrgNameOf(r.type) ? (
            <Text className="verify-card__desc">
              {certDefinition(r.type)?.targetOrgNameLabel || '目标组织'}：{targetOrgNameOf(r.type)}
            </Text>
          ) : null}
          {reasonOf(r.types ?? [r.type]) ? (
            <Text className="verify-card__desc" style={{ color: '#cf1322', marginTop: 4 }}>
              驳回原因：{reasonOf(r.types ?? [r.type])}
            </Text>
          ) : null}
        </View>
        <Text className="verify-card__arrow">›</Text>
      </View>
    )

    return (
      <View className={`verify-page ${fontClass()}`}>
        <StateView loading={loading} error={error} onRetry={() => void load()}>
          <Text className="verify-section">我的身份</Text>
          <View className="detail-block">
            <Text className="detail-block__title">
              {identityType === 2 ? orgTypeLabel(identityOrgType) : identityType === 1 ? '个人' : '未选择身份'}
            </Text>
            <Text className="detail-block__body">
              {identityType === 2
                ? identityOrg || '—'
                : identityType === 1
                  ? `姓名：${identityName || '—'}`
                  : '尚未选择个人或组织身份'}
              {'\n'}入驻状态：{onboardingText}
            </Text>
            <Text className="form-field__label">
              入驻身份由入驻审核确定，个人/组织身份不可在此变更。
            </Text>
            {onboardingTone !== 'ok' ? (
              <Button
                className="btn-secondary"
                size="mini"
                style={{ marginTop: 8 }}
                onClick={() => {
                  if (onboardingText.startsWith('加载失败')) void load()
                  else void Taro.navigateTo({ url: '/pages/onboarding/index' })
                }}
              >
                {onboardingTone === 'pending'
                  ? '查看入驻进度'
                  : onboardingText.startsWith('加载失败')
                    ? '重新加载'
                    : '去完成入驻'}
              </Button>
            ) : null}
          </View>

          {sections.map((section) => (
            <View key={section.key}>
              <Text className="verify-section">{section.label}</Text>
              {section.rows.map(renderRow)}
            </View>
          ))}

          <Text className="verify-section">认证进度</Text>
          <View className="verify-card verify-card--progress" onClick={() => Taro.navigateTo({ url: '/pages/verify/progress' })}>
            <View className="verify-card__icon">✉</View>
            <View className="verify-card__body">
              <Text className="verify-card__title">认证材料与结果</Text>
              <Text className="verify-card__desc">查看材料、驳回原因，可修改后重新提交（5.7.4）</Text>
            </View>
            <Text className="verify-card__arrow">›</Text>
          </View>
        </StateView>
      </View>
    )
  }

  return (
    <View className={`page ${fontClass()}`}>
      <StateView loading={loading} error={error} onRetry={() => void load()}>
        {focusedKind > 1 ? (
          <View className="detail-head">
            <Text className="detail-head__title">{certLabel(focusedKind)}</Text>
            <Text className="detail-head__type">{certHint(focusedKind)}</Text>
          </View>
        ) : null}
        {focusedKind > 1 && reasonOf([focusedKind]) ? (
          <View className="detail-block">
            <Text className="detail-block__title">已驳回</Text>
            <Text className="detail-block__body" style={{ color: '#cf1322' }}>
              驳回原因：{reasonOf([focusedKind])}
            </Text>
            <Text className="form-field__label">可按原因修改材料后重新提交。</Text>
          </View>
        ) : null}
        {/* 1. 实名 */}
        {focusedKind === 1 ? (
          <>
        {realnamePending ? (
          <View className="detail-block">
            <Text className="detail-block__title">实名认证审核中</Text>
            <Text className="detail-block__body">已提交身份证材料，请等待运营管理员审核；审核通过后可发布内容、创建圈子与猫立方。</Text>
          </View>
        ) : passed && !editRealname ? (
          <View className="detail-block">
            <Text className="detail-block__title">已实名认证</Text>
            <Text className="detail-block__body">你已完成实名认证，可发布内容、创建圈子与猫立方。</Text>
            <Button
              className="btn-secondary"
              style={{ marginTop: '16px' }}
              onClick={() => void startEditRealname()}
            >
              修改认证信息
            </Button>
            <Text className="form-field__label">修改后需重新审核，审核期间现有认证继续有效。</Text>
          </View>
        ) : (
          <>
            <View className="detail-block">
              <Text className="detail-block__title">实名认证</Text>
              <Text className="detail-block__body">
                仅用于发布内容、创建圈子与猫立方等操作；浏览、搜索、查看详情无需实名。
              </Text>
            </View>
            {rejected ? (
              <View className="policy-gate">
                <Text className="policy-gate__hint">上次认证未通过：{realname?.reject_reason || '信息不一致'}</Text>
              </View>
            ) : null}
            <FormField label="真实姓名" required value={name} onChange={setName} />
            <FormField label="身份证号" required value={idNo} onChange={setIdNo} />
            <Uploader
              label="身份证正反面（人像面 + 国徽面）"
              required
              max={2}
              value={idFiles}
              onChange={setIdFiles}
            />
            <View className="agreement" onClick={() => setAgreed(!agreed)}>
              <Text className={agreed ? 'checkbox checkbox--on' : 'checkbox'}>{agreed ? '✓' : ''}</Text>
              <Text className="agreement__text">我已阅读并同意《实名认证服务协议》</Text>
            </View>
            <Button className="btn-primary" loading={submitting} onClick={() => void submitRealname()}>
              提交认证
            </Button>
          </>
        )}

          </>
        ) : null}

        {kind !== 0 ? (
          <>
            <Text className="detail-block__body">{certHint(kind)}</Text>
            {certDefinition(kind)?.carriesRealName ? (
              <FormField label="姓名" value={name} readOnly onChange={() => undefined} />
            ) : null}
            {certDefinition(kind)?.requiresTarget ? (
              <>
                <EntityPicker
                  kind="org"
                  label={certDefinition(kind)?.targetLabel || '目标组织'}
                  required
                  eligibleOrgOnly={Boolean(certDefinition(kind)?.eligibleOrgOnly)}
                  value={targetOrg}
                  valueName={targetOrgName}
                  onChange={(id, orgName) => {
                    setTargetOrg(id)
                    setTargetOrgName(orgName)
                  }}
                />
                <Text className="form-field__hint">{certDefinition(kind)?.targetHint || ''}</Text>
              </>
            ) : null}
            {certFields(kind).map((f) => (
              <FormField
                key={f.key}
                label={f.label}
                required={f.required}
                value={details[f.key] ?? ''}
                placeholder={f.placeholder}
                onChange={(v) => setDetails((d) => ({ ...d, [f.key]: v }))}
              />
            ))}
            <Uploader label="认证材料（必传）" required max={3} value={materials} onChange={setMaterials} />
            <FormField label="补充说明（可选）" value={extra} onChange={setExtra} />
            <Button className="btn-primary" loading={submitting} onClick={() => void submitMaterialCert()}>
              提交{certDefinition(kind)?.submitLabel || '审核'}
            </Button>
            {/* 本类型的认证记录详情（字段按类型不同，与其它类型不是同一张页） */}
            <Button
              className="btn-secondary"
              style={{ marginTop: '16px' }}
              onClick={() => Taro.navigateTo({ url: `/pages/verify/progress?type=${kind}` })}
            >
              查看我的{certLabel(kind)}记录
            </Button>
          </>
        ) : null}

        {identityType === 2 ? (
          <OrgReview
            pending={pending}
            pendingCerts={pendingCerts}
            managedLoading={managedLoading}
            onLoadPending={() => void loadPending()}
            onPreviewMaterials={(ids) => void previewMaterials(ids)}
            onVerifyAff={(id, pass) => void verifyAff(id, pass)}
            onDecideOrgCert={(id, pass) => void decideOrgCert(id, pass)}
          />
        ) : null}
      </StateView>
    </View>
  )
}

// 组织类型展示名：入驻填写的是自由文本（企业/商协会·校友会/高校·科研/服务机构/其他），
// 这里归一成固定名称，用于个人中心身份展示。
