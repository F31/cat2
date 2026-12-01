import type { ReactNode } from 'react'
import { useState } from 'react'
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
  const [cursor, setCursor] = useState<number | undefined>(undefined)
  const handleInput = (detail: { value: string; cursor?: number }) => {
    onChange(detail.value)
    if (typeof detail.cursor === 'number') setCursor(detail.cursor)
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
          cursor={cursor}
          maxlength={maxLength}
          disabled={readOnly}
          placeholder={placeholder ?? `请输入${label}`}
          onInput={(e) => handleInput(e.detail)}
        />
      ) : (
        <Input
          className={readOnly ? 'form-field__input form-field__input--readonly' : 'form-field__input'}
          value={value}
          cursor={cursor}
          disabled={readOnly}
          placeholder={placeholder ?? `请输入${label}`}
          onInput={(e) => handleInput(e.detail)}
        />
      )}
    </View>
  )
}
