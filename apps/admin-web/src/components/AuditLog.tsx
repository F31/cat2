import { useCallback, useEffect, useState } from 'react'
import { Button, Descriptions, Drawer, Input, InputNumber, Select, Space, Tag, Tooltip, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { adminApi, type AuditEntry } from '../api/admin'
import DataTable from './DataTable'

const RESULT: Record<number, { text: string; color: string }> = {
  0: { text: '成功', color: 'green' },
  1: { text: '拒绝', color: 'red' },
  2: { text: '失败', color: 'orange' },
}
const CHANNEL: Record<string, string> = { admin: '后台', mp: '小程序', jobs: '任务', open: '开放' }

const ACTION_LABEL: Record<string, string> = {
  'admin:login:password': '后台密码登录',
  'admin:password:change': '修改后台密码',
  'admin:password:reset': '重置后台密码',
  'admin:password:reset:code': '生成密码重置验证码',
  'admin:perm:denied': '权限不足被拒绝',
  'identity:consent:record': '记录协议同意',
  'identity:login:locked': '登录锁定',
  'identity:user:create': '创建用户',
  'identity:user:update': '更新用户',
  'identity:user:ban': '封禁用户',
  'identity:user:unban': '解封用户',
  'identity:sms:test': '测试短信通道',
  'profile:contact:view': '查看联系方式',
  'profile:identity:modify:denied': '拒绝身份信息修改',
  'profile:admin:org:update': '后台更新组织资料',
  'content:review:approve': '内容审核通过',
  'content:review:reject': '内容审核驳回',
  'content:takedown': '内容下架',
  'content:restore': '内容恢复',
  'content:review': '内容审核',
  'ops:feedback:handle': '处理用户反馈',
  'ops:setting:set': '修改系统设置',
  'ops:miniapp:set': '修改小程序配置',
  'ops:rbac:assign': '分配角色权限',
  'verify:cert:review': '审核认证材料',
  'verify:cert:realname:view': '查看实名认证信息',
  'cube:admin:chat_view': '查看猫立方群聊',
  'trade:pay:notify:invalid_sign': '支付回调验签失败',
  'trade:refund:execute': '执行订单退款',
}
const actionText = (code: string, label?: string) =>
  label || ACTION_LABEL[code] || code.split(':').map((s) => s.trim()).filter(Boolean).join(' · ')

function fmtTime(v?: number): string {
  if (!v) return '—'
  const d = new Date(v * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

/** 审计轨迹共享组件（五维筛选 + target_ref 反查 + detail 快照）。 */
export default function AuditLog() {
  const [rows, setRows] = useState<AuditEntry[]>([])
  const [loading, setLoading] = useState(false)
  const [filters, setFilters] = useState<{ actor_id?: string; action?: string; result?: string; target_ref?: string; limit: number }>({
    limit: 50,
  })
  const [detail, setDetail] = useState<AuditEntry | null>(null)

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true)
    try {
      const res = await adminApi.audits(filters, signal)
      setRows(res.items ?? [])
    } catch (e) {
      if (e instanceof Error && e.name === 'AbortError') return
      message.error(e instanceof Error ? e.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [filters])

  useEffect(() => {
    const c = new AbortController()
    const t = setTimeout(() => void load(c.signal), 300)
    return () => {
      clearTimeout(t)
      c.abort()
    }
  }, [load])

  const open = async (id: number) => {
    try {
      setDetail(await adminApi.auditDetail(id))
    } catch (e) {
      message.error(e instanceof Error ? e.message : '详情加载失败')
    }
  }

  const columns: ColumnsType<AuditEntry> = [
    {
      title: '操作者',
      dataIndex: 'actor_name',
      width: 200,
      render: (v: string | undefined, r) => (
        <Space size={4}>
          <span>{v || (r.actor_id === '0' ? '系统' : `用户#${r.actor_id}`)}</span>
          <Tag>{CHANNEL[r.channel ?? ''] ?? r.channel ?? '—'}</Tag>
        </Space>
      ),
    },
    { title: '时间', dataIndex: 'created_at', width: 180, render: (v?: number) => fmtTime(v) },
    { title: 'IP 地址', dataIndex: 'ip', width: 140, render: (v?: string) => v || '—' },
    {
      title: '动作',
      dataIndex: 'action_label',
      render: (v: string | undefined, r) => (
        <Tooltip title={r.action}>
          <span>{actionText(r.action, v)}</span>
        </Tooltip>
      ),
    },
    { title: '对象', dataIndex: 'target_ref', render: (v?: string) => (v ? <code>{v}</code> : '—') },
    {
      title: '结果',
      dataIndex: 'result',
      width: 90,
      render: (v: number) => {
        const r = RESULT[v] ?? { text: String(v), color: 'default' }
        return <Tag color={r.color}>{r.text}</Tag>
      },
    },
    {
      title: '操作',
      width: 80,
      render: (_, r) => (
        <Button size="small" onClick={() => void open(r.id)}>
          详情
        </Button>
      ),
    },
  ]

  return (
    <>
      <Space wrap style={{ marginBottom: 16 }}>
        <Input placeholder="操作者 ID" style={{ width: 140 }} onChange={(e) => setFilters((f) => ({ ...f, actor_id: e.target.value || undefined }))} />
        <Input
          placeholder="动作（如 trade:refund:execute）"
          style={{ width: 240 }}
          onChange={(e) => setFilters((f) => ({ ...f, action: e.target.value || undefined }))}
        />
        <Select
          placeholder="结果"
          style={{ width: 120 }}
          allowClear
          options={[
            { value: '0', label: '成功' },
            { value: '1', label: '拒绝' },
            { value: '2', label: '失败' },
          ]}
          onChange={(v) => setFilters((f) => ({ ...f, result: v || undefined }))}
        />
        <Input placeholder="对象反查（如 order:123）" style={{ width: 200 }} onChange={(e) => setFilters((f) => ({ ...f, target_ref: e.target.value || undefined }))} />
        <InputNumber min={1} max={200} value={filters.limit} onChange={(v) => setFilters((f) => ({ ...f, limit: Number(v) || 50 }))} />
        <Button type="primary" onClick={() => void load()}>
          查询
        </Button>
      </Space>
      <DataTable rowKey="id" loading={loading} columns={columns} dataSource={rows} />
      <Drawer title={`审计详情 #${detail?.id ?? ''}`} width={560} open={!!detail} onClose={() => setDetail(null)}>
        {detail ? (
          <Descriptions column={1} size="small" bordered>
            <Descriptions.Item label="操作者">
              {`${detail.actor_name || (detail.actor_id === '0' ? '系统' : `用户#${detail.actor_id}`)}（${CHANNEL[detail.channel ?? ''] ?? detail.channel ?? '—'}）`}
            </Descriptions.Item>
            <Descriptions.Item label="时间">{fmtTime(detail.created_at)}</Descriptions.Item>
            <Descriptions.Item label="IP 地址">{detail.ip || '—'}</Descriptions.Item>
            <Descriptions.Item label="动作">
              <Space direction="vertical" size={0}>
                <span>{actionText(detail.action, detail.action_label)}</span>
                <code>{detail.action}</code>
              </Space>
            </Descriptions.Item>
            <Descriptions.Item label="结果">{RESULT[detail.result]?.text ?? detail.result}</Descriptions.Item>
            <Descriptions.Item label="对象">{detail.target_ref || '—'}</Descriptions.Item>
            <Descriptions.Item label="请求 ID">{detail.request_id || '—'}</Descriptions.Item>
            <Descriptions.Item label="哈希">{detail.hash}</Descriptions.Item>
            <Descriptions.Item label="前序哈希">{detail.prev_hash || '—'}</Descriptions.Item>
            <Descriptions.Item label="快照（已脱敏）">
              <pre style={{ margin: 0, whiteSpace: 'pre-wrap' }}>{JSON.stringify(detail.detail ?? {}, null, 2)}</pre>
            </Descriptions.Item>
          </Descriptions>
        ) : null}
      </Drawer>
    </>
  )
}
