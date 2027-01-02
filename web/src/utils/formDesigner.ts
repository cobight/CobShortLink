export type DesignerFieldType =
  | 'input'
  | 'textarea'
  | 'number'
  | 'select'
  | 'radio'
  | 'checkbox'
  | 'switch'
  | 'datePicker'
  | 'timePicker'

export type DesignerPreset = '' | 'phone' | 'id_card' | 'email'

export interface DesignerOption {
  label: string
  value: any
  disabled: boolean
}

export interface DesignerField {
  uid: string
  type: DesignerFieldType
  field: string
  title: string
  info: string
  placeholder: string
  required: boolean
  requiredMessage: string
  // hasName 记录旧规则是否显式带有 name，保存时继续输出以保持兼容。
  hasName: boolean
  options: DesignerOption[]
  direction: 'horizontal' | 'vertical'
  minlength: number | null
  maxlength: number | null
  min: number | null
  max: number | null
  precision: number | null
  pattern: string
  patternMessage: string
  width: string
  activeText: string
  inactiveText: string
  preset: DesignerPreset
  // 保留旧模板中未在属性面板展示的规则字段，保存时继续写回。
  extraRule: Record<string, any>
  extraProps: Record<string, any>
  extraValidate: Array<Record<string, any>>
  extraStyle: Record<string, any>
  requiredExtra: Record<string, any> | null
  rangeExtra: Record<string, any> | null
  patternExtra: Record<string, any> | null
}

export interface PaletteItem {
  key: string
  label: string
  description: string
  type?: DesignerFieldType
  preset?: DesignerPreset
  special?: 'hidden_location'
}

export const FIELD_PALETTE: PaletteItem[] = [
  { key: 'input', label: '单行文本', description: '姓名、标题等短文本', type: 'input' },
  { key: 'textarea', label: '多行文本', description: '备注、说明等长文本', type: 'textarea' },
  { key: 'number', label: '数字', description: '数量、年龄等数值', type: 'number' },
  { key: 'phone', label: '手机号', description: '11 位手机号校验', type: 'input', preset: 'phone' },
  { key: 'id_card', label: '身份证', description: '18 位身份证号校验', type: 'input', preset: 'id_card' },
  { key: 'email', label: '邮箱', description: '电子邮箱格式校验', type: 'input', preset: 'email' },
  { key: 'date', label: '日期', description: '日期选择', type: 'datePicker' },
  { key: 'time', label: '时间', description: '时间选择', type: 'timePicker' },
  { key: 'select', label: '下拉选择', description: '单项下拉选择', type: 'select' },
  { key: 'radio', label: '单选', description: '横向或纵向单选', type: 'radio' },
  { key: 'checkbox', label: '多选', description: '多项勾选', type: 'checkbox' },
  { key: 'switch', label: '开关', description: '是/否开关选择', type: 'switch' },
  { key: 'hidden_location', label: '隐藏定位', description: '不显示，提交时采集定位', special: 'hidden_location' },
]

const FIELD_KEY_RE = /^[A-Za-z][A-Za-z0-9_]{0,63}$/
const FIELD_TYPES = new Set<DesignerFieldType>([
  'input',
  'textarea',
  'number',
  'select',
  'radio',
  'checkbox',
  'switch',
  'datePicker',
  'timePicker',
])

let uidSeed = 0

function nextUid(): string {
  uidSeed += 1
  return `field_${Date.now().toString(36)}_${uidSeed}_${Math.random().toString(36).slice(2, 6)}`
}

function isPlainObject(value: any): value is Record<string, any> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function cloneValue<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

function toStringValue(value: any): string {
  return typeof value === 'string' ? value : value === undefined || value === null ? '' : String(value)
}

function toNumberOrNull(value: any): number | null {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return null
}

function normalizeOptionValue(value: any, fallback: string): any {
  if (typeof value === 'string' || typeof value === 'boolean') return value
  if (typeof value === 'number' && Number.isFinite(value)) return value
  return fallback
}

// fieldKeyValid 校验字段标识是否符合后端白名单格式。
export function fieldKeyValid(field: string): boolean {
  return FIELD_KEY_RE.test(field)
}

