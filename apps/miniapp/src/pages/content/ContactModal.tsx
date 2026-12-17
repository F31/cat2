import { View, Text, Button } from '@tarojs/components'

interface Props {
  open: boolean
  phone: string | null
  onClose: () => void
  onCall: () => void
  onOpenSession: () => void
}

export default function ContactModal({ open, phone, onClose, onCall, onOpenSession }: Props) {
  if (!open) return null
  return (
    <View className="auth-mask">
      <View className="auth-modal">
        <Text className="auth-modal__title">联系方式</Text>
        <Text className="auth-modal__row auth-modal__phone" onClick={onCall}>
          {phone ? phone : '对方暂未配置联系方式'}
        </Text>
        {phone ? <Text className="form-field__label">点击号码可直接拨打</Text> : null}
        <View className="auth-modal__actions">
          <Button className="btn-secondary auth-modal__btn" onClick={onClose}>
            关闭
          </Button>
          <Button className="btn-primary auth-modal__btn" onClick={onOpenSession}>
            发消息
          </Button>
        </View>
      </View>
    </View>
  )
}
