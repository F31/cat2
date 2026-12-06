import { useCallback, useEffect, useState } from 'react'
import { Button, Card, Input, Modal, Space, Table, Tag, Typography, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { profileApi, type AdminIdentityChange } from '../api/profile'

const TYPE: Record<number, string> = { 1: '个人', 2: '企业/机构' }

// 个人/组织身份变更审核：切换不即时生效，平台审核通过后才更新账号身份与名片。
export default function IdentityChanges() {
  const [rows, setRows] = useState<AdminIdentityChange[]>([])
  const [loading, setLoading] = useState(false)
  const [action, setAction] = useState<{ row: AdminIdentityChange; pass: boolean } | null>(null)
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await profileApi.identityChanges()
      setRows(res.items ?? [])
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const submit = async () => {
    if (!action) return
    if (!action.pass && !reason.trim()) {
      message.warning('拒绝时必须填写原因')
      return
    }
    setSaving(true)
    try {
      await profileApi.reviewIdentityChange(action.row.id, action.pass, reason.trim())
      message.success(action.pass ? '已通过' : '已拒绝')
      setAction(null)
      setReason('')
      void load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '操作失败')
    } finally {
      setSaving(false)
    }
  }

  const columns: ColumnsType<AdminIdentityChange> = [
    {
      title: '用户',
      render: (_, r) => (
        <div>
          <div>{r.user_name || `用户 ${r.user_id}`}</div>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            ID {r.user_id}
          </Typography.Text>
        </div>
      ),
    },
    {
      title: '变更类型',
      render: (_, r) =>
        r.kind === 'avatar' ? (
          <Space>
            <Tag color="blue">Logo 变更</Tag>
            <span>更换企业/机构头像（审核通过后生效）</span>
          </Space>
        ) : r.kind === 'org_name' ? (
          <Space>
            <Tag color="gold">企业改名</Tag>
            <span>
              {r.user_name || '企业'} → <b>{r.to_name}</b>
            </span>
          </Space>
        ) : (
          <Space>
            <Tag>身份切换</Tag>
            <Tag>{TYPE[r.from_type] ?? r.from_type}</Tag>
            <span>→</span>
            <Tag color="blue">{TYPE[r.to_type] ?? r.to_type}</Tag>
          </Space>
        ),
    },
    {
      title: '申请时间',
      dataIndex: 'created_at',
      render: (v?: string) => (v ? v.slice(0, 19).replace('T', ' ') : '—'),
    },
    { title: '状态', render: () => <Tag color="orange">待审核</Tag> },
    {
      title: '操作',
      render: (_, r) => (
        <Space>
          <Button size="small" type="primary" onClick={() => setAction({ row: r, pass: true })}>
            通过
          </Button>
          <Button size="small" danger onClick={() => setAction({ row: r, pass: false })}>
            拒绝
          </Button>
        </Space>
      ),
    },
  ]

  return (
    <Card
      title="个人 / 组织身份变更"
      extra={
        <Button onClick={() => void load()} loading={loading}>
          刷新
        </Button>
      }
    >
      <Typography.Paragraph type="secondary">
        用户在「我的名片」切换个人/机构身份后不会立即生效，需平台审核。通过后会更新账号身份类型、名片主体与搜索投影。
      </Typography.Paragraph>
      <Table rowKey="id" loading={loading} columns={columns} dataSource={rows} pagination={{ pageSize: 20 }} />
      <Modal
        title={action?.pass ? '通过身份变更' : '拒绝身份变更'}
        open={!!action}
        onCancel={() => {
          setAction(null)
          setReason('')
        }}
        onOk={() => void submit()}
        confirmLoading={saving}
        okText={action?.pass ? '确认通过' : '确认拒绝'}
        okButtonProps={action?.pass ? undefined : { danger: true }}
      >
        {action ? (
          <div style={{ marginBottom: 12 }}>
            {action.row.user_name || `用户 ${action.row.user_id}`}：{TYPE[action.row.from_type]} →{' '}
            {TYPE[action.row.to_type]}
          </div>
        ) : null}
        {!action?.pass ? (
          <Input.TextArea rows={3} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="请填写拒绝原因" />
        ) : (
          <Typography.Text type="secondary">通过后用户下次登录/刷新即可看到新身份。</Typography.Text>
        )}
      </Modal>
    </Card>
  )
}
