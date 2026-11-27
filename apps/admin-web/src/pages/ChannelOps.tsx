import { useCallback, useEffect, useState } from 'react'
import { Button, Card, Descriptions, Drawer, Form, Input, InputNumber, Modal, Space, Statistic, Table, Tabs, Tag, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { channelsApi, type ChannelOperatorRow } from '../api/channels'
import { getToken } from '../auth'

const STATUS: Record<number, { text: string; color: string }> = {
  0: { text: '申请中', color: 'gold' },
  1: { text: '已开通', color: 'green' },
  2: { text: '已停用', color: 'red' },
}
const yuan = (v: unknown) => (Number(v ?? 0) / 100).toFixed(2)

// 渠道运营：运营商开通/详情、归属查询纠错、保底任务、对账导出。
export default function ChannelOps() {
  const [operators, setOperators] = useState<ChannelOperatorRow[]>([])
  const [targets, setTargets] = useState<Array<Record<string, unknown>>>([])
  const [recon, setRecon] = useState<Array<Record<string, unknown>>>([])
  const [attrs, setAttrs] = useState<Array<Record<string, unknown>>>([])
  const [month, setMonth] = useState(() => new Date().toISOString().slice(0, 7))
  const [detail, setDetail] = useState<Record<string, unknown> | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [correct, setCorrect] = useState<Record<string, unknown> | null>(null)
  const [form] = Form.useForm()
  const [correctForm] = Form.useForm()
  const token = getToken() ?? ''

  const load = useCallback(async () => {
    try {
      const [ops, tg, rc, at] = await Promise.all([
        channelsApi.channelOperators(),
        channelsApi.channelTargets(),
        channelsApi.channelReconciliation(month),
        fetch('/api/admin/v1/channel/attributions', { headers: { 'X-Admin-Token': token } })
          .then((r) => r.json())
          .then((x) => x.data?.items ?? []),
      ])
      setOperators(ops.items ?? [])
      setTargets(tg.items ?? [])
      setRecon(rc.items ?? [])
      setAttrs(at ?? [])
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载失败')
    }
  }, [month, token])

  useEffect(() => { void load() }, [load])

  const openDetail = async (id: string) => {
    try {
      setDetail(await channelsApi.channelOperatorDetail(id))
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载详情失败')
    }
  }

  const create = async () => {
    const v = await form.validateFields()
    try {
      await channelsApi.channelCreateOperator({
        user_id: String(v.user_id),
        region_code: v.region_code,
        name: v.name,
        referrer_operator_id: Number(v.referrer_operator_id) || 0,
      })
      message.success('已开通运营商')
      setCreateOpen(false)
      void load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '开通失败')
    }
  }

  const correctAttr = async () => {
    if (!correct) return
    const v = await correctForm.validateFields()
    try {
      const r = await fetch(`/api/admin/v1/channel/attributions/${correct.id}/correct`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Admin-Token': token },
        body: JSON.stringify({ operator_id: Number(v.operator_id), reason: v.reason }),
      })
      const x = await r.json()
      if (x.code !== 0) throw new Error(x.message)
      message.success('已纠错')
      setCorrect(null)
      void load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '纠错失败')
    }
  }

  const exportCSV = async () => {
    const res = await fetch(channelsApi.channelReconciliationExportURL(month), {
      headers: { 'X-Admin-Token': token },
    })
    if (!res.ok) {
      message.error('导出失败')
      return
    }
    const blob = await res.blob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `channel-reconciliation-${month}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }

  const opColumns: ColumnsType<ChannelOperatorRow> = [
    { title: 'ID', dataIndex: 'id' },
    { title: '名称', dataIndex: 'name' },
    { title: '区域', render: (_, r) => `${r.region_name || ''}（${r.region_code}）` },
    { title: '用户', dataIndex: 'user_id' },
    { title: '状态', render: (_, r) => <Tag color={STATUS[r.status]?.color}>{STATUS[r.status]?.text ?? r.status}</Tag> },
    { title: '推荐运营商', dataIndex: 'referrer_operator_id', render: (v) => (v && v !== '0' ? v : '—') },
    {
      title: '操作',
      render: (_, r) => (
        <Space>
          <Button size="small" onClick={() => void openDetail(r.id)}>详情</Button>
          {r.status === 0 ? <Button size="small" type="primary" onClick={() => channelsApi.channelOpenOperator(r.id).then(load)}>开通</Button> : null}
          {r.status === 1 ? <Button size="small" danger onClick={() => channelsApi.channelSuspendOperator(r.id).then(load)}>停用</Button> : null}
        </Space>
      ),
    },
  ]

  return (
    <Card
      title="渠道运营"
      extra={
        <Space>
          <Button onClick={() => void load()}>刷新</Button>
          <Button type="primary" onClick={() => { form.resetFields(); setCreateOpen(true) }}>开通运营商</Button>
        </Space>
      }
    >
      <Tabs
        items={[
          {
            key: 'operators',
            label: `运营商（${operators.length}）`,
            children: <Table rowKey="id" columns={opColumns} dataSource={operators} size="small" pagination={{ pageSize: 10 }} />,
          },
          {
            key: 'targets',
            label: `保底任务（${targets.length}）`,
            children: (
              <Table
                rowKey="id"
                size="small"
                dataSource={targets}
                columns={[
                  { title: '运营商', dataIndex: 'name' },
                  { title: '区域', dataIndex: 'region_code' },
                  { title: '付费会员', render: (_, r) => `${r.paid_member_count}/${r.target_paid_member_count}` },
                  { title: '落地项目', render: (_, r) => `${r.landing_project_count}/${r.target_landing_project_count}` },
                  { title: '预警', render: (_, r) => <Tag color={Object.keys((r.warn_flags as object) ?? {}).length ? 'red' : 'green'}>{Object.keys((r.warn_flags as object) ?? {}).length ? '低于保底' : '正常'}</Tag> },
                ]}
              />
            ),
          },
          {
            key: 'recon',
            label: '对账与导出',
            children: (
              <>
                <Space style={{ marginBottom: 12 }}>
                  <Input value={month} onChange={(e) => setMonth(e.target.value)} placeholder="YYYY-MM" style={{ width: 140 }} />
                  <Button type="primary" onClick={() => void load()}>查询</Button>
                  <Button onClick={() => void exportCSV()}>导出 CSV</Button>
                </Space>
                <Table
                  rowKey={(r) => `${r.operator_id}-${r.month}`}
                  size="small"
                  dataSource={recon}
                  columns={[
                    { title: '运营商', dataIndex: 'name' },
                    { title: '区域', dataIndex: 'region_code' },
                    { title: '佣金', render: (_, r) => `¥${yuan(r.commission_fen)}` },
                    { title: '应结', render: (_, r) => `¥${yuan(r.payable_fen)}` },
                    { title: '结算状态', dataIndex: 'settlement_status' },
                  ]}
                />
              </>
            ),
          },
          {
            key: 'attrs',
            label: '归属查询与纠错',
            children: (
              <Table
                rowKey="id"
                size="small"
                dataSource={attrs}
                columns={[
                  { title: '归属ID', dataIndex: 'id' },
                  { title: '用户', dataIndex: 'user_id' },
                  { title: '运营商', dataIndex: 'operator_id' },
                  { title: '区域', dataIndex: 'region_code' },
                  { title: '来源', dataIndex: 'source' },
                  { title: '绑定时间', dataIndex: 'bound_at', render: (v) => (v ? new Date(Number(v) * 1000).toLocaleString('zh-CN', { hour12: false }) : '—') },
                  { title: '操作', render: (_, r) => <Button size="small" onClick={() => { correctForm.resetFields(); setCorrect(r) }}>纠错</Button> },
                ]}
              />
            ),
          },
        ]}
      />

      <Drawer title="运营商详情" width={520} open={!!detail} onClose={() => setDetail(null)}>
        {detail ? (
          <>
            <Descriptions column={1} size="small">
              <Descriptions.Item label="名称">{String(detail.name)}</Descriptions.Item>
              <Descriptions.Item label="用户 ID">{String(detail.user_id)}</Descriptions.Item>
              <Descriptions.Item label="区域">{String(detail.region_code)}</Descriptions.Item>
              <Descriptions.Item label="状态">{STATUS[Number(detail.status)]?.text ?? String(detail.status)}</Descriptions.Item>
              <Descriptions.Item label="代理费">¥{yuan(detail.agency_fee_paid_fen)}</Descriptions.Item>
              <Descriptions.Item label="保证金">¥{yuan(detail.guarantee_fen)}</Descriptions.Item>
            </Descriptions>
            <Space style={{ marginTop: 16 }}>
              <Statistic title="本月佣金" value={`¥${yuan(detail.commission_fen)}`} />
              <Statistic title="本月应结" value={`¥${yuan(detail.payable_fen)}`} />
            </Space>
          </>
        ) : null}
      </Drawer>

      <Modal title="开通运营商" open={createOpen} onOk={() => void create()} onCancel={() => setCreateOpen(false)} okText="开通">
        <Form form={form} layout="vertical">
          <Form.Item name="user_id" label="用户 ID" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="name" label="运营商名称" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="region_code" label="区域编码" rules={[{ required: true }]}><Input placeholder="例如 310000" /></Form.Item>
          <Form.Item name="referrer_operator_id" label="推荐运营商 ID"><InputNumber style={{ width: '100%' }} /></Form.Item>
        </Form>
      </Modal>

      <Modal title="归属纠错" open={!!correct} onOk={() => void correctAttr()} onCancel={() => setCorrect(null)} okText="提交">
        <Form form={correctForm} layout="vertical">
          <Form.Item name="operator_id" label="目标运营商 ID" rules={[{ required: true }]}><InputNumber style={{ width: '100%' }} /></Form.Item>
          <Form.Item name="reason" label="纠错原因" rules={[{ required: true }]}><Input.TextArea rows={3} /></Form.Item>
        </Form>
      </Modal>
    </Card>
  )
}