function uniqueFieldKey(base: string, used: Set<string>): string {
  const safeBase = FIELD_KEY_RE.test(base) ? base : 'field'
  if (!used.has(safeBase)) return safeBase
  for (let index = 2; index < 10000; index += 1) {
    const suffix = `_${index}`
    const candidate = `${safeBase.slice(0, 64 - suffix.length)}${suffix}`
    if (!used.has(candidate)) return candidate
  }
  return `field_${Date.now().toString(36)}`
}

// PALETTE_ICONS 映射左侧组件库各组件图标字符，未知组件回退为全角加号。
export const PALETTE_ICONS: Record<string, string> = {
  input: 'A',
  textarea: '≡',
  number: '#',
  phone: '☎',
  id_card: '证',
  email: '@',
  date: '日',
  time: '时',
  select: '▾',
  radio: '○',
  checkbox: '☑',
  switch: '◐',
  hidden_location: '◎',
}

// paletteIcon 返回组件面板展示的图标字符。
export function paletteIcon(item: PaletteItem): string {
  return PALETTE_ICONS[item.key] || '＋'
}

// fieldTypeLabel 返回字段类型在属性面板标题中的中文名称。
export function fieldTypeLabel(field: DesignerField): string {
  if (field.type === 'input') {
    if (field.preset === 'phone') return '手机号'
    if (field.preset === 'id_card') return '身份证'
    if (field.preset === 'email') return '邮箱'
    return '单行文本'
  }
  if (field.type === 'textarea') return '多行文本'
  if (field.type === 'number') return '数字'
  if (field.type === 'select') return '下拉选择'
  if (field.type === 'radio') return '单选'
  if (field.type === 'checkbox') return '多选'
  if (field.type === 'switch') return '开关'
  if (field.type === 'datePicker') return '日期'
  if (field.type === 'timePicker') return '时间'
  return field.type
}

// isOptionField 判断字段是否为需要维护选项列表的类型。
export function isOptionField(field: DesignerField | null): boolean {
  return !!field && (field.type === 'select' || field.type === 'radio' || field.type === 'checkbox')
}

// supportsPlaceholder 判断字段是否支持配置占位提示。
export function supportsPlaceholder(field: DesignerField | null): boolean {
  return (
    !!field &&
    ['input', 'textarea', 'number', 'select', 'datePicker', 'timePicker'].includes(field.type)
  )
}

type FieldKeyIssue = '' | 'empty' | 'format' | 'duplicate'

// fieldKeyIssue 统一判定字段标识的错误类型，供属性面板实时提示与保存前校验复用。
function fieldKeyIssue(key: string, duplicate: boolean): FieldKeyIssue {
  if (!key) return 'empty'
  if (!FIELD_KEY_RE.test(key)) return 'format'
  if (duplicate) return 'duplicate'
  return ''
}

function isPatternValid(pattern: string): boolean {
  try {
    new RegExp(pattern)
    return true
  } catch {
    return false
  }
}

// fieldKeyError 返回属性面板字段标识的实时校验错误，未选中或合法时返回空字符串。
export function fieldKeyError(field: DesignerField | null, fields: DesignerField[]): string {
  if (!field) return ''
  const key = field.field.trim()
  const duplicate = fields.some((item) => item.uid !== field.uid && item.field.trim() === key)
  const issue = fieldKeyIssue(key, duplicate)
  if (issue === 'empty') return '字段标识不能为空'
  if (issue === 'format') return '需以字母开头，仅包含字母、数字、下划线，长度 1-64'
  if (issue === 'duplicate') return '字段标识与其它字段重复'
  return ''
}

// patternError 返回属性面板正则校验的实时错误，未填写或合法时返回空字符串。
export function patternError(field: DesignerField | null): string {
  if (!field || !field.pattern.trim()) return ''
  return isPatternValid(field.pattern) ? '' : '正则表达式不合法，请检查语法'
}

