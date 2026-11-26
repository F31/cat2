import { useCallback, useEffect, useState } from 'react'
import { Alert, Button, Descriptions, Input, Modal, Select, Space, Tag, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { adminApi, type ReviewDetail, type ReviewTask } from '../api/admin'
import DataTable from './DataTable'
import MediaThumb from './MediaThumb'

const SOURCE: Record<number, string> = {
  1: '系统自动初筛',
  2: '用户举报',
  3: '认证材料复核',
  4: '产品入库合规',
  5: '高风险抽检',
}
const SUBJECT: Record<string, string> = {
  content: '内容',
  'content.project': '项目',
  'content.product': '产品',
  'content.meeting': '会议',
  'content.event': '活动',
  'msg.message': '聊天消息',
  circle: '圈子',
  user: '个人',
  org: '企业/机构',
  comment: '评论',
  demand: '需求',
  feed: '动态',
}
const RISK: Record<number, string> = { 1: '低', 2: '中', 3: '高' }
const sourceText = (v: number) => SOURCE[v] ?? `来源 ${v}`
const subjectText = (v: string) => SUBJECT[v] ?? v
const riskText = (v: number) => RISK[v] ?? String(v)
const errText = (e: unknown) => (e instanceof Error ? e.message : '操作失败')

/** 审核队列共享组件（按 SLA 到期排序；通过无需原因，驳回必填原因）。 */
export default function ReviewQueue() {
  const [rows, setRows] = useState<ReviewTask[]>([])
  const [loading, setLoading] = useState(false)
  const [action, setAction] = useState<{ task: ReviewTask; confirmed: boolean } | null>(null)
  const [reason, setReason] = useState('')
  const [sug, setSug] = useState<{ id: string; text: string } | null>(null)
  const [detail, setDetail] = useState<ReviewDetail | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [selected, setSelected] = useState<string[]>([])
  const [owner, setOwner] = useState<{ name: string; phone: string } | null>(null)
  const [batch, setBatch] = useState<{ pass: boolean } | null>(null)
  const [batchReason, setBatchReason] = useState('')
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(0)
  const [source, setSource] = useState<number | undefined>()
  const [risk, setRisk] = useState<number | undefined>()
  const [overdue, setOverdue] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await adminApi.reviewTasks(page, 10, { source, risk, overdue })
      setRows(res.items ?? [])
      setTotal(res.total ?? 0)
    } catch (e) {
      message.error(errText(e))
    } finally {
      setLoading(false)
    }
  }, [page, source, risk, overdue])

  useEffect(() => {
    void load()
  }, [load])

  const open = (task: ReviewTask, confirmed: boolean) => {
    setAction({ task, confirmed })
    setReason('')
  }

  const confirm = async () => {
    if (!action) return
    if (!action.confirmed && !reason.trim()) {
      message.warning('驳回必须填写原因')
      return
    }
    try {
      await adminApi.resolveReview(action.task.id, action.confirmed, reason)
      message.success('已处理')
      setAction(null)
      void load()
    } catch (e) {
      message.error(errText(e))
    }
  }

  const openDetail = async (task: ReviewTask) => {
    setDetailLoading(true)
    try {
      const d = await adminApi.reviewTaskDetail(task.id)
      setDetail(d)
      setOwner(null)
      if (d.owner_id) {
        const u = await adminApi.userDetail(d.owner_id).catch(() => null)
        if (u) setOwner({ name: u.real_name || u.nickname || `用户 ${u.id}`, phone: u.phone_masked || '未绑定' })
      }
    } catch (e) {
      message.error(errText(e))
    } finally {
      setDetailLoading(false)
    }
  }

  const confirmBatch = async () => {
    if (!batch || selected.length === 0) return
    if (!batch.pass && !batchReason.trim()) {
      message.warning('批量驳回必须填写原因')
      return
    }
    try {
      const res = await adminApi.batchResolveReviews(selected.map(String), batch.pass, batchReason)
      if (res.failed > 0) {
        const first = res.items.find((x) => !x.ok)
        message.warning(`成功 ${res.succeeded} 条，失败 ${res.failed} 条${first?.error ? `：${first.error}` : ''}`)
      } else {
        message.success(`已处理 ${res.succeeded} 条`)
      }
      setSelected([])
      setBatch(null)
      setBatchReason('')
      void load()
    } catch (e) {
      message.error(errText(e))
    }
  }

  const askAI = async (task: ReviewTask) => {    try {
      const r = await adminApi.reviewSuggestion(task.id)
      setSug({
        id: task.id,
        text: r.available
          ? `分类：${r.category ?? '—'}｜风险：${r.risk ?? 0}/3｜摘要：${r.summary ?? ''}`
          : 'AI 未启用或暂不可用（不影响审核）',
      })
    } catch (e) {
      message.error(errText(e))
    }
  }

  const columns: ColumnsType<ReviewTask> = [
    { title: 'ID', dataIndex: 'id' },
    { title: '触发来源', dataIndex: 'source', render: (s: number) => sourceText(s) },
    {
      title: '审核对象',
      dataIndex: 'subject_type',
      render: (v: string, r) => <div>{r.subject_title || subjectText(v)}</div>,
    },
    { title: '风险等级', dataIndex: 'risk_level', render: (v: number) => <Tag color={v >= 3 ? 'red' : v === 2 ? 'orange' : 'green'}>{riskText(v)}</Tag> },
    { title: '触发原因', dataIndex: 'reason', render: (v?: string) => v || '—' },
    { title: '处理时限', dataIndex: 'sla_overdue', render: (v: boolean) => (v ? <Tag color="red">已超时</Tag> : <Tag color="green">正常</Tag>) },
    {
      title: '操作',
      render: (_, r) => (
        <Space>
          <Button size="small" type="primary" onClick={() => open(r, true)}>
            通过
          </Button>
          <Button size="small" danger onClick={() => open(r, false)}>
            驳回
          </Button>
          <Button size="small" loading={detailLoading} onClick={() => void openDetail(r)}>
            详情
          </Button>
          <Button size="small" onClick={() => void askAI(r)}>
            AI 建议
          </Button>
        </Space>
      ),
    },
  ]

  return (
    <>
      <Alert
        type="info"
        showIcon
        style={{ marginBottom: 16 }}
        message="内容合规审核队列"
        description="发布内容会先由系统自动做敏感词、图片风险初筛；命中后进入本队列。队列也会接收用户举报、认证材料复核、产品入库合规和高风险抽检任务。通过后内容上线，驳回必须填写原因并通知发布者。"
      />
      <Space style={{ marginBottom: 16 }} wrap>
        <Select
          allowClear
          placeholder="来源"
          style={{ width: 170 }}
          value={source}
          onChange={(v) => { setSource(v); setPage(1) }}
          options={[1, 2, 3, 4, 5].map((v) => ({ value: v, label: sourceText(v) }))}
        />
        <Select
          allowClear
          placeholder="风险等级"
          style={{ width: 130 }}
          value={risk}
          onChange={(v) => { setRisk(v); setPage(1) }}
          options={[1, 2, 3].map((v) => ({ value: v, label: riskText(v) }))}
        />
        <Button type={overdue ? 'primary' : 'default'} onClick={() => { setOverdue(!overdue); setPage(1) }}>
          仅看超时
        </Button>
        <Button onClick={() => void load()}>刷新队列</Button>
        <Button type="primary" disabled={selected.length === 0} onClick={() => setBatch({ pass: true })}>
          批量通过{selected.length > 0 ? `（${selected.length}）` : ''}
        </Button>
        <Button danger disabled={selected.length === 0} onClick={() => setBatch({ pass: false })}>
          批量驳回{selected.length > 0 ? `（${selected.length}）` : ''}
        </Button>
      </Space>
      <DataTable
        rowKey="id"
        loading={loading}
        columns={columns}
        dataSource={rows}
        rowSelection={{ selectedRowKeys: selected, onChange: (keys) => setSelected(keys.map(String)) }}
        pagination={{ current: page, total, pageSize: 10, showSizeChanger: false, onChange: setPage, showTotal: (n) => `共 ${n} 条` }}
      />
      {sug ? (
        <Modal title={`AI 建议（任务 ${sug.id}）`} open onCancel={() => setSug(null)} footer={null}>
          {sug.text}
        </Modal>
      ) : null}
      <Modal
        title={action?.confirmed ? '通过审核' : '驳回审核'}
        open={!!action}
        onOk={() => void confirm()}
        onCancel={() => setAction(null)}
        okText="确认"
        okButtonProps={{ danger: !action?.confirmed }}
      >
        <Input.TextArea
          rows={3}
          placeholder={action?.confirmed ? '备注（可选）' : '驳回原因（必填）'}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
      </Modal>
      <Modal
        title={batch?.pass ? `批量通过（${selected.length} 条）` : `批量驳回（${selected.length} 条）`}
        open={!!batch}
        onOk={() => void confirmBatch()}
        onCancel={() => {
          setBatch(null)
          setBatchReason('')
        }}
        okText="确认"
        okButtonProps={{ danger: !batch?.pass }}
      >
        <Input.TextArea
          rows={3}
          placeholder={batch?.pass ? '备注（可选）' : '批量驳回原因（必填）'}
          value={batchReason}
          onChange={(e) => setBatchReason(e.target.value)}
        />
      </Modal>
      <Modal
        title="审核详情"
        open={!!detail}
        onCancel={() => setDetail(null)}
        footer={null}
        width={720}
      >
        {detail ? (
          <>
            <Descriptions column={1} bordered size="small">
              <Descriptions.Item label="任务 ID">{detail.task.id}</Descriptions.Item>
              <Descriptions.Item label="触发来源">{sourceText(detail.task.source)}</Descriptions.Item>
              <Descriptions.Item label="审核对象">
                {detail.task.subject_title || subjectText(detail.task.subject_type)}
              </Descriptions.Item>
              <Descriptions.Item label="归属用户">
                {owner ? `${owner.name}（${owner.phone}）` : detail.owner_id || '—'}
              </Descriptions.Item>
              <Descriptions.Item label="风险等级">{riskText(detail.task.risk_level)}</Descriptions.Item>
              <Descriptions.Item label="触发原因">{detail.task.reason || '—'}</Descriptions.Item>
            </Descriptions>
            {detail.text ? (
              <div style={{ marginTop: 12 }}>
                <div style={{ fontWeight: 600, marginBottom: 6 }}>内容</div>
                <div style={{ whiteSpace: 'pre-wrap', background: '#F1EDE7', border: '1px solid #E3DCD1', color: '#3F3A34', padding: 14, borderRadius: 6, lineHeight: 1.7 }}>
                  {detail.text}
                </div>
              </div>
            ) : null}
            {(detail.image_file_ids ?? []).length > 0 ? (
              <div style={{ marginTop: 12 }}>
                <div style={{ fontWeight: 600, marginBottom: 6 }}>图片</div>
                <Space wrap size="middle">
                  {(detail.image_file_ids ?? []).map((id) => (
                    <MediaThumb key={id} id={id} width={160} height={120} />
                  ))}
                </Space>
              </div>
            ) : null}
            {!detail.text && (detail.image_file_ids ?? []).length === 0 ? (
              <p style={{ color: '#888', marginTop: 12 }}>该对象暂无可展示的素材。</p>
            ) : null}
          </>
        ) : null}
      </Modal>
    </>
  )
}
