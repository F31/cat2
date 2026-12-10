import { Card, Typography } from 'antd'
import SettingsCenter from '../components/SettingsCenter'

// 系统管理 → 系统配置 → OCR 接入：一套腾讯云凭据，两个独立场景开关。
export default function OcrSettings() {
  return (
    <>
      <Card title="腾讯云 OCR（身份证 + 营业执照）" style={{ marginBottom: 16 }}>
        <Typography.Paragraph type="secondary" style={{ marginBottom: 8 }}>
          一套 SecretId/SecretKey 同时服务两个场景，用下面的开关分别控制：
        </Typography.Paragraph>
        <Typography.Paragraph type="secondary" style={{ marginBottom: 8 }}>
          ① <b>身份证 OCR 预检</b>：实名提交时校验姓名/证件号是否与照片一致，不一致直接驳回；
          <br />
          ② <b>营业执照 OCR</b>：组织入驻时识别执照，结果只作审核员参考（不自动通过），
          识别失败不阻断提交、转人工。
        </Typography.Paragraph>
        <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
          营业执照的复印件/翻拍告警、营业期限自动拼接固定开启；兼容非营业执照类证件固定关闭。
          SecretId/SecretKey 请使用仅授予 OCR 权限的腾讯云子账号。
        </Typography.Paragraph>
      </Card>
      <SettingsCenter only="ocr" plain />
    </>
  )
}
