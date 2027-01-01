import type { FormOption, FormSchema, FormSchemaRule } from '@/types'
import { formatLocationValue, type PublicLocationValue } from './location'

export interface VantRuleAdaptation {
  rules: Record<string, any>[]
  hiddenLocationRules: FormSchemaRule[]
}

export interface PublicValidationResult {
  errors: Record<string, string>
  firstError?: { field: string; label: string; message: string }
}

export interface PublicSummaryItem {
  field: string
  label: string
  display: string
}

const EMAIL_RE = /^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$/
const PHONE_RE = /^1[3-9][0-9]{9}$/
const FIELD_KEY_RE = /^[A-Za-z][A-Za-z0-9_]{0,63}$/

function isPlainObject(value: any): value is Record<string, any> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function hasOwn(obj: Record<string, any> | undefined | null, key: string): boolean {
  return !!obj && Object.prototype.hasOwnProperty.call(obj, key)
}

function canonicalType(type: any): string {
  switch (type) {
    case 'inputNumber':
    case 'input-number':
      return 'number'
    case 'date-picker':
      return 'datePicker'
    case 'time-picker':
      return 'timePicker'
    default:
      return typeof type === 'string' ? type : ''
  }
}

export function fieldLabel(rule: FormSchemaRule): string {
  if (typeof rule.title === 'string' && rule.title.trim() !== '') return rule.title
  if (typeof rule.field === 'string' && rule.field !== '') return rule.field
  return '字段'
}

function normalizeOptions(raw: any): FormOption[] {
  if (!Array.isArray(raw)) return []
  const out: FormOption[] = []
  for (const item of raw) {
    if (!isPlainObject(item)) continue
    const value = item.value
    if (typeof value !== 'string' && typeof value !== 'number' && typeof value !== 'boolean') {
      continue
    }
    const label =
      typeof item.label === 'string'
        ? item.label
        : item.label === undefined || item.label === null
          ? String(value)
          : String(item.label)
    const option: FormOption = { label, value }
    if (typeof item.disabled === 'boolean') option.disabled = item.disabled
    out.push(option)
  }
  return out
}

function ruleOptions(rule: FormSchemaRule): FormOption[] {
  if (Array.isArray(rule.options)) return normalizeOptions(rule.options)
  const props = isPlainObject(rule.props) ? rule.props : {}
  if (Array.isArray(props.options)) return normalizeOptions(props.options)
  if (Array.isArray(props.columns)) return normalizeOptions(props.columns)
  return []
}

function strictScalarEqual(a: any, b: any): boolean {
  if (typeof a !== typeof b) return false
  if (typeof a === 'number') return Number.isFinite(a) && a === b
  if (typeof a === 'string' || typeof a === 'boolean') return a === b
  return false
}

function looseScalarEqual(a: any, b: any): boolean {
  if (strictScalarEqual(a, b)) return true
  const scalar = (v: any) =>
    typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean'
  if (!scalar(a) || !scalar(b)) return false
  return String(a) === String(b)
}

function findOption(rule: FormSchemaRule, value: any): FormOption | undefined {
  const options = ruleOptions(rule)
  const strict = options.find((opt) => strictScalarEqual(opt.value, value))
  if (strict) return strict
  return options.find((opt) => looseScalarEqual(opt.value, value))
}

function isEmptyForRequired(value: any): boolean {
  if (value === null || value === undefined) return true
  if (typeof value === 'string') return value.trim() === ''
  if (Array.isArray(value)) return value.length === 0
  if (isPlainObject(value)) return Object.keys(value).length === 0
  return false
}

function emptyOptionalValue(value: any): boolean {
  if (value === null || value === undefined) return true
  if (typeof value === 'string') return value === ''
  if (Array.isArray(value)) return value.length === 0
  return false
}

