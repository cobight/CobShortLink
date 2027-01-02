import type { FormSchemaRule } from '@/types'
import { fieldKeyValid, type DesignerField } from './formDesigner'

// HiddenLocationConfig 是设计器隐藏定位字段的完整可编辑配置。
export interface HiddenLocationConfig {
  enabled: boolean
  field: string
  title: string
  info: string
  precision: number
  allowManual: boolean
  extras: FormSchemaRule[]
}

// DEFAULT_HIDDEN_LOCATION_FIELD 是隐藏定位字段的默认字段标识。
export const DEFAULT_HIDDEN_LOCATION_FIELD = 'location'
// DEFAULT_HIDDEN_LOCATION_TITLE 是隐藏定位字段的默认标题。
export const DEFAULT_HIDDEN_LOCATION_TITLE = '定位信息'
// DEFAULT_HIDDEN_LOCATION_PRECISION 是经纬度默认保留小数位。
export const DEFAULT_HIDDEN_LOCATION_PRECISION = 6

// defaultHiddenLocationConfig 返回全新的隐藏定位默认配置。
export function defaultHiddenLocationConfig(): HiddenLocationConfig {
  return {
    enabled: false,
    field: DEFAULT_HIDDEN_LOCATION_FIELD,
    title: DEFAULT_HIDDEN_LOCATION_TITLE,
    info: '',
    precision: DEFAULT_HIDDEN_LOCATION_PRECISION,
    allowManual: true,
    extras: [],
  }
}

function isPlainObject(value: any): value is Record<string, any> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

// parseHiddenLocationConfig 从模板 schema 解析隐藏定位配置及额外保留的隐藏定位规则。
export function parseHiddenLocationConfig(
  schema?: { rules?: FormSchemaRule[] } | null,
): HiddenLocationConfig {
  const rules = Array.isArray(schema?.rules) ? schema!.rules : []
  const hidden = rules.filter(
    (rule): rule is FormSchemaRule =>
      !!rule && typeof rule === 'object' && rule.type === 'hidden_location',
  )
  if (!hidden.length) return defaultHiddenLocationConfig()
  const primary = hidden[0]
  const props = isPlainObject(primary.props) ? primary.props : {}
  return {
    enabled: true,
    field:
      typeof primary.field === 'string' && fieldKeyValid(primary.field)
        ? primary.field
        : DEFAULT_HIDDEN_LOCATION_FIELD,
    title:
      typeof primary.title === 'string' && primary.title.trim()
        ? primary.title
        : DEFAULT_HIDDEN_LOCATION_TITLE,
    info: typeof primary.info === 'string' ? primary.info : '',
    precision:
      typeof props.precision === 'number' &&
      Number.isInteger(props.precision) &&
      props.precision >= 0 &&
      props.precision <= 10
        ? props.precision
        : DEFAULT_HIDDEN_LOCATION_PRECISION,
    allowManual: props.allowManual !== false,
    extras: hidden.slice(1).map((rule) => JSON.parse(JSON.stringify(rule)) as FormSchemaRule),
  }
}

// pickHiddenLocationField 选择不与普通字段冲突的隐藏定位字段标识。
export function pickHiddenLocationField(
  usedFields: Set<string>,
  configuredValue: string,
): string {
  const configured = configuredValue.trim()
  let field = fieldKeyValid(configured) ? configured : DEFAULT_HIDDEN_LOCATION_FIELD
  if (!usedFields.has(field)) return field
  if (!usedFields.has('location')) return 'location'
  field = 'location_geo'
  let index = 2
  while (usedFields.has(field)) {
    field = `location_geo_${index}`
    index += 1
  }
  return field
}

function usedFields(
  visibleFields: Set<string>,
  current: FormSchemaRule[],
  field: string,
): boolean {
  if (visibleFields.has(field)) return true
  return current.some((rule) => rule.field === field)
}

// buildHiddenLocationRules 根据隐藏定位配置生成需要注入 schema 的隐藏定位规则列表。
export function buildHiddenLocationRules(
  config: HiddenLocationConfig,
  visibleFields: Set<string>,
): FormSchemaRule[] {
  if (!config.enabled) return []
  const field = pickHiddenLocationField(visibleFields, config.field)
  const title = config.title.trim() || DEFAULT_HIDDEN_LOCATION_TITLE
  const info = config.info.trim()
  const rawPrecision = Number(config.precision)
  const precision =
    typeof config.precision === 'number' && Number.isFinite(rawPrecision)
      ? Math.min(10, Math.max(0, Math.round(rawPrecision)))
      : DEFAULT_HIDDEN_LOCATION_PRECISION
  const rule: FormSchemaRule = {
    type: 'hidden_location',
    field,
    title,
    props: { precision, allowManual: !!config.allowManual },
  }
  if (info) rule.info = info
  const out: FormSchemaRule[] = [rule]
  for (const extra of config.extras) {
    if (!extra || extra.type !== 'hidden_location' || typeof extra.field !== 'string') continue
    if (usedFields(visibleFields, out, extra.field)) continue
    out.push(JSON.parse(JSON.stringify(extra)) as FormSchemaRule)
  }
  return out
}

// effectiveHiddenLocationField 返回当前普通字段集合下隐藏定位字段的生效字段标识。
export function effectiveHiddenLocationField(
  fields: DesignerField[],
  configuredValue: string,
): string {
  const used = new Set(fields.map((field) => field.field.trim()).filter(Boolean))
  return pickHiddenLocationField(used, configuredValue)
}
