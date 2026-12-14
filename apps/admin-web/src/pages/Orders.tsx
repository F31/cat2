import { useState } from 'react'
import { Button, Input, InputNumber, Modal, Select, Space, Tag, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { adminApi, type AdminOrder } from '../api/admin'
import DataTable from '../components/DataTable'
import { useServerTable } from '../hooks/useServerTable'
import { useOwnerBriefs } from '../hooks/useOwnerBriefs'
import Can from '../components/Can'
import { fenToYuan } from '@catcube/utils'

const STATUS: Record<number, { text: string; color: string }> = {
  0: { text: '待支付', color: 'orange' },
  1: { text: '已支付', color: 'green' },
  2: { text: '已关闭', color: 'default' },
  3: { text: '已退款', color: 'red' },
}

const BIZ: Record<string, string> = {
  member: '会员服务',
  cube_plan: '立方方案',
  cube_apportion: '立方分摊',
}
const bizText = (v: string) => BIZ[v] ?? v

// 订单管理（p4 §8.1 trade）：列表 + 退款执行 / 履约补偿重试（均写审计）。
export default function Orders() {
  const [status, setStatus] = useState<number | undefined>()
  const [refunding, setRefunding] = useState<AdminOrder | null>(null)
  const [amount, setAmount] = useState(0)
  const [reason, setReason] = useState('')
  const [reviewToken, setReviewToken] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [page, setPage] = useState(1)

  const { rows, loading, total, reload } = useServerTable<AdminOrder>(async () => {
    const res = await adminApi.orders({ status, page, pageSize: 10 })
    const items = res.items ?? []
    return { items, total: res.total ?? items.length }
  }, [status, page])
  // 归属人摘要独立拉取（不阻塞列表；旧请求 abort 后不再写状态）
  const ownerInfo = useOwnerBriefs(rows.map((o) => o.buyer_id))

  const openRefund = async (o: AdminOrder) => {
    setRefunding(o)
    setAmount(o.amount_fen)
    setReason('')
    setReviewToken('')
    // 会员订单：按「剩余完整年数×年费×折扣」自动试算，仍允许人工调整
    if (o.biz_type === 'member') {
      try {
        const q = await adminApi.membershipRefundQuote(o.id)
        if (q.amount_fen >= 0) setAmount(q.amount_fen)
      } catch {
        /* 试算失败时保留原订单金额，人工填写 */
      }
    }
  }

  const confirmRefund = async () => {
    if (!refunding) return
    if (amount <= 0 || !reason.trim()) {
      message.warning('退款金额与原因必填')
      return
    }
    try {
      await adminApi.refund(refunding.id, amount, reason, reviewToken.trim() || undefined)
      message.success('退款已执行')
      setRefunding(null)
      void reload()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '退款失败')
    }
  }

  const retry = async (o: AdminOrder) => {
    try {
      await adminApi.retryFulfillment(o.id)
      message.success('履约补偿已重试')
      void reload()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '重试失败')
    }
  }

  const selectedRows = rows.filter((r) => selected.includes(r.id))
  const closedRows = selectedRows.filter((r) => r.status === 2)

  const confirmDelete = async () => {
    if (closedRows.length === 0) return
    try {
      const res = await adminApi.batchDeleteOrders(closedRows.map((o) => o.id))
      if (res.failed > 0) {
        const first = res.items.find((x) => !x.ok)
        message.warning(`成功 ${res.succeeded} 个，失败 ${res.failed} 个${first?.error ? `：${first.error}` : ''}`)
      } else {
        message.success(`已删除 ${res.succeeded} 个已关闭订单`)
      }
      setSelected([])
      setDeleteOpen(false)
      void reload()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '删除失败')
    }
  }

  const columns: ColumnsType<AdminOrder> = [
    { title: '订单号', dataIndex: 'id' },
    { title: '业务类型', dataIndex: 'biz_type', render: (v: string) => bizText(v) },
    {
      title: '用户',
      width: 210,
      render: (_, r) => {
        const u = ownerInfo[r.buyer_id]
        return u ? `${u.name}（${u.phone}）` : r.buyer_id
      },
    },
    { title: '金额（元）', dataIndex: 'amount_fen', render: (f: number) => fenToYuan(f) },
    {
      title: '状态',
      dataIndex: 'status',
      render: (s: number) => <Tag color={STATUS[s]?.color}>{STATUS[s]?.text ?? s}</Tag>,
    },
    {
      title: '支付截止',
      dataIndex: 'pay_expire_at',
      render: (t: string) => (t ? t.slice(0, 19).replace('T', ' ') : ''),
    },
    {
      title: '操作',
      render: (_, r) => (
        <Space>
          <Can perm="trade:refund:approve">
            <Button size="small" danger disabled={r.status !== 1} onClick={() => openRefund(r)}>
              退款
            </Button>
          </Can>
          <Can perm="trade:refund:approve">
            <Button size="small" disabled={r.status !== 1} onClick={() => void retry(r)}>
              履约补偿
            </Button>
          </Can>
        </Space>
      ),
    },
  ]

  return (
    <>
      <Space style={{ marginBottom: 16 }} wrap>
        <Select
          allowClear
          placeholder="状态"
          style={{ width: 160 }}
          value={status}
          onChange={(v) => { setStatus(v); setPage(1) }}
          options={[
            { value: 0, label: '待支付' },
            { value: 1, label: '已支付' },
            { value: 2, label: '已关闭' },
            { value: 3, label: '已退款' },
          ]}
        />
        <Button onClick={() => void reload()}>刷新</Button>
        <Button danger disabled={closedRows.length === 0} onClick={() => setDeleteOpen(true)}>
          批量删除{closedRows.length > 0 ? `（${closedRows.length}）` : ''}
        </Button>
        <span style={{ color: '#888' }}>仅已关闭订单可删除。</span>
      </Space>
      <DataTable
        rowKey="id"
        loading={loading}
        columns={columns}
        dataSource={rows}
        rowSelection={{ selectedRowKeys: selected, onChange: (keys) => setSelected(keys.map(String)) }}
        pagination={{ current: page, total, pageSize: 10, showSizeChanger: false, onChange: setPage, showTotal: (n) => `共 ${n} 条` }}
      />
      <Modal
        title={`退款（订单 ${refunding?.id ?? ''}）`}
        open={!!refunding}
        onOk={() => void confirmRefund()}
        onCancel={() => setRefunding(null)}
        okText="确认退款"
        okButtonProps={{ danger: true }}
      >
        <Space direction="vertical" style={{ width: '100%' }}>
          <InputNumber
            style={{ width: '100%' }}
            min={1}
            max={refunding?.amount_fen}
            value={amount}
            onChange={(v) => setAmount(Number(v) || 0)}
            addonBefore="金额（分）"
          />
          <Input.TextArea rows={3} placeholder="退款原因（必填，写入审计）" value={reason} onChange={(e) => setReason(e.target.value)} />
          <Input.Password
            placeholder="复核人 X-Review-Token（双人复核开启时必填，且不能与当前账号相同）"
            value={reviewToken}
            onChange={(e) => setReviewToken(e.target.value)}
          />
        </Space>
      </Modal>
      <Modal
        title={`批量删除已关闭订单（${closedRows.length}）`}
        open={deleteOpen}
        onOk={() => void confirmDelete()}
        onCancel={() => setDeleteOpen(false)}
        okText="确认删除"
        okButtonProps={{ danger: true }}
      >
        <p style={{ color: '#888' }}>仅删除已关闭且未支付的订单记录，删除后不可恢复。选中的其他状态订单不会处理。</p>
      </Modal>
    </>
  )
}