export function isRuleRequired(rule: FormSchemaRule): boolean {
  const list = Array.isArray(rule.validate) ? rule.validate : []
  return list.some((item) => isPlainObject(item) && item.required === true)
}

function requiredMessage(rule: FormSchemaRule): string | undefined {
  const list = Array.isArray(rule.validate) ? rule.validate : []
  for (const item of list) {
    if (isPlainObject(item) && item.required === true) {
      if (typeof item.message === 'string' && item.message.trim() !== '') return item.message
      return `${fieldLabel(rule)}为必填项`
    }
  }
  return undefined
}

function fieldPreset(rule: FormSchemaRule, settings: Record<string, any>): string {
  const presets = isPlainObject(settings) ? settings.fieldPresets : undefined
  if (isPlainObject(presets)) {
    const preset = presets[rule.field]
    if (typeof preset === 'string' && preset !== '') return preset
  }
  const props = isPlainObject(rule.props) ? rule.props : {}
  if (props.type === 'email') return 'email'
  if (props.type === 'tel') return 'phone'
  return ''
}

function toNumberValue(value: any): number | undefined {
  if (typeof value === 'number') return Number.isFinite(value) ? value : undefined
  if (typeof value === 'string' && value.trim() !== '') {
    const num = Number(value)
    if (Number.isFinite(num)) return num
  }
  return undefined
}

function validateIdCard(raw: string): boolean {
  const value = raw.trim().toUpperCase()
  if (value.length !== 18) return false
  const weights = [7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2]
  let sum = 0
  for (let i = 0; i < 17; i++) {
    const code = value.charCodeAt(i)
    if (code < 48 || code > 57) return false
    sum += (code - 48) * weights[i]
  }
  if (value[17] !== '10X98765432'[sum % 11]) return false
  const year = Number(value.slice(6, 10))
  const month = Number(value.slice(10, 12))
  const day = Number(value.slice(12, 14))
  const date = new Date(Date.UTC(year, month - 1, day))
  return (
    date.getUTCFullYear() === year &&
    date.getUTCMonth() === month - 1 &&
    date.getUTCDate() === day
  )
}

function isValidDateValue(value: any): boolean {
  if (typeof value !== 'string') return false
  if (/^\d{4}-\d{2}-\d{2}$/.test(value)) {
    const [year, month, day] = value.split('-').map(Number)
    const date = new Date(Date.UTC(year, month - 1, day))
    return (
      date.getUTCFullYear() === year &&
      date.getUTCMonth() === month - 1 &&
      date.getUTCDate() === day
    )
  }
  if (/^\d{4}-\d{2}-\d{2}T/.test(value)) {
    return Number.isFinite(Date.parse(value))
  }
  return false
}

