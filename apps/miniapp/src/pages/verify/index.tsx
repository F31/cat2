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

// 猫²认证（p4 §6.9）：
// 1) 实名（1）：姓名 + 身份证号 + 协议，第三方二要素实时核验（免证件照）。
// 2) 其他四类（2 个人资质 / 3 个人企业身份 / 4 企业 / 5 机构）：材料多图（每类 ≤3）+ 说明，
//    3 类由所选企业管理员审，2/4/5 类由平台审。
// 3) 单位归属（一人多单位）：申请 → 组织管理员核验（未核验置灰、已核验红框）；可设主单位。
// 4) 组织管理员：查看本组织管理员列表与待核验归属（红点），核验处理。
const CERT_LABELS: Record<number, string> = {
  1: '实名认证',
  2: '个人资质认证',
  3: '个人组织认证',
  4: '企业认证',
  5: '机构认证',
  6: '组织关系认证',
}
const CERT_HINT: Record<number, string> = {
  2: '上传专业资质/证书图片（≤3），并填写个人身份信息，平台审核 1-3 个工作日',
  3: '目标组织须已入驻猫平方并通过企业/机构认证；上传任职证明（≤3），由该组织管理员审核',
  4: '填写企业信息并上传营业执照、法人身份证（≤3），平台审核',
  5: '填写机构信息并上传证件/批文、负责人身份证明、授权书（≤3），平台审核',
  6: '主体组织须由你管理，关联组织须为入驻用户；上传关系证明（≤3），由关联组织管理员确认。有效期可留空（长期）',
}

// 各认证类型保留的原有字段（提交时写入 cert.extra，后台审核可见）。
const EXTRA_FIELDS: Record<number, Array<{ key: string; label: string; required?: boolean; placeholder: string }>> = {
  2: [
    { key: 'identity_label', label: '个人身份 / 标签', required: true, placeholder: '如：产业投资人 / 园区招商' },
    { key: 'industry', label: '所属行业', required: true, placeholder: '如：智能制造' },
    { key: 'intro', label: '个人简介', placeholder: '选填，个人经历与专长' },
  ],
  3: [
    { key: 'position', label: '企业内职务', required: true, placeholder: '如：副总经理 / 采购总监' },
    { key: 'proof', label: '任职说明', placeholder: '选填，说明任职情况' },
  ],
  4: [
    { key: 'company_name', label: '企业名称', required: true, placeholder: '与营业执照一致的企业全称' },
    { key: 'credit_code', label: '统一社会信用代码', required: true, placeholder: '18 位统一社会信用代码' },
    { key: 'legal_person', label: '法定代表人', required: true, placeholder: '营业执照上的法定代表人' },
    { key: 'contact', label: '联系人', placeholder: '选填，姓名 / 电话' },
  ],
  5: [
    { key: 'org_name', label: '机构名称', required: true, placeholder: '与登记证书一致的全称' },
    { key: 'org_type', label: '机构类型', required: true, placeholder: '商协会 / 校友会 / 高校科研 / 服务机构' },
    { key: 'reg_no', label: '登记证号 / 批文号', required: true, placeholder: '登记证书或批准文件编号' },
    { key: 'legal_person', label: '负责人', required: true, placeholder: '机构负责人姓名' },
    { key: 'contact', label: '联系人', placeholder: '选填，姓名 / 电话' },
  ],
  // 组织↔组织关系认证：主体组织（你担任管理员）+ 关联组织（审核方，从下方"目标组织"选）
  6: [
    { key: 'anchor_org_id', label: '主体组织账号 ID', required: true, placeholder: '你担任管理员的组织账号 ID' },
    { key: 'relation_label', label: '关系名称', required: true, placeholder: '如：××协会 理事单位' },
    { key: 'valid_until', label: '有效期（选填）', placeholder: 'YYYY-MM-DD，留空为长期' },
  ],
}
const STATUS_TEXT: Record<number, string> = { 0: '待审核', 1: '已通过', 2: '已驳回', 3: '已撤销' }
const AFF_STATUS: Record<number, string> = { 0: '待核验', 1: '已核验', 2: '已驳回', 3: '已撤销' }

