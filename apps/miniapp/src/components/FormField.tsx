import type { ReactNode } from 'react'
import { View, Text, Input, Textarea } from '@tarojs/components'

export interface FormFieldProps {
  label: string
  value: string
  required?: boolean
  placeholder?: string
  multiline?: boolean
  maxLength?: number
  readOnly?: boolean
  onChange: (v: string) => void
  /** 光标位置变化（用于语音等需要按光标插入的输入）。 */
  onCursor?: (pos: number) => void
  /** 标签行右侧附加内容（如语音按钮）。 */
  labelExtra?: ReactNode
}

// 统一表单字段：必填标记 + 定位第一个未填项由页面在提交时处理。
//
// 注意：这里不传 `cursor` 受控属性。微信语音输入在“受控光标 + 受控 value”下
// 会出现同一段文字被写入两次的问题；光标位置仍通过 onCursor 上报给需要的页面。
export default function FormField({
  label,
  value,
  required,
  placeholder,
  multiline,
  maxLength,
  readOnly,
  onChange,
  onCursor,
  labelExtra,
}: FormFieldProps) {
  const handleInput = (detail: { value: string; cursor?: number }) => {
    onChange(detail.value)
    if (onCursor) onCursor(typeof detail.cursor === 'number' ? detail.cursor : detail.value.length)
  }

  return (
    <View className="form-field">
      <View className="form-field__head">
        <Text className="form-field__label">
          {label}
          {required ? <Text className="form-field__req">*</Text> : null}
        </Text>
        {labelExtra ? <View className="form-field__extra">{labelExtra}</View> : null}
      </View>
      {multiline ? (
        <Textarea
          className={readOnly ? 'form-field__input form-field__input--area form-field__input--readonly' : 'form-field__input form-field__input--area'}
          value={value}
          maxlength={maxLength}
          disabled={readOnly}
          placeholder={placeholder ?? `请输入${label}`}
          onInput={(e) => handleInput(e.detail)}
        />
      ) : (
        <Input
          className={readOnly ? 'form-field__input form-field__input--readonly' : 'form-field__input'}
          value={value}
          maxlength={maxLength}
          disabled={readOnly}
          placeholder={placeholder ?? `请输入${label}`}
          onInput={(e) => handleInput(e.detail)}
        />
      )}
    </View>
  )
}
