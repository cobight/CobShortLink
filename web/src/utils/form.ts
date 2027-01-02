import type { FormOption, FormSchema, FormSchemaRule } from '@/types'
import { formatLocationValue } from '@/public/location'

// canonicalFieldType 将 form-create 的别名类型归一到统一字段类型。
export function canonicalFieldType(type: unknown): string {
  switch (type) {
    case 'input-number':
    case 'number':
      return 'number'
    case 'date-picker':
      return 'datePicker'
    case 'time-picker':
      return 'timePicker'
    default:
      return typeof type === 'string' ? type : ''
  }
}

// fieldLabel 返回字段标题，缺失时降级为字段名。
export function fieldLabel(rule: FormSchemaRule | undefined | null): string {
  if (!rule) return ''
  const title = typeof rule.title === 'string' ? rule.title.trim() : ''
  if (title) return title
  return typeof rule.field === 'string' ? rule.field : ''
}

// schemaRules 提取 schema 中可用于展示的规则列表。
export function schemaRules(schema: FormSchema | undefined | null): FormSchemaRule[] {
  const rules = schema && Array.isArray(schema.rules) ? schema.rules : []
  return rules.filter((rule): rule is FormSchemaRule => !!rule && typeof rule === 'object')
}

function looseScalarEqual(a: any, b: any): boolean {
  if (a === b) return true
  if (a === null || a === undefined || b === null || b === undefined) return false
  return String(a) === String(b)
}

// formRuleOptions 返回字段规则中的可选项列表（兼容 options 与 props.options/columns）。
export function formRuleOptions(rule: FormSchemaRule): FormOption[] {
  const options = rule.options || (rule.props && (rule.props.options || rule.props.columns))
  return Array.isArray(options) ? options.filter((item: any) => item && typeof item === 'object') : []
}

const ruleOptions = formRuleOptions

function findOption(rule: FormSchemaRule, value: any): FormOption | undefined {
  return ruleOptions(rule).find((option) => looseScalarEqual(option.value, value))
}

function stringifyValue(value: any): string {
  if (value === null || value === undefined) return '—'
  if (typeof value === 'string') return value === '' ? '—' : value
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  if (Array.isArray(value)) {
    if (!value.length) return '—'
    return value.map((item) => (typeof item === 'object' ? JSON.stringify(item) : String(item))).join('、')
  }
  if (typeof value === 'object') {
    try {
      return JSON.stringify(value)
    } catch {
      return String(value)
    }
  }
  return String(value)
}

// formatSubmissionValue 按字段规则格式化提交值，定位字段在未采集时展示占位说明。
export function formatSubmissionValue(rule: FormSchemaRule | undefined | null, value: any): string {
  const type = canonicalFieldType(rule?.type)
  if (type === 'hidden_location') {
    return formatLocationValue(value)
  }
  if (value === undefined || value === null) return '—'
  if (!rule) return stringifyValue(value)
  if (type === 'select' || type === 'radio') {
    const option = findOption(rule, value)
    return option ? String(option.label ?? option.value) : stringifyValue(value)
  }
  if (type === 'checkbox') {
    if (!Array.isArray(value)) return stringifyValue(value)
    if (!value.length) return '未选择'
    return value
      .map((item) => {
        const option = findOption(rule, item)
        return option ? String(option.label ?? option.value) : stringifyValue(item)
      })
      .join('、')
  }
  if (type === 'switch') {
    const props = rule.props || {}
    if (value === true) {
      return typeof props.activeText === 'string' && props.activeText ? props.activeText : '是'
    }
    if (value === false) {
      return typeof props.inactiveText === 'string' && props.inactiveText ? props.inactiveText : '否'
    }
    return stringifyValue(value)
  }
  return stringifyValue(value)
}

// validateFormPassword 校验表单访问密码，与后端 6-72 字节约束保持一致。
export function validateFormPassword(password: string): string {
  if (Array.from(password).length < 6) return '访问密码至少需要 6 位'
  if (new TextEncoder().encode(password).length > 72) return '访问密码不能超过 72 字节'
  return ''
}
