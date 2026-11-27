import { useCallback, useEffect, useMemo, useState } from 'react'
import { Alert, Button, Card, Col, Descriptions, Form, Input, Row, Select, Space, Statistic, Tag, Typography, message } from 'antd'
import { settingsApi, type SettingItem } from '../api/settings'
import { storageApi, type StorageStatus, type StorageUsage } from '../api/storage'

const MASK = '******'

const FIELDS = [
  'storage.local.path',
  'storage.public_base_url',
  'storage.oss.endpoint',
  'storage.oss.bucket',
  'storage.oss.ak',
  'storage.oss.sk',
  'storage.oss.cdn_host',
  'storage.cos.secret_id',
  'storage.cos.secret_key',
  'storage.cos.bucket',
  'storage.cos.region',
  'storage.cos.domain',
]

const DEFAULTS: Record<string, string> = {
  'storage.provider': 'local',
  'storage.local.path': '/data/oss',
}

function fmtBytes(n?: number) {
  if (!n || n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let v = n
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

function providerLabel(p?: string) {
  return p === 'oss' ? '阿里云 OSS' : p === 'cos' ? '腾讯云 COS' : '本地目录'
}

// 统一存储：后台切换本地目录 / 阿里云 OSS / 腾讯云 COS，并监控连接与用量。
export default function Storage() {
  const [form] = Form.useForm()
  const [items, setItems] = useState<SettingItem[]>([])
  const [status, setStatus] = useState<StorageStatus | null>(null)
  const [usage, setUsage] = useState<StorageUsage | null>(null)
  const [loading, setLoading] = useState(false)
  const [testing, setTesting] = useState(false)
  const [provider, setProvider] = useState('local')

  const byKey = useMemo(() => new Map(items.map((i) => [i.key, i])), [items])

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [s, u, st] = await Promise.all([
        settingsApi.settings(),
        storageApi.usage().catch(() => null),
        storageApi.status().catch(() => null),
      ])
      const list = (s.items ?? []).filter((i) => i.key === 'storage.provider' || FIELDS.includes(i.key))
      setItems(list)
      const vals: Record<string, string> = {}
      list.forEach((i) => {
        vals[i.key] = i.sensitive && i.value === MASK ? '' : i.value
      })
      vals['storage.provider'] = vals['storage.provider'] || DEFAULTS['storage.provider']
      setProvider(vals['storage.provider'])
      form.setFieldsValue(vals)
      setUsage(u)
      setStatus(st)
      if (st?.configured && !st.connected) {
        void storageApi
          .test()
          .then((next) => setStatus(next))
          .catch(() => undefined)
      }
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [form])

  useEffect(() => {
    void load()
  }, [load])

  const save = async () => {
    const values = form.getFieldsValue(true) as Record<string, string>
    const active =
      provider === 'local'
        ? ['storage.local.path', 'storage.public_base_url']
        : provider === 'oss'
          ? ['storage.oss.endpoint', 'storage.oss.bucket', 'storage.oss.ak', 'storage.oss.sk', 'storage.oss.cdn_host']
          : ['storage.cos.secret_id', 'storage.cos.secret_key', 'storage.cos.bucket', 'storage.cos.region', 'storage.cos.domain']
    const keys = ['storage.provider', ...active]
    let changed = 0
    try {
      for (const key of keys) {
        const item = byKey.get(key)
        const next = String(values[key] ?? '').trim()
        if (item?.sensitive && (!next || next === MASK)) continue
        const original = item?.sensitive ? '' : String(item?.value ?? '').trim()
        if (key === 'storage.provider' || next !== original) {
          await settingsApi.setSetting(key, next)
          changed++
        }
      }
      message.success(changed > 0 ? `已保存 ${changed} 项配置` : '没有需要保存的变更')
      await load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '保存失败')
    }
  }

  const test = async () => {
    setTesting(true)
    try {
      const st = await storageApi.test()
      setStatus(st)
      if (st.connected) message.success(`连接正常，${st.latency_ms ?? 0} ms`)
      else message.error(st.message || '连接失败')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '连接测试失败')
    } finally {
      setTesting(false)
    }
  }

  const secretRules = (key: string) =>
    byKey.get(key)?.value === MASK ? [] : [{ required: true, message: '请填写' }]

  const currentLabel = status ? (status.configured ? providerLabel(status.provider) : '未配置') : '加载中'

  return (
    <Space direction="vertical" size={16} style={{ width: '100%' }}>
      <Card
        title="当前存储"
        extra={
          <Tag color={status?.connected ? 'green' : status?.configured ? 'orange' : 'red'}>
            {status?.connected ? '连接正常' : status?.configured ? '待测试' : '未配置'}
          </Tag>
        }
      >
        <Alert
          type={status?.connected ? 'success' : status?.configured ? 'warning' : 'error'}
          showIcon
          message={`当前存储：${currentLabel}`}
          description={status?.message || (status ? '当前存储尚未启用，请选择存储方式并保存配置。' : '正在读取存储状态…')}
        />
        <Descriptions column={2} size="small" style={{ marginTop: 16 }}>
          <Descriptions.Item label="存储方式">{providerLabel(status?.provider)}</Descriptions.Item>
          {status?.provider === 'local' ? (
            <>
              <Descriptions.Item label="本地目录">{status?.root || '—'}</Descriptions.Item>
              <Descriptions.Item label="访问前缀">{status?.public_base_url || '相对路径'}</Descriptions.Item>
            </>
          ) : (
            <>
              <Descriptions.Item label="Bucket">{status?.bucket || '—'}</Descriptions.Item>
              <Descriptions.Item label="Region">{status?.region || '—'}</Descriptions.Item>
            </>
          )}
          <Descriptions.Item label="延迟">{status?.latency_ms != null ? `${status.latency_ms} ms` : '—'}</Descriptions.Item>
          <Descriptions.Item label="检测时间">
            {status?.checked_at ? new Date(status.checked_at).toLocaleString('zh-CN', { hour12: false }) : '—'}
          </Descriptions.Item>
        </Descriptions>
      </Card>
      <Row gutter={16}>
        <Col span={6}>
          <Card><Statistic title="平台文件" value={usage?.platform_files ?? 0} suffix="个" /></Card>
        </Col>
        <Col span={6}>
          <Card><Statistic title="平台文件体积" value={fmtBytes(usage?.platform_bytes)} /></Card>
        </Col>
        <Col span={6}>
          <Card><Statistic title="有效引用文件" value={usage?.active_files ?? 0} suffix="个" /></Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic
              title="本地目录实际占用"
              value={usage?.local_bytes == null ? '—' : fmtBytes(usage.local_bytes)}
            />
          </Card>
        </Col>
      </Row>

      <Card
        title="存储配置"
        extra={
          <Space>
            <Button onClick={() => void test()} loading={testing}>测试连接</Button>
            <Button type="primary" onClick={() => void save()} loading={loading}>保存配置</Button>
          </Space>
        }
      >
        <Form form={form} layout="vertical" onValuesChange={(v) => {
          if (v['storage.provider']) setProvider(v['storage.provider'])
        }}>
          <Form.Item name="storage.provider" label="存储方式" rules={[{ required: true }]}>
            <Select
              style={{ width: 260 }}
              options={[
                { value: 'local', label: '本地目录' },
                { value: 'oss', label: '阿里云 OSS' },
                { value: 'cos', label: '腾讯云 COS' },
              ]}
            />
          </Form.Item>

          {provider === 'local' && (
            <>
              <Form.Item name="storage.local.path" label="本地目录绝对路径" extra="例如 /data/oss；容器部署需挂载持久卷。">
                <Input placeholder="/data/oss" />
              </Form.Item>
              <Form.Item name="storage.public_base_url" label="本地访问前缀（可选）" extra="用于生成图片绝对 URL，例如 https://bjmpf.com；不填则返回本站相对路径。">
                <Input placeholder="https://bjmpf.com" />
              </Form.Item>
            </>
          )}

          {provider === 'oss' && (
            <>
              <Form.Item name="storage.oss.endpoint" label="Endpoint" rules={[{ required: true }]}>
                <Input placeholder="https://oss-cn-hangzhou.aliyuncs.com" />
              </Form.Item>
              <Form.Item name="storage.oss.bucket" label="Bucket" rules={[{ required: true }]}>
                <Input placeholder="catcube-prod" />
              </Form.Item>
              <Form.Item name="storage.oss.ak" label="AccessKey ID" rules={secretRules('storage.oss.ak')} extra={byKey.get('storage.oss.ak')?.value === MASK ? '已设置，留空保持不变' : ''}>
                <Input.Password placeholder="RAM 子账号 AccessKey" />
              </Form.Item>
              <Form.Item name="storage.oss.sk" label="AccessKey Secret" rules={secretRules('storage.oss.sk')} extra={byKey.get('storage.oss.sk')?.value === MASK ? '已设置，留空保持不变' : ''}>
                <Input.Password placeholder="RAM 子账号 Secret" />
              </Form.Item>
              <Form.Item name="storage.oss.cdn_host" label="CDN 域名（可选）">
                <Input placeholder="cdn.example.com" />
              </Form.Item>
            </>
          )}

          {provider === 'cos' && (
            <>
              <Form.Item name="storage.cos.secret_id" label="SecretId" rules={secretRules('storage.cos.secret_id')} extra={byKey.get('storage.cos.secret_id')?.value === MASK ? '已设置，留空保持不变' : ''}>
                <Input.Password placeholder="腾讯云 API 密钥 SecretId" />
              </Form.Item>
              <Form.Item name="storage.cos.secret_key" label="SecretKey" rules={secretRules('storage.cos.secret_key')} extra={byKey.get('storage.cos.secret_key')?.value === MASK ? '已设置，留空保持不变' : ''}>
                <Input.Password placeholder="腾讯云 API 密钥 SecretKey" />
              </Form.Item>
              <Form.Item name="storage.cos.bucket" label="Bucket" rules={[{ required: true }]}>
                <Input placeholder="catcube-1250000000" />
              </Form.Item>
              <Form.Item name="storage.cos.region" label="Region" rules={[{ required: true }]}>
                <Input placeholder="ap-guangzhou" />
              </Form.Item>
              <Form.Item name="storage.cos.domain" label="自定义 / CDN 域名（可选）">
                <Input placeholder="cdn.example.com" />
              </Form.Item>
            </>
          )}
        </Form>
        <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
          保存后配置热加载，无需重启。连接测试会写入并删除一个临时对象，用于验证凭证、Bucket 与读写权限。
        </Typography.Paragraph>
      </Card>
    </Space>
  )
}
