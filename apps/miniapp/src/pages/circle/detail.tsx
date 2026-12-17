import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow, useRouter, useShareAppMessage } from '@tarojs/taro'
import { View, Text, Button, Canvas, Image } from '@tarojs/components'
import type { Circle, CircleDemand, CircleFeed, CircleMember, CircleMount } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { getToken } from '../../utils/token'
import StateView from '../../components/StateView'
import FormField from '../../components/FormField'
import { useMediaURL } from '../../hooks/useMediaURL'

const DEMAND_STATUS: Record<number, string> = { 0: '有效', 1: '已过期', 2: '已删除' }
const FEED_PREVIEW_MAX = 50
const feedText = (text: string) => {
  const chars = Array.from(text || '')
  return chars.length > FEED_PREVIEW_MAX ? `${chars.slice(0, FEED_PREVIEW_MAX).join('')}…` : (text || '')
}

// 圈详情：游客/非成员仅关于本圈+申请；成员看公告/动态/需求/挂载/成员；圈主可审核入圈申请。
export default function CircleDetail() {
  const router = useRouter()
  const id = router.params.id ?? ''
  const [circle, setCircle] = useState<Circle | null>(null)
  const coverURL = useMediaURL(circle?.cover_file_id || '')
  const [feeds, setFeeds] = useState<CircleFeed[]>([])
  const [demands, setDemands] = useState<CircleDemand[]>([])
  const [mounts, setMounts] = useState<CircleMount[]>([])
  const [members, setMembers] = useState<CircleMember[]>([])
  const [pendingCount, setPendingCount] = useState(0)
  const [myUserId, setMyUserId] = useState('')
  const [regionName, setRegionName] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  // 圈子已被清理/删除：给出明确提示，而不是笼统的“加载失败”
  const [gone, setGone] = useState(false)
  const [tab, setTab] = useState<'about' | 'feed' | 'mount' | 'members' | 'events'>('about')
  const [editingAnnouncement, setEditingAnnouncement] = useState(false)
  const [announcementInput, setAnnouncementInput] = useState('')
  const [announcementSaving, setAnnouncementSaving] = useState(false)

  const load = async () => {
    if (!getToken()) {
      void Taro.redirectTo({ url: '/pages/auth/enter' })
      return
    }
    setLoading(true)
    setError(false)
    try {
      const c = await api.circleDetail(id) // 已登录才可浏览圈子
      setCircle(c)
      if (c.region_code) {
        if (c.region_code === '0') {
          setRegionName('全国')
        } else {
          void api
            .listDict('region', undefined, c.region_code)
            .then((res) => {
              const hit = (res.items ?? []).find((x) => x.code === c.region_code)
              setRegionName(hit?.name ?? '')
            })
            .catch(() => undefined)
        }
      }
      const joined = c.joined || (c.my_role ?? 0) > 0
      if (joined) {
        // 成员数据失败只影响对应区块，不能把整页打成「加载失败」
        try {
          await ensureLogin()
          const [f, d, m, ms, me, apps] = await Promise.all([
            api.listCircleFeeds(id),
            api.listCircleDemands(id),
            api.circleMounts(id),
            api.circleMembers(id),
            api.me(),
            c.my_role === 1 ? api.listCircleApplications(id, 1).catch(() => null) : Promise.resolve(null),
          ])
          setFeeds(f.items ?? [])
          setDemands(d.items ?? [])
          setMounts(m.items ?? [])
          setMembers(ms.items ?? [])
          setMyUserId(me.id)
          if (apps) setPendingCount((apps.items ?? []).length)
        } catch (e) {
          console.warn('[circle] 成员数据加载失败', e)
        }
      }
    } catch (e) {
      const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      if (code === 140001) {
        setGone(true)
      } else {
        setError(true)
      }
    } finally {
      setLoading(false)
    }
  }

  useDidShow(() => {
    void load()
    void Taro.showShareMenu({ withShareTicket: true })
  })

  useShareAppMessage(() => ({
    title: circle ? `来自「${circle.name}」的圈子` : '猫平方圈子',
    path: `/pages/circle/detail?id=${id}`,
  }))

  const saveCard = async () => {
    if (!circle) return
    try {
      Taro.showLoading({ title: '生成名片…' })
      const c = await api.circleCard(id)
      const fs = Taro.getFileSystemManager()
      const qrPath = `${Taro.env.USER_DATA_PATH}/circle-qr-${Date.now()}.png`
      fs.writeFileSync(qrPath, Taro.base64ToArrayBuffer(c.qr_png_base64), 'binary')
      const ctx = Taro.createCanvasContext('circleCard')
      ctx.setFillStyle('#ffffff')
      ctx.fillRect(0, 0, 750, 1000)
      ctx.setFillStyle('#2f54eb')
      ctx.fillRect(0, 0, 750, 12)
      ctx.setFillStyle('#111111')
      ctx.setFontSize(46)
      ctx.fillText(c.name.slice(0, 14), 40, 110)
      ctx.setFillStyle('#666666')
      ctx.setFontSize(26)
      wrapText(ctx, c.intro || '这个圈子还没有简介', 40, 175, 24, 38)
      ctx.setFillStyle('#333333')
      ctx.setFontSize(28)
      ctx.fillText(`圈主：${c.owner_name}`, 40, 470)
      ctx.fillText(`${c.member_count} 位成员`, 40, 520)
      ctx.setFillStyle('#2f54eb')
      ctx.setFontSize(30)
      ctx.fillText('扫码加入圈子', 40, 780)
      ctx.setFillStyle('#999999')
      ctx.setFontSize(22)
      ctx.fillText(`邀请码 ${c.invite_code}`, 40, 830)
      ctx.drawImage(qrPath, 470, 720, 220, 220)
      await new Promise<void>((resolve) => ctx.draw(false, () => resolve()))
      const res = await Taro.canvasToTempFilePath({ canvasId: 'circleCard' })
      await Taro.saveImageToPhotosAlbum({ filePath: res.tempFilePath })
      Taro.hideLoading()
      Taro.showToast({ title: '已保存到相册', icon: 'success' })
    } catch {
      Taro.hideLoading()
      Taro.showToast({ title: '保存失败（需相册权限）', icon: 'none' })
    }
  }

  const join = async () => {
    try {
      await ensureLogin()
      await api.applyCircle(id)
      Taro.showToast({ title: '已提交申请，等待圈主审核', icon: 'success' })
      void load()
    } catch (e) {
      const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      Taro.showToast({ title: code === 140003 ? '需先完成实名认证' : '申请失败', icon: 'none' })
    }
  }

  const share = async () => {
    try {
      await ensureLogin()
      const t = await api.circleInvite(id)
      Taro.setClipboardData({ data: t.code })
      Taro.showToast({ title: '邀请码已复制', icon: 'success' })
    } catch {
      Taro.showToast({ title: '仅成员可邀请', icon: 'none' })
    }
  }

  const deleteFeed = async (f: CircleFeed) => {
    const r = await Taro.showModal({ title: '删除动态', content: '删除后不可恢复，确认删除？' })
    if (!r.confirm) return
    try {
      await api.deleteCircleFeed(id, f.id)
      Taro.showToast({ title: '已删除', icon: 'success' })
      void load()
    } catch {
      Taro.showToast({ title: '仅圈主或作者可删除', icon: 'none' })
    }
  }

  const renew = async (d: CircleDemand) => {
    try {
      await api.renewCircleDemand(d.id)
      Taro.showToast({ title: '已续期 30 天', icon: 'success' })
      void load()
    } catch {
      Taro.showToast({ title: '仅作者可续期', icon: 'none' })
    }
  }

  const toCube = async (d: CircleDemand) => {
    try {
      const res = await api.listCubes()
      const cubes = res.items ?? []
      if (cubes.length === 0) {
        Taro.showToast({ title: '请先创建或加入猫立方', icon: 'none' })
        return
      }
      const pick = await Taro.showActionSheet({ itemList: cubes.map((c) => c.name) })
      const cube = cubes[pick.tapIndex]
      if (!cube) return
      await api.demandToCube(id, d.id, cube.id)
      Taro.showToast({ title: '已转入猫立方办', icon: 'success' })
      void load()
    } catch (e) {
      const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      Taro.showToast({ title: code === 140002 ? '仅猫王/猫蜜可发起' : '转入失败', icon: 'none' })
    }
  }

  const openMount = (m: CircleMount) => {
    Taro.navigateTo({ url: `/pages/content/detail?ref=${encodeURIComponent(m.item_ref)}` })
  }

  const leaveCircle = async () => {
    const r = await Taro.showModal({
      title: '退出圈子',
      content: '退出后将不再收到圈内动态与需求，可凭邀请码重新加入。确定退出吗？',
      confirmText: '确认退出',
      confirmColor: '#C2410C',
    }).catch(() => null)
    if (!r?.confirm) return
    try {
      await api.leaveCircle(id)
      Taro.showToast({ title: '已退出圈子', icon: 'success' })
      setTimeout(() => {
        void Taro.navigateBack().catch(() => Taro.switchTab({ url: '/pages/home-circle/index' }))
      }, 600)
    } catch (e) {
      const msg = e instanceof Error ? e.message.replace(/^circle:\s*/i, '') : ''
      Taro.showToast({ title: msg || '退出失败', icon: 'none' })
    }
  }

  // 圈主移出成员（二次确认，避免误触）
  const kickMember = async (m: CircleMember) => {
    const r = await Taro.showModal({
      title: '移出成员',
      content: `确认把「${m.nickname || '圈成员'}」移出圈子？对方可凭邀请码重新加入。`,
      confirmText: '移出',
      confirmColor: '#C2410C',
    }).catch(() => null)
    if (!r?.confirm) return
    try {
      await api.removeCircleMember(id, m.user_id)
      Taro.showToast({ title: '已移出', icon: 'success' })
      void load()
    } catch (e) {
      const msg = e instanceof Error ? e.message.replace(/^circle:\s*/i, '') : ''
      Taro.showToast({ title: msg || '移出失败', icon: 'none' })
    }
  }

  const decideMount = async (m: CircleMount, approve: boolean) => {
    try {
      await api.decideCircleMount(m.id, approve)
      Taro.showToast({ title: approve ? '已同意挂载' : '已拒绝挂载', icon: 'success' })
      void load()
    } catch {
      Taro.showToast({ title: '操作失败', icon: 'none' })
    }
  }

  if (gone) {
    return (
      <View className={`page ${fontClass()}`}>
        <View className="detail-block">
          <Text className="detail-block__title">该圈子已不存在</Text>
          <Text className="detail-block__body">
            这个圈子可能已被清理或解散，相关通知先保留但内容已不可访问。你可以返回消息列表，或去「圈子广场」看看其他圈子。
          </Text>
          <Button className="btn-primary" onClick={() => void Taro.navigateBack()}>
            返回
          </Button>
        </View>
      </View>
    )
  }

  if (!circle && (loading || error)) {
    return (
      <View className={`page ${fontClass()}`}>
        <StateView loading={loading} error={error} onRetry={() => void load()} />
      </View>
    )
  }
  if (!circle) return null
  const joined = circle.joined || (circle.my_role ?? 0) > 0
  const isOwner = circle.my_role === 1
  const dynamics = feeds
  const defaultAnnouncement = `欢迎加入${circle.name}`
  const startEditAnnouncement = () => {
    setAnnouncementInput(circle.announcement ?? '')
    setEditingAnnouncement(true)
  }
  const cancelEditAnnouncement = () => {
    setEditingAnnouncement(false)
    setAnnouncementInput('')
  }
  const saveAnnouncement = async () => {
    const text = announcementInput.trim()
    if (Array.from(text).length > 100) {
      Taro.showToast({ title: '公告最多 100 字', icon: 'none' })
      return
    }
    setAnnouncementSaving(true)
    try {
      const res = await api.updateCircleAnnouncement(id, text)
      setCircle((prev) => (prev ? { ...prev, announcement: res.announcement } : prev))
      setEditingAnnouncement(false)
      setAnnouncementInput('')
      Taro.showToast({ title: '公告已保存', icon: 'success' })
    } catch (e) {
      const msg = e instanceof Error ? e.message.replace(/^circle:\s*/i, '') : ''
      Taro.showToast({ title: msg || '保存失败', icon: 'none' })
    } finally {
      setAnnouncementSaving(false)
    }
  }
  const renderFeed = (f: CircleFeed) => (
    <View key={f.id} className="menu__item menu__item--block">
      <View className="menu__row">
        <Text>{f.author_name || '圈成员'}</Text>
      </View>
      <Text className="detail-block__body circle-feed__text">{feedText(f.text)}</Text>
      <Text className="form-field__label">{f.created_at?.slice(0, 16).replace('T', ' ')}</Text>
      {isOwner || f.author_id === myUserId ? (
        <Text className="row-action" onClick={() => void deleteFeed(f)}>删除</Text>
      ) : null}
    </View>
  )

  return (
    <View className={`page circle-detail ${fontClass()}`}>
      <View className="circle-hero">
        <View className="circle-hero__top">
          <View className="circle-hero__icon">
            {coverURL ? <Image src={coverURL} mode="aspectFill" style={{ width: 64, height: 64, borderRadius: 12 }} /> : <Text>圈</Text>}
          </View>
          <View className="circle-hero__body">
            <Text className="circle-hero__title">{circle.name}</Text>
            <Text className="circle-hero__meta">
              {circle.type === 1 ? '小猫圈' : '大猫圈'} · {circle.member_count} 人 · {circle.status === 0 ? '进行中' : circle.status === 1 ? '已结束' : '已解散'}
            </Text>
            <Text className="circle-hero__intro">{circle.intro || '暂无简介'}</Text>
          </View>
        </View>
      </View>

      {!joined ? (
        <View className="detail-block">
          <Text className="detail-block__title">关于本圈</Text>
          <Text className="detail-block__body">{circle.intro || '暂无简介'}</Text>
          {circle.region_code ? <Text className="form-field__label">区域：{regionName || circle.region_code}</Text> : null}
        </View>
      ) : null}

      {!joined ? (
        <>
          {circle.apply_status === 1 ? (
            <View className="detail-block">
              <Text className="detail-block__title">申请已提交</Text>
              <Text className="detail-block__body">等待圈主审核，通过后会收到通知。</Text>
            </View>
          ) : null}
          {circle.apply_status === 3 ? (
            <View className="detail-block">
              <Text className="detail-block__title">上次申请未通过</Text>
              <Text className="detail-block__body">{circle.apply_reason || '可修改资料后重新申请。'}</Text>
            </View>
          ) : null}
          <View className="detail-actions">
            <Button className="btn-secondary" openType="share">
              分享圈子
            </Button>
            <Button className="btn-primary" disabled={circle.apply_status === 1} onClick={() => void join()}>
              {circle.apply_status === 1 ? '审核中' : circle.apply_status === 3 ? '重新申请' : '申请加入'}
            </Button>
          </View>
          <Text className="empty__hint">非成员仅可见「关于本圈」；加入后可查看动态、挂载与成员。</Text>
        </>
      ) : (
        <>
          {isOwner ? (
            <View className="detail-actions">
              <Button className="btn-secondary" onClick={() => Taro.navigateTo({ url: `/pages/circle/applications?id=${id}` })}>
                入圈申请{pendingCount > 0 ? `（${pendingCount}）` : ''}
              </Button>
              <Button className="btn-primary" onClick={() => Taro.navigateTo({ url: `/pages/circle/publish?id=${id}&owner=1&tab=feed` })}>
                发布动态 / 需求
              </Button>
            </View>
          ) : (
            <Button className="btn-primary" onClick={() => Taro.navigateTo({ url: `/pages/circle/publish?id=${id}&owner=${isOwner ? 1 : 0}` })}>
              发布需求 / 动态
            </Button>
          )}

          <View className="tabs circle-tabs">
            {[
              ['about', '关于本圈'],
              ['feed', '圈内动态'],
              ['mount', '挂载内容'],
              ['members', '成员'],
              ['events', '圈内活动'],
            ].map(([key, label]) => (
              <Text
                key={key}
                className={tab === key ? 'tabs__item tabs__item--active' : 'tabs__item'}
                onClick={() => setTab(key as typeof tab)}
              >
                {label}
              </Text>
            ))}
          </View>

          {tab === 'about' ? (
            <View className="detail-block">
              <Text className="detail-block__title">关于本圈</Text>
              <Text className="detail-block__body">{circle.intro || '暂无简介'}</Text>
              {circle.region_code ? <Text className="form-field__label">区域：{regionName || circle.region_code}</Text> : null}
            </View>
          ) : null}

          {tab === 'feed' ? (
            <>
          <View className="detail-block">
            <View className="menu__row">
              <Text className="detail-block__title">圈公告</Text>
              {isOwner && !editingAnnouncement ? (
                <Text className="row-action" onClick={startEditAnnouncement}>编辑</Text>
              ) : null}
            </View>
            {editingAnnouncement ? (
              <>
                <FormField
                  label="公告内容"
                  value={announcementInput}
                  onChange={setAnnouncementInput}
                  multiline
                  placeholder={defaultAnnouncement}
                />
                <Text className="form-field__hint">
                  {Array.from(announcementInput).length}/100 · 留空保存恢复默认欢迎语
                </Text>
                <View className="detail-actions">
                  <Button size="mini" className="btn-secondary" disabled={announcementSaving} onClick={cancelEditAnnouncement}>
                    取消
                  </Button>
                  <Button size="mini" className="btn-primary" loading={announcementSaving} onClick={() => void saveAnnouncement()}>
                    保存
                  </Button>
                </View>
              </>
            ) : (
              <Text className="detail-block__body">{circle.announcement || defaultAnnouncement}</Text>
            )}
          </View>

          <View className="detail-block">
            <Text className="detail-block__title">圈内动态</Text>
            {dynamics.map(renderFeed)}
            {dynamics.length === 0 ? <Text className="form-field__label">暂无动态</Text> : null}
          </View>

          <View className="detail-block">
            <Text className="detail-block__title">圈内需求</Text>
            {demands.map((d) => (
              <View key={d.id} className="menu__item menu__item--block">
                <Text className="circle-demand__title">{d.title}</Text>
                <Text className="form-field__label">发布者：{d.author_name || '圈成员'}</Text>
                <Text className="detail-block__body circle-demand__body">{d.content}</Text>
                <View className="menu__row-extra">
                  <Text className="row-tag">{d.transfer_ref ? '已转入猫立方' : DEMAND_STATUS[d.status] ?? d.status}</Text>
                  {d.status === 1 ? (
                    <Text className="row-action" onClick={() => void renew(d)}>续期</Text>
                  ) : null}
                  {!d.transfer_ref ? (
                    <Text className="row-action" onClick={() => void toCube(d)}>到猫立方办</Text>
                  ) : null}
                </View>
              </View>
            ))}
            {demands.length === 0 ? <Text className="form-field__label">暂无需求</Text> : null}
          </View>
            </>
          ) : null}

          {tab === 'events' ? (
          <View className="detail-block">
            <Text className="detail-block__title">圈内活动 / 会议</Text>
            {mounts.filter(isTimedMounted).map((m) => (
              <View key={m.id} className="menu__item menu__item--block" onClick={() => openMount(m)}>
                <View className="menu__row">
                  <Text>{m.title || m.item_ref}</Text>
                  <Text className="row-tag">{m.kind === 'event' ? '活动' : '会议'}</Text>
                </View>
                <Text className="form-field__label">
                  {fmtRange(m.start_at)}
                  {m.location ? ` · ${m.location}` : ''}
                </Text>
              </View>
            ))}
            {mounts.filter(isTimedMounted).length === 0 ? (
              <Text className="form-field__label">暂无圈内活动或会议</Text>
            ) : null}
          </View>
          ) : null}

          {tab === 'mount' ? (
          <View className="detail-block">
            <Text className="detail-block__title">挂载内容（{mounts.filter((m) => !isTimedMounted(m)).length}）</Text>
            {mounts.filter((m) => !isTimedMounted(m)).map((m) => (
              <View key={m.id} className="menu__item menu__item--block" onClick={() => openMount(m)}>
                <View className="menu__row">
                  <Text>{m.title || m.item_ref}</Text>
                  <Text className="row-tag">{mountLabel(m)}</Text>
                </View>
                {m.can_decide ? (
                  <View className="menu__row-extra">
                    <Text className="row-action" onClick={(e) => { e.stopPropagation(); void decideMount(m, true) }}>同意</Text>
                    <Text className="row-action" onClick={(e) => { e.stopPropagation(); void decideMount(m, false) }}>拒绝</Text>
                  </View>
                ) : null}
              </View>
            ))}
            {mounts.filter((m) => !isTimedMounted(m)).length === 0 ? <Text className="form-field__label">暂无挂载</Text> : null}
          </View>
          ) : null}

          {tab === 'members' ? (
          <View className="detail-block">
            {/* 人数以圈子 member_count 为准（含圈主），避免"卡片 N 人、列表 M 人"的口径差异 */}
            <Text className="detail-block__title">成员（{circle.member_count}）</Text>
            {!joined ? (
              <Text className="detail-block__body">成员名单仅圈子成员可见。</Text>
            ) : null}
            {members.map((m) => (
              <View key={m.user_id} className="detail-block__row">
                <Text className="detail-block__body">
                  {m.nickname || '圈成员'} · {m.role === 1 ? '圈主' : '成员'}
                </Text>
                {/* 圈主可移出成员（不能移出自己） */}
                {isOwner && m.user_id !== myUserId && m.role !== 1 ? (
                  <Text className="detail-block__action" onClick={() => void kickMember(m)}>
                    移出
                  </Text>
                ) : null}
              </View>
            ))}
          </View>
          ) : null}

          <View className="detail-actions">
            <Button className="btn-secondary" onClick={() => void share()}>
              邀请成员
            </Button>
            <Button className="btn-secondary" onClick={() => void saveCard()}>
              保存圈名片
            </Button>
          </View>
          {isOwner ? (
            <Button className="btn-secondary" onClick={() => Taro.navigateTo({ url: `/pages/circle/settings?id=${id}` })}>
              圈设置
            </Button>
          ) : (
            // 普通成员可自助退出；圈主解散入口统一放在圈设置页
            <Button className="btn-danger" style={{ marginTop: '16px' }} onClick={() => void leaveCircle()}>
              退出圈子
            </Button>
          )}
        </>
      )}
      <Canvas canvasId="circleCard" id="circleCard" style={{ position: 'fixed', left: '-2000px', top: 0, width: '750px', height: '1000px' }} />
    </View>
  )
}

function mountLabel(m: CircleMount): string {
  if (m.approval_status === 0) return '待确认'
  if (m.approval_status === 2) return '已拒绝'
  if (m.kind === 'event') return '活动'
  if (m.kind === 'meeting') return '会议'
  return m.kind === 'project' ? '项目' : m.kind === 'product' ? '产品' : '内容'
}

function isTimedMounted(m: CircleMount): boolean {
  return m.approval_status === 1 && (m.kind === 'event' || m.kind === 'meeting')
}

function fmtRange(v?: string): string {
  if (!v) return '时间待定'
  return v.slice(0, 16).replace('T', ' ')
}

// 简单按字符换行（中文为主；最多 6 行）。
function wrapText(ctx: Taro.CanvasContext, text: string, x: number, y: number, perLine: number, lineHeight: number) {
  const chars = Array.from(text)
  let line = 0
  for (let i = 0; i < chars.length && line < 6; i += perLine) {
    ctx.fillText(chars.slice(i, i + perLine).join(''), x, y + line * lineHeight)
    line++
  }
}
