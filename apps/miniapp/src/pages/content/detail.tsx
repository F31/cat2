import { fontClass } from '../../services/font'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import Taro, { useRouter, useShareAppMessage } from '@tarojs/taro'
import { requireOnboarded, isOnboardRequiredError, promptOnboardRequired } from '../../services/onboardGate'
import { View, Text, Button } from '@tarojs/components'
import { ApiError, type ContentKindSchema, type DetailData, type SignupState, type CircleMount } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { getToken } from '../../utils/token'
import { useLoginState } from '../../hooks/useLoginState'
import StateView from '../../components/StateView'
import SubscribeAsk from '../../components/SubscribeAsk'
import { askSubscribe } from '../../services/subscribe'
import PolicyGate from '../../components/PolicyGate'
import ContentMedia from '../../components/ContentMedia'
import ContentOwner from '../../components/ContentOwner'
import { formatField } from '../../utils/contentFormat'
import { isPast, timedInfo } from '../../utils/contentTime'

const LEVEL_LABEL: Record<number, string> = { 1: 'VIP 会员', 2: 'SVIP 会员', 3: 'SVIP 会员' }
const SIGNUP_KINDS = new Set(['event', 'meeting'])
const TIMED_KEYS = new Set(['start_at', 'end_at', 'location', 'venue_point', 'participant_limit', 'participant_count', 'signup_method', 'poster_file_id', 'intro'])
const FIELD_LABELS: Record<string, string> = {
  amount_wan: '金额（万元）',
  stage: '阶段',
  core_strength: '核心优势',
  key_points: '关键点',
  intro: '简介',
  target_customers: '目标客户',
  target_channels: '目标渠道',
  carousel_file_ids: '产品图片',
  image_file_ids: '项目图片',
  venue_point: '场馆点位',
  participant_limit: '人数上限',
  participant_count: '已报名人数',
  signup_method: '报名方式',
  signup_required: '报名方式',
  start_at: '开始时间',
  end_at: '结束时间',
  location: '地点',
  project_type: '项目类型',
  cooperation_mode: '合作方式',
  budget_text: '预算',
  demander: '需求方',
  undertaker: '承接方',
  cooperation_demand: '合作需求',
  category: '产品分类',
  brand: '品牌',
  spec: '规格型号',
  unit_price_text: '单价',
  supply_cycle: '供货周期',
  application_scenario: '应用场景',
  agency_policy: '代理政策',
  theme: '会议主题',
  host: '主办方',
  attendee_target: '参会对象',
  agenda: '议程',
  event_type: '活动类型',
  ticketing_plan: '票务方案',
  contact_phone: '合作联系',
  cover_file_id: '封面',
  poster_file_id: '海报',
}
const HIDDEN_FIELDS = new Set(['warehouse_status'])
const KIND_TITLE: Record<string, string> = {  'content.project': '项目详情',
  'content.product': '产品详情',
  'content.meeting': '会议详情',
  'content.event': '活动详情',
  project: '项目详情',
  product: '产品详情',
  meeting: '会议详情',
  event: '活动详情',
}
const KIND_GLYPH: Record<string, string> = { project: '项', product: '品', meeting: '会', event: '活' }
const MEDIA_KEYS = new Set(['image_file_ids', 'carousel_file_ids', 'poster_file_id', 'cover_file_id'])

