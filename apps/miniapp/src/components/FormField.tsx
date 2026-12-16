import { useEffect, useRef, useState } from 'react'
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
  /** 标签行右侧附加内容（如语音按钮） */
  labelExtra?: ReactNode
}

// 统一表单字段：必填标记 + 定位第一个未填项由页面在提交时处理。
// 普通输入框使用非受控 defaultValue，只在外部值变化（加载/重置）时通过 key 重挂，
// 避免微信小程序受控 Input 在中间位置输入时光标跳到末尾；语音类字段继续走受控 value。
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
  const [syncKey, setSyncKey] = useState(0)
  const emittedValue = useRef(value)

  useEffect(() => {
    if (value !== emittedValue.current) {
      emittedValue.current = value
      setSyncKey((k) => k + 1)
    }
  }, [value])

  const handleInput = (detail: { value: string; cursor?: number }) => {
    emittedValue.current = detail.value
    onChange(detail.value)
    if (onCursor) onCursor(typeof detail.cursor === 'number' ? detail.cursor : detail.value.length)
  }

  const inputClass = readOnly ? 'form-field__input form-field__input--readonly' : 'form-field__input'
  const areaClass = readOnly
    ? 'form-field__input form-field__input--area form-field__input--readonly'
    : 'form-field__input form-field__input--area'
  const hint = placeholder ?? `请输入${label}`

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
        onCursor ? (
          <Textarea
            className={areaClass}
            value={value}
            maxlength={maxLength}
            disabled={readOnly}
            placeholder={hint}
            onInput={(e) => handleInput(e.detail)}
          />
        ) : (
          <Textarea
            key={syncKey}
            className={areaClass}
            defaultValue={value}
            maxlength={maxLength}
            disabled={readOnly}
            placeholder={hint}
            onInput={(e) => handleInput(e.detail)}
          />
        )
      ) : onCursor ? (
        <Input
          className={inputClass}
          value={value}
          maxlength={maxLength}
          disabled={readOnly}
          placeholder={hint}
          onInput={(e) => handleInput(e.detail)}
        />
      ) : (
        <Input
          key={syncKey}
          className={inputClass}
          defaultValue={value}
          maxlength={maxLength}
          disabled={readOnly}
          placeholder={hint}
          onInput={(e) => handleInput(e.detail)}
        />
      )}
    </View>
  )
}
