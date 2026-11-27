import { useCallback, useEffect, useState } from 'react'
import { Button, Card, Input, Space, Statistic, Table, Tabs, Tag, message } from 'antd'
import { call } from '../api/http'

interface Violation {
  id: string
  user_id: string
  nickname?: string
  points: number
  source_task_id?: string
  created_at: string
}
interface Restriction {
  id: string
  user_id: string
  nickname?: string
  type: number
  days: number
  reason?: string
  expires_at?: string
  lifted_at?: string
  created_at: string
}

// 用户违规记录：违规记分与限制/封禁记录。
export default function Violations() {
  const [userID, setUserID] = useState('')
  const [violations, setViolations] = useState<Violation[]>([])
  const [restrictions, setRestrictions] = useState<Restriction[]>([])
  const [loading, setLoading] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await call<{ violations: Violation[]; restrictions: Restriction[] }>(
        'GET',
        `/admin/v1/violations${userID ? `?user_id=${encodeURIComponent(userID)}` : ''}`,
      )
      setViolations(res.violations ?? [])
      setRestrictions(res.restrictions ?? [])
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [userID])

  useEffect(() => { void load() }, [load])

  const points = violations.reduce((n, v) => n + Number(v.points || 0), 0)
  const activeRestrictions = restrictions.filter((r) => !r.lifted_at && (!r.expires_at || new Date(r.expires_at) > new Date())).length

  return (
    <Card
      title="用户违规记录"
      extra={
        <Space>
          <Input placeholder="用户 ID（可选）" value={userID} onChange={(e) => setUserID(e.target.value)} style={{ width: 180 }} />
          <Button type="primary" onClick={() => void load()} loading={loading}>查询</Button>
        </Space>
      }
    >
      <Space size={48} style={{ marginBottom: 16 }}>
        <Statistic title="违规记分" value={points} />
        <Statistic title="限制记录" value={restrictions.length} />
        <Statistic title="当前生效限制" value={activeRestrictions} />
      </Space>
      <Tabs
        items={[
          {
            key: 'scores',
            label: `违规记分（${violations.length}）`,
            children: (
              <Table
                rowKey="id"
                size="small"
                dataSource={violations}
                columns={[
                  { title: '用户', render: (_, r) => r.nickname || r.user_id },
                  { title: '用户 ID', dataIndex: 'user_id' },
                  { title: '记分', dataIndex: 'points' },
                  { title: '来源任务', dataIndex: 'source_task_id', render: (v) => v || '—' },
                  { title: '时间', dataIndex: 'created_at', render: (v) => new Date(v).toLocaleString('zh-CN', { hour12: false }) },
                ]}
              />
            ),
          },
          {
            key: 'restrictions',
            label: `限制记录（${restrictions.length}）`,
            children: (
              <Table
                rowKey="id"
                size="small"
                dataSource={restrictions}
                columns={[
                  { title: '用户', render: (_, r) => r.nickname || r.user_id },
                  { title: '用户 ID', dataIndex: 'user_id' },
                  { title: '类型', dataIndex: 'type', render: (v) => (v === 1 ? '限制发布' : '封禁') },
                  { title: '天数', dataIndex: 'days' },
                  { title: '原因', dataIndex: 'reason', ellipsis: true },
                  {
                    title: '状态',
                    render: (_, r) => (
                      <Tag color={r.lifted_at ? 'default' : r.expires_at && new Date(r.expires_at) <= new Date() ? 'default' : 'red'}>
                        {r.lifted_at ? '已解除' : r.expires_at && new Date(r.expires_at) <= new Date() ? '已过期' : '生效中'}
                      </Tag>
                    ),
                  },
                  { title: '到期', dataIndex: 'expires_at', render: (v) => (v ? new Date(v).toLocaleString('zh-CN', { hour12: false }) : '—') },
                ]}
              />
            ),
          },
        ]}
      />
    </Card>
  )
}
