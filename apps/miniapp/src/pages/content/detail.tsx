import { fontClass } from '../../services/font'
import { useEffect, useState, type ReactNode } from 'react'
import Taro, { useRouter, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Image, Swiper, SwiperItem } from '@tarojs/components'
import { ApiError, type DetailData, type SignupState } from '@catcube/api-client'
import { api } from '../../services/request'
import { mediaURLs } from '../../services/media'
import { ensureLogin } from '../../services/auth'
import { getToken } from '../../utils/token'
import StateView from '../../components/StateView'
import SubscribeAsk from '../../components/SubscribeAsk'
import { askSubscribe } from '../../services/subscribe'
import PolicyGate from '../../components/PolicyGate'
import { useDictName } from '../../hooks/useDictName'
import { useMediaURL } from '../../hooks/useMediaURL'

const LEVEL_LABEL: Record<number, string> = { 1: 'VIP 会员', 2: 'SVIP 会员', 3: '企业版' }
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
const DICT_FIELD: Record<string, string> = {
  need_codes: 'cooperation_demand',
  offer_codes: 'cooperation_supply',
  cooperation_demand: 'cooperation_demand',
  cooperation_supply: 'cooperation_supply',
  industry_codes: 'industry',
  industry: 'industry',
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
  const [signup, setSignup] = useState<SignupState | null>(null)
  const [myUserId, setMyUserId] = useState('')
  const [regionNames, setRegionNames] = useState<Record<string, string>>({})
  const [mounting, setMounting] = useState(false)
  const loggedIn = Boolean(getToken())

  const load = async () => {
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
      if (getToken()) {
        try {
          const me = await api.me()
          setMyUserId(me.id)
        } catch {
          setMyUserId('')
        }
      }
      if (data.content && kind && SIGNUP_KINDS.has(kind) && getToken()) {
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

  useEffect(() => {
    void load()
    void Taro.showShareMenu({ withShareTicket: true })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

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
    try {
      await ensureLogin()
      if (detail.following) {
        await api.unfollow(ref)
        setJustFollowed(false)
      } else {
        await api.follow(ref)
        setJustFollowed(true) // 关注=订阅：提示后续动态通知
      }
      setDetail({ ...detail, following: !detail.following })
    } catch {
      Taro.showToast({ title: '操作失败', icon: 'none' })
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
  const ordered = content ? (KIND_SECTIONS[content.kind] ?? []) : []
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

      {detail.owner ? <OwnerSummary owner={detail.owner} onOpen={openPublisher} /> : null}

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
            <View className="detail-lock">
              <Text className="detail-lock__title">登录后查看完整资料</Text>
              <Text className="detail-lock__desc">项目详情、合作需求、供给与联系方式需登录后查看。</Text>
              <Button className="btn-primary detail-lock__btn" onClick={() => void Taro.navigateTo({ url: '/pages/auth/enter' })}>
                去登录
              </Button>
            </View>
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
          {loggedIn ? (
            <Button className="btn-secondary" loading={mounting} style={{ marginTop: '20px' }} onClick={() => void mountToCircle()}>
              {isOwner ? '挂载到我的圈子' : '申请挂载到我的圈子'}
            </Button>
          ) : null}
          {isOwner && content.status === 2 ? (
            <Button
              className="btn-primary"
              style={{ marginTop: '16px' }}
              onClick={async () => {
                const r = await Taro.showModal({
                  title: '重新上架',
                  content: '将恢复修改前已审核通过的内容并重新展示。',
                  confirmText: '恢复上架',
                })
                if (!r.confirm) return
                try {
                  await api.restoreContent(content.id)
                  Taro.showToast({ title: '已提交恢复审核', icon: 'success' })
                  setTimeout(() => Taro.navigateBack(), 600)
                } catch {
                  Taro.showToast({ title: '暂无可恢复内容', icon: 'none' })
                }
              }}
            >
              重新上架（修改前内容）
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
        <Button className="btn-secondary" onClick={() => void toggleFollow()}>
          {detail.following ? '已关注' : '关注Ta'}
        </Button>
        <Button className="btn-primary" onClick={() => void revealContact()}>
          联系Ta（会员）
        </Button>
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

function OwnerSummary({ owner, onOpen }: { owner: NonNullable<DetailData['owner']>; onOpen: () => void }) {
  const avatarURL = useMediaURL(owner.avatar_file_id || '')
  const company = [owner.company, owner.job_title].filter(Boolean).join(' · ')
  return (
    <View className="cd-owner" onClick={onOpen}>
      <View className="cd-owner__head">
        {avatarURL ? <Image className="cd-owner__avatar" src={avatarURL} mode="aspectFill" /> : null}
        <View className="cd-owner__body">
          <Text className="cd-owner__name">{owner.name || '平台用户'}</Text>
          {company ? <Text className="cd-owner__sub">{company}</Text> : null}
          {owner.association ? <Text className="cd-owner__assoc">{owner.association}</Text> : null}
        </View>
      </View>
      {(owner.industry_codes?.length ?? 0) + (owner.need_codes?.length ?? 0) + (owner.offer_codes?.length ?? 0) > 0 ? (
        <View className="cd-owner__tags">
          {owner.industry_codes && owner.industry_codes.length > 0 ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--industry">行业：</Text>
              {owner.industry_codes.slice(0, 3).map((c) => (
                <DictText key={`i-${c}`} dimension="industry" code={c} />
              ))}
            </View>
          ) : null}
          {owner.offer_codes && owner.offer_codes.length > 0 ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--offer">供：</Text>
              {owner.offer_codes.slice(0, 2).map((c) => (
                <DictText key={`o-${c}`} dimension="cooperation_supply" code={c} />
              ))}
            </View>
          ) : null}
          {owner.need_codes && owner.need_codes.length > 0 ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--need">需：</Text>
              {owner.need_codes.slice(0, 2).map((c) => (
                <DictText key={`n-${c}`} dimension="cooperation_demand" code={c} />
              ))}
            </View>
          ) : null}
        </View>
      ) : null}
      {owner.advantage_field || owner.identity_tag ? (
        <View className="cd-owner__tags">
          {owner.advantage_field ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--advantage">优势：</Text>
              <Text className="cd-owner__value">{owner.advantage_field}</Text>
            </View>
          ) : null}
          {owner.identity_tag ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--identity">身份：</Text>
              <Text className="cd-owner__value">{owner.identity_tag}</Text>
            </View>
          ) : null}
        </View>
      ) : null}
    </View>
  )
}

function ContentMedia({ fields, kind, cover }: { fields: Record<string, unknown>; kind: string; cover?: string }) {
  const [urls, setUrls] = useState<string[]>([])
  const raw: string[] = []
  for (const key of ['image_file_ids', 'carousel_file_ids']) {
    const v = fields[key]
    if (Array.isArray(v)) raw.push(...v.map((x) => String(x)))
  }
  if (raw.length === 0 && fields.poster_file_id) raw.push(String(fields.poster_file_id))
  if (raw.length === 0 && fields.cover_file_id) raw.push(String(fields.cover_file_id))
  if (raw.length === 0 && cover) raw.push(String(cover))
  const key = raw.join(',')
  useEffect(() => {
    let alive = true
    if (raw.length === 0) {
      setUrls([])
      return
    }
    void mediaURLs(raw.slice(0, 6)).then((list) => {
      if (alive) setUrls(list.filter((u): u is string => Boolean(u)))
    })
    return () => {
      alive = false
    }
  }, [key])
  if (urls.length === 0) return null
  const preview = (current: string) => {
    void Taro.previewImage({ current, urls })
  }
  if (urls.length === 1) {
    return (
      <View className={`detail-media detail-media--${kind}`}>
        <Image className="detail-media__img" src={urls[0]} mode="aspectFill" onClick={() => preview(urls[0])} />
      </View>
    )
  }
  return (
    <Swiper className="detail-media__swiper" circular indicatorDots autoplay={false}>
      {urls.map((u) => (
        <SwiperItem key={u}>
          <Image className="detail-media__img" src={u} mode="aspectFill" onClick={() => preview(u)} />
        </SwiperItem>
      ))}
    </Swiper>
  )
}

function timedInfo(fields: Record<string, unknown>): string {
  const start = fmtTime(fields.start_at)
  const end = fmtTime(fields.end_at)
  const time = start && end ? `${start} 至 ${end}` : start || end || '待定'
  const lines = [`时间：${time}`]
  if (fields.location) lines.push(`地点：${String(fields.location)}`)
  if (fields.venue_point) lines.push(`场地：${String(fields.venue_point)}`)
  if (fields.signup_method) lines.push(`报名方式：${String(fields.signup_method)}`)
  if (fields.intro) lines.push(`简介：${String(fields.intro)}`)
  return lines.join('\n')
}

function fmtTime(v: unknown): string {
  if (typeof v !== 'string' || !v) return ''
  return v.slice(0, 16).replace('T', ' ')
}

function formatField(key: string, v: unknown): ReactNode {
  const dimension = DICT_FIELD[key]
  if (dimension) {
    if (Array.isArray(v) && v.length > 0) {
      return (
        <View className="chips">
          {v.map((c) => (
            <DictText key={String(c)} dimension={dimension} code={String(c)} />
          ))}
        </View>
      )
    }
    if (typeof v === 'string' && v) return <DictText dimension={dimension} code={v} />
  }
  if (key === 'amount_wan') return `${String(v)} 万`
  if (key === 'carousel_file_ids' && Array.isArray(v)) return v.length > 0 ? `已上传 ${v.length} 张图片` : '未上传'
  if (typeof v === 'string' || typeof v === 'number') return String(v)
  if (Array.isArray(v)) return v.join('、')
  return JSON.stringify(v)
}

function DictText({ dimension, code }: { dimension: string; code: string }) {
  const name = useDictName(dimension, code)
  return <Text className="chip chip--tag">{name || code}</Text>
}

function isPast(v: unknown): boolean {
  if (typeof v !== 'string' || !v) return false
  const t = Date.parse(v)
  return Number.isFinite(t) && t < Date.now()
}

function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <View className="detail-block">
      <Text className="detail-block__title">{title}</Text>
      <Text className="detail-block__body">{children}</Text>
    </View>
  )
}
