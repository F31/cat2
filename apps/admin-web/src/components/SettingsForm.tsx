import { useMemo } from 'react'
import { Button, Form, Input, InputNumber, Select, Space, Switch, message } from 'antd'
import { adminApi, type SettingItem } from '../api/admin'

const MASK = '******'

function isBool(it: SettingItem) {
  return it.type === 'bool'
}
function isMoney(it: SettingItem) {
  return it.type === 'fen'
}
function isRate(it: SettingItem) {
  return it.type === 'rate'
}
function isNum(it: SettingItem) {
  return it.type === 'int' || isMoney(it) || isRate(it)
}

// 上传大小以 MB 展示/填写，存储仍是字节
const BYTES_PER_MB = 1024 * 1024
function isBytes(it: SettingItem) {
  return it.key === 'media.upload.max_bytes'
}

function isChannelScope(it: SettingItem) {
  return it.key === 'channel.commission.scope'
}

// 后台按“元/百分比/中文选项”展示，存储仍保持“分/万分比/业务代码”。
function toDisplay(it: SettingItem): unknown {
  if (isChannelScope(it)) {
    return String(it.value ?? '')
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)
  }
  if (isMoney(it) || isRate(it)) {
    const n = Number(it.value)
    return Number.isFinite(n) ? n / 100 : undefined
  }
  if (isBytes(it)) {
    const n = Number(it.value)
    return Number.isFinite(n) ? Math.round((n / BYTES_PER_MB) * 100) / 100 : undefined
  }
  return isBool(it) ? it.value === 'true' : it.value
}

function toStored(it: SettingItem, raw: unknown): string {
  if (isChannelScope(it)) {
    return Array.isArray(raw) ? raw.join(',') : String(raw ?? '')
  }
  if (isMoney(it) || isRate(it)) {
    const n = Number(raw)
    return Number.isFinite(n) ? String(Math.round(n * 100)) : ''
  }
  if (isBytes(it)) {
    const n = Number(raw)
    return Number.isFinite(n) ? String(Math.round(n * BYTES_PER_MB)) : ''
  }
  return typeof raw === 'boolean' ? String(raw) : String(raw ?? '')
}

function unitExtra(it: SettingItem): string | undefined {
  if (isChannelScope(it)) return '选择参与计佣的业务；不含立方分摊与保证金。'
  if (isMoney(it)) return '按元填写，保存时自动换算为分'
  if (isBytes(it)) return '按 MB 填写，保存时自动换算为字节'
  if (isRate(it)) {
    return it.key.includes('discount') ? '按百分比填写：90 表示九折（收原价的 90%）' : '按百分比填写：30 表示 30%'
  }
  return undefined
}

/** 按 SettingsSchema 自动渲染一组配置（新增配置项无需改前端代码）。 */
export default function SettingsForm({ items, onSaved }: { items: SettingItem[]; onSaved: () => void }) {
  const [form] = Form.useForm()
  const initial = useMemo(() => {
    const m: Record<string, unknown> = {}
    for (const it of items) {
      m[it.key] = toDisplay(it)
    }
    return m
  }, [items])

  const save = async () => {
    const values = form.getFieldsValue()
    try {
      let changed = 0
      for (const it of items) {
        const raw = values[it.key]
        if (it.sensitive && raw === MASK) continue // 未修改的敏感项
        const value = toStored(it, raw)
        if (value !== it.value) {
          await adminApi.setSetting(it.key, value)
          changed++
        }
      }
      message.success(changed > 0 ? `已保存 ${changed} 项（热生效）` : '无变更')
      onSaved()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '保存失败')
    }
  }

  return (
    <Form form={form} layout="vertical" initialValues={initial} key={items.map((i) => i.key).join(',')}>
      {items.map((it) => (
        <Form.Item
          key={it.key}
          name={it.key}
          label={it.description ?? it.key}
          extra={
            it.key === 'system.test_mode'
              ? '测试模式：不发起真实支付，点击开通直接生效；生产模式：走正常支付流程。'
              : unitExtra(it)
          }
        >
          {isBool(it) ? (
            it.key === 'system.test_mode' ? (
              <Select
                style={{ width: 280 }}
                options={[
                  { value: true, label: '测试模式（直接开通，不支付）' },
                  { value: false, label: '生产模式（正常支付）' },
                ]}
              />
            ) : (
              <Switch checkedChildren="开" unCheckedChildren="关" />
            )
          ) : isChannelScope(it) ? (
            <Select
              mode="multiple"
              style={{ maxWidth: 480 }}
              placeholder="选择计佣业务"
              options={[{ value: 'membership', label: '会员订阅' }]}
            />
          ) : isNum(it) ? (
            <InputNumber
              style={{ width: 240 }}
              min={0}
              precision={isMoney(it) || isRate(it) ? 2 : 0}
              addonAfter={isMoney(it) ? '元' : isRate(it) ? '%' : undefined}
            />
          ) : it.sensitive ? (
            <Input.Password style={{ maxWidth: 480 }} placeholder={it.value === MASK ? '已设置（不回显）' : it.default} />
          ) : (
            <Input style={{ maxWidth: 480 }} placeholder={it.default ?? ''} />
          )}
        </Form.Item>
      ))}
      <Space>
        <Button type="primary" onClick={() => void save()}>
          保存
        </Button>
        <Button onClick={() => form.resetFields()}>重置</Button>
      </Space>
    </Form>
  )
}