// addDesignerOption 向字段追加一个不冲突的新选项；达到 200 个上限时返回 false。
export function addDesignerOption(field: DesignerField): boolean {
  if (field.options.length >= 200) return false
  let index = field.options.length + 1
  const used = new Set(
    field.options.map((option) => `${typeof option.value}:${String(option.value)}`),
  )
  let value = `option${index}`
  while (used.has(`string:${value}`)) {
    index += 1
    value = `option${index}`
  }
  field.options.push({ label: `选项 ${index}`, value, disabled: false })
  return true
}

// fieldPlaceholder 返回字段在手机壳/预览中的占位文案，空值回退到按类型生成的默认文案。
export function fieldPlaceholder(field: DesignerField): string {
  const value = field.placeholder.trim()
  if (value) return value
  switch (field.type) {
    case 'textarea':
      return `请输入${field.title || '内容'}`
    case 'number':
      return `请输入${field.title || '数字'}`
    case 'select':
      return `请选择${field.title || '选项'}`
    case 'datePicker':
      return `请选择${field.title || '日期'}`
    case 'timePicker':
      return `请选择${field.title || '时间'}`
    default:
      return `请输入${field.title || '内容'}`
  }
}

// fieldDisplayLabel 返回手机壳/属性面板使用的标签。
export function fieldDisplayLabel(field: DesignerField): string {
  return field.title.trim() || field.field || '未命名字段'
}

// createDesignerField 按左侧组件类型创建字段并生成不冲突的字段标识。
export function createDesignerField(item: PaletteItem, existingFields: DesignerField[]): DesignerField {
  const type = item.type || 'input'
  const preset = item.preset || ''
  const used = new Set(existingFields.map((field) => field.field).filter(Boolean))
  const baseKey: Record<string, string> = {
    input: 'field',
    textarea: 'textarea',
    number: 'number',
    phone: 'phone',
    id_card: 'id_card',
    email: 'email',
    date: 'date',
    time: 'time',
    select: 'select',
    radio: 'radio',
    checkbox: 'checkbox',
    switch: 'switch',
  }
  const presetTitle: Record<string, string> = {
    phone: '手机号',
    id_card: '身份证号',
    email: '邮箱',
  }
  const presetPlaceholder: Record<string, string> = {
    phone: '请输入手机号',
    id_card: '请输入身份证号',
    email: '请输入邮箱',
  }
  const field = uniqueFieldKey(baseKey[item.key] || item.key || 'field', used)
  const title = preset ? presetTitle[preset] : item.label
  const placeholder = preset ? presetPlaceholder[preset] : ''
  const options: DesignerOption[] = []
  if (type === 'select' || type === 'radio' || type === 'checkbox') {
    options.push(
      { label: '选项 1', value: 'option1', disabled: false },
      { label: '选项 2', value: 'option2', disabled: false },
    )
  }
  const extraProps: Record<string, any> = {}
  if (type === 'textarea') extraProps.rows = 3
  if (preset === 'id_card') extraProps.autocomplete = 'off'
  return {
    uid: nextUid(),
    type,
    field,
    title,
    info: '',
    placeholder,
    required: false,
    requiredMessage: '',
    hasName: false,
    options,
    direction: 'horizontal',
    minlength: null,
    maxlength: preset === 'phone' ? 11 : preset === 'id_card' ? 18 : null,
    min: null,
    max: null,
    precision: null,
    pattern: '',
    patternMessage: '',
    width: '',
    activeText: '是',
    inactiveText: '否',
    preset,
    extraRule: {},
    extraProps,
    extraValidate: [],
    extraStyle: {},
    requiredExtra: null,
    rangeExtra: null,
    patternExtra: null,
  }
}

