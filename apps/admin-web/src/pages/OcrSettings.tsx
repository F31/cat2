import { Card, Typography } from 'antd'
import SettingsCenter from '../components/SettingsCenter'

// 系统管理 → 系统配置 → OCR 接入：腾讯云身份证 OCR 预检凭据与开关。
export default function OcrSettings() {
  return (
    <>
      <Card title="腾讯云身份证 OCR" style={{ marginBottom: 16 }}>
        <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
          用于实名认证提交时的身份证正面预检：姓名/证件号与照片不一致会直接驳回；OCR
          失败不阻断提交，转人工审核。SecretId/SecretKey 请使用仅授予 OCR 权限的腾讯云子账号。
        </Typography.Paragraph>
      </Card>
      <SettingsCenter only="ocr" plain />
    </>
  )
}
