import { Card, Typography } from 'antd'
import SettingsCenter from '../components/SettingsCenter'

// 系统管理 → 系统配置 → OCR 接入：腾讯云 OCR 凭据与开关（身份证预检 + 营业执照识别辅助）。
export default function OcrSettings() {
  return (
    <>
      <Card title="腾讯云 OCR（身份证 + 营业执照）" style={{ marginBottom: 16 }}>
        <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
          用于两处：①实名认证的身份证正面预检（不一致直接驳回）；②入驻审核的营业执照识别（仅作为审核员参考，不自动通过）。OCR
          失败不阻断提交，转人工审核。SecretId/SecretKey 请使用仅授予 OCR 权限的腾讯云子账号。
        </Typography.Paragraph>
      </Card>
      <SettingsCenter only="ocr" plain />
    </>
  )
}
