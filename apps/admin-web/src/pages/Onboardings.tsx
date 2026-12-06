import { useCallback, useEffect, useState } from 'react'
import { Button, Card, Input, Modal, Space, Table, Tag, Typography, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { profileApi, type AdminOnboarding } from '../api/profile'

const TYPE: Record<number, string> = { 1: '个人', 2: '企业/机构' }

// 入驻审核：个人只核"姓名+头像"是否真实；组织必须核营业执照/资质（关键）。
// 通过后用户获得关注/收藏、入圈、看完整名片的权益；驳回退回注册用户权限。
export default function Onboardings() {
  const [rows, setRows] = useState<AdminOnboarding[]>([])
  const [loading, setLoading] = useState(false)
  const [status, setStatus] = useState(0)
  const [action, setAction] = useState<{ row: AdminOnboarding; pass: boolean } | null>(null)
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)

  const load = useCallback(async (st: number) => {
    setLoading(true)
    try {
      const res = await profileApi.onboardings(st)
      setRows(res.items ?? [])
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load(status)
  }, [load, status])

  const submit = async () => {
    if (!action) return
    if (!action.pass && !reason.trim()) {
      message.warning('驳回时必须填写原因')
      return
    }
    setSaving(true)
    try {
      await profileApi.reviewOnboarding(action.row.id, action.pass, reason.trim())
      message.success(action.pass ? '已通过' : '已驳回')
      setAction(null)
      setReason('')
      void load(status)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '操作失败')
    } finally {
      setSaving(false)
    }
  }

  const columns: ColumnsType<AdminOnboarding> = [
    {
      title: '申请人',
      render: (_, r) => (
        <div>
          <div>{r.name || `用户 ${r.user_id}`}</div>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            ID {r.user_id}
          </Typography.Text>
        </div>
      ),
    },
    { title: '身份', dataIndex: 'identity_type', width: 110, render: (v: number) => TYPE[v] ?? v },
    {
      title: '组织 / 资质',
      render: (_, r) =>
        r.identity_type === 2 ? (
          <div>
            <div>{r.org_name || '-'}</div>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              资质材料 {r.license_file_ids?.length ?? 0} 份
            </Typography.Text>
          </div>
        ) : (
          <Typography.Text type="secondary">个人（姓名/头像）</Typography.Text>
        ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 100,
      render: (v: number) => (
        <Tag color={v === 0 ? 'gold' : v === 1 ? 'green' : 'red'}>{v === 0 ? '待审' : v === 1 ? '已通过' : '已驳回'}</Tag>
      ),
    },
    { title: '提交时间', dataIndex: 'created_at', width: 170, render: (v?: string) => v?.slice(0, 16).replace('T', ' ') ?? '-' },
    {
      title: '操作',
      width: 160,
      render: (_, r) =>
        r.status === 0 ? (
          <Space>
            <Button size="small" type="primary" onClick={() => setAction({ row: r, pass: true })}>
              通过
            </Button>
            <Button size="small" danger onClick={() => setAction({ row: r, pass: false })}>
              驳回
            </Button>
          </Space>
        ) : (
          <Typography.Text type="secondary">{r.reject_reason || '已处理'}</Typography.Text>
        ),
    },
  ]

  return (
    <Card
      title="入驻审核"
      extra={
        <Space>
          <Button type={status === 0 ? 'primary' : 'default'} onClick={() => setStatus(0)}>
            待审
          </Button>
          <Button type={status === 1 ? 'primary' : 'default'} onClick={() => setStatus(1)}>
            已通过
          </Button>
          <Button type={status === 2 ? 'primary' : 'default'} onClick={() => setStatus(2)}>
            已驳回
          </Button>
          <Button onClick={() => void load(status)}>刷新</Button>
        </Space>
      }
    >
      <Typography.Paragraph type="secondary">
        个人：核验姓名与头像是否真实；组织：必须核验营业执照或相关资质。通过后才有"关注/收藏、入圈、看完整名片"权益；驳回退回注册用户权限。
      </Typography.Paragraph>
      <Table rowKey="id" loading={loading} columns={columns} dataSource={rows} pagination={{ pageSize: 20 }} />

      <Modal
        open={Boolean(action)}
        title={action?.pass ? '通过入驻申请' : '驳回入驻申请'}
        onCancel={() => setAction(null)}
        onOk={() => void submit()}
        confirmLoading={saving}
        okText={action?.pass ? '通过' : '驳回'}
      >
        <Typography.Paragraph>
          {action?.row.name || `用户 ${action?.row.user_id}`}
          {action?.row.identity_type === 2 ? `（${action?.row.org_name || '组织'}）` : ''}
        </Typography.Paragraph>
        {!action?.pass ? (
          <Input.TextArea
            rows={3}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder="驳回原因（申请人可见）"
          />
        ) : null}
      </Modal>
    </Card>
  )
}
