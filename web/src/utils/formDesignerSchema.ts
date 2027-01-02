import type { FormSchema } from '@/types'
import {
  buildFieldPresets,
  ruleFromDesignerField,
  type DesignerField,
} from './formDesigner'
import {
  buildHiddenLocationRules,
  type HiddenLocationConfig,
} from './formDesignerHiddenLocation'
import { normalizeFormSchema } from './formSchema'
import { normalizeFormTheme } from './formThemes'

// DesignerDocumentState 是构建设置、快照与保存载荷所需的模板文档字段。
export interface DesignerDocumentState {
  name: string
  description: string
  statusEnabled: boolean
  submitText: string
  successMessage: string
  theme: string
  loadedSettings: Record<string, any>
}

// buildDesignerSettings 基于已加载设置重建可保存 settings，保留 geofence 等未知设置键。
export function buildDesignerSettings(
  fields: DesignerField[],
  doc: DesignerDocumentState,
): Record<string, any> {
  const settings: Record<string, any> = { ...(doc.loadedSettings || {}) }
  delete settings.submitText
  delete settings.successMessage
  delete settings.theme
  delete settings.fieldPresets
  if (doc.submitText.trim()) settings.submitText = doc.submitText.trim()
  if (doc.successMessage.trim()) settings.successMessage = doc.successMessage.trim()
  settings.theme = normalizeFormTheme(doc.theme)
  const presets = buildFieldPresets(fields)
  if (Object.keys(presets).length) settings.fieldPresets = presets
  return settings
}

// buildDesignerSnapshot 生成用于脏检查的稳定 JSON 快照，字段与顺序与历史实现保持一致。
export function buildDesignerSnapshot(
  fields: DesignerField[],
  doc: DesignerDocumentState,
  hiddenConfig: HiddenLocationConfig,
): string {
  return JSON.stringify({
    name: doc.name.trim(),
    description: doc.description.trim(),
    statusEnabled: doc.statusEnabled,
    submitText: doc.submitText.trim(),
    successMessage: doc.successMessage.trim(),
    theme: normalizeFormTheme(doc.theme),
    hiddenLocation: {
      enabled: hiddenConfig.enabled,
      field: hiddenConfig.field,
      title: hiddenConfig.title.trim(),
      info: hiddenConfig.info.trim(),
      precision: hiddenConfig.precision,
      allowManual: hiddenConfig.allowManual,
      extras: hiddenConfig.extras,
    },
    rules: fields.map((field) => ruleFromDesignerField(field)),
  })
}

// buildNormalizedDesignerSchema 规范化普通字段与设置，并在开启隐藏定位时追加隐藏定位规则。
export function buildNormalizedDesignerSchema(
  fields: DesignerField[],
  doc: DesignerDocumentState,
  hiddenConfig: HiddenLocationConfig,
): { schema: FormSchema; warnings: string[] } {
  const normalized = normalizeFormSchema(
    fields.map((field) => ruleFromDesignerField(field)),
    buildDesignerSettings(fields, doc),
    [],
  )
  if (hiddenConfig.enabled) {
    const visibleFields = new Set(
      normalized.schema.rules
        .map((rule) => rule.field)
        .filter((field): field is string => typeof field === 'string' && field !== ''),
    )
    normalized.schema.rules.push(...buildHiddenLocationRules(hiddenConfig, visibleFields))
  }
  return normalized
}

// buildTemplatePayload 组装新建或更新模板请求载荷，可选覆盖名称与版本说明。
export function buildTemplatePayload(
  doc: DesignerDocumentState,
  schema: FormSchema,
  options: { name?: string; changeNote?: string } = {},
): {
  name: string
  description: string
  schema: FormSchema
  status: number
  changeNote?: string
} {
  const payload: {
    name: string
    description: string
    schema: FormSchema
    status: number
    changeNote?: string
  } = {
    name: options.name !== undefined ? options.name : doc.name.trim(),
    description: doc.description.trim(),
    schema,
    status: doc.statusEnabled ? 1 : 0,
  }
  if (options.changeNote) payload.changeNote = options.changeNote
  return payload
}

// mergeSaveAsNote 将本地版本说明合并为“基于 vN 另存”格式并截断为 200 字符。
export function mergeSaveAsNote(localNote: string, sourceVersion: number): string {
  const note = localNote.trim()
  const suffix = `基于 v${sourceVersion} 另存`
  const merged = note.includes(suffix) ? note : note ? `${suffix}：${note}` : suffix
  return Array.from(merged).slice(0, 200).join('')
}