function isValidUrl(value: any): boolean {
  if (typeof value !== 'string' || !/^https?:\/\//i.test(value)) return false
  try {
    const url = new URL(value)
    return (url.protocol === 'http:' || url.protocol === 'https:') && !!url.host
  } catch {
    return false
  }
}

function checkValidateType(type: string, value: any): boolean {
  switch (type) {
    case 'string':
      return typeof value === 'string'
    case 'number':
    case 'float':
      return typeof value === 'number' && Number.isFinite(value)
    case 'integer':
      return typeof value === 'number' && Number.isInteger(value)
    case 'boolean':
      return typeof value === 'boolean'
    case 'array':
      return Array.isArray(value)
    case 'object':
      return isPlainObject(value)
    case 'email':
      return typeof value === 'string' && EMAIL_RE.test(value)
    case 'url':
      return isValidUrl(value)
    case 'date':
      return isValidDateValue(value)
    case 'enum':
      return true
    default:
      return false
  }
}

function lengthOfValue(value: any): { kind: 'string' | 'array' | 'number'; size: number } | null {
  if (typeof value === 'string') return { kind: 'string', size: Array.from(value).length }
  if (Array.isArray(value)) return { kind: 'array', size: value.length }
  if (typeof value === 'number' && Number.isFinite(value)) return { kind: 'number', size: value }
  return null
}

// normalizeRuleValue 按后端提交规范校验单个字段并返回规范化值。
function normalizeRuleValue(
  rule: FormSchemaRule,
  value: any,
  settings: Record<string, any>,
): { value?: any; error?: string } {
  const label = fieldLabel(rule)
  const required = isRuleRequired(rule)
  if (isEmptyForRequired(value)) {
    if (required) return { error: requiredMessage(rule) || `${label}为必填项` }
    return {}
  }
  const type = canonicalType(rule.type)
  const props = isPlainObject(rule.props) ? rule.props : {}
  let normalized = value
  switch (type) {
    case 'input':
    case 'textarea': {
      if (typeof value !== 'string') return { error: `${label}必须为字符串` }
      const length = Array.from(value).length
      const maxLen = toNumberValue(props.maxlength)
      if (maxLen !== undefined && length > maxLen) {
        return { error: `${label}长度不能超过 ${maxLen}` }
      }
      const minLen = toNumberValue(props.minlength)
      if (minLen !== undefined && value !== '' && length < minLen) {
        return { error: `${label}长度不能少于 ${minLen}` }
      }
      normalized = value
      break
    }
    case 'number': {
      const num = toNumberValue(value)
      if (num === undefined) return { error: `${label}必须为数字` }
      normalized = num
      break
    }
    case 'select':
    case 'radio': {
      const option = findOption(rule, value)
      if (!option) return { error: `${label}的值不在可选项中` }
      normalized = option.value
      break
    }
    case 'checkbox': {
      if (!Array.isArray(value)) return { error: `${label}必须为数组` }
      const out: any[] = []
      const seen: string[] = []
      for (const item of value) {
        const option = findOption(rule, item)
        if (!option) return { error: `${label}包含无效选项` }
        const key = `${typeof option.value}:${String(option.value)}`
        if (seen.includes(key)) return { error: `${label}包含重复选项` }
        seen.push(key)
        out.push(option.value)
      }
      normalized = out
      break
    }
    case 'switch': {
      if (typeof value !== 'boolean') {
        const active = props.activeValue
        const inactive = props.inactiveValue
        if (active !== undefined && strictScalarEqual(value, active)) {
          normalized = true
        } else if (inactive !== undefined && strictScalarEqual(value, inactive)) {
          normalized = false
        } else {
          return { error: `${label}必须为布尔值` }
        }
      }
      break
    }
    case 'datePicker':
    case 'timePicker': {
      if (typeof value === 'string') {
        if (Array.from(value).length > 200) return { error: `${label}的日期时间值过长` }
      } else if (typeof value !== 'number' || !Number.isFinite(value)) {
        return { error: `${label}的日期时间值不合法` }
      }
      break
    }
    case 'hidden_location':
      return {}
    default:
      return {}
  }

  const validateList = Array.isArray(rule.validate) ? rule.validate : []
  for (const vr of validateList) {
    if (!isPlainObject(vr)) continue
    const custom = typeof vr.message === 'string' && vr.message.trim() !== '' ? vr.message : ''
    const fail = (def: string) => custom || def
    if (vr.required === true && isEmptyForRequired(normalized)) {
      return { error: fail(`${label}为必填项`) }
    }
    if (typeof vr.type === 'string' && vr.type !== '') {
      if (!checkValidateType(vr.type, normalized)) {
        return { error: fail(`${label}类型不符合要求`) }
      }
    }
    if (typeof vr.pattern === 'string' && vr.pattern !== '') {
      if (typeof normalized !== 'string') {
        return { error: fail(`${label}格式不正确`) }
      }
      let regex: RegExp
      try {
        regex = new RegExp(vr.pattern)
      } catch {
        return { error: fail(`${label}格式不正确`) }
      }
      if (!regex.test(normalized)) {
        return { error: fail(`${label}格式不正确`) }
      }
    }
    if (vr.whitespace === true && typeof normalized === 'string' && normalized.trim() === '') {
      return { error: fail(`${label}不能为空白`) }
    }
    if (Array.isArray(vr.enum)) {
      if (!vr.enum.some((item: any) => looseScalarEqual(item, normalized))) {
        return { error: fail(`${label}不在允许的枚举值中`) }
      }
    }
    for (const key of ['min', 'max', 'len'] as const) {
      if (vr[key] === undefined) continue
      const limit = toNumberValue(vr[key])
      if (limit === undefined) continue
      const length = lengthOfValue(normalized)
      if (!length) return { error: fail(`${label}的校验规则不适用于当前值`) }
      if (key === 'min' && length.size < limit) {
        return { error: fail(`${label}小于最小限制`) }
      }
      if (key === 'max' && length.size > limit) {
        return { error: fail(`${label}超过最大限制`) }
      }
      if (key === 'len' && length.size !== limit) {
        return { error: fail(`${label}长度不符合要求`) }
      }
    }
  }

  if (typeof normalized === 'string' && normalized !== '') {
    const preset = fieldPreset(rule, settings)
    if (preset === 'phone' && !PHONE_RE.test(normalized)) {
      return { error: `${label}不是合法的手机号` }
    }
    if (preset === 'email' && !EMAIL_RE.test(normalized)) {
      return { error: `${label}不是合法的邮箱` }
    }
    if (preset === 'id_card' && !validateIdCard(normalized)) {
      return { error: `${label}不是合法的身份证号` }
    }
  }
  return { value: normalized }
}

function isRenderedRule(rule: FormSchemaRule): boolean {
  if (canonicalType(rule.type) === 'hidden_location') return false
  if (rule.hidden === true) return false
  if (rule.display === false) return false
  return typeof rule.field === 'string' && FIELD_KEY_RE.test(rule.field)
}

export function visibleRules(schema: FormSchema): FormSchemaRule[] {
  const rules = Array.isArray(schema.rules) ? schema.rules : []
  return rules.filter((rule) => isPlainObject(rule) && isRenderedRule(rule))
}

export function hiddenLocationRules(schema: FormSchema): FormSchemaRule[] {
  const rules = Array.isArray(schema.rules) ? schema.rules : []
  return rules.filter(
    (rule) =>
      isPlainObject(rule) &&
      canonicalType(rule.type) === 'hidden_location' &&
      typeof rule.field === 'string' &&
      rule.field !== '',
  )
}

// validateFormData 按后端规则对当前表单值做前端校验，返回逐字段错误和第一条错误。
export function validateFormData(
  schema: FormSchema,
  settings: Record<string, any>,
  rawData: Record<string, any>,
): PublicValidationResult {
  const errors: Record<string, string> = {}
  let firstError: PublicValidationResult['firstError']
  for (const rule of visibleRules(schema)) {
    const result = normalizeRuleValue(rule, rawData?.[rule.field], settings)
    if (result.error) {
      errors[rule.field] = result.error
      if (!firstError) {
        firstError = { field: rule.field, label: fieldLabel(rule), message: result.error }
      }
    }
  }
  return { errors, firstError }
}

function buildVantValidate(
  rule: FormSchemaRule,
  settings: Record<string, any>,
): Record<string, any>[] {
  const required = isRuleRequired(rule)
  const item: Record<string, any> = {
    required,
    adapter: true,
    trigger: ['onChange', 'onBlur'],
    validator(value: any, callback: (error?: string) => void) {
      try {
        const result = normalizeRuleValue(rule, value, settings)
        if (result.error) callback(result.error)
        else callback()
      } catch {
        callback(`${fieldLabel(rule)}校验失败`)
      }
    },
  }
  if (required) {
    item.message = requiredMessage(rule) || `${fieldLabel(rule)}为必填项`
  }
  return [item]
}

function boolProp(props: Record<string, any>, key: string, def = false): boolean {
  return typeof props[key] === 'boolean' ? props[key] : def
}

function defaultPlaceholder(rule: FormSchemaRule, label: string, isSelect = false): string {
  const props = isPlainObject(rule.props) ? rule.props : {}
  if (typeof props.placeholder === 'string' && props.placeholder !== '') return props.placeholder
  return isSelect ? `请选择${label}` : `请输入${label}`
}

function adaptRule(rule: FormSchemaRule, settings: Record<string, any>, initialData: Record<string, any>) {
  const label = fieldLabel(rule)
  const props = isPlainObject(rule.props) ? rule.props : {}
  const type = canonicalType(rule.type)
  const preset = fieldPreset(rule, settings)
  const adapted: Record<string, any> = {
    type: 'input',
    field: rule.field,
    title: label,
    validate: buildVantValidate(rule, settings),
  }
  if (hasOwn(initialData, rule.field)) {
    adapted.value = initialData[rule.field]
  }
  const vProps: Record<string, any> = {}
  if (boolProp(props, 'disabled')) vProps.disabled = true
  if (boolProp(props, 'readonly')) vProps.readonly = true

  if (type === 'input' || type === 'textarea') {
    const isTextarea = type === 'textarea' || props.type === 'textarea'
    vProps.type = isTextarea ? 'textarea' : 'text'
    vProps.placeholder = defaultPlaceholder(rule, label)
    vProps.clearable = boolProp(props, 'clearable', true)
    if (typeof props.maxlength === 'number' && props.maxlength >= 0) {
      vProps.maxlength = props.maxlength
    }
    if (typeof props.minlength === 'number' && props.minlength >= 0) {
      vProps.minlength = props.minlength
    }
    if (boolProp(props, 'showWordLimit')) vProps.showWordLimit = true
    if (props.autosize !== undefined) {
      vProps.autosize = props.autosize === true || isPlainObject(props.autosize)
      if (isPlainObject(props.autosize) && typeof props.autosize.minRows === 'number') {
        vProps.rows = Math.max(1, props.autosize.minRows)
      }
    }
    if (typeof props.rows === 'number' && props.rows > 0) vProps.rows = props.rows
    if (typeof props.autocomplete === 'string' && props.autocomplete !== '') {
      vProps.autocomplete = props.autocomplete
    }
    if (typeof props.inputmode === 'string' && props.inputmode !== '') {
      vProps.inputmode = props.inputmode
    }
    if (isTextarea) {
      vProps.type = 'textarea'
    } else if (preset === 'phone' || props.type === 'tel') {
      vProps.type = 'tel'
      if (!vProps.inputmode) vProps.inputmode = 'numeric'
      if (vProps.maxlength === undefined) vProps.maxlength = 11
    } else if (preset === 'email' || props.type === 'email') {
      vProps.type = 'email'
      if (!vProps.autocomplete) vProps.autocomplete = 'email'
    } else if (preset === 'id_card') {
      vProps.type = 'text'
      if (vProps.maxlength === undefined) vProps.maxlength = 18
      if (!vProps.autocomplete) vProps.autocomplete = 'off'
    } else if (
      typeof props.type === 'string' &&
      ['number', 'digit', 'date', 'time', 'month', 'datetime-local'].includes(props.type)
    ) {
      vProps.type = props.type
    }
  } else if (type === 'number') {
    const precision = toNumberValue(props.precision)
    vProps.type = precision === 0 ? 'digit' : 'number'
    vProps.placeholder = defaultPlaceholder(rule, label)
    vProps.clearable = boolProp(props, 'clearable', true)
  } else if (type === 'select') {
    adapted.type = 'select'
    const disabled = boolProp(props, 'disabled')
    adapted.options = ruleOptions(rule).map((opt) => ({
      ...opt,
      disabled: opt.disabled === true || disabled,
    }))
    vProps.placeholder = defaultPlaceholder(rule, label, true)
    vProps.clearable = boolProp(props, 'clearable', true)
  } else if (type === 'radio' || type === 'checkbox') {
    adapted.type = type
    const disabled = boolProp(props, 'disabled')
    adapted.options = ruleOptions(rule).map((opt) => ({
      ...opt,
      disabled: opt.disabled === true || disabled,
    }))
    vProps.direction = props.direction === 'vertical' ? 'vertical' : 'horizontal'
  } else if (type === 'switch') {
    adapted.type = 'switch'
    vProps.activeValue = true
    vProps.inactiveValue = false
  } else if (type === 'datePicker') {
    adapted.type = 'datePicker'
    vProps.placeholder = defaultPlaceholder(rule, label, true)
    vProps.clearable = boolProp(props, 'clearable', true)
  } else if (type === 'timePicker') {
    adapted.type = 'timePicker'
    vProps.placeholder = defaultPlaceholder(rule, label, true)
    vProps.clearable = boolProp(props, 'clearable', true)
    const format = typeof props.format === 'string' ? props.format : ''
    vProps.columnsType = /s/i.test(format) ? ['hour', 'minute', 'second'] : ['hour', 'minute']
  } else {
    // 其他极端类型降级为文本输入，保证页面仍然可填写。
    vProps.placeholder = defaultPlaceholder(rule, label)
  }
  if (Object.keys(vProps).length) adapted.props = vProps
  return adapted
}

// buildVantRules 将后端规则适配为 @form-create/vant 可渲染的规则，并预填初始值。
export function buildVantRules(
  schema: FormSchema,
  settings: Record<string, any>,
  initialData: Record<string, any> = {},
): VantRuleAdaptation {
  const rules = visibleRules(schema).map((rule) => adaptRule(rule, settings, initialData || {}))
  return { rules, hiddenLocationRules: hiddenLocationRules(schema) }
}

function scalarOrUndefined(value: any): string | number | boolean | undefined {
  if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
    return value
  }
  return undefined
}

