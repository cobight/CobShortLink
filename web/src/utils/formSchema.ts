import type { FormOption, FormSchema, FormSchemaRule } from '@/types'

export const FORM_SCHEMA_VERSION = 1

type PropKind = 'string' | 'bool' | 'number' | 'scalar' | 'options' | 'autosize'

const RULE_TYPES = new Set([
  'input',
  'textarea',
  'input-number',
  'number',
  'select',
  'radio',
  'checkbox',
  'switch',
  'date-picker',
  'datePicker',
  'time-picker',
  'timePicker',
  'hidden_location',
])

const ALLOWED_STYLE_KEYS = new Set([
  'width',
  'minWidth',
  'maxWidth',
  'height',
  'margin',
  'marginTop',
  'marginBottom',
  'marginLeft',
  'marginRight',
  'padding',
  'display',
  'textAlign',
])

const PROP_RULES: Record<string, PropKind> = {
  placeholder: 'string',
  type: 'string',
  autocomplete: 'string',
  inputmode: 'string',
  name: 'string',
  format: 'string',
  valueFormat: 'string',
  activeText: 'string',
  inactiveText: 'string',
  leftIcon: 'string',
  rightIcon: 'string',
  clearIcon: 'string',
  size: 'string',
  align: 'string',
  buttonSize: 'string',
  icon: 'string',
  checkedColor: 'string',
  uncheckedColor: 'string',
  labelField: 'string',
  valueField: 'string',
  direction: 'string',
  shape: 'string',
  disabled: 'bool',
  readonly: 'bool',
  clearable: 'bool',
  showWordLimit: 'bool',
  filterable: 'bool',
  multiple: 'bool',
  allowCreate: 'bool',
  collapseTags: 'bool',
  controls: 'bool',
  border: 'bool',
  isLink: 'bool',
  clickable: 'bool',
  showPlus: 'bool',
  showMinus: 'bool',
  maxlength: 'number',
  minlength: 'number',
  rows: 'number',
  max: 'number',
  min: 'number',
  step: 'number',
  precision: 'number',
  decimalLength: 'number',
  allowManual: 'bool',
  activeValue: 'scalar',
  inactiveValue: 'scalar',
  options: 'options',
  columns: 'options',
  autosize: 'autosize',
}

const VALIDATE_TYPES = new Set([
  'string',
  'number',
  'integer',
  'float',
  'boolean',
  'array',
  'object',
  'email',
  'url',
  'date',
  'enum',
])

const ALLOWED_PRESETS = new Set(['phone', 'id_card', 'email'])

export interface NormalizeFormSchemaResult {
  schema: FormSchema
  warnings: string[]
}

export interface DesignerSchemaResult {
  rules: Record<string, any>[]
  hiddenLocationRules: FormSchemaRule[]
}

function isPlainObject(value: any): value is Record<string, any> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function cloneValue<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

function scalarValue(value: any): string | number | boolean | undefined {
  if (typeof value === 'string' || typeof value === 'boolean') return value
  if (typeof value === 'number' && Number.isFinite(value)) return value
  return undefined
}

function numericValue(value: any): number | undefined {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return undefined
}