// 六类详情页的字段顺序（PRD 5.4）：项目/产品偏商业信息，会议/活动偏时间地点报名。
const KIND_SECTIONS: Record<string, Array<[string, string]>> = {
  project: [
    ['project_type', '项目类型'],
    ['cooperation_mode', '合作方式'],
    ['budget_text', '预算'],
    ['demander', '需求方'],
    ['undertaker', '承接方'],
    ['target_customers', '目标客户'],
    ['target_channels', '目标渠道'],
    ['cooperation_demand', '合作需求'],
    ['core_strength', '项目核心优势'],
    ['key_points', '项目关键点'],
    ['intro', '项目简介'],
    ['contact_phone', '合作联系'],
  ],
  product: [
    ['category', '产品分类'],
    ['brand', '品牌'],
    ['spec', '规格型号'],
    ['unit_price_text', '单价'],
    ['supply_cycle', '供货周期'],
    ['target_customers', '目标客户'],
    ['target_channels', '目标渠道'],
    ['core_strength', '产品核心优势'],
    ['key_points', '产品关键点'],
    ['application_scenario', '应用场景'],
    ['agency_policy', '代理政策'],
    ['intro', '产品简介'],
    ['contact_phone', '合作联系'],
  ],
  meeting: [
    ['theme', '会议主题'],
    ['host', '主办方'],
    ['attendee_target', '参会对象'],
    ['agenda', '会议议程'],
    ['signup_required', '报名方式'],
    ['intro', '会议简介'],
  ],
  event: [
    ['event_type', '活动类型'],
    ['host', '主办方'],
    ['attendee_target', '参会对象'],
    ['agenda', '活动议程'],
    ['ticketing_plan', '票务方案'],
    ['signup_required', '报名方式'],
    ['intro', '活动简介'],
  ],
}