// 认证错误码 → 用户可读文案（后端 message 只用于排障，不直接展示）
const CERT_ERR_TEXT: Record<number, string> = {
  100002: '姓名与证件号不一致，请核对后重试',
  100008: '请先完成实名认证',
  100009: '目标组织不存在、已停用或尚未通过企业/机构认证',
  100010: '认证审核中，请勿重复提交',
  100011: '请选择目标企业/组织',
  100012: '身份证照片与填写的姓名/证件号不一致，请核对后重新提交',
}

function errText(e: unknown, fallback: string): string {
  const code = e && typeof e === 'object' && 'code' in e ? Number((e as { code: unknown }).code) : 0
  const mapped = CERT_ERR_TEXT[code]
  if (mapped) return mapped
  const msg = e instanceof Error ? e.message : ''
  // 不把 "verify: ..." 这类内部错误原文抛给用户
  if (msg && !/^verify:/i.test(msg)) return msg
  return fallback
}

function normalizeOrgID(v: string): string {
  return v
    .replace(/[\s\u3000]/g, '')
    .replace(/[０-９]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0))
}

function isOrgID(v: string): boolean {
  return /^\d{1,19}$/.test(normalizeOrgID(v))
}

function latestCertOf(certs: Cert[], type: number): Cert | null {
  let latest: Cert | null = null
  for (const c of certs) {
    if (c.cert_type !== type) continue
    if (!latest) {
      latest = c
      continue
    }
    const ct = new Date(c.submitted_at).getTime()
    const lt = new Date(latest.submitted_at).getTime()
    if (ct > lt) {
      latest = c
      continue
    }
    if (ct === lt) {
      const cl = String(c.id)
      const ll = String(latest.id)
      if (cl.length > ll.length || (cl.length === ll.length && cl > ll)) latest = c
    }
  }
  return latest
}