function normalizeOptions(raw: any): FormOption[] {
  if (!Array.isArray(raw)) return []
  const out: FormOption[] = []
  for (const item of raw) {
    if (!isPlainObject(item)) continue
    const value = scalarValue(item.value)
    if (value === undefined) continue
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

function normalizeProps(raw: any): Record<string, any> | undefined {
  if (!isPlainObject(raw)) return undefined
  const out: Record<string, any> = {}
  for (const [key, value] of Object.entries(raw)) {
    const kind = PROP_RULES[key]
    if (!kind || value === undefined || value === null) continue
    if (kind === 'string') {
      if (typeof value === 'string') out[key] = value
      continue
    }
    if (kind === 'bool') {
      if (typeof value === 'boolean') out[key] = value
      continue
    }
    if (kind === 'number') {
      const num = numericValue(value)
      if (num !== undefined) out[key] = num
      continue
    }
    if (kind === 'scalar') {
      const scalar = scalarValue(value)
      if (scalar !== undefined) out[key] = scalar
      continue
    }
    if (kind === 'options') {
      if (Array.isArray(value)) out[key] = normalizeOptions(value)
      continue
    }
    if (kind === 'autosize') {
      if (typeof value === 'boolean') {
        out[key] = value
      } else if (isPlainObject(value)) {
        const size: Record<string, number> = {}
        if (typeof value.minRows === 'number' && Number.isInteger(value.minRows) && value.minRows >= 0) {
          size.minRows = value.minRows
        }
        if (typeof value.maxRows === 'number' && Number.isInteger(value.maxRows) && value.maxRows >= 0) {
          size.maxRows = value.maxRows
        }
        if (Object.keys(size).length) out[key] = size
      }
    }
  }
  return Object.keys(out).length ? out : undefined
}

function normalizeStyle(raw: any): Record<string, string | number | boolean> | undefined {
  if (!isPlainObject(raw)) return undefined
  const out: Record<string, string | number | boolean> = {}
  for (const [key, value] of Object.entries(raw)) {
    if (!ALLOWED_STYLE_KEYS.has(key)) continue
    const scalar = scalarValue(value)
    if (scalar !== undefined) out[key] = scalar
  }
  return Object.keys(out).length ? out : undefined
}

function normalizeTrigger(value: any): string | string[] | undefined {
  if (typeof value === 'string') {
    return value.length <= 32 ? value : value.slice(0, 32)
  }
  if (Array.isArray(value)) {
    const items = value.filter((item): item is string => typeof item === 'string' && item.length <= 32)
    if (items.length) return items.slice(0, 10)
  }
  return undefined
}

// normalizeValidate 将后端校验项和设计器校验项统一转换为后端白名单格式。
function normalizeValidate(rawRule: Record<string, any>, warnings: Set<string>): Record<string, any>[] {
  const out: Record<string, any>[] = []
  let requiredAdded = false

  const addRequired = (item: Record<string, any>) => {
    if (!requiredAdded) {
      out.push(item)
      requiredAdded = true
      return
    }
    const existing = out.find((entry) => entry.required === true)
    if (existing && !existing.message && typeof item.message === 'string' && item.message) {
      existing.message = item.message
    }
  }

  const requiredRaw = rawRule.$required
  if (typeof requiredRaw === 'string' && requiredRaw.length > 0) {
    addRequired({ required: true, message: requiredRaw })
  } else if (requiredRaw === true) {
    addRequired({ required: true })
  }

  const rawList = Array.isArray(rawRule.validate) ? rawRule.validate : []
  for (const rawItem of rawList) {
    if (!isPlainObject(rawItem)) continue
    const mode = typeof rawItem.mode === 'string' ? rawItem.mode : ''
    const trigger = normalizeTrigger(rawItem.trigger)
    const message =
      typeof rawItem.message === 'string' && rawItem.message.length > 0 ? rawItem.message : undefined

    if (rawItem.required === true || (mode === 'required' && rawItem.required !== false)) {
      const item: Record<string, any> = { required: true }
      if (trigger !== undefined) item.trigger = trigger
      if (message) item.message = message
      addRequired(item)
      continue
    }
    if (mode === 'required' && rawItem.required === false) continue

    const item: Record<string, any> = {}
    if (trigger !== undefined) item.trigger = trigger
    if (message) item.message = message
    if (typeof rawItem.whitespace === 'boolean') item.whitespace = rawItem.whitespace

    let produced = false
    const setType = (type: string) => {
      if (!VALIDATE_TYPES.has(type)) return
      item.type = type
      produced = true
    }
    const setNumber = (key: 'min' | 'max' | 'len', value: any) => {
      const num = numericValue(value)
      if (num === undefined) return
      item[key] = num
      produced = true
    }

    if (typeof rawItem.type === 'string' && VALIDATE_TYPES.has(rawItem.type)) {
      setType(rawItem.type)
    }
    if (rawItem.min !== undefined) setNumber('min', rawItem.min)
    if (rawItem.max !== undefined) setNumber('max', rawItem.max)
    if (rawItem.len !== undefined) setNumber('len', rawItem.len)
    if (typeof rawItem.pattern === 'string' && rawItem.pattern !== '') {
      item.pattern = rawItem.pattern
      produced = true
    }
    if (Array.isArray(rawItem.enum)) {
      const enumValues = rawItem.enum.map((entry) => scalarValue(entry))
      if (enumValues.length === rawItem.enum.length && enumValues.length > 0) {
        item.enum = enumValues
        produced = true
      }
    }

    if (mode && mode !== 'required') {
      switch (mode) {
        case 'len':
          setNumber('len', rawItem.len ?? rawItem.minLen ?? rawItem.maxLen)
          break
        case 'maxLen':
          setNumber('max', rawItem.maxLen ?? rawItem.max)
          break
        case 'minLen':
          setNumber('min', rawItem.minLen ?? rawItem.min)
          break
        case 'min':
          setNumber('min', rawItem.min)
          break
        case 'max':
          setNumber('max', rawItem.max)
          break
        case 'pattern':
          if (typeof rawItem.pattern === 'string' && rawItem.pattern !== '') {
            item.pattern = rawItem.pattern
            produced = true
          }
          break
        case 'email':
          setType('email')
          break
        case 'url':
          setType('url')
          break
        case 'number':
          setType('number')
          break
        case 'integer':
          setType('integer')
          break
        case 'float':
          setType('float')
          break
        case 'boolean':
          setType('boolean')
          break
        case 'array':
          setType('array')
          break
        case 'object':
          setType('object')
          break
        case 'date':
          setType('date')
          break
        case 'string':
        case 'enum':
        case 'whitespace':
          break
        case 'validator':
          warnings.add('自定义 validator 校验不被后端支持，已忽略')
          break
        default:
          warnings.add(`校验类型 ${mode} 不被后端支持，已忽略`)
          break
      }
    }

    if (!produced && item.whitespace === undefined) continue
    out.push(item)
  }
  return out
}

function flattenRawRules(list: any[], out: any[]) {
  for (const item of list) {
    if (!isPlainObject(item)) continue
    if (item.type === 'DragBox') {
      flattenRawRules(Array.isArray(item.children) ? item.children : [], out)
      continue
    }
    if (item.type === 'DragTool') {
      flattenRawRules(Array.isArray(item.children) ? item.children : [], out)
      continue
    }
    out.push(item)
  }
}

function normalizeRule(raw: any, index: number, warnings: Set<string>): FormSchemaRule {
  if (!isPlainObject(raw)) throw new Error(`第 ${index + 1} 个字段规则格式不合法`)
  if (typeof raw.type !== 'string' || !raw.type) {
    throw new Error(`第 ${index + 1} 个字段缺少 type`)
  }
  let type = raw.type
  if (type === 'inputNumber' || type === 'input-number') type = 'number'
  else if (type === 'date-picker') type = 'datePicker'
  else if (type === 'time-picker') type = 'timePicker'
  if (!RULE_TYPES.has(type)) {
    throw new Error(`第 ${index + 1} 个字段类型不受支持: ${type}`)
  }
  if (Array.isArray(raw.children) && raw.children.length > 0) {
    throw new Error(`第 ${index + 1} 个字段包含不支持的嵌套子字段`)
  }

  const rule: FormSchemaRule = {
    type,
    field: typeof raw.field === 'string' ? raw.field : '',
  }
  if (typeof raw.name === 'string' && /^[A-Za-z][A-Za-z0-9_]{0,63}$/.test(raw.name)) {
    rule.name = raw.name
  }
  if (typeof raw.title === 'string' && raw.title !== '') rule.title = raw.title
  if (typeof raw.info === 'string' && raw.info !== '') rule.info = raw.info

  const props = normalizeProps(raw.props)
  if (props) rule.props = props

  if (typeof raw.hidden === 'boolean' && raw.hidden) rule.hidden = true
  if (typeof raw.display === 'boolean' && !raw.display) rule.display = false
  if (typeof raw.native === 'boolean' && raw.native) rule.native = true
  if (typeof raw.className === 'string' && raw.className !== '') rule.className = raw.className
  const style = normalizeStyle(raw.style)
  if (style) rule.style = style

  const needOptions = type === 'select' || type === 'radio' || type === 'checkbox'
  const options = normalizeOptions(raw.options)
  if (options.length > 0 || (needOptions && raw.options !== undefined)) {
    rule.options = options
  } else if (needOptions && isPlainObject(raw.props) && raw.props.options === undefined) {
    rule.options = []
  }

  const validate = normalizeValidate(raw, warnings)
  if (validate.length) rule.validate = validate

  return rule
}

function normalizeSettings(
  raw: any,
  fieldNames: Set<string>,
): Record<string, any> {
  if (!isPlainObject(raw)) return {}
  const out: Record<string, any> = {}
  if (typeof raw.submitText === 'string' && raw.submitText !== '') {
    out.submitText = raw.submitText
  }
  if (typeof raw.successMessage === 'string' && raw.successMessage !== '') {
    out.successMessage = raw.successMessage
  }
  if (typeof raw.allowEdit === 'boolean') out.allowEdit = raw.allowEdit
  if (typeof raw.theme === 'string' && /^[a-z][a-z0-9_-]{0,31}$/.test(raw.theme)) {
    out.theme = raw.theme
  }
  if (isPlainObject(raw.fieldPresets)) {
    const presets: Record<string, string> = {}
    for (const [field, preset] of Object.entries(raw.fieldPresets)) {
      if (fieldNames.has(field) && typeof preset === 'string' && ALLOWED_PRESETS.has(preset)) {
        presets[field] = preset
      }
    }
    if (Object.keys(presets).length) out.fieldPresets = presets
  }
  // geofence 由表单设置弹框独立维护，设计器保存模板时需要原样保留。
  if (isPlainObject(raw.geofence)) {
    out.geofence = cloneValue(raw.geofence)
  }
  return out
}

// normalizeFormSchema 把设计器规则与设置清洗为后端 P1A 白名单要求的 schema 包装。
export function normalizeFormSchema(
  rawRules: any[],
  rawSettings?: Record<string, any>,
  hiddenLocationRules: FormSchemaRule[] = [],
): NormalizeFormSchemaResult {
  const warnings = new Set<string>()
  const flattened: any[] = []
  flattenRawRules(Array.isArray(rawRules) ? rawRules : [], flattened)
  const rules: FormSchemaRule[] = []
  flattened.forEach((item, index) => {
    rules.push(normalizeRule(item, index, warnings))
  })
  for (const hidden of hiddenLocationRules) {
    if (isPlainObject(hidden)) rules.push(cloneValue(hidden) as FormSchemaRule)
  }
  const fieldNames = new Set(
    rules.map((rule) => rule.field).filter((field) => typeof field === 'string' && field !== ''),
  )
  const settings = normalizeSettings(rawSettings, fieldNames)
  return {
    schema: { version: FORM_SCHEMA_VERSION, rules, settings },
    warnings: Array.from(warnings),
  }
}

function toDesignerValidateItems(item: Record<string, any>): Record<string, any>[] {
  const base: Record<string, any> = { adapter: true }
  if (item.trigger !== undefined) base.trigger = item.trigger
  if (typeof item.message === 'string') base.message = item.message
  const out: Record<string, any>[] = []

  const typeModes: Record<string, string> = {
    email: 'email',
    url: 'url',
    number: 'number',
    integer: 'integer',
  }
  if (typeof item.type === 'string') {
    const mode = typeModes[item.type]
    if (mode) {
      out.push({ ...base, mode, [mode]: true })
    } else if (item.type !== 'string') {
      out.push(cloneValue(item))
    }
  }
  if (item.min !== undefined) out.push({ ...base, mode: 'min', min: item.min })
  if (item.max !== undefined) out.push({ ...base, mode: 'max', max: item.max })
  if (item.len !== undefined) out.push({ ...base, mode: 'len', len: item.len })
  if (typeof item.pattern === 'string' && item.pattern !== '') {
    out.push({ ...base, mode: 'pattern', pattern: item.pattern })
  }
  if (typeof item.whitespace === 'boolean') out.push({ ...base, whitespace: item.whitespace })
  if (Array.isArray(item.enum) && !out.length) out.push(cloneValue(item))
  return out
}

// toDesignerRules 把后端 schema 转换为 FcDesigner 可编辑规则，并暂存不支持编辑的隐藏定位字段。
export function toDesignerRules(schema?: FormSchema | null): DesignerSchemaResult {
  const rules: Record<string, any>[] = []
  const hiddenLocationRules: FormSchemaRule[] = []
  const source = Array.isArray(schema?.rules) ? schema!.rules : []
  for (const raw of source) {
    if (!isPlainObject(raw)) continue
    if (raw.type === 'hidden_location') {
      hiddenLocationRules.push(cloneValue(raw) as FormSchemaRule)
      continue
    }
    const rule: Record<string, any> = cloneValue(raw)
    delete rule.name
    delete rule.children
    const type = rule.type
    if (type === 'number' || type === 'input-number') {
      rule.type = 'inputNumber'
      rule._fc_drag_tag = 'inputNumber'
    } else if (type === 'date-picker') {
      rule.type = 'datePicker'
    } else if (type === 'time-picker') {
      rule.type = 'timePicker'
    } else if (type === 'textarea') {
      rule.type = 'input'
      rule.props = { ...(isPlainObject(rule.props) ? rule.props : {}), type: 'textarea' }
      rule._fc_drag_tag = 'textarea'
    } else if (type === 'input' && isPlainObject(rule.props) && rule.props.type === 'textarea') {
      rule._fc_drag_tag = 'textarea'
    }
    if (!Array.isArray(rule.options) && isPlainObject(rule.props) && Array.isArray(rule.props.options)) {
      rule.options = cloneValue(rule.props.options)
    }
    const validate = Array.isArray(rule.validate) ? rule.validate : []
    const designerValidate: Record<string, any>[] = []
    let requiredValue: boolean | string = false
    for (const item of validate) {
      if (!isPlainObject(item)) continue
      if (item.required === true) {
        requiredValue = typeof item.message === 'string' && item.message ? item.message : true
        const rest: Record<string, any> = cloneValue(item)
        delete rest.required
        delete rest.message
        delete rest.trigger
        if (
          rest.type !== undefined ||
          rest.min !== undefined ||
          rest.max !== undefined ||
          rest.len !== undefined ||
          rest.pattern !== undefined ||
          rest.whitespace !== undefined ||
          rest.enum !== undefined
        ) {
          designerValidate.push(...toDesignerValidateItems(rest))
        }
        continue
      }
      designerValidate.push(...toDesignerValidateItems(item))
    }
    delete rule.validate
    if (requiredValue !== false) rule.$required = requiredValue
    if (designerValidate.length) rule.validate = designerValidate
    rules.push(rule)
  }
  return { rules, hiddenLocationRules }
}
