import { useEffect, useState, type ReactNode } from 'react'
import { Card, Col, Row, Statistic, message } from 'antd'
import {
  AimOutlined,
  AppstoreOutlined,
  BlockOutlined,
  BranchesOutlined,
  BugOutlined,
  ClockCircleOutlined,
  CrownOutlined,
  ExperimentOutlined,
  EyeOutlined,
  FieldTimeOutlined,
  FileTextOutlined,
  GlobalOutlined,
  MoneyCollectOutlined,
  PhoneOutlined,
  RiseOutlined,
  RobotOutlined,
  SafetyCertificateOutlined,
  SearchOutlined,
  ShoppingCartOutlined,
  TeamOutlined,
  UserAddOutlined,
  UserOutlined,
  WarningOutlined,
} from '@ant-design/icons'
import { adminApi, type ReviewMetrics } from '../api/admin'

// 概览：审核 SLA 指标 + 平台核心指标（口径见 docs/ops/dashboards.md，实时查询）。
export default function Dashboard() {
  const [metrics, setMetrics] = useState<ReviewMetrics | null>(null)
  const [core, setCore] = useState<Record<string, number>>({})
  const [groups, setGroups] = useState<Record<string, Record<string, number>>>({})
  const [funnel, setFunnel] = useState<Array<{ key: string; label: string; users: number; conversion: number }>>([])
  const [match, setMatch] = useState<{
    impressions: number
    unique_users: number
    unique_refs: number
    clicks: number
    ctr: number
    buckets?: Array<{ bucket: number; impressions: number; clicks: number; ctr: number }>
  } | null>(null)

  useEffect(() => {
    adminApi
      .reviewMetrics()
      .then(setMetrics)
      .catch((e) => message.error(e instanceof Error ? e.message : '加载失败'))
    adminApi
      .dashboard()
      .then((r) => {
        setCore(r.metrics ?? {})
        setGroups(r.sections ?? {})
      })
      .catch(() => undefined)
    adminApi
      .dashboardFunnel(7)
      .then((r) => setFunnel(r.steps ?? []))
      .catch(() => undefined)
    adminApi
      .discoveryMetrics()
      .then(setMatch)
      .catch(() => undefined)
  }, [])

  const money = (fen?: number) => ((fen ?? 0) / 100).toFixed(2)
  const pct = (v?: number) => ((v ?? 0) * 100).toFixed(2)

  const card = (
    icon: ReactNode,
    title: string,
    value: string | number,
    opts: { suffix?: string; color?: string; note?: string } = {},
  ) => (
    <Card className="dashboard-stat" style={{ height: '100%' }} styles={{ body: { padding: '16px 18px' } }}>
      <Statistic
        title={
          <span className="dashboard-stat__title">
            <span className="dashboard-stat__icon">{icon}</span>
            {title}
          </span>
        }
        value={value}
        suffix={opts.suffix}
        valueStyle={opts.color ? { color: opts.color } : undefined}
      />
      {opts.note ? <div style={{ marginTop: 6, color: '#8c8c8c', fontSize: 12 }}>{opts.note}</div> : null}
    </Card>
  )

  const statCol = (key: string, node: ReactNode) => (
    <Col key={key} xs={24} sm={12} lg={8} xl={4}>
      {node}
    </Col>
  )

  return (
    <>
      <Row gutter={[16, 16]}>
        {statCol('pending', card(<ClockCircleOutlined />, '待审任务', metrics?.pending ?? 0))}
        {statCol('overdue', card(<WarningOutlined />, '超 SLA 任务', metrics?.overdue ?? 0, { color: '#cf1322' }))}
        {statCol('avg', card(<FieldTimeOutlined />, '平均复核耗时（秒）', metrics?.avg_review_seconds ?? 0))}
        {statCol('impressions', card(<EyeOutlined />, '24h 匹配曝光', match?.impressions ?? 0))}
        {statCol('unique_users', card(<TeamOutlined />, '24h 曝光用户', match?.unique_users ?? 0))}
        {statCol('unique_refs', card(<AppstoreOutlined />, '24h 曝光对象', match?.unique_refs ?? 0))}
      </Row>

      <Row gutter={[16, 16]} style={{ marginTop: 16 }}>
        {statCol('clicks', card(<AimOutlined />, '24h 匹配点击', match?.clicks ?? 0))}
        {statCol('ctr', card(<RiseOutlined />, '24h 匹配 CTR', pct(match?.ctr), { suffix: '%' }))}
        {statCol(
          'bucket0',
          card(<ExperimentOutlined />, '对照组 CTR', pct(match?.buckets?.find((x) => x.bucket === 0)?.ctr), {
            suffix: '%',
            note: `曝光 ${match?.buckets?.find((x) => x.bucket === 0)?.impressions ?? 0} · 点击 ${
              match?.buckets?.find((x) => x.bucket === 0)?.clicks ?? 0
            }`,
          }),
        )}
        {statCol(
          'bucket1',
          card(<BranchesOutlined />, '实验组 CTR', pct(match?.buckets?.find((x) => x.bucket === 1)?.ctr), {
            suffix: '%',
            note: `曝光 ${match?.buckets?.find((x) => x.bucket === 1)?.impressions ?? 0} · 点击 ${
              match?.buckets?.find((x) => x.bucket === 1)?.clicks ?? 0
            }`,
          }),
        )}
        {statCol('users_total', card(<UserOutlined />, '用户总数', core.users_total ?? 0))}
        {statCol('users_new', card(<UserAddOutlined />, '今日新增用户', core.users_new_today ?? 0))}
      </Row>

      <Row gutter={[16, 16]} style={{ marginTop: 16 }}>
        {statCol('realname', card(<SafetyCertificateOutlined />, '已实名用户', core.realname_users ?? 0))}
        {statCol('members', card(<CrownOutlined />, '在有效会员', core.members_active ?? 0))}
        {statCol('orders', card(<ShoppingCartOutlined />, '今日支付订单', core.orders_paid_today ?? 0))}
        {statCol('gmv', card(<MoneyCollectOutlined />, '今日 GMV（元）', money(core.gmv_fen_today)))}
        {statCol('circles', card(<GlobalOutlined />, '活跃圈子', core.circles_active ?? 0))}
        {statCol('cubes', card(<BlockOutlined />, '活跃立方', core.cubes_active ?? 0))}
      </Row>

      <Row gutter={[16, 16]} style={{ marginTop: 16 }}>
        {statCol('search', card(<SearchOutlined />, '今日搜索', core.search_events_today ?? 0))}
        {statCol('feed_clicks', card(<AimOutlined />, '今日匹配点击', core.feed_clicks_today ?? 0))}
        {statCol('contacts', card(<PhoneOutlined />, '今日联系发起', core.contacts_today ?? 0))}
        {statCol(
          'ai',
          card(<RobotOutlined />, 'AI 调用 / 降级', `${core.ai_calls_today ?? 0} / ${core.ai_degraded_today ?? 0}`),
        )}
        {statCol(
          'dead',
          card(<BugOutlined />, '死信', core.outbox_dead ?? 0, { color: core.outbox_dead ? '#cf1322' : undefined }),
        )}
        {statCol(
          'review_overdue',
          card(<WarningOutlined />, '审核超 SLA', core.review_overdue ?? 0, {
            color: core.review_overdue ? '#cf1322' : undefined,
          }),
        )}
      </Row>

      <Row gutter={16} align="stretch" style={{ marginTop: 16 }}>
        <Col span={12}>
          <Card
            title="漏斗（近 7 天，去重用户）"
            style={{ height: '100%' }}
            styles={{ body: { padding: 20, minHeight: 220 } }}
          >
            {funnel.map((s) => (
              <div key={s.key} style={{ marginBottom: 10 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 4 }}>
                  <span>{s.label}</span>
                  <span>
                    {s.users}（{(s.conversion * 100).toFixed(1)}%）
                  </span>
                </div>
                <div style={{ height: 8, background: '#16263d', borderRadius: 4 }}>
                  <div
                    style={{
                      width: `${Math.min(100, s.conversion * 100).toFixed(1)}%`,
                      height: 8,
                      background: '#1677ff',
                      borderRadius: 4,
                    }}
                  />
                </div>
              </div>
            ))}
            {funnel.length === 0 ? <span>暂无埋点数据</span> : null}
          </Card>
        </Col>
        <Col span={12} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div className="dashboard-published">
            <span className="dashboard-published__label">
              <FileTextOutlined />
              内容展示中
            </span>
            <span className="dashboard-published__value">{core.contents_published ?? 0}</span>
            <span className="dashboard-published__unit">条</span>
          </div>
          <Card
            title="协作 / 资金（实时）"
            style={{ flex: 1 }}
            styles={{ body: { padding: 20, minHeight: 220 } }}
          >
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, alignContent: 'space-between', height: '100%' }}>
              <span>活跃圈 {groups.collaboration?.circles_active ?? 0}</span>
              <span>活跃立方 {groups.collaboration?.cubes_active ?? 0}</span>
              <span>进行中需求 {groups.collaboration?.demands_active ?? 0}</span>
              <span>分摊进行中 {groups.collaboration?.apportion_open ?? 0}</span>
              <span>今日退款笔数 {groups.funds?.refunds_today ?? 0}</span>
              <span>今日退款（元）{money(groups.funds?.refund_fen_today)}</span>
              <span>履约异常 {groups.funds?.fulfillment_stuck ?? 0}</span>
              <span>24h 拒绝审计 {groups.security?.denied_24h ?? 0}</span>
            </div>
          </Card>
        </Col>
      </Row>
    </>
  )
}