export default function Verify({ initialKind = 0 }: { initialKind?: number }) {
  const [certs, setCerts] = useState<Cert[]>([])
  const [affs, setAffs] = useState<Affiliation[]>([])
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

  // 单位归属表单
  const [affOrg, setAffOrg] = useState('')
  const [affOrgName, setAffOrgName] = useState('')
  const [affRole, setAffRole] = useState('')
  const [affProof, setAffProof] = useState<string[]>([])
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
        setRealnameStatus(meRes.realname_status ?? 0)
        // 姓名变更后重新认证：用名片中的新姓名预填
        if (!name.trim() && cardRes.name && cardRes.name !== '猫平方用户') {
          setName(cardRes.name)
        }
      } catch {
        /* 忽略：不影响认证列表 */
      }
      try {
        const a = await api.myAffiliations()
        setAffs(a.items ?? [])
      } catch {
        setAffs([])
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
    if (identityType === 2 && (focusedKind === 3 || kind === 3)) {
      setKind((v) => (v === 3 ? 6 : v))
      setFocusedKind((v) => (v === 3 ? 6 : v))
    } else if (identityType === 1 && (focusedKind === 6 || kind === 6)) {
      setKind((v) => (v === 6 ? 3 : v))
      setFocusedKind((v) => (v === 6 ? 3 : v))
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
    if (kind === 3 && !normalizeOrgID(targetOrg)) {
      Taro.showToast({ title: '请选择目标组织', icon: 'none' })
      return
    }
    if (kind === 3 && !isOrgID(targetOrg)) {
      Taro.showToast({ title: '目标组织数据异常，请重新选择', icon: 'none' })
      return
    }
    if (kind === 6 && (!normalizeOrgID(targetOrg) || !isOrgID(targetOrg))) {
      Taro.showToast({ title: '请选择关联组织（审核方）', icon: 'none' })
      return
    }
    if (kind === 6 && String(details.anchor_org_id ?? '').trim() === String(normalizeOrgID(targetOrg))) {
      Taro.showToast({ title: '主体组织与关联组织不能相同', icon: 'none' })
      return
    }
    const missing = (EXTRA_FIELDS[kind] ?? []).find((f) => f.required && !(details[f.key] ?? '').trim())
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
        target_org_id: kind === 3 || kind === 6 ? normalizeOrgID(targetOrg) : undefined,
        extra: { ...details, ...((kind === 2 || kind === 3) && name ? { real_name: name } : {}), ...(extra ? { note: extra } : {}) },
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

  const applyAffiliation = async () => {
    if (!normalizeOrgID(affOrg)) {
      Taro.showModal({
        title: '请选择组织',
        content: '请先搜索并选择已认证企业/机构；无需手动填写账号 ID。',
        showCancel: false,
        confirmText: '知道了',
      })
      return
    }
    if (!isOrgID(affOrg)) {
      Taro.showToast({ title: '组织数据异常，请重新选择', icon: 'none' })
      return
    }
    setSubmitting(true)
    try {
      await ensureLogin()
      await api.applyAffiliation(normalizeOrgID(affOrg), affRole.trim(), affProof)
      Taro.showToast({ title: '已提交，等待组织管理员核验', icon: 'success' })
      setTimeout(() => void Taro.navigateBack().catch(() => undefined), 600)
      setAffOrg('')
      setAffRole('')
      setAffProof([])
      void load()
    } catch (e) {
      Taro.showToast({ title: errText(e, '提交失败'), icon: 'none' })
    } finally {
      setSubmitting(false)
    }
  }

  const setPrimary = async (id: string) => {
    try {
      await api.setPrimaryAffiliation(id)
      Taro.showToast({ title: '已设为主单位', icon: 'success' })
      void load()
    } catch (e) {
      Taro.showToast({ title: errText(e, '操作失败'), icon: 'none' })
    }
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
            个人认证、个人组织认证、企业认证、机构认证均以实名认证为前提。完成实名认证后再提交对应材料。
          </Text>
          <Button className="btn-primary" onClick={() => Taro.redirectTo({ url: '/pages/verify/person' })}>
            去实名认证
          </Button>
        </View>
      </View>
    )
  }

  if (focusedKind === 0) {
    const rows: Array<{ type: number; title: string; desc: string; icon: string; path: string; types?: number[] }> =
      identityType === 2
        ? [
            { type: 1, title: '实名认证', desc: '姓名 + 身份证号', icon: '证', path: '/pages/verify/person' },
            { type: 4, title: '企业认证', desc: '营业执照、法定代表人身份证等；平台审核', icon: '企', path: '/pages/verify/enterprise' },
            { type: 5, title: '机构认证', desc: '机构证件/批文、负责人身份证明等；平台审核', icon: '机', path: '/pages/verify/institution' },
            {
              type: 6, types: [6], title: '组织关系认证',
              desc: '申请认证与其它组织的关系；审核并批准加入本组织的个人申请 / 组织申请', icon: '关', path: '/pages/verify/org-relation',
            },
          ]
        : identityType === 1
        ? [
            { type: 1, title: '实名认证', desc: '姓名 + 身份证号', icon: '证', path: '/pages/verify/person' },
            { type: 2, title: '个人认证', desc: '个人身份与标签（5.7）', icon: '人', path: '/pages/verify/qualification' },
            {
              type: 3, types: [3], title: '个人组织认证',
              desc: '组织与职务，可多条；认证由所属组织管理员审核', icon: '关', path: '/pages/verify/person-enterprise',
            },
          ]
        : []
    const personalRowCount = identityType === 2 ? 1 : 2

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

          {rows.length > 0 ? (
            <>
          <Text className="verify-section">个人认证</Text>
          {rows.slice(0, personalRowCount).map((r) => (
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
                    {r.type === 6 ? '关联组织' : r.type === 3 ? '所属组织' : '目标组织'}：{targetOrgNameOf(r.type)}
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
          ))}

          <Text className="verify-section">组织认证</Text>
          {rows.slice(personalRowCount).map((r) => (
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
                    {r.type === 6 ? '关联组织' : r.type === 3 ? '所属组织' : '目标组织'}：{targetOrgNameOf(r.type)}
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
          ))}

            </>
          ) : null}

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
            <Text className="detail-head__title">{CERT_LABELS[focusedKind] ?? '认证'}</Text>
            <Text className="detail-head__type">{CERT_HINT[focusedKind] ?? ''}</Text>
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
        {focusedKind === 4 || focusedKind === 5 ? (
          <View className="tabs">
            <Text
              className={focusedKind === 4 ? 'tabs__item tabs__item--active' : 'tabs__item'}
              onClick={() => { resetForm(); setFocusedKind(4); setKind(4) }}
            >
              企业认证
            </Text>
            <Text
              className={focusedKind === 5 ? 'tabs__item tabs__item--active' : 'tabs__item'}
              onClick={() => { resetForm(); setFocusedKind(5); setKind(5) }}
            >
              机构认证
            </Text>
          </View>
        ) : null}
        {focusedKind === 0 ? (
          <View className="detail-block">
            <Text className="detail-block__title">认证中心</Text>
            {/* 入驻核验放在最前：它是门槛类，且不应被下方实名表单挤出首屏 */}
            <View className="menu__row" style={{ padding: '10px 0' }} onClick={() => Taro.navigateTo({ url: '/pages/onboarding/index' })}>
              <Text>入驻核验</Text>
              <Text className="row-tag">身份真实性</Text>
            </View>
            <View className="menu__row" style={{ padding: '10px 0' }} onClick={() => Taro.navigateTo({ url: '/pages/verify/person' })}>
              <Text>实名认证</Text>
              <Text className="row-tag">{passed ? '已通过' : realnamePending ? '审核中' : '去认证'}</Text>
            </View>
            <View className="menu__row" style={{ padding: '10px 0' }} onClick={() => Taro.navigateTo({ url: '/pages/verify/qualification' })}>
              <Text>个人资质认证</Text>
              <Text className="row-tag">去认证</Text>
            </View>
            <View className="menu__row" style={{ padding: '10px 0' }} onClick={() => Taro.navigateTo({ url: '/pages/verify/person-enterprise' })}>
              <Text>个人企业身份</Text>
              <Text className="row-tag">去认证</Text>
            </View>
            <View className="menu__row" style={{ padding: '10px 0' }} onClick={() => Taro.navigateTo({ url: '/pages/verify/enterprise' })}>
              <Text>企业认证</Text>
              <Text className="row-tag">去认证</Text>
            </View>
            <View className="menu__row" style={{ padding: '10px 0' }} onClick={() => Taro.navigateTo({ url: '/pages/verify/institution' })}>
              <Text>机构认证</Text>
              <Text className="row-tag">去认证</Text>
            </View>
          </View>
        ) : null}

        {/* 1. 实名 */}
        {focusedKind === 0 || focusedKind === 1 ? (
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

        {/* 2. 其他认证类型 */}
        {focusedKind === 0 ? (
          <>
        {/* 入驻核验 = 身份阶梯第一级（门槛类）；下面才是认证（标识类） */}
        <View className="detail-block" onClick={() => void Taro.navigateTo({ url: '/pages/onboarding/index' })}>
          <Text className="detail-block__title">入驻核验 ›</Text>
          <Text className="detail-block__body">
            门槛类：确认"你以什么身份使用平台"（个人核姓名与头像，组织核营业执照）。通过后才能关注/收藏、加入圈子、查看完整名片。
          </Text>
        </View>
        <View className="detail-block">
          <Text className="detail-block__title">更多认证（标识类）</Text>
          <Text className="detail-block__body">
            个人资质 / 个人组织身份 / 企业 / 机构 / 组织关系；材料每类最多 3 项，通过后只增加名片与广场上的认证标识。
          </Text>
        </View>
        {certs
          .filter((c) => c.cert_type !== 1)
          .map((c) => (
            <View key={String(c.id)} className="list-row">
              <Text className="list-row__title">
                {CERT_LABELS[c.cert_type] ?? `类型 ${c.cert_type}`}
                {c.target_org_name ? ` · ${c.target_org_name}` : ''}
              </Text>
              <Text className="list-row__meta">{STATUS_TEXT[c.status] ?? c.status}</Text>
            </View>
          ))}
        <View className="tabs">
          {[2, 3, 4, 5, 6].map((k) => (
            <Text
              key={k}
              className={kind === k ? 'tabs__item tabs__item--active' : 'tabs__item'}
              onClick={() => setKind(kind === k ? 0 : k)}
            >
              {CERT_LABELS[k]}
            </Text>
          ))}
        </View>
          </>
        ) : null}
        {kind !== 0 ? (
          <>
            <Text className="detail-block__body">{CERT_HINT[kind]}</Text>
            {kind === 2 || kind === 3 ? (
              <FormField label="姓名" value={name} readOnly onChange={() => undefined} />
            ) : null}
            {kind === 3 || kind === 6 ? (
              <>
                <EntityPicker
                  kind="org"
                  label={kind === 6 ? '关联组织（审核方）' : '目标组织'}
                  required
                  eligibleOrgOnly={kind === 3}
                  value={targetOrg}
                  valueName={targetOrgName}
                  onChange={(id, orgName) => {
                    setTargetOrg(id)
                    setTargetOrgName(orgName)
                  }}
                />
                <Text className="form-field__hint">
                  {kind === 6
                    ? '按组织名称搜索并选择；关联组织须为入驻用户，由它的管理员确认这条关系。'
                    : '按组织名称搜索并选择；目标组织须已入驻平台并通过企业/机构认证。'}
                </Text>
              </>
            ) : null}
            {(EXTRA_FIELDS[kind] ?? []).map((f) => (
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
              提交{kind === 3 ? '企业审核' : kind === 6 ? '关联组织审核' : '平台审核'}
            </Button>
            {/* 本类型的认证记录详情（字段按类型不同，与其它类型不是同一张页） */}
            <Button
              className="btn-secondary"
              style={{ marginTop: '16px' }}
              onClick={() => Taro.navigateTo({ url: `/pages/verify/progress?type=${kind}` })}
            >
              查看我的{CERT_LABELS[kind] ?? '认证'}记录
            </Button>
          </>
        ) : null}

        {/* 3. 单位归属（一人多单位） */}
        {focusedKind === 0 ? (
          <>
        <View className="detail-block">
          <Text className="detail-block__title">单位归属（一人多单位）</Text>
          <Text className="detail-block__body">仅已实名用户可申请；核验通过后展示红框标识，未核验置灰。可设唯一主单位。</Text>
        </View>
        {affs.map((a) => (
          <View key={String(a.id)} className="list-row">
            <Text className={a.status === 1 ? 'list-row__title list-row__title--verified' : 'list-row__title'}>
              {`${a.org_name || '组织成员'}${a.role ? ` · ${a.role}` : ''}${a.is_primary ? ' · 主单位' : ''}`}
            </Text>
            <Text className="list-row__meta">{AFF_STATUS[a.status] ?? a.status}</Text>
            {a.status === 1 && !a.is_primary ? (
              <Button size="mini" className="btn-secondary" onClick={() => void setPrimary(String(a.id))}>
                设为主单位
              </Button>
            ) : null}
          </View>
        ))}
        <EntityPicker
          kind="org"
          label="选择组织"
          required
          value={affOrg}
          valueName={affOrgName}
          onChange={(id, orgName) => {
            setAffOrg(id)
            setAffOrgName(orgName)
          }}
        />
        <Text className="form-field__hint">按组织名称搜索并选择；不是企业名称或个人手机号。</Text>
        <FormField label="职务 / 角色（可选）" value={affRole} onChange={setAffRole} />
        <Uploader label="任职证明（可选）" max={3} value={affProof} onChange={setAffProof} />
        <Button className="btn-secondary" loading={submitting} onClick={() => void applyAffiliation()}>
          申请加入组织
        </Button>

        {/* 4. 组织管理员核验（管理员视角：红点提醒） */}
        {identityType === 2 ? (
          <>
        <View className="detail-block">
          <Text className="detail-block__title">待我核验的归属</Text>
          <Text className="detail-block__body">
            仅显示你担任管理员的组织；通过后申请人获得该组织背书，驳回会通知申请人补充材料。
          </Text>
        </View>
        <Button className="btn-secondary" loading={managedLoading} onClick={() => void loadPending()}>
          刷新待核验（红点）
        </Button>
        {/* 企业管理员：待审的「个人组织认证」（cert_type=3，reviewer_type=2） */}
        {pendingCerts.length > 0 ? (
          <View className="detail-block">
            <Text className="detail-block__title">待我审核的认证（{pendingCerts.length}）</Text>
            {pendingCerts.map((c) => (
              <View key={`pc-${String(c.id)}`} className="detail-block">
                <Text className="detail-block__body">
                  {CERT_LABELS[c.cert_type] ?? '认证'} · 认证 #{String(c.id)} · 提交于{' '}
                  {c.submitted_at ? c.submitted_at.slice(0, 16).replace('T', ' ') : ''} · 材料{' '}
                  {c.material_file_ids?.length ?? 0} 份
                </Text>
                {c.cert_type === 6 ? (
                  <>
                    {c.target_org_name ? (
                      <Text className="detail-block__body">关联组织：{c.target_org_name}</Text>
                    ) : null}
                    {c.anchor_org_name ? (
                      <Text className="detail-block__body">主体组织：{c.anchor_org_name}</Text>
                    ) : null}
                    <Text className="detail-block__body">
                      关系：{c.extra?.relation_label || '—'}　有效期：
                      {c.extra?.valid_until || '长期'}
                    </Text>
                  </>
                ) : null}
                {(c.material_file_ids?.length ?? 0) > 0 ? (
                  <Text
                    className="detail-block__body"
                    style={{ color: '#2f54eb' }}
                    onClick={() => void previewMaterials(c.material_file_ids ?? [])}
                  >
                    查看认证材料 ›
                  </Text>
                ) : null}
                <View className="detail-actions" style={{ marginTop: '16px' }}>
                  <Button size="mini" className="btn-primary" onClick={() => void decideOrgCert(String(c.id), true)}>
                    审核通过
                  </Button>
                  <Button size="mini" className="btn-secondary" onClick={() => void decideOrgCert(String(c.id), false)}>
                    驳回
                  </Button>
                </View>
              </View>
            ))}
          </View>
        ) : null}
        {pending.length === 0 ? (
          <Text className="detail-block__body">暂无待核验</Text>
        ) : (
          pending.map((a) => (
            <View key={`v-${String(a.id)}`} className="detail-block">
              <Text className="detail-block__title">
                {a.user_name || `用户 ${a.user_id}`} → {a.org_name || `组织 ${a.org_id}`}
              </Text>
              <Text className="detail-block__body">
                职务：{a.role || '未填写'} · 材料 {a.proof_file_ids?.length ?? 0} 份
              </Text>
              <Text className="form-field__label">{a.created_at ? a.created_at.slice(0, 16).replace('T', ' ') : ''}</Text>
              <View className="detail-actions" style={{ marginTop: '16px' }}>
                <Button size="mini" className="btn-primary" onClick={() => void verifyAff(String(a.id), true)}>
                  审核通过
                </Button>
                <Button size="mini" className="btn-secondary" onClick={() => void verifyAff(String(a.id), false)}>
                  拒绝
                </Button>
              </View>
            </View>
          ))
        )}
          </>
        ) : null}
          </>
        ) : null}
        {focusedKind !== 0 && identityType === 2 ? (
          <>
            <View className="detail-block">
              <Text className="detail-block__title">企业 / 机构审核</Text>
              <Text className="detail-block__body">
                已认证企业/机构的管理员，可在此核验归属于本组织的个人用户。
              </Text>
            </View>
            <Button className="btn-secondary" loading={managedLoading} onClick={() => void loadPending()}>
              查看待核验（{pending.length}）
            </Button>
            {pending.length === 0 ? (
              <Text className="detail-block__body">暂无待核验</Text>
            ) : (
              pending.map((a) => (
                <View key={`focus-v-${String(a.id)}`} className="detail-block">
                  <Text className="detail-block__title">
                    {a.user_name || `用户 ${a.user_id}`} → {a.org_name || `组织 ${a.org_id}`}
                  </Text>
                  <Text className="detail-block__body">
                    职务：{a.role || '未填写'} · 材料 {a.proof_file_ids?.length ?? 0} 份
                  </Text>
                  <View className="detail-actions" style={{ marginTop: '16px' }}>
                    <Button size="mini" className="btn-primary" onClick={() => void verifyAff(String(a.id), true)}>
                      审核通过
                    </Button>
                    <Button size="mini" className="btn-secondary" onClick={() => void verifyAff(String(a.id), false)}>
                      拒绝
                    </Button>
                  </View>
                </View>
              ))
            )}

            {/* 批准加入本组织的个人认证（cert_type=3）/ 组织关系认证（cert_type=6） */}
            {identityType === 2 ? (
              <>
                <View className="detail-block">
                  <Text className="detail-block__title">待我审核的加入申请（{pendingCerts.length}）</Text>
                  <Text className="detail-block__body">
                    用户申请加入本组织（个人组织认证）或认证与其它组织的关系时，由本组织管理员审核。
                  </Text>
                </View>
                {pendingCerts.length === 0 ? (
                  <Text className="detail-block__body">暂无待审核的加入申请</Text>
                ) : (
                  pendingCerts.map((c) => (
                    <View key={`focus-pc-${String(c.id)}`} className="detail-block">
                      <Text className="detail-block__title">
                        {c.cert_type === 6
                          ? '组织申请 · 组织关系认证'
                          : c.cert_type === 3
                            ? '个人申请 · 个人组织认证'
                            : (CERT_LABELS[c.cert_type] ?? '认证')}{' '}
                        · 认证 #{String(c.id)}
                      </Text>
                      <Text className="detail-block__body">
                        {c.applicant_name || c.extra?.real_name
                          ? `申请人：${c.applicant_name || c.extra?.real_name}　`
                          : ''}
                        {c.extra?.position ? `职务：${c.extra.position}` : ''}
                      </Text>
                      {c.cert_type === 3 && c.target_org_name ? (
                        <Text className="detail-block__body">申请加入：{c.target_org_name}</Text>
                      ) : null}
                      {c.cert_type === 6 ? (
                        <>
                          {c.target_org_name ? (
                            <Text className="detail-block__body">关联组织：{c.target_org_name}</Text>
                          ) : null}
                          {c.anchor_org_name ? (
                            <Text className="detail-block__body">主体组织：{c.anchor_org_name}</Text>
                          ) : null}
                          <Text className="detail-block__body">
                            关系：{c.extra?.relation_label || '—'}　有效期：{c.extra?.valid_until || '长期'}
                          </Text>
                        </>
                      ) : null}
                      <Text className="form-field__label">
                        提交于 {c.submitted_at ? c.submitted_at.slice(0, 16).replace('T', ' ') : ''} · 材料{' '}
                        {c.material_file_ids?.length ?? 0} 份
                      </Text>
                      {(c.material_file_ids?.length ?? 0) > 0 ? (
                        <Text
                          className="detail-block__body"
                          style={{ color: '#2f54eb' }}
                          onClick={() => void previewMaterials(c.material_file_ids ?? [])}
                        >
                          查看认证材料 ›
                        </Text>
                      ) : null}
                      <View className="detail-actions" style={{ marginTop: '16px' }}>
                        <Button size="mini" className="btn-primary" onClick={() => void decideOrgCert(String(c.id), true)}>
                          批准加入
                        </Button>
                        <Button size="mini" className="btn-secondary" onClick={() => void decideOrgCert(String(c.id), false)}>
                          驳回
                        </Button>
                      </View>
                    </View>
                  ))
                )}
              </>
            ) : null}
          </>
        ) : null}
      </StateView>
    </View>
  )
}

// 组织类型展示名：入驻填写的是自由文本（企业/商协会·校友会/高校·科研/服务机构/其他），
// 这里归一成固定名称，用于个人中心身份展示。
function orgTypeLabel(raw?: string): string {
  const s = (raw || '').trim()
  if (!s) return '组织'
  if (s === 'company') return '企业'
  if (s === 'association') return '商协会'
  if (s === 'research') return '科研机构'
  if (s === 'service_org' || s === 'gov_service') return '服务机构'
  if (s === 'institution') return '机构'
  if (s === 'other') return '其他'
  if (s.includes('企业')) return '企业'
  if (s.includes('商协会')) return '商协会'
  if (s.includes('校友')) return '校友会'
  if (s.includes('高校')) return '高校'
  if (s.includes('科研')) return '科研机构'
  if (s.includes('服务')) return '服务机构'
  return s
}