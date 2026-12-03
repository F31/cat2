import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro, { useRouter } from '@tarojs/taro'
import { View, Text, Button, Picker } from '@tarojs/components'
import type { ContentKindSchema } from '@catcube/api-client'
import { api } from '../../services/request'
import { draftPublish, AI_PUBLISH } from '../../services/ai'
import { ensureLogin } from '../../services/auth'
import { getToken } from '../../utils/token'
import AiEntry from '../../ai-entry'
import FormField from '../../components/FormField'
import DateTimeField from '../../components/DateTimeField'
import TagPicker from '../../components/TagPicker'
import Uploader from '../../components/Uploader'

interface FieldDef {
  key: string
  label: string
  required?: boolean
  multiline?: boolean
  number?: boolean
  datetime?: boolean
  options?: string[]
  imageMax?: number
  imageInt?: boolean
}

const KINDS: { key: string; label: string }[] = [
  { key: 'project', label: '项目' },
  { key: 'product', label: '产品' },
  { key: 'meeting', label: '会议' },
  { key: 'event', label: '活动' },
]

const PROJECT_TYPES = ['产业园区', '智能制造', '能源环保', '数字基建', '文旅文创', '其他']
const COOPERATION_MODES = ['联合投资', '联合体承接', '方案合作', '代理分销', '其他']
const PRODUCT_CATEGORIES = ['智能装备', '工业软件', '硬件终端', '耗材配件', '服务方案', '其他']
const EVENT_TYPES = ['行业峰会', '闭门对接', '展会展览', '培训沙龙', '其他']

// 字段对齐 PRD 8.5：项目 / 产品 / 会议 / 活动。
const FIELDS: Record<string, FieldDef[]> = {
  project: [
    { key: 'project_type', label: '项目类型', required: true, options: PROJECT_TYPES },
    { key: 'cooperation_mode', label: '合作模式', required: true, options: COOPERATION_MODES },
    { key: 'budget_text', label: '预算说明（如"面议"）' },
    { key: 'amount_wan', label: '预算金额（万元）', number: true },
    { key: 'demander', label: '需求方' },
    { key: 'undertaker', label: '承接方' },
    { key: 'image_file_ids', label: '项目图片（最多5张）', required: true, imageMax: 5 },
    { key: 'core_strength', label: '项目核心优势', required: true, multiline: true },
    { key: 'cooperation_demand', label: '合作需求说明', multiline: true },
    { key: 'key_points', label: '项目关键点描述', required: true, multiline: true },
    { key: 'intro', label: '项目简介', multiline: true },
    { key: 'target_customers', label: '目标客户', required: true },
    { key: 'target_channels', label: '目标渠道', required: true },
    { key: 'contact_phone', label: '合作联系（手机号，会员可见）' },
  ],
  product: [
    { key: 'category', label: '产品分类', required: true, options: PRODUCT_CATEGORIES },
    { key: 'brand', label: '品牌' },
    { key: 'spec', label: '规格型号' },
    { key: 'unit_price_text', label: '单价' },
    { key: 'supply_cycle', label: '供货周期' },
    { key: 'carousel_file_ids', label: '产品图片轮播（最多8张）', required: true, imageMax: 8 },
    { key: 'core_strength', label: '产品核心优势', required: true, multiline: true },
    { key: 'application_scenario', label: '应用场景', multiline: true },
    { key: 'agency_policy', label: '代理政策', multiline: true },
    { key: 'key_points', label: '产品关键点描述', required: true, multiline: true },
    { key: 'target_customers', label: '目标客户', required: true },
    { key: 'target_channels', label: '目标渠道', required: true },
    { key: 'intro', label: '产品简介', multiline: true },
    { key: 'contact_phone', label: '合作联系（手机号，会员可见）' },
  ],
  meeting: [
    { key: 'theme', label: '会议主题', required: true },
    { key: 'host', label: '主办单位', required: true },
    { key: 'cover_file_id', label: '会议封面', imageMax: 1, imageInt: true },
    { key: 'start_at', label: '开始时间', required: true, datetime: true },
    { key: 'end_at', label: '结束时间', required: true, datetime: true },
    { key: 'location', label: '地点', required: true },
    { key: 'signup_method', label: '报名方式', required: true },
    { key: 'participant_limit', label: '人数上限', number: true },
    { key: 'attendee_target', label: '参会对象' },
    { key: 'agenda', label: '会议议程', multiline: true },
    { key: 'intro', label: '会议简介', multiline: true },
  ],
  event: [
    { key: 'event_type', label: '活动类型', required: true, options: EVENT_TYPES },
    { key: 'host', label: '主办方', required: true },
    { key: 'poster_file_id', label: '活动海报', required: true, imageMax: 1, imageInt: true },
    { key: 'start_at', label: '开始时间', required: true, datetime: true },
    { key: 'end_at', label: '结束时间', required: true, datetime: true },
    { key: 'location', label: '地点', required: true },
    { key: 'signup_method', label: '报名方式', required: true },
    { key: 'participant_limit', label: '人数上限', number: true },
    { key: 'ticketing_plan', label: '票务方案', multiline: true },
    { key: 'intro', label: '活动简介', multiline: true },
  ],
}