// designerFieldFromRule 将后端规则转换为可编辑字段，保留未在面板编辑的扩展属性以兼容旧模板。
export function designerFieldFromRule(
  rawRule: Record<string, any>,
  fieldPresets: Record<string, any> = {},
): DesignerField | null {
  if (!isPlainObject(rawRule)) return null
  if (rawRule.type === 'hidden_location') return null
  const raw = cloneValue(rawRule)
  const rawProps = isPlainObject(raw.props) ? cloneValue(raw.props) : {}
  let type = toStringValue(raw.type) as DesignerFieldType
  if (type === ('input-number' as any) || type === ('number' as any)) type = 'number'
  else if (type === ('date-picker' as any)) type = 'datePicker'
  else if (type === ('time-picker' as any)) type = 'timePicker'
  else if (raw.type === 'input' && rawProps.type === 'textarea') {
    type = 'textarea'
    delete rawProps.type
  }
  if (!FIELD_TYPES.has(type)) type = 'input'

  const field = toStringValue(raw.field)
  const title = toStringValue(raw.title)
  const info = toStringValue(raw.info)
  const style = isPlainObject(raw.style) ? cloneValue(raw.style) : {}
  const width = style.width !== undefined && style.width !== null ? String(style.width) : ''
  delete style.width

  const rawOptions = Array.isArray(raw.options)
    ? raw.options
    : Array.isArray(rawProps.options)
      ? rawProps.options
      : Array.isArray(rawProps.columns)
        ? rawProps.columns
        : []
  const options: DesignerOption[] = []
  rawOptions.forEach((item: any, index: number) => {
    if (!isPlainObject(item)) return
    const fallback = `option${index + 1}`
    options.push({
      label: toStringValue(item.label) || toStringValue(item.value) || fallback,
      value: normalizeOptionValue(item.value, fallback),
      disabled: item.disabled === true,
    })
  })

  const validateList = Array.isArray(raw.validate) ? raw.validate : []
  let required = false
  let requiredExtra: Record<string, any> | null = null
  let requiredMessage = ''
  let rangeExtra: Record<string, any> | null = null
  let min: number | null = null
  let max: number | null = null
  let patternExtra: Record<string, any> | null = null
  let pattern = ''
  let patternMessage = ''
  const extraValidate: Array<Record<string, any>> = []
  for (const item of validateList) {
    if (!isPlainObject(item)) continue
    if ((item.required === true || (item.mode === 'required' && item.required !== false)) && !required) {
      required = true
      const requiredRule: Record<string, any> = { required: true }
      if (typeof item.message === 'string' && item.message) requiredRule.message = item.message
      if (item.trigger !== undefined) requiredRule.trigger = cloneValue(item.trigger)
      if (typeof item.whitespace === 'boolean') requiredRule.whitespace = item.whitespace
      requiredExtra = requiredRule
      requiredMessage = typeof item.message === 'string' ? item.message : ''
      // 旧规则可能把 required 与 min/max/pattern 合并在同一条校验里，拆出其余约束避免规范化时丢失。
      const rest: Record<string, any> = {}
      for (const [key, value] of Object.entries(item)) {
        if (['required', 'message', 'trigger', 'mode', 'whitespace'].includes(key)) continue
        rest[key] = cloneValue(value)
      }
      if (Object.keys(rest).length) {
        if (typeof item.message === 'string' && item.message) rest.message = item.message
        if (item.trigger !== undefined) rest.trigger = cloneValue(item.trigger)
        extraValidate.push(rest)
      }
      continue
    }
    if (type === 'number' && !rangeExtra && ('min' in item || 'max' in item || 'len' in item)) {
      rangeExtra = cloneValue(item)
      min = toNumberOrNull(item.min)
      max = toNumberOrNull(item.max)
      continue
    }
    if (
      (type === 'input' || type === 'textarea') &&
      !patternExtra &&
      typeof item.pattern === 'string' &&
      item.pattern !== ''
    ) {
      patternExtra = cloneValue(item)
      pattern = item.pattern
      patternMessage = typeof item.message === 'string' ? item.message : ''
      continue
    }
    extraValidate.push(cloneValue(item))
  }

  const presetMap = isPlainObject(fieldPresets) ? fieldPresets : {}
  let preset: DesignerPreset = ''
  const rawPreset = presetMap[field]
  if (rawPreset === 'phone' || rawPreset === 'id_card' || rawPreset === 'email') {
    preset = rawPreset
  } else if (type === 'input' && rawProps.type === 'email') {
    preset = 'email'
  } else if (type === 'input' && rawProps.type === 'tel') {
    preset = 'phone'
  }

  const extraProps = cloneValue(rawProps)
  delete extraProps.placeholder
  if (type === 'input' || type === 'textarea') {
    delete extraProps.minlength
    delete extraProps.maxlength
    if (extraProps.type === 'email' || extraProps.type === 'tel' || extraProps.type === 'textarea') {
      delete extraProps.type
    }
  }
  if (type === 'number') delete extraProps.precision
  if (type === 'select' || type === 'radio' || type === 'checkbox') {
    delete extraProps.options
    delete extraProps.columns
  }
  if (type === 'radio' || type === 'checkbox') delete extraProps.direction
  if (type === 'switch') {
    delete extraProps.activeText
    delete extraProps.inactiveText
  }

  const extraRule = cloneValue(raw)
  const hasName = typeof raw.name === 'string' && raw.name !== ''
  for (const key of ['type', 'field', 'title', 'info', 'props', 'options', 'validate', 'style', 'name']) {
    delete extraRule[key]
  }

  return {
    uid: nextUid(),
    type,
    field,
    title,
    info,
    placeholder: toStringValue(rawProps.placeholder),
    required,
    requiredMessage,
    hasName,
    options,
    direction: rawProps.direction === 'vertical' ? 'vertical' : 'horizontal',
    minlength: toNumberOrNull(rawProps.minlength),
    maxlength: toNumberOrNull(rawProps.maxlength),
    min,
    max,
    precision: toNumberOrNull(rawProps.precision),
    pattern,
    patternMessage,
    width,
    activeText: toStringValue(rawProps.activeText) || '是',
    inactiveText: toStringValue(rawProps.inactiveText) || '否',
    preset,
    extraRule,
    extraProps,
    extraValidate,
    extraStyle: style,
    requiredExtra,
    rangeExtra,
    patternExtra,
  }
}