// buildSubmissionData 把表单组件值转换为后端白名单字段与类型。
export function buildSubmissionData(
  schema: FormSchema,
  rawData: Record<string, any>,
  locationValues: Record<string, PublicLocationValue>,
  baseData?: Record<string, any>,
): Record<string, any> {
  const out: Record<string, any> = {}
  const rules = Array.isArray(schema.rules) ? schema.rules : []
  for (const rule of rules) {
    if (!isPlainObject(rule) || typeof rule.field !== 'string' || !rule.field) continue
    const field = rule.field
    const type = canonicalType(rule.type)
    if (type === 'hidden_location') {
      const loc = locationValues?.[field] ?? (hasOwn(baseData, field) ? baseData![field] : undefined)
      if (loc !== undefined && loc !== null) out[field] = JSON.parse(JSON.stringify(loc))
      continue
    }
    if (!isRenderedRule(rule)) {
      if (hasOwn(baseData, field) && baseData![field] !== undefined && baseData![field] !== null) {
        out[field] = JSON.parse(JSON.stringify(baseData![field]))
      }
      continue
    }
    const value = rawData?.[field]
    if (type === 'input' || type === 'textarea') {
      if (typeof value === 'string' && value !== '') out[field] = value
      continue
    }
    if (type === 'number') {
      const num = toNumberValue(value)
      if (num !== undefined) out[field] = num
      continue
    }
    if (type === 'select' || type === 'radio') {
      if (value === undefined || value === null || value === '') continue
      const option = findOption(rule, value)
      if (option) out[field] = option.value
      else {
        const scalar = scalarOrUndefined(value)
        if (scalar !== undefined) out[field] = scalar
      }
      continue
    }
    if (type === 'checkbox') {
      if (!Array.isArray(value)) continue
      const mapped: any[] = []
      for (const item of value) {
        const option = findOption(rule, item)
        if (option) mapped.push(option.value)
        else {
          const scalar = scalarOrUndefined(item)
          if (scalar !== undefined) mapped.push(scalar)
        }
      }
      if (mapped.length) out[field] = mapped
      continue
    }
    if (type === 'switch') {
      if (typeof value === 'boolean') {
        out[field] = value
      } else if (value !== undefined && value !== null && value !== '') {
        const active = rule.props?.activeValue
        const inactive = rule.props?.inactiveValue
        if (active !== undefined && looseScalarEqual(value, active)) out[field] = true
        else if (inactive !== undefined && looseScalarEqual(value, inactive)) out[field] = false
        else out[field] = Boolean(value)
      }
      continue
    }
    if (type === 'datePicker' || type === 'timePicker') {
      if (typeof value === 'string' && value !== '') out[field] = value
      else if (typeof value === 'number' && Number.isFinite(value)) out[field] = value
      continue
    }
    const scalar = scalarOrUndefined(value)
    if (scalar !== undefined) out[field] = scalar
  }
  return out
}