export default function Publish() {
  const router = useRouter()
  const editId = router.params.id ?? ''
  const isEdit = !!editId

  useEffect(() => {
    if (!getToken()) {
      void Taro.redirectTo({ url: '/pages/auth/enter' })
    }
  }, [])
  useEffect(() => {
    let alive = true
    void api
      .contentKinds()
      .then((res) => {
        if (!alive) return
        setSchema(Object.fromEntries(res.items.map((it) => [it.kind, it])))
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [])
  const [loadingEdit, setLoadingEdit] = useState(isEdit)
  const [kind, setKind] = useState(router.params.kind && FIELDS[router.params.kind] ? router.params.kind : 'project')
  const [title, setTitle] = useState('')
  const [cover, setCover] = useState('')
  const [region, setRegion] = useState('')
  const [industry, setIndustry] = useState<string[]>([])
  const [need, setNeed] = useState<string[]>([])
  const [offer, setOffer] = useState<string[]>([])
  const [fields, setFields] = useState<Record<string, string | string[]>>({})
  const [schema, setSchema] = useState<Record<string, ContentKindSchema>>({})
  const [submitting, setSubmitting] = useState(false)
  const [publishReady, setPublishReady] = useState<boolean | null>(null)
  const [aiCallID, setAiCallID] = useState('')
  const [autoCircle, setAutoCircle] = useState(false)

  // 发布门槛前置提示：个人实名，或企业/机构认证通过。
  useEffect(() => {
    if (isEdit) return
    let alive = true
    void api
      .myCerts()
      .then((res) => {
        if (!alive) return
        const ok = (res.items ?? []).some(
          (c) => c.status === 1 && (c.cert_type === 1 || c.cert_type === 4 || c.cert_type === 5),
        )
        setPublishReady(ok)
      })
      .catch(() => {
        if (alive) setPublishReady(null)
      })
    return () => {
      alive = false
    }
  }, [isEdit])

  // 修改模式：拉取本人内容回填（kind 不可改；提交后进入审核中）
  useEffect(() => {
    if (!editId) return
    let alive = true
    void (async () => {
      try {
        await ensureLogin()
        const raw = await api.getContent(editId)
        const it = raw as unknown as {
          kind?: string
          title?: string
          cover_file_id?: string
          region_code?: string
          tagset?: { industry?: string[]; need?: string[]; offer?: string[] }
          fields?: Record<string, unknown>
        }
        if (!alive) return
        if (it.kind && FIELDS[it.kind]) setKind(it.kind)
        setTitle(it.title ?? '')
        setCover(it.cover_file_id ?? '')
        setRegion(it.region_code ?? '')
        setIndustry(it.tagset?.industry ?? [])
        setNeed(it.tagset?.need ?? [])
        setOffer(it.tagset?.offer ?? [])
        const next: Record<string, string | string[]> = {}
        for (const [k, v] of Object.entries(it.fields ?? {})) {
          if (v === null || v === undefined) continue
          if (Array.isArray(v)) {
            next[k] = v.map((x) => String(x))
          } else if (typeof v !== 'object') {
            next[k] = String(v)
          }
        }
        setFields(next)
      } catch {
        Taro.showToast({ title: '内容加载失败，请返回重试', icon: 'none' })
      } finally {
        if (alive) setLoadingEdit(false)
      }
    })()
    return () => {
      alive = false
    }
  }, [editId])

  // 采纳反馈（仅在有草稿且已提交时记录）
  const markAdopted = (adopted: boolean) => {
    if (!aiCallID) return
    void api.aiFeedback(aiCallID, adopted).catch(() => undefined)
    setAiCallID('')
  }

  const defs = (FIELDS[kind] ?? []).map((d) => {
    const remote = schema[kind]?.fields.find((f) => f.key === d.key)
    return remote ? { ...d, required: remote.required || d.required } : d
  })
  const setField = (k: string, v: string) => setFields((f) => ({ ...f, [k]: v }))
  const setImages = (k: string, ids: string[]) => setFields((f) => ({ ...f, [k]: ids }))

  // 表单不再单独展示「封面」，列表封面取首图/海报。
  const firstImageID = () => {
    for (const key of ['image_file_ids', 'carousel_file_ids', 'poster_file_id', 'cover_file_id']) {
      const v = fields[key]
      if (Array.isArray(v) && v[0]) return String(v[0])
      if (typeof v === 'string' && v) return v
    }
    return ''
  }

  const submit = async () => {
    if (!isEdit && publishReady === false) {
      Taro.showToast({ title: '发布需先完成实名或企业/机构认证', icon: 'none' })
      void Taro.navigateTo({ url: '/pages/verify/index' })
      return
    }
    if (!title.trim()) {
      Taro.showToast({ title: '请填写标题', icon: 'none' })
      return
    }
    if (!region || industry.length === 0 || need.length === 0 || offer.length === 0) {
      Taro.showToast({ title: '请选择区域、行业、合作需求与合作供给', icon: 'none' })
      return
    }
    for (const d of defs) {
      const raw = fields[d.key]
      const empty = raw === undefined || raw === '' || (Array.isArray(raw) && raw.length === 0)
      if (d.required && empty) {
        Taro.showToast({ title: `请填写${d.label}`, icon: 'none' })
        return
      }
      if (d.number && typeof raw === 'string' && raw) {
        const n = Number(raw)
        if (!Number.isFinite(n)) {
          Taro.showToast({ title: `${d.label}请填写数字`, icon: 'none' })
          return
        }
        // 金额（万元）：非负、最多 2 位小数（服务端同一规则兜底）
        if (d.key === 'amount_wan') {
          if (n < 0) {
            Taro.showToast({ title: '预算金额不能为负数', icon: 'none' })
            return
          }
          if (n > 1000000) {
            Taro.showToast({ title: '预算金额不能超过 1000000 万元', icon: 'none' })
            return
          }
          if (Math.abs(n * 100 - Math.round(n * 100)) > 1e-9) {
            Taro.showToast({ title: '预算金额最多 2 位小数', icon: 'none' })
            return
          }
        }
      }
      // 合作联系电话：非空必须是 11 位手机号
      if (d.key === 'contact_phone' && typeof raw === 'string' && raw && !/^1\d{10}$/.test(raw.trim())) {
        Taro.showToast({ title: '联系电话需为 11 位手机号', icon: 'none' })
        return
      }
      // 预算说明：≤40 字
      if (d.key === 'budget_text' && typeof raw === 'string' && raw.trim().length > 40) {
        Taro.showToast({ title: '预算说明最多 40 字', icon: 'none' })
        return
      }
    }
    let timedEnd = ''
    if (kind === 'meeting' || kind === 'event') {
      const start = typeof fields.start_at === 'string' ? fields.start_at : ''
      const end = typeof fields.end_at === 'string' ? fields.end_at : ''
      const t = new Date(start)
      const e = new Date(end)
      if (!start || !end || Number.isNaN(t.getTime()) || Number.isNaN(e.getTime())) {
        Taro.showToast({ title: '请选择开始时间和结束时间', icon: 'none' })
        return
      }
      if (e.getTime() < t.getTime()) {
        Taro.showToast({ title: '结束时间不能早于开始时间', icon: 'none' })
        return
      }
      timedEnd = e.toISOString()
    }
    setSubmitting(true)
    try {
      await ensureLogin()
      const payload: Record<string, unknown> = {}
      for (const d of defs) {
        const raw = fields[d.key]
        if (raw === undefined || raw === '') continue
        if (d.imageInt) {
          const arr = Array.isArray(raw) ? raw : [raw]
          if (arr[0]) payload[d.key] = Number(arr[0])
        } else if (d.imageMax) {
          payload[d.key] = Array.isArray(raw) ? raw : [raw]
        } else if (d.number) {
          payload[d.key] = Number(raw)
        } else {
          payload[d.key] = raw
        }
      }
      if (timedEnd) payload.end_at = timedEnd
      // 活动编辑：已报名人数由系统维护，表单不展示，但修改时需保留。
      if (kind === 'event' && typeof fields.participant_count === 'string' && fields.participant_count) {
        payload.participant_count = Number(fields.participant_count)
      }
      const body = {
        kind,
        title,
        cover_file_id: cover || firstImageID() || undefined,
        region_code: region || undefined,
        tagset: { industry, need, offer },
        fields: payload,
      }
      if (isEdit) {
        await api.updateContent(editId, body)
        markAdopted(true)
        Taro.showToast({ title: '已提交修改，等待审核', icon: 'none' })
        setTimeout(() => Taro.navigateBack(), 700)
        return
      }
      const item = await api.publishContent(body)
      const id = String(item.id ?? '')
      if (id) await api.submitContent(id)
      let circleCreated = false
      let circleFailed = false
      if (id && autoCircle && (kind === 'event' || kind === 'meeting')) {
        try {
          await api.createCircleFromContent(`content.${kind}:${id}`)
          circleCreated = true
        } catch {
          circleFailed = true
        }
      }
      markAdopted(true) // AI 草稿被采用（人在回路确认后）
      Taro.showToast({
        title: circleCreated ? '已提交并创建活动圈' : circleFailed ? '已提交，自动建圈失败' : '已提交审核',
        icon: circleCreated ? 'success' : 'none',
      })
      setTimeout(() => Taro.navigateBack(), 700)
    } catch (e) {
      // 110004：发布需先实名 → 引导实名认证；110006：限制期；其余直接展示服务端原因
      const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      if (code === 110004) {
        Taro.showToast({ title: '发布需先完成实名或企业认证', icon: 'none' })
        void Taro.navigateTo({ url: '/pages/verify/index' })
      } else if (code === 110006) {
        Taro.showToast({ title: '账号处于限制期，暂不能发布', icon: 'none' })
      } else if (e instanceof Error && e.message) {
        Taro.showToast({ title: e.message.replace(/^content:\s*/i, ''), icon: 'none' })
      } else {
        Taro.showToast({ title: '发布失败，请重试', icon: 'none' })
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      {!isEdit && publishReady === false ? (
        <View className="detail-block">
          <Text className="detail-block__title">发布前需完成认证</Text>
          <Text className="detail-block__body">
            请先完成个人实名认证，或企业/机构实名认证，通过后即可发布项目、产品、会议与活动。
          </Text>
          <Button className="btn-primary" onClick={() => void Taro.navigateTo({ url: '/pages/verify/index' })}>
            去认证
          </Button>
        </View>
      ) : null}
      {isEdit ? (
        <View className="detail-block">
          <Text className="detail-block__title">修改内容</Text>
          <Text className="detail-block__body">
            保存后进入「审核中」，审核通过前不在广场展示；审核期间不可再次修改。
          </Text>
        </View>
      ) : (
        <View className="tabs">
          {KINDS.map((k) => (
            <Text
              key={k.key}
              className={k.key === kind ? 'tabs__item tabs__item--active' : 'tabs__item'}
              onClick={() => {
                setKind(k.key)
                setFields({})
                setAutoCircle(false)
              }}
            >
              {k.label}
            </Text>
          ))}
        </View>
      )}

      <AiEntry
        flag={AI_PUBLISH}
        hint="一句话生成草稿（生成后请确认，提交仍走原校验）"
        placeholder="例如：华东重工寻钣金供应商，预算 100 万"
        buttonLabel="AI 生成草稿"
        unavailableHint="AI 暂不可用，请手动填写"
        run={async (aiText) => {
          const d = await draftPublish(kind, aiText)
          if (d.title) setTitle(d.title)
          setFields((f) => {
            const next = { ...f }
            for (const x of d.fields ?? []) {
              if (defs.some((dd) => dd.key === x.field)) next[x.field] = x.value
            }
            return next
          })
          setAiCallID(d.call_id)
          Taro.showToast({ title: '草稿已生成，请确认后提交', icon: 'none' })
        }}
      />

      <FormField label="标题" required value={title} onChange={setTitle} />
      <TagPicker label="所在区域" dimension="region" multiple={false} required value={region ? [region] : []} onChange={(v) => setRegion(v[0] ?? '')} />
      <TagPicker label="所属行业" dimension="industry" required value={industry} onChange={setIndustry} />
      <TagPicker label="合作需求" dimension="cooperation_demand" required value={need} onChange={setNeed} />
      <TagPicker label="合作供给" dimension="cooperation_supply" required value={offer} onChange={setOffer} />

      {defs.map((d) => {
        if (d.imageMax) {
          const ids = Array.isArray(fields[d.key]) ? (fields[d.key] as string[]) : []
          return (
            <Uploader
              key={d.key}
              label={`${d.label}${d.required ? ' *' : ''}`}
              value={ids}
              max={d.imageMax}
              onChange={(next) => setImages(d.key, next)}
            />
          )
        }
        if (d.options) {
          const raw = typeof fields[d.key] === 'string' ? (fields[d.key] as string) : ''
          const index = Math.max(0, d.options.indexOf(raw))
          return (
            <View className="form-field" key={d.key}>
              <View className="form-field__head">
                <Text className="form-field__label">
                  {d.label}
                  {d.required ? <Text className="form-field__req">*</Text> : null}
                </Text>
              </View>
              <Picker
                mode="selector"
                range={d.options}
                value={index}
                onChange={(e) => setField(d.key, d.options?.[Number(e.detail.value)] ?? '')}
              >
                <View className="form-field__input picker-value">{raw || `请选择${d.label}`}</View>
              </Picker>
            </View>
          )
        }
        if (d.datetime) {
          return (
            <DateTimeField
              key={d.key}
              label={d.label}
              required={d.required}
              value={typeof fields[d.key] === 'string' ? (fields[d.key] as string) : ''}
              onChange={(v) => setField(d.key, v)}
            />
          )
        }
        return (
          <FormField
            key={d.key}
            label={d.label}
            required={d.required}
            multiline={d.multiline}
            value={typeof fields[d.key] === 'string' ? (fields[d.key] as string) : ''}
            onChange={(v) => setField(d.key, v)}
          />
        )
      })}

      {!isEdit && (kind === 'event' || kind === 'meeting') ? (
        <View className="menu__item" onClick={() => setAutoCircle((v) => !v)}>
          <View className="menu__row">
            <Text>自动创建圈子</Text>
            <Text className="row-tag">{autoCircle ? '已开启' : '关闭'}</Text>
          </View>
          <Text className="form-field__label">开启后，报名者自动加入本活动圈子；活动结束后圈子保留。</Text>
        </View>
      ) : null}

      <Button className="btn-primary" loading={submitting || loadingEdit} onClick={() => void submit()}>
        {isEdit ? '保存并提交审核' : '提交审核'}
      </Button>
    </View>
  )
}
