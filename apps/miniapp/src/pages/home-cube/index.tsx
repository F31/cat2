import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button, Input, Image } from '@tarojs/components'
import type { Cube, CubeQuota } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { consumeAuthBack } from '../../utils/authBack'
import { getToken } from '../../utils/token'
import StateView from '../../components/StateView'
import NavBar from '../../components/NavBar'
import LoginGate from '../../components/LoginGate'
import { useAuthGate } from '../../hooks/useAuthGate'
import { useOnboardGate } from '../../hooks/useOnboardGate'
import OnboardGateView from '../../components/OnboardGateView'

// 猫立方 Tab：空态（创建/输入邀请码）或立方列表；点开进入详情。
const CUBE_CAT = require('../../assets/cube-cat.png')

export default function CubeTab() {
  const authed = useAuthGate()
  const { state: gate, recheck } = useOnboardGate(authed, '猫立方')
  const [cubes, setCubes] = useState<Cube[]>([])
  const [quota, setQuota] = useState<CubeQuota | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [code, setCode] = useState('')
  const [tab, setTab] = useState<'joined' | 'created'>('joined')
  const [myId, setMyId] = useState('')
  const [inviteOpen, setInviteOpen] = useState(false)

  const goCreate = async () => {
    try {
      await ensureLogin()
      const [me, certs] = await Promise.all([api.me(), api.myCerts().catch(() => ({ items: [] }))])
      const cert = (certs.items ?? []).find((c) => c.cert_type === 1)
      if (me.realname_status === 1 || cert?.status === 1) {
        void Taro.navigateTo({ url: '/pages/cube/create' })
        return
      }
      if (cert?.status === 0) {
        await Taro.showModal({
          title: '实名审核中',
          content: '你的实名认证正在审核中，审核通过后即可创建猫立方。请耐心等待。',
          showCancel: false,
          confirmText: '知道了',
        })
        return
      }
      const r = await Taro.showModal({
        title: '请先完成实名认证',
        content: '创建猫立方需要先完成实名认证。认证通过后即可创建猫立方并邀请猫蜜。',
        confirmText: '去认证',
        cancelText: '稍后',
      })
      if (r.confirm) void Taro.navigateTo({ url: '/pages/verify/index' })
    } catch {
      Taro.showToast({ title: '请先登录后创建猫立方', icon: 'none' })
    }
  }

  const load = async () => {
    setLoading(true)
    setError(false)
    try {
      await ensureLogin()
      const [res, q, me] = await Promise.all([
        api.listCubes(),
        api.cubeQuota().catch(() => null),
        api.me().catch(() => null),
      ])
      setCubes(res.items ?? [])
      setQuota(q)
      setMyId(me?.id ?? '')
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (authed && gate === 'ok') void load()
  }, [authed, gate])

  useDidShow(() => {
    consumeAuthBack()
    if (!getToken()) return
    if (gate === 'ok') void load()
  })

  const join = async () => {
    if (!code.trim()) return
    try {
      await ensureLogin()
      const cube = await api.joinCube(code.trim())
      setCode('')
      setInviteOpen(false)
      Taro.navigateTo({ url: `/pages/cube/detail?id=${cube.id}` })
    } catch (e) {
      const code2 = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      const msg = e instanceof Error ? e.message.replace(/^cube:\s*/i, '') : ''
      if (code2 === 130003) {
        Taro.showModal({
          title: '加入猫立方需先实名认证',
          content: '当前账号尚未完成实名认证，完成后即可凭邀请码加入。',
          confirmText: '去认证',
          success: (r) => {
            if (r.confirm) void Taro.navigateTo({ url: '/pages/verify/index' })
          },
        })
        return
      }
      Taro.showToast({
        title:
          code2 === 130007
            ? '可加入的猫立方数量已达上限'
            : code2 === 130006
              ? '已被移除，须重新受邀加入'
              : msg || '邀请码无效或已过期',
        icon: 'none',
      })
    }
  }

  const PLAN: Record<number, string> = { 1: '小猫立方', 2: '大猫立方', 3: '大猫立方' }
  const visible = tab === 'created' ? cubes.filter((c) => c.leader_id === myId) : cubes

  if (!authed) {
    return <LoginGate title="猫立方" description="登录后可创建或加入猫立方，与猫蜜协作推进项目。" />
  }

  if (gate !== 'ok') {
    return (
      <>
        <NavBar title="猫立方" />
        <View className={`page cube-page ${fontClass()}`}>
          <OnboardGateView state={gate} onRetry={recheck} />
        </View>
      </>
    )
  }

  return (
    <>
      <NavBar title="猫立方" actions={[{ label: '＋ 创建', onClick: () => void goCreate() }]} />
      <View className={`page cube-page ${fontClass()}`}>
        {cubes.length === 0 ? (
          <StateView loading={loading} error={error} onRetry={() => void load()}>
            <View className="cube-empty">
              <Image className="cube-empty__cat" src={CUBE_CAT} mode="aspectFit" />
              <Text className="cube-empty__title">你还没有加入猫立方</Text>
              <Text className="cube-empty__sub">
                猫立方是产业协作的私密空间：重点合作研究、项目承接、客户报备、集体沟通都在这里完成。
              </Text>
              <View className="cube-empty__actions">
                <Button className="btn-primary cube-empty__action" onClick={() => void goCreate()}>
                  创建猫立方
                </Button>
                <Button className="btn-secondary cube-empty__action" onClick={() => setInviteOpen(true)}>
                  输入邀请码
                </Button>
              </View>
            </View>
          </StateView>
        ) : (
          <>
            <View className="cube-summary">
              <View>
                <Text className="cube-summary__title">小群体深度协作与履约空间</Text>
                <Text className="cube-summary__sub">把合作从「聊过」变成「办成」</Text>
              </View>
              {quota ? (
                <Text className="cube-summary__quota">
                  创建 {quota.created}/{quota.create_limit === 0 ? '不限' : quota.create_limit} · 加入 {quota.joined}/
                  {quota.join_limit === 0 ? '不限' : quota.join_limit}
                </Text>
              ) : null}
            </View>

            <View className="cube-seg">
              <Text className={tab === 'joined' ? 'cube-seg__item cube-seg__item--active' : 'cube-seg__item'} onClick={() => setTab('joined')}>
                我加入
              </Text>
              <Text className={tab === 'created' ? 'cube-seg__item cube-seg__item--active' : 'cube-seg__item'} onClick={() => setTab('created')}>
                我创建
              </Text>
            </View>

            <StateView loading={loading} error={error} onRetry={() => void load()}>
              <View className="cube-list">
                {(['小猫立方', '大猫立方'] as const).map((group) => {
                  const items = visible.filter((c) => (group === '小猫立方' ? c.plan_level <= 1 : c.plan_level >= 2))
                  if (items.length === 0) return null
                  return (
                    <View key={group}>
                      <Text className="section-title">
                        {group}（{items.length}）
                      </Text>
                      {items.map((c) => (
                        <View key={c.id} className="cube-card" onClick={() => Taro.navigateTo({ url: `/pages/cube/detail?id=${c.id}` })}>
                          <View className="cube-card__head">
                            <View className="cube-card__avatar"><Text>猫</Text></View>
                            <View className="cube-card__body">
                              <Text className="cube-card__name">{c.name}</Text>
                              <Text className="cube-card__meta">
                                {c.member_count} 人 · {PLAN[c.plan_level] ?? '小猫立方'}
                                {c.my_role === 1 ? ' · 猫王' : c.my_role === 2 ? ' · 猫蜜' : ''}
                              </Text>
                            </View>
                            <Text className="cube-card__arrow">›</Text>
                          </View>
                          <Text className="cube-card__intro">
                            {c.direction || c.resources || c.strength || '多方协作、项目承接与任务跟进'}
                          </Text>
                        </View>
                      ))}
                    </View>
                  )
                })}
                {visible.length === 0 ? (
                  <Text className="cube-empty-text">{tab === 'created' ? '还没有创建猫立方' : '还没有加入猫立方'}</Text>
                ) : null}
              </View>
            </StateView>

            <View className="cube-actions">
              {tab === 'created' ? (
                <Button className="btn-primary cube-actions__btn" onClick={() => void goCreate()}>
                  创建新猫立方
                </Button>
              ) : null}
              {tab === 'joined' ? (
                <View className="cube-invite">
                  <Input className="cube-invite__input" value={code} placeholder="输入邀请码加入" onInput={(e) => setCode(e.detail.value)} />
                  <Button className="btn-secondary cube-invite__btn" size="mini" onClick={() => void join()}>
                    加入
                  </Button>
                </View>
              ) : null}
            </View>
          </>
        )}
      </View>
      {inviteOpen ? (
        <View className="auth-mask">
          <View className="auth-modal">
            <Text className="auth-modal__title">输入邀请码</Text>
            <Text className="auth-modal__row">输入猫立方邀请码，验证通过后直接进入。</Text>
            <Input
              className="search-row__input"
              value={code}
              placeholder="请输入邀请码"
              focus
              onInput={(e) => setCode(e.detail.value)}
            />
            <View className="auth-modal__actions">
              <Button className="btn-secondary auth-modal__btn" onClick={() => setInviteOpen(false)}>
                取消
              </Button>
              <Button className="btn-primary auth-modal__btn" onClick={() => void join()}>
                加入
              </Button>
            </View>
          </View>
        </View>
      ) : null}
    </>
  )
}
