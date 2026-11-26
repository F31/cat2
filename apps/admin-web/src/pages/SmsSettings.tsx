import { useState } from 'react'
import { Button, Card, Input, Space, Typography, message } from 'antd'
import SettingsCenter from '../components/SettingsCenter'
import { adminApi } from '../api/admin'

// 系统管理 → 系统配置 → 短信网关：配置 + 真实发送测试（用于验证凭据/签名/模板）。
export default function SmsSettings() {
  const [phone, setPhone] = useState('')
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState('')

  const sendTest = async () => {
    if (!/^1[3-9]\d{9}$/.test(phone.trim())) {
      message.warning('请输入正确的 11 位手机号')
      return
    }
    setBusy(true)
    setResult('')
    try {
      const res = await adminApi.testSMS(phone.trim())
      if (res.sent) {
        setResult(`发送成功 · 模板 ${res.template_id || '-'} · 流水号 ${res.provider_id || '-'}`)
        message.success('测试短信已发送')
      } else {
        setResult(res.note || '未实际发送')
      }
    } catch (e) {
      setResult(e instanceof Error ? e.message : '发送失败')
      message.error('发送失败，请检查凭据/签名/模板')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <Card title="测试短信发送" style={{ marginBottom: 16 }}>
        <Space wrap>
          <Input
            placeholder="接收测试短信的手机号"
            value={phone}
            maxLength={11}
            style={{ width: 240 }}
            onChange={(e) => setPhone(e.target.value)}
            onPressEnter={() => void sendTest()}
          />
          <Button type="primary" loading={busy} onClick={() => void sendTest()}>
            发送测试短信
          </Button>
        </Space>
        <Typography.Paragraph type="secondary" style={{ marginTop: 12, marginBottom: 0 }}>
          会真实发送 1 条短信并产生费用，用于验证 SecretId/SecretKey、签名与模板是否配置正确；不会生成可用于登录的验证码。
        </Typography.Paragraph>
        {result ? (
          <Typography.Paragraph style={{ marginTop: 12, marginBottom: 0 }} copyable={false}>
            {result}
          </Typography.Paragraph>
        ) : null}
      </Card>
      <SettingsCenter only="sms" />
    </>
  )
}
