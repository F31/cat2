import { useCallback, useEffect, useMemo, useState } from 'react'
import { Button, Input, InputNumber, Select, Space, Switch, Tabs, Tag, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { adminApi, type DictOption, type DictSubjectType } from '../api/admin'
import DataTable from '../components/DataTable'

const DIMENSIONS = [
  { value: 'industry', label: '行业' },
  { value: 'sub_industry', label: '子行业' },
  { value: 'region', label: '区域' },
  { value: 'nature', label: '性质' },
  { value: 'need', label: '需求' },
  { value: 'offer', label: '供给' },
  { value: 'domain', label: '领域' },
]

interface OptionNode extends DictOption {
  children?: OptionNode[]
}

function sortNodes(nodes: OptionNode[]): OptionNode[] {
  nodes.sort((a, b) => a.sort - b.sort || a.code.localeCompare(b.code))
  for (const n of nodes) if (n.children?.length) sortNodes(n.children)
  return nodes
}

function buildTree(list: DictOption[]): OptionNode[] {
  const map = new Map<string, OptionNode>()
  for (const o of list) map.set(o.code, { ...o, children: [] })
  const roots: OptionNode[] = []
  for (const node of map.values()) {
    const parent = node.parent_code ? map.get(node.parent_code) : undefined
    if (parent) parent.children!.push(node)
    else roots.push(node)
  }
  for (const node of map.values()) {
    if (node.children && node.children.length === 0) delete node.children
  }
  return sortNodes(roots)
}

function filterTree(nodes: OptionNode[], kw: string): OptionNode[] {
  const out: OptionNode[] = []
  for (const node of nodes) {
    const children = node.children ? filterTree(node.children, kw) : []
    const hit = [node.code, node.label, node.parent_code ?? ''].some((v) => String(v).toLowerCase().includes(kw))
    if (hit || children.length > 0) out.push({ ...node, children: hit ? node.children : children })
  }
  return out
}

// 主体类型与字典选项：选项按行业等维度展示为可编辑树形表。
export default function DictPage() {
  const [types, setTypes] = useState<DictSubjectType[]>([])
  const [opts, setOpts] = useState<DictOption[]>([])
  const [dimension, setDimension] = useState('industry')
  const [keyword, setKeyword] = useState('')
  const [tab, setTab] = useState<'types' | 'options'>('types')
  const [loading, setLoading] = useState(false)
  const [editing, setEditing] = useState<string>('')
  const [draft, setDraft] = useState<{ label: string; sort: number; enabled: boolean }>({ label: '', sort: 0, enabled: true })

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [t, o] = await Promise.all([adminApi.dictSubjectTypes(), adminApi.dictOptions(dimension)])
      setTypes(t ?? [])
      setOpts(o ?? [])
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [dimension])

  useEffect(() => {
    void load()
  }, [load])

  const filteredOpts = useMemo(() => {
    const kw = keyword.trim().toLowerCase()
    if (!kw) return opts
    return opts.filter((o) => [o.code, o.label, o.parent_code ?? ''].some((v) => String(v).toLowerCase().includes(kw)))
  }, [opts, keyword])

  const tree = useMemo(() => {
    const built = buildTree(opts)
    const kw = keyword.trim().toLowerCase()
    return kw ? filterTree(built, kw) : built
  }, [opts, keyword])

  const levelOf = (code: string) => {
    if (dimension === 'industry') {
      return code.length === 1 ? '门类' : code.length === 2 ? '大类' : code.length === 3 ? '中类' : '小类'
    }
    if (dimension === 'region') {
      return code.endsWith('0000') ? '省级' : code.endsWith('00') ? '市级' : '区县级'
    }
    return '—'
  }

  const startEdit = (o: DictOption) => {
    setEditing(o.code)
    setDraft({ label: o.label, sort: o.sort, enabled: o.enabled })
  }

  const save = async () => {
    if (!editing || !draft.label.trim()) {
      message.warning('名称不能为空')
      return
    }
    try {
      await adminApi.updateDictOption(editing, { label: draft.label.trim(), sort: draft.sort, enabled: draft.enabled })
      message.success('已保存')
      setEditing('')
      void load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '保存失败')
    }
  }

  const typeCols: ColumnsType<DictSubjectType> = [
    { title: '编码', dataIndex: 'code' },
    { title: '名称', dataIndex: 'name' },
    { title: '可发布', dataIndex: 'can_publish', render: (v: boolean) => (v ? <Tag color="green">是</Tag> : '—') },
    { title: '首页展示', dataIndex: 'home_visible', render: (v: boolean) => (v ? <Tag color="blue">是</Tag> : '—') },
    { title: '排序', dataIndex: 'sort' },
    { title: '启用', dataIndex: 'enabled', render: (v: boolean) => (v ? <Tag>启用</Tag> : <Tag color="red">停用</Tag>) },
  ]

  const optCols: ColumnsType<OptionNode> = [
    {
      title: '名称',
      dataIndex: 'label',
      render: (v: string, r) =>
        editing === r.code ? <Input value={draft.label} onChange={(e) => setDraft({ ...draft, label: e.target.value })} /> : v,
    },
    { title: '编码', dataIndex: 'code', width: 130 },
    { title: '层级', dataIndex: 'code', width: 80, render: (v: string) => levelOf(v) },
    {
      title: '排序',
      dataIndex: 'sort',
      width: 90,
      render: (v: number, r) => (editing === r.code ? <InputNumber value={draft.sort} onChange={(x) => setDraft({ ...draft, sort: Number(x ?? 0) })} /> : v),
    },
    {
      title: '启用',
      dataIndex: 'enabled',
      width: 100,
      render: (v: boolean, r) => (editing === r.code ? <Switch checked={draft.enabled} onChange={(x) => setDraft({ ...draft, enabled: x })} /> : v ? <Tag>启用</Tag> : <Tag color="red">停用</Tag>),
    },
    {
      title: '操作',
      width: 140,
      render: (_, r) =>
        editing === r.code ? (
          <Space>
            <Button size="small" type="primary" onClick={() => void save()}>保存</Button>
            <Button size="small" onClick={() => setEditing('')}>取消</Button>
          </Space>
        ) : (
          <Button size="small" onClick={() => startEdit(r)}>编辑</Button>
        ),
    },
  ]

  return (
    <>
      <Tabs
        activeKey={tab}
        onChange={(k) => setTab(k as 'types' | 'options')}
        items={[
          { key: 'types', label: '主体类型' },
          { key: 'options', label: `选项（${DIMENSIONS.find((d) => d.value === dimension)?.label}，共 ${filteredOpts.length} 条）` },
        ]}
      />

      {tab === 'types' ? (
        <DataTable rowKey="code" loading={loading} columns={typeCols} dataSource={types} pagination={false} />
      ) : (
        <>
          <Space style={{ marginBottom: 16 }} wrap>
            <Select style={{ width: 160 }} value={dimension} onChange={setDimension} options={DIMENSIONS} />
            <Input
              allowClear
              style={{ width: 260 }}
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="搜索编码 / 名称 / 父级"
            />
            <Button onClick={() => void load()} loading={loading}>刷新</Button>
            <span style={{ color: '#888' }}>树形展示，支持逐级展开；名称、排序、启用状态可编辑。</span>
          </Space>
          <DataTable
            rowKey="code"
            loading={loading}
            columns={optCols}
            dataSource={tree}
            scroll={{ x: 900 }}
            pagination={{ pageSize: 10, showSizeChanger: true, pageSizeOptions: [10, 20] }}
          />
        </>
      )}
    </>
  )
}