// ruleFromDesignerField 将可编辑字段还原为后端白名单兼容的规则对象。
export function ruleFromDesignerField(field: DesignerField): Record<string, any> {
  const type = field.type
  const fieldKey = field.field.trim()
  const raw: Record<string, any> = {
    ...cloneValue(field.extraRule || {}),
    type,
    field: fieldKey,
    title: field.title.trim(),
  }
  if (field.hasName && fieldKey) raw.name = fieldKey
  if (!raw.title) delete raw.title
  if (field.info.trim()) raw.info = field.info.trim()
  else delete raw.info

  const props = cloneValue(field.extraProps || {})
  if (field.placeholder.trim()) props.placeholder = field.placeholder.trim()
  else delete props.placeholder

  if (type === 'input' || type === 'textarea') {
    if (field.maxlength !== null) props.maxlength = field.maxlength
    else delete props.maxlength
    if (field.minlength !== null) props.minlength = field.minlength
    else delete props.minlength
    if (field.preset === 'phone') props.type = 'tel'
    else if (field.preset === 'email') props.type = 'email'
    else if (props.type === 'tel' || props.type === 'email') delete props.type
  } else if (type === 'number') {
    if (field.precision !== null) props.precision = field.precision
    else delete props.precision
  } else if (type === 'radio' || type === 'checkbox') {
    if (field.direction === 'vertical') props.direction = 'vertical'
    else delete props.direction
  } else if (type === 'switch') {
    if (field.activeText.trim()) props.activeText = field.activeText.trim()
    else delete props.activeText
    if (field.inactiveText.trim()) props.inactiveText = field.inactiveText.trim()
    else delete props.inactiveText
  }
  if (Object.keys(props).length) raw.props = props
  else delete raw.props

  if (type === 'select' || type === 'radio' || type === 'checkbox') {
    raw.options = field.options.map((option, index) => {
      const outOption: Record<string, any> = {
        label: option.label.trim() || toStringValue(option.value) || `选项 ${index + 1}`,
        value:
          option.value === '' || option.value === undefined || option.value === null
            ? `option${index + 1}`
            : option.value,
      }
      if (option.disabled) outOption.disabled = true
      return outOption
    })
  } else {
    delete raw.options
  }

  const validate: Array<Record<string, any>> = []
  if (field.required) {
    const requiredRule: Record<string, any> = { ...(field.requiredExtra || {}), required: true }
    if (field.requiredMessage.trim()) requiredRule.message = field.requiredMessage.trim()
    else delete requiredRule.message
    validate.push(requiredRule)
  }
  if (type === 'number') {
    const hasRange = field.min !== null || field.max !== null
    if (hasRange || field.rangeExtra) {
      const rangeRule: Record<string, any> = { ...(field.rangeExtra || {}) }
      if (field.min !== null) rangeRule.min = field.min
      else delete rangeRule.min
      if (field.max !== null) rangeRule.max = field.max
      else delete rangeRule.max
      const hasOtherKeys = Object.keys(rangeRule).some((key) => !['min', 'max'].includes(key))
      if (hasRange || hasOtherKeys) validate.push(rangeRule)
    }
  }
  if ((type === 'input' || type === 'textarea') && field.pattern.trim()) {
    const patternRule: Record<string, any> = { ...(field.patternExtra || {}), pattern: field.pattern.trim() }
    if (field.patternMessage.trim()) patternRule.message = field.patternMessage.trim()
    else delete patternRule.message
    validate.push(patternRule)
  }
  for (const extra of field.extraValidate || []) {
    if (isPlainObject(extra)) validate.push(cloneValue(extra))
  }
  if (validate.length) raw.validate = validate
  else delete raw.validate

  const style = cloneValue(field.extraStyle || {})
  if (field.width.trim()) style.width = field.width.trim()
  if (Object.keys(style).length) raw.style = style
  else delete raw.style

  return raw
}

