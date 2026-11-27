import { useCallback, useEffect, useState } from 'react'
import { Button, Card, Input, Modal, Space, Table, Tag, Typography, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { verifyApi, type AdminAffiliation } from '../api/verify'

// 组织归属审核：个人申请加入企业/机构，由组织管理员或平台审核。
export default function Affiliations() {
  const [rows, setRows] = useState<AdminAffiliation[]>([])
  const [loading, setLoading] = useState(false)
  const [action, setAction] = useState<{ row: AdminAffiliation; pass: boolean } | null>(null)
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await verifyApi.pendingAffiliations()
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
      await verifyApi.resolveAffiliation(action.row.id, action.pass, reason.trim())
      message.success(action.pass ? '已审核通过' : '已拒绝')
      setAction(null)
      setReason('')
      void load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '操作失败')
    } finally {
      setSaving(false)
    }
  }

  const columns: ColumnsType<AdminAffiliation> = [
    {
      title: '申请人',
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
      title: '申请加入',
      render: (_, r) => r.org_name || `组织 ${r.org_id}`,
    },
    { title: '职务', dataIndex: 'role', render: (v?: string) => v || '—' },
    {
      title: '材料',
      render: (_, r) => (r.proof_file_ids?.length ? <Tag color="blue">{r.proof_file_ids.length} 份</Tag> : '—'),
    },
    {
      title: '提交时间',
      dataIndex: 'created_at',
      render: (v?: string) => (v ? v.slice(0, 19).replace('T', ' ') : '—'),
    },
    {
      title: '状态',
      render: () => <Tag color="orange">待审核</Tag>,
    },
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
      title="组织归属审核"
      extra={
        <Button onClick={() => void load()} loading={loading}>
          刷新
        </Button>
      }
    >
      <Typography.Paragraph type="secondary">
        个人申请加入企业/机构后，由该组织管理员审核；平台可在此查看全部待审核记录并代处理。通过后申请人获得组织背书，拒绝需填写原因。
      </Typography.Paragraph>
      <Table rowKey="id" loading={loading} columns={columns} dataSource={rows} pagination={{ pageSize: 20 }} />

      <Modal
        title={action?.pass ? '审核通过' : '拒绝归属申请'}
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
            {action.row.user_name || `用户 ${action.row.user_id}`} → {action.row.org_name || `组织 ${action.row.org_id}`}
          </div>
        ) : null}
        {!action?.pass ? (
          <Input.TextArea
            rows={3}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder="请填写拒绝原因，将展示给申请人"
          />
        ) : (
          <Typography.Text type="secondary">通过后，该用户的名片与内容将展示所属组织背书。</Typography.Text>
        )}
      </Modal>
    </Card>
  )
}