function formatFieldDisplay(rule: FormSchemaRule, value: any): string {
  const type = canonicalType(rule.type)
  const props = isPlainObject(rule.props) ? rule.props : {}
  if (type === 'hidden_location') return formatLocationValue(value)
  if (type === 'select' || type === 'radio') {
    const option = findOption(rule, value)
    return option ? option.label : String(scalarOrUndefined(value) ?? '')
  }
  if (type === 'checkbox') {
    if (!Array.isArray(value)) return ''
    if (!value.length) return '未选择'
    return value
      .map((item) => {
        const option = findOption(rule, item)
        return option ? option.label : String(scalarOrUndefined(item) ?? '')
      })
      .join('、')
  }
  if (type === 'switch') {
    if (value === true) return typeof props.activeText === 'string' && props.activeText ? props.activeText : '是'
    if (value === false) return typeof props.inactiveText === 'string' && props.inactiveText ? props.inactiveText : '否'
    return String(value ?? '')
  }
  if (value === null || value === undefined) return ''
  if (typeof value === 'string') return value
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  if (Array.isArray(value)) {
    return value
      .map((item) => (typeof item === 'object' ? JSON.stringify(item) : String(item)))
      .join('、')
  }
  return JSON.stringify(value)
}

// summarizeSubmission 按提交时 schema 顺序生成结果页字段汇总。
export function summarizeSubmission(schema: FormSchema | null | undefined, data: Record<string, any>): PublicSummaryItem[] {
  const rules = schema && Array.isArray(schema.rules) ? schema.rules : []
  const values = isPlainObject(data) ? data : {}
  const items: PublicSummaryItem[] = []
  for (const rule of rules) {
    if (!isPlainObject(rule) || typeof rule.field !== 'string' || !rule.field) continue
    const hasValue = hasOwn(values, rule.field) && values[rule.field] !== undefined && values[rule.field] !== null
    const type = canonicalType(rule.type)
    let display = ''
    if (type === 'hidden_location') {
      display = hasValue ? formatLocationValue(values[rule.field]) : '未采集（定位能力将在后续版本提供）'
    } else if (!hasValue) {
      display = '未填写'
    } else if (
      type === 'input' ||
      type === 'textarea' ||
      typeof values[rule.field] === 'string'
    ) {
      const raw = String(values[rule.field])
      display = raw === '' ? '未填写' : formatFieldDisplay(rule, values[rule.field])
    } else if (Array.isArray(values[rule.field]) && !values[rule.field].length) {
      display = '未选择'
    } else {
      display = formatFieldDisplay(rule, values[rule.field])
    }
    items.push({ field: rule.field, label: fieldLabel(rule), display: display || '未填写' })
  }
  return items
}

export { emptyOptionalValue }