// buildFieldPresets 根据字段预设生成 settings.fieldPresets。
export function buildFieldPresets(fields: DesignerField[]): Record<string, string> {
  const presets: Record<string, string> = {}
  for (const field of fields) {
    const name = field.field.trim()
    if (!name || !FIELD_KEY_RE.test(name)) continue
    if (field.preset === 'phone' || field.preset === 'id_card' || field.preset === 'email') {
      presets[name] = field.preset
    }
  }
  return presets
}

// duplicateDesignerField 复制字段并生成新的 uid 与唯一字段标识。
export function duplicateDesignerField(field: DesignerField, existingFields: DesignerField[]): DesignerField {
  const copy = cloneValue(field)
  copy.uid = nextUid()
  const used = new Set(existingFields.map((item) => item.field).filter(Boolean))
  copy.field = uniqueFieldKey(field.field || 'field', used)
  copy.title = `${field.title || field.field} 副本`
  return copy
}

// validateDesignerFields 在保存前校验字段标识、选项与范围等基础约束。
export function validateDesignerFields(fields: DesignerField[]): string {
  const seenFields = new Set<string>()
  for (const field of fields) {
    const key = field.field.trim()
    const label = fieldDisplayLabel(field)
    const keyIssue = fieldKeyIssue(key, seenFields.has(key))
    if (keyIssue === 'empty') {
      return `字段「${label}」的字段标识不能为空`
    }
    if (keyIssue === 'format') {
      return `字段标识「${key}」不合法：需以字母开头，仅包含字母、数字、下划线，长度 1-64`
    }
    if (keyIssue === 'duplicate') {
      return `字段标识「${key}」重复，请修改为唯一标识`
    }
    seenFields.add(key)
    if (field.type === 'select' || field.type === 'radio' || field.type === 'checkbox') {
      if (!field.options.length) return `字段「${label}」至少需要一个选项`
      if (field.options.length > 200) return `字段「${label}」选项不能超过 200 个`
      const seenValues = new Set<string>()
      for (const option of field.options) {
        const valueKey = `${typeof option.value}:${String(option.value)}`
        if (seenValues.has(valueKey)) {
          return `字段「${label}」存在重复选项值，请修改后再保存`
        }
        seenValues.add(valueKey)
      }
    }
    if (field.min !== null && field.max !== null && field.min > field.max) {
      return `字段「${label}」最小值不能大于最大值`
    }
    if (field.minlength !== null && field.maxlength !== null && field.minlength > field.maxlength) {
      return `字段「${label}」最小长度不能大于最大长度`
    }
    if (
      (field.type === 'input' || field.type === 'textarea') &&
      field.pattern.trim() &&
      !isPatternValid(field.pattern)
    ) {
      return `字段「${label}」的正则表达式不合法`
    }
  }
  return ''
}