// 六类详情页共用壳（详细设计 5.6）：基本信息/认证标识/标签/需求供给/核心优势/简介；
// 底部「关注Ta / 联系Ta（会员）」；游客可看，联系方式仅会员可见。
export default function ContentDetail() {
  const router = useRouter()
  const ref = decodeURIComponent(router.params.ref ?? '')
  const [detail, setDetail] = useState<DetailData | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [contactOpen, setContactOpen] = useState(false)
  const [phone, setPhone] = useState<string | null>(null)
  const [justFollowed, setJustFollowed] = useState(false)
  const [favorited, setFavorited] = useState(false)
  const [favoriteBusy, setFavoriteBusy] = useState(false)
  const [signup, setSignup] = useState<SignupState | null>(null)
  const [myUserId, setMyUserId] = useState('')
  const [regionNames, setRegionNames] = useState<Record<string, string>>({})
  const [mounting, setMounting] = useState(false)
  const [mounts, setMounts] = useState<CircleMount[]>([])
  const [schemas, setSchemas] = useState<Record<string, ContentKindSchema>>({})
  // 登录态必须是可响应的：冷启动瞬间令牌可能尚未恢复，直接用 getToken() 会把页面
  // 固化成"未登录"（一直显示「去登录」），直到下次进入页面才恢复。
  const { logged: loggedIn, settling: authSettling } = useLoginState()

  const load = async () => {
    if (getToken() && !(await requireOnboarded())) return
    setLoading(true)
    setError(false)
    try {
      const data = await api.getDetail(ref)
      setDetail(data)
      const codes = [data.card?.region_code, data.content?.region_code].filter(
        (v, i, arr): v is string => !!v && arr.indexOf(v) === i,
      )
      for (const code of codes) {
        void api
          .listDict('region', undefined, code)
          .then((res) => {
            const hit = (res.items ?? []).find((x) => x.code === code)
            if (hit?.name) setRegionNames((prev) => ({ ...prev, [code]: hit.name }))
          })
          .catch(() => undefined)
      }
      const kind = data.content?.kind
      if (loggedIn) {
        try {
          const me = await api.me()
          setMyUserId(me.id)
        } catch {
          setMyUserId('')
        }
      }
      if (data.content && kind && SIGNUP_KINDS.has(kind) && loggedIn) {
        try {
          setSignup(await api.signupState(data.content.id))
        } catch {
          setSignup(null)
        }
      }
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  // 首次进入加载一次；登录态从"未登录"变为"已登录"后再补一次（取完整详情/报名状态）。
  const lastLogged = useRef<boolean | null>(null)
  useEffect(() => {
    if (lastLogged.current === loggedIn) return
    lastLogged.current = loggedIn
    void load()
  }, [loggedIn])

  useEffect(() => {
    void Taro.showShareMenu({ withShareTicket: true })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    let alive = true
    void api
      .contentKinds()
      .then((res) => {
        if (alive) setSchemas(Object.fromEntries(res.items.map((it) => [it.kind, it])))
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [])

  const loadMounts = async () => {
    if (!getToken()) {
      setMounts([])
      return
    }
    try {
      const res = await api.myCircleMounts(ref)
      setMounts(res.items ?? [])
    } catch {
      setMounts([])
    }
  }

  useEffect(() => {
    void loadMounts()
  }, [detail?.content?.id, loggedIn])

  useEffect(() => {
    if (!detail?.content || !loggedIn) {
      setFavorited(false)
      return
    }
    let alive = true
    const targetType = detail.ref.slice(0, detail.ref.lastIndexOf(':'))
    void api
      .favorites(detail.content.kind)
      .then((res) => {
        if (!alive) return
        setFavorited((res.items ?? []).some((it) => it.target.type === targetType && it.target.id === detail.content?.id))
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [detail?.content?.id, detail?.ref, loggedIn])

  useShareAppMessage(() => {
    const fc = detail?.from_circle
    const base = `/pages/content/detail?ref=${encodeURIComponent(ref)}`
    return {
      title: fc ? `来自「${fc.name}」的分享` : detail?.card?.name ?? String(detail?.content?.title ?? '猫平方'),
      path: fc ? `${base}&from_circle=${fc.id}` : base,
    }
  })

  const joinFromCircle = async () => {
    if (!detail?.from_circle) return
    if (detail.from_circle.joined) {
      Taro.navigateTo({ url: `/pages/circle/detail?id=${detail.from_circle.id}` })
      return
    }
    try {
      await ensureLogin()
      await api.applyCircle(detail.from_circle.id)
      Taro.showToast({ title: '已申请加入', icon: 'success' })
      void load()
    } catch (e) {
      const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      Taro.showToast({ title: code === 140003 ? '需先完成实名认证' : '加入失败', icon: 'none' })
    }
  }

  const toggleFollow = async () => {
    if (!detail) return
    const owner = detail.owner
    if (!owner?.user_id) {
      Taro.showToast({ title: '无法识别发布者', icon: 'none' })
      return
    }
    try {
      await ensureLogin()
      const target = `${owner.identity_type === 2 ? 'org' : 'user'}:${owner.user_id}`
      if (detail.following) {
        await api.unfollow(target)
        setJustFollowed(false)
      } else {
        await api.follow(target)
        setJustFollowed(true) // 关注=订阅：提示后续动态通知
      }
      setDetail({ ...detail, following: !detail.following })
    } catch (e) {
      if (isOnboardRequiredError(e)) {
        await promptOnboardRequired()
        return
      }
      Taro.showToast({ title: '操作失败', icon: 'none' })
    }
  }

  const toggleFavorite = async () => {
    if (!detail?.content || favoriteBusy) return
    setFavoriteBusy(true)
    try {
      await ensureLogin()
      const target = detail.ref
      if (favorited) {
        await api.unfavorite(target)
        setFavorited(false)
        Taro.showToast({ title: '已取消收藏', icon: 'none' })
      } else {
        await api.favorite(target)
        setFavorited(true)
        Taro.showToast({ title: '已收藏', icon: 'success' })
      }
    } catch {
      Taro.showToast({ title: '操作失败，请重试', icon: 'none' })
    } finally {
      setFavoriteBusy(false)
    }
  }

  const toggleSignup = async () => {
    if (!detail?.content || detail.preview_only) return
    try {
      await ensureLogin()
      const id = detail.content.id
      const res = signup?.signed_up ? await api.cancelSignup(id) : await api.signupContent(id)
      setSignup(res)
      if (res.signed_up) {
        Taro.showToast({ title: '报名成功', icon: 'success' })
      } else {
        Taro.showToast({ title: '已取消报名', icon: 'success' })
      }
    } catch (e) {
      if (e instanceof ApiError && e.code === 110007) {
        Taro.showToast({ title: '名额已满', icon: 'none' })
      } else if (e instanceof ApiError && e.code === 110008) {
        Taro.showToast({ title: '该内容不支持报名', icon: 'none' })
      } else if (e instanceof ApiError && e.code === 110009) {
        Taro.showToast({ title: '报名已截止', icon: 'none' })
      } else {
        Taro.showToast({ title: '操作失败，请重试', icon: 'none' })
      }
    }
  }

  const mountToCircle = async () => {
    if (!detail?.content || mounting) return
    setMounting(true)
    try {
      await ensureLogin()
      const res = await api.listCircles()
      const circles = res.items ?? []
      if (circles.length === 0) {
        Taro.showToast({ title: '请先创建或加入圈子', icon: 'none' })
        return
      }
      const pick = await Taro.showActionSheet({ itemList: circles.map((c) => c.name) }).catch(() => null)
      if (!pick) return
      const circle = circles[pick.tapIndex]
      if (!circle) return
      const r = await api.mountCircleItem(circle.id, ref)
      await loadMounts()
      Taro.showToast({ title: r.direct ? '已挂载到圈子' : '已提交挂载申请', icon: 'success' })
    } catch (e) {
      const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      Taro.showToast({
        title: code === 140010 ? '该圈挂载已满' : code === 140002 ? '请先加入该圈子' : '挂载失败',
        icon: 'none',
      })
    } finally {
      setMounting(false)
    }
  }

  const withdrawMount = async (m: CircleMount) => {
    const r = await Taro.showModal({
      title: '取消挂载',
      content: `确定取消「${m.circle_name || '该圈子'}」的挂载吗？`,
      confirmText: '取消挂载',
      confirmColor: '#C2410C',
    }).catch(() => null)
    if (!r?.confirm) return
    try {
      await api.withdrawCircleMount(m.id)
      setMounts((prev) => prev.filter((x) => x.id !== m.id))
      Taro.showToast({ title: '已取消挂载', icon: 'success' })
    } catch {
      Taro.showToast({ title: '取消失败，请重试', icon: 'none' })
    }
  }

  const publisherRef = detail?.card?.user_id
    ? `user:${detail.card.user_id}`
    : detail?.owner?.user_id
      ? `user:${detail.owner.user_id}`
      : ''
  const openPublisher = () => {
    const owner = detail?.owner
    if (!owner?.user_id) return
    const idType = detail?.card?.identity_type ?? owner.identity_type
    const ref = `${idType === 2 ? 'org' : 'user'}:${owner.user_id}`
    void Taro.navigateTo({ url: `/pages/card/index?ref=${encodeURIComponent(ref)}` })
  }

  // 查看内容自带的合作联系电话（发布时填写，会员可见）。
  // 与"联系Ta"不同：这里揭示的是项目/产品字段里的联系方式，不是发布人名片。
  const revealItemContact = async () => {
    if (!ref) return
    try {
      await ensureLogin()
      const res = await api.contactOf(ref)
      setPhone(res.phone)
      setContactOpen(true)
    } catch (e) {
      if (e instanceof ApiError && e.code === 120007) {
        Taro.navigateTo({ url: '/pages/member/open' })
      } else if (e instanceof ApiError && e.code === 2) {
        Taro.showToast({ title: '请先登录', icon: 'none' })
      } else {
        Taro.showToast({ title: '对方暂未配置联系方式', icon: 'none' })
      }
    }
  }

  // 联系Ta：会员权益（揭示手机号）；非会员引导开通。
  const revealContact = async () => {
    try {
      await ensureLogin()
      const targetRef = publisherRef || ref
      const res = await api.contactOf(targetRef)
      setPhone(res.phone)
      setContactOpen(true)
    } catch (e) {
      if (e instanceof ApiError && e.code === 120007) {
        Taro.navigateTo({ url: '/pages/member/open' })
      } else if (e instanceof ApiError && e.code === 2) {
        Taro.showToast({ title: '请先登录', icon: 'none' })
      } else {
        Taro.showToast({ title: '操作失败，请重试', icon: 'none' })
      }
    }
  }

  const callPhone = async () => {
    const number = String(phone || '').replace(/[^\d+]/g, '')
    if (!number) {
      Taro.showToast({ title: '暂无可拨打的联系电话', icon: 'none' })
      return
    }
    try {
      await Taro.makePhoneCall({ phoneNumber: number })
    } catch {
      /* 用户取消拨号 */
    }
  }

  const openSession = async () => {
    if (!publisherRef) {
      Taro.showToast({ title: '无法识别发布者，暂不能发消息', icon: 'none' })
      return
    }
    try {
      await ensureLogin()
      // 单聊只接受 user:<id>；不能把 content.<kind>:<id> 当会话目标。
      const res = await api.ensureSession(publisherRef)
      const title = detail?.card?.name ?? String(detail?.content?.title ?? '会话')
      Taro.navigateTo({
        url: `/pages/msg/chat?session=${encodeURIComponent(res.session.id)}&peer=${encodeURIComponent(title)}`,
      })
    } catch (e) {
      if (e instanceof ApiError && e.code === 70004) {
        Taro.navigateTo({ url: '/pages/member/open' })
      } else {
        Taro.showToast({ title: '发起会话失败', icon: 'none' })
      }
    }
  }

  if (!detail) {
    return (
      <View className={`page ${fontClass()}`}>
        <StateView loading={loading} error={error} onRetry={() => void load()} />
      </View>
    )
  }

  const card = detail.card
  const content = detail.content
  const title = card?.name ?? String(content?.title ?? '未命名')
  const typeName = card ? (card.identity_type === 2 ? '企业/机构详情' : '个人详情') : (KIND_TITLE[detail.type] ?? KIND_TITLE[`content.${detail.type}`] ?? '详情')
  const signupEnded = !!content && SIGNUP_KINDS.has(content.kind) && isPast(content.fields?.end_at)
  const isOwner = !!content && !!myUserId && detail.owner?.user_id === myUserId
  const fields = content?.fields ?? {}
  const ordered = content
    ? (KIND_SECTIONS[content.kind] ?? []).slice().sort((a, b) => {
        const order = schemas[content.kind]?.detail_fields ?? []
        const ia = order.indexOf(a[0])
        const ib = order.indexOf(b[0])
        return (ia < 0 ? 999 : ia) - (ib < 0 ? 999 : ib)
      })
    : []
  const orderedKeys = new Set(ordered.map(([k]) => k))

  const typeGlyph = content ? (KIND_GLYPH[content.kind] ?? content.kind.slice(0, 1)) : '猫'

  return (
    <View className={`page content-detail ${fontClass()}`}>
      <View className="cd-hero">
        <View className={`cd-hero__avatar cd-hero__avatar--${content?.kind ?? 'default'}`}>
          <Text>{typeGlyph}</Text>
        </View>
        <View className="cd-hero__body">
          <Text className="cd-hero__title">{title}</Text>
          <Text className="cd-hero__meta">
            {typeName}
            {card?.region_code ? ` · ${regionNames[card.region_code] || card.region_code}` : ''}
            {content?.region_code ? ` · ${regionNames[content.region_code] || content.region_code}` : ''}
          </Text>
          {detail.owner?.name ? (
            <Text className="cd-hero__owner" onClick={openPublisher}>
              发布方：{detail.owner.name} ›
            </Text>
          ) : null}
        </View>
      </View>
      {detail.badges && detail.badges.length > 0 ? (
        <View className="detail-badges cd-badges">
          {detail.badges.map((b) => (
            <Text key={b.code} className="tag tag--verified">
              {b.label}
            </Text>
          ))}
          {detail.member ? (
            <Text className="tag tag--member">{LEVEL_LABEL[detail.member.level] ?? '会员'}</Text>
          ) : null}
        </View>
      ) : null}

      {detail.owner ? <ContentOwner owner={detail.owner} onOpen={openPublisher} /> : null}

      {content ? <ContentMedia fields={fields} kind={content.kind} cover={content.cover_file_id} /> : null}

      {detail.from_circle ? (
        <View className="detail-block" style={{ background: '#f6f8ff', borderRadius: '12px', padding: '16px' }}>
          <Text className="detail-block__title">来自「{detail.from_circle.name}」</Text>
          <Text className="detail-block__body">
            {detail.preview_only ? '加入圈子后可查看全文' : detail.from_circle.joined ? '你已在该圈中' : '加入圈子，参与讨论'}
          </Text>
          <Button className="btn-primary" disabled={!detail.from_circle.can_join && !detail.from_circle.joined} onClick={() => void joinFromCircle()}>
            {detail.from_circle.joined ? '进入圈子' : detail.from_circle.can_join ? '加入圈子' : '该圈已结束'}
          </Button>
        </View>
      ) : null}

      {card ? (
        <>
          {card.industry_codes && card.industry_codes.length > 0 ? (
            <Block title="行业标签">
              <View className="chips">
                {card.industry_codes.map((c) => (
                  <Text key={c} className="chip chip--tag">
                    {c}
                  </Text>
                ))}
              </View>
            </Block>
          ) : null}
          {card.target_customers ? <Block title="目标客户">{card.target_customers}</Block> : null}
          {card.need_codes && card.need_codes.length > 0 ? (
            <Block title="需求">
              <View className="chips">
                {card.need_codes.map((c) => (
                  <Text key={c} className="chip chip--tag">
                    {c}
                  </Text>
                ))}
              </View>
            </Block>
          ) : null}
          {card.offer_codes && card.offer_codes.length > 0 ? (
            <Block title="供给">
              <View className="chips">
                {card.offer_codes.map((c) => (
                  <Text key={c} className="chip chip--tag">
                    {c}
                  </Text>
                ))}
              </View>
            </Block>
          ) : null}
          {card.advantage_field ? <Block title="优势领域">{card.advantage_field}</Block> : null}
          {card.background ? <Block title="背景身份">{card.background}</Block> : null}
          {card.core_strength ? <Block title="核心优势">{card.core_strength}</Block> : null}
          {card.intro ? <Block title="简介">{card.intro}</Block> : null}
        </>
      ) : null}

      {content ? (
        <>
          {content.summary ? <Block title="摘要">{content.summary}</Block> : null}
          {!loggedIn ? (
            authSettling ? (
              <View className="detail-lock">
                <Text className="detail-lock__title">正在恢复登录状态…</Text>
                <Text className="detail-lock__desc">正在自动登录，稍候即可查看完整资料。</Text>
              </View>
            ) : (
              <View className="detail-lock">
                <Text className="detail-lock__title">登录后查看完整资料</Text>
                <Text className="detail-lock__desc">项目详情、合作需求、供给与联系方式需登录后查看。</Text>
                <Button className="btn-primary detail-lock__btn" onClick={() => void Taro.navigateTo({ url: '/pages/auth/enter' })}>
                  去登录
                </Button>
              </View>
            )
          ) : null}
          {content.region_code ? (
            <Block title="区域">{regionNames[content.region_code] || content.region_code}</Block>
          ) : null}
          {content.reject_reason ? <Block title="审核备注">{content.reject_reason}</Block> : null}
          {loggedIn && SIGNUP_KINDS.has(content.kind) ? (
            <View className="detail-block">
              <Text className="detail-block__title">活动信息</Text>
              <Text className="detail-block__body">{timedInfo(content.fields ?? {})}</Text>
              <Text className="detail-block__body" style={{ marginTop: '12px' }}>
                已报名 {signup?.count ?? Number(content.fields?.participant_count ?? 0)} 人
                {(signup?.limit ?? Number(content.fields?.participant_limit ?? 0)) > 0
                  ? ` / 上限 ${signup?.limit ?? Number(content.fields?.participant_limit ?? 0)} 人`
                  : ''}
              </Text>
              {!detail.preview_only ? (
                <Button
                  className="btn-primary"
                  style={{ marginTop: '20px' }}
                  disabled={!signup?.signed_up && (signupEnded || ((signup?.limit ?? 0) > 0 && (signup?.count ?? 0) >= (signup?.limit ?? 0)))}
                  onClick={() => void toggleSignup()}
                >
                  {signup?.signed_up
                    ? '已报名，取消报名'
                    : signupEnded
                      ? '报名已截止'
                      : (signup?.limit ?? 0) > 0 && (signup?.count ?? 0) >= (signup?.limit ?? 0)
                        ? '名额已满'
                        : '报名参加'}
                </Button>
              ) : null}
              {isOwner ? (
                <Button
                  className="btn-secondary"
                  style={{ marginTop: '16px' }}
                  onClick={() => Taro.navigateTo({ url: `/pages/content/signups?id=${content.id}` })}
                >
                  查看报名名单
                </Button>
              ) : null}
            </View>
          ) : null}

          {ordered.map(([k, label]) =>
            fields[k] !== undefined && fields[k] !== '' && !MEDIA_KEYS.has(k) ? (
              <Block key={k} title={label}>
                {formatField(k, fields[k])}
              </Block>
            ) : null,
          )}

          {Object.entries(fields)
            .filter(
              ([k]) =>
                !HIDDEN_FIELDS.has(k) &&
                !orderedKeys.has(k) &&
                !MEDIA_KEYS.has(k) &&
                (!SIGNUP_KINDS.has(content.kind) || !TIMED_KEYS.has(k)),
            )
            .map(([k, v]) => (
              <Block key={k} title={FIELD_LABELS[k] ?? k}>
                {formatField(k, v)}
              </Block>
            ))}
          <PolicyGate
            allowed={!loggedIn || !(content.member_gate && content.member_gate.length > 0)}
            reason="member.required"
            unlockText="去开通"
            onUnlock={() => Taro.navigateTo({ url: '/pages/member/open' })}
          >
            <View />
          </PolicyGate>
          {loggedIn && mounts.length > 0 ? (
            <View className="mount-panel">
              <Text className="mount-panel__title">已挂载的圈子</Text>
              {mounts.map((m) => (
                <View key={m.id} className="mount-item">
                  <View className="mount-item__body">
                    <Text className="mount-item__name">{m.circle_name || '圈子'}</Text>
                    <Text
                      className={`mount-item__status ${m.approval_status === 1 ? 'mount-item__status--ok' : 'mount-item__status--pending'}`}
                    >
                      {m.approval_status === 1 ? '已挂载' : '待内容方确认'}
                    </Text>
                  </View>
                  <Text className="mount-item__cancel" onClick={() => void withdrawMount(m)}>
                    取消挂载
                  </Text>
                </View>
              ))}
            </View>
          ) : null}
          {loggedIn ? (
            <Button className="btn-secondary" loading={mounting} style={{ marginTop: '20px' }} onClick={() => void mountToCircle()}>
              {isOwner ? '挂载到我的圈子' : '申请挂载到我的圈子'}
            </Button>
          ) : null}
          {isOwner && content.status === 2 ? (
            <Button
              className="btn-primary"
              style={{ marginTop: '16px' }}
              disabled={content.pending_action === 'restore'}
              onClick={async () => {
                if (content.pending_action === 'restore') return
                const r = await Taro.showModal({
                  title: '申诉恢复上架',
                  content: '提交后将由平台重新审核；审核通过后内容会恢复展示。请确认内容已按规范整改。',
                  confirmText: '提交申诉',
                })
                if (!r.confirm) return
                try {
                  await api.restoreContent(content.id)
                  setDetail((prev) => (prev ? { ...prev, content: { ...prev.content!, pending_action: 'restore' } } : prev))
                  Taro.showToast({ title: '已提交申诉，等待平台审核', icon: 'success' })
                } catch {
                  Taro.showToast({ title: '提交失败，请稍后重试', icon: 'none' })
                }
              }}
            >
              {content.pending_action === 'restore' ? '恢复审核中' : '申诉恢复上架'}
            </Button>
          ) : null}
        </>
      ) : null}

      <SubscribeAsk
        visible={justFollowed && detail.following}
        actionText="开启通知"
        onAction={() => void askSubscribe()}
      />

      <View className="detail-actions">
        {detail.content?.has_contact ? (
          <Button className="btn-secondary" onClick={() => void revealItemContact()}>
            查看合作联系方式
          </Button>
        ) : null}
        {detail.content ? (
          <Button className="btn-primary" loading={favoriteBusy} onClick={() => void toggleFavorite()}>
            {favorited ? '已收藏' : '收藏'}
          </Button>
        ) : null}
      </View>

      {contactOpen ? (
        <View className="auth-mask">
          <View className="auth-modal">
            <Text className="auth-modal__title">联系方式</Text>
            <Text className="auth-modal__row auth-modal__phone" onClick={() => void callPhone()}>
              {phone ? phone : '对方暂未配置联系方式'}
            </Text>
            {phone ? <Text className="form-field__label">点击号码可直接拨打</Text> : null}
            <View className="auth-modal__actions">
              <Button className="btn-secondary auth-modal__btn" onClick={() => setContactOpen(false)}>
                关闭
              </Button>
              <Button className="btn-primary auth-modal__btn" onClick={() => void openSession()}>
                发消息
              </Button>
            </View>
          </View>
        </View>
      ) : null}
    </View>
  )
}

function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <View className="detail-block">
      <Text className="detail-block__title">{title}</Text>
      <Text className="detail-block__body">{children}</Text>
    </View>
  )
}
