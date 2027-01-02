<script setup lang="ts">
import { computed, getCurrentInstance, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import 'vant/lib/index.css'
import '@/styles/formThemes.css'
import MobileFormPreview from '@/components/MobileFormPreview.vue'
import { formApi } from '@/api/forms'
import type { FormSchema, FormSchemaRule, FormTemplate, FormTemplateConflictCurrent } from '@/types'
import { errorText, formatUnixTime } from '@/utils/format'
import { parseTemplateConflict, templateConflictMessage } from '@/utils/templateConflict'
import { normalizeFormSchema } from '@/utils/formSchema'
import { setUnsavedWork } from '@/utils/appUpdate'
import {
  FIELD_PALETTE,
  buildFieldPresets,
  createDesignerField,
  designerFieldFromRule,
  duplicateDesignerField,
  fieldDisplayLabel,
  fieldKeyValid,
  fieldPlaceholder,
  ruleFromDesignerField,
  validateDesignerFields,
  type DesignerField,
  type PaletteItem,
} from '@/utils/formDesigner'
import { FORM_THEMES, normalizeFormTheme, type FormThemeOption } from '@/utils/formThemes'
import { ensureMobileRenderer } from '@/utils/mobileRenderer'

ensureMobileRenderer(getCurrentInstance()?.appContext.app)

const route = useRoute()
const router = useRouter()

const loading = ref(false)
const saving = ref(false)
const ready = ref(false)
const loadError = ref('')
const error = ref('')
const warningText = ref('')
const dirty = ref(false)

const name = ref('')
const description = ref('')
const statusEnabled = ref(true)
const submitText = ref('')
const successMessage = ref('')
const theme = ref('blue')
const loadedSettings = ref<Record<string, any>>({})
const loadedTemplate = ref<FormTemplate | null>(null)
const changeNote = ref('')
// baseVersion 是编辑器持有的模板乐观锁版本号：加载/保存成功/另存成功后更新，冲突时保持不变。
const baseVersion = ref(1)

// 模板乐观锁冲突对话框状态。
const conflictOpen = ref(false)
const conflictCurrent = ref<FormTemplateConflictCurrent | null>(null)
const conflictActing = ref(false)
const conflictText = computed(() =>
  conflictCurrent.value ? templateConflictMessage(conflictCurrent.value) : '',
)

const fields = ref<DesignerField[]>([])
const selectedUid = ref('')
const phoneScreen = ref<HTMLElement | null>(null)

let savedRawSnapshot = ''

// 隐藏定位字段配置：作为表单级开关维护，默认关闭，保存时注入 hidden_location 规则。
const locationEnabled = ref(false)
const locationField = ref('location')
const locationTitle = ref('定位信息')
const locationInfo = ref('')
const locationPrecision = ref(6)
const locationAllowManual = ref(true)
const extraHiddenLocationRules = ref<FormSchemaRule[]>([])
const locationDialogOpen = ref(false)

const previewOpen = ref(false)
const previewSchema = ref<FormSchema | null>(null)
const previewName = ref('')
const previewDescription = ref('')

interface DragState {
  kind: 'palette' | 'field'
  key?: string
  uid?: string
}

const dragState = ref<DragState | null>(null)
const dropIndex = ref<number | null>(null)

const isEdit = computed(() => route.params.id !== undefined && route.params.id !== '')
const entityId = computed(() => {
  const id = Number(route.params.id)
  return Number.isFinite(id) && id > 0 ? id : 0
})
const pageTitle = computed(() => (isEdit.value ? '编辑表单模板' : '新建表单模板'))
const templateMeta = computed(() => {
  const tpl = loadedTemplate.value
  if (!tpl) return ''
  return `ID #${tpl.id} · 创建于 ${formatUnixTime(tpl.createdAt)} · 更新于 ${formatUnixTime(tpl.updatedAt)}`
})
const currentVersion = computed(() => loadedTemplate.value?.version ?? 1)

const selectedField = computed<DesignerField | null>(
  () => fields.value.find((field) => field.uid === selectedUid.value) || null,
)
const selectedIndex = computed(() =>
  fields.value.findIndex((field) => field.uid === selectedUid.value),
)
const currentTheme = computed<FormThemeOption>(
  () => FORM_THEMES.find((item) => item.id === theme.value) || FORM_THEMES[0],
)

const fieldKeyError = computed(() => {
  const field = selectedField.value
  if (!field) return ''
  const key = field.field.trim()
  if (!key) return '字段标识不能为空'
  if (!fieldKeyValid(key)) return '需以字母开头，仅包含字母、数字、下划线，长度 1-64'
  if (
    fields.value.some(
      (item) => item.uid !== field.uid && item.field.trim() === key,
    )
  ) {
    return '字段标识与其它字段重复'
  }
  return ''
})

const patternError = computed(() => {
  const field = selectedField.value
  if (!field || !field.pattern.trim()) return ''
  try {
    new RegExp(field.pattern)
    return ''
  } catch {
    return '正则表达式不合法，请检查语法'
  }
})

const effectiveLocationField = computed(() => {
  const used = new Set(fields.value.map((field) => field.field.trim()).filter(Boolean))
  return pickHiddenLocationField(used, locationField.value)
})

const PALETTE_ICONS: Record<string, string> = {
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

function themeSwatchStyle(item: FormThemeOption) {
  return {
    background: `linear-gradient(135deg, ${item.accent} 0 52%, ${item.background} 52% 100%)`,
  }
}

function paletteIcon(item: PaletteItem): string {
  return PALETTE_ICONS[item.key] || '＋'
}

function fieldTypeLabel(field: DesignerField): string {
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

function isOptionField(field: DesignerField | null): boolean {
  return !!field && (field.type === 'select' || field.type === 'radio' || field.type === 'checkbox')
}

function supportsPlaceholder(field: DesignerField | null): boolean {
  return !!field && ['input', 'textarea', 'number', 'select', 'datePicker', 'timePicker'].includes(field.type)
}

function rawSnapshot() {
  return JSON.stringify({
    name: name.value.trim(),
    description: description.value.trim(),
    statusEnabled: statusEnabled.value,
    submitText: submitText.value.trim(),
    successMessage: successMessage.value.trim(),
    theme: normalizeFormTheme(theme.value),
    hiddenLocation: {
      enabled: locationEnabled.value,
      field: locationField.value,
      title: locationTitle.value.trim(),
      info: locationInfo.value.trim(),
      precision: locationPrecision.value,
      allowManual: locationAllowManual.value,
      extras: extraHiddenLocationRules.value,
    },
    rules: fields.value.map((field) => ruleFromDesignerField(field)),
  })
}

function resetSavedSnapshot() {
  savedRawSnapshot = rawSnapshot()
  dirty.value = false
  setUnsavedWork('form-designer', false)
}

function refreshDirty() {
  if (!ready.value || loading.value || loadError.value) return
  const next = rawSnapshot() !== savedRawSnapshot
  if (dirty.value !== next) dirty.value = next
  setUnsavedWork('form-designer', next)
}

function buildSettings() {
  const settings: Record<string, any> = { ...(loadedSettings.value || {}) }
  delete settings.submitText
  delete settings.successMessage
  delete settings.theme
  delete settings.fieldPresets
  if (submitText.value.trim()) settings.submitText = submitText.value.trim()
  if (successMessage.value.trim()) settings.successMessage = successMessage.value.trim()
  settings.theme = normalizeFormTheme(theme.value)
  const presets = buildFieldPresets(fields.value)
  if (Object.keys(presets).length) settings.fieldPresets = presets
  return settings
}

function resetHiddenLocationConfig() {
  locationEnabled.value = false
  locationField.value = 'location'
  locationTitle.value = '定位信息'
  locationInfo.value = ''
  locationPrecision.value = 6
  locationAllowManual.value = true
  extraHiddenLocationRules.value = []
}

function applyHiddenLocationConfig(schema?: { rules?: FormSchemaRule[] } | null) {
  const rules = Array.isArray(schema?.rules) ? schema!.rules : []
  const hidden = rules.filter(
    (rule): rule is FormSchemaRule =>
      !!rule && typeof rule === 'object' && rule.type === 'hidden_location',
  )
  if (!hidden.length) {
    resetHiddenLocationConfig()
    return
  }
  const primary = hidden[0]
  const props =
    primary.props && typeof primary.props === 'object' && !Array.isArray(primary.props)
      ? primary.props
      : {}
  locationEnabled.value = true
  locationField.value =
    typeof primary.field === 'string' && /^[A-Za-z][A-Za-z0-9_]{0,63}$/.test(primary.field)
      ? primary.field
      : 'location'
  locationTitle.value =
    typeof primary.title === 'string' && primary.title.trim() ? primary.title : '定位信息'
  locationInfo.value = typeof primary.info === 'string' ? primary.info : ''
  locationPrecision.value =
    typeof props.precision === 'number' &&
    Number.isInteger(props.precision) &&
    props.precision >= 0 &&
    props.precision <= 10
      ? props.precision
      : 6
  locationAllowManual.value = props.allowManual !== false
  extraHiddenLocationRules.value = hidden.slice(1).map((rule) => JSON.parse(JSON.stringify(rule)))
}

function pickHiddenLocationField(usedFields: Set<string>, configuredValue: string): string {
  const configured = configuredValue.trim()
  let field = /^[A-Za-z][A-Za-z0-9_]{0,63}$/.test(configured) ? configured : 'location'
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

function buildHiddenLocationRules(visibleFields: Set<string>): FormSchemaRule[] {
  if (!locationEnabled.value) return []
  const field = pickHiddenLocationField(visibleFields, locationField.value)
  const title = locationTitle.value.trim() || '定位信息'
  const info = locationInfo.value.trim()
  const rawPrecision = Number(locationPrecision.value)
  const precision =
    typeof locationPrecision.value === 'number' && Number.isFinite(rawPrecision)
      ? Math.min(10, Math.max(0, Math.round(rawPrecision)))
      : 6
  const rule: FormSchemaRule = {
    type: 'hidden_location',
    field,
    title,
    props: { precision, allowManual: !!locationAllowManual.value },
  }
  if (info) rule.info = info
  const out: FormSchemaRule[] = [rule]
  for (const extra of extraHiddenLocationRules.value) {
    if (!extra || extra.type !== 'hidden_location' || typeof extra.field !== 'string') continue
    if (usedFields(visibleFields, out, extra.field)) continue
    out.push(JSON.parse(JSON.stringify(extra)) as FormSchemaRule)
  }
  return out
}

function usedFields(visibleFields: Set<string>, current: FormSchemaRule[], field: string): boolean {
  if (visibleFields.has(field)) return true
  return current.some((rule) => rule.field === field)
}

function buildNormalizedSchema() {
  const normalized = normalizeFormSchema(
    fields.value.map((field) => ruleFromDesignerField(field)),
    buildSettings(),
    [],
  )
  if (locationEnabled.value) {
    const visibleFields = new Set(
      normalized.schema.rules
        .map((rule) => rule.field)
        .filter((field): field is string => typeof field === 'string' && field !== ''),
    )
    normalized.schema.rules.push(...buildHiddenLocationRules(visibleFields))
  }
  return normalized
}

function setError(message: string) {
  error.value = message
  if (message) ElMessage.error(message)
}

function applyTemplateResult(tpl: FormTemplate, options: { preserveField?: string } = {}) {
  loadedTemplate.value = tpl
  baseVersion.value = tpl.version > 0 ? tpl.version : 1
  name.value = tpl.name
  description.value = tpl.description
  statusEnabled.value = tpl.status === 1
  const schema = tpl.schema || { version: 1, rules: [], settings: {} }
  loadedSettings.value = { ...(schema.settings || {}) }
  submitText.value =
    typeof loadedSettings.value.submitText === 'string' ? loadedSettings.value.submitText : ''
  successMessage.value =
    typeof loadedSettings.value.successMessage === 'string'
      ? loadedSettings.value.successMessage
      : ''
  theme.value = normalizeFormTheme(loadedSettings.value.theme)
  applyHiddenLocationConfig(schema)
  const presets =
    loadedSettings.value.fieldPresets &&
    typeof loadedSettings.value.fieldPresets === 'object' &&
    !Array.isArray(loadedSettings.value.fieldPresets)
      ? loadedSettings.value.fieldPresets
      : {}
  const nextFields: DesignerField[] = []
  for (const rule of Array.isArray(schema.rules) ? schema.rules : []) {
    if (!rule || rule.type === 'hidden_location') continue
    const field = designerFieldFromRule(rule, presets)
    if (field) nextFields.push(field)
  }
  fields.value = nextFields
  if (options.preserveField) {
    const matched = nextFields.find((field) => field.field === options.preserveField)
    selectedUid.value = matched ? matched.uid : ''
  } else {
    selectedUid.value = ''
  }
  resetDrag()
}

async function loadTemplate() {
  error.value = ''
  warningText.value = ''
  loadError.value = ''
  changeNote.value = ''
  conflictOpen.value = false
  conflictCurrent.value = null
  ready.value = false
  loading.value = true
  resetDrag()
  previewOpen.value = false
  locationDialogOpen.value = false
  try {
    if (!isEdit.value) {
      loadedTemplate.value = null
      baseVersion.value = 1
      name.value = ''
      description.value = ''
      statusEnabled.value = true
      submitText.value = ''
      successMessage.value = ''
      theme.value = 'blue'
      loadedSettings.value = {}
      fields.value = []
      selectedUid.value = ''
      resetHiddenLocationConfig()
      ready.value = true
      resetSavedSnapshot()
      return
    }
    if (!entityId.value) {
      loadError.value = '模板 ID 不合法'
      return
    }
    const res = await formApi.getTemplate(entityId.value)
    applyTemplateResult(res.template)
    ready.value = true
    resetSavedSnapshot()
  } catch (e) {
    loadError.value = errorText(e, '加载表单模板失败')
    ElMessage.error(loadError.value)
  } finally {
    loading.value = false
  }
}

function scrollFieldIntoView(uid: string) {
  nextTick(() => {
    const el = phoneScreen.value?.querySelector(`[data-uid="${uid}"]`) as HTMLElement | null
    el?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  })
}

function addField(item: PaletteItem, index?: number) {
  if (item.special === 'hidden_location') {
    openLocationDialog()
    return
  }
  const field = createDesignerField(item, fields.value)
  const insertAt =
    index === undefined || index < 0 || index > fields.value.length ? fields.value.length : index
  fields.value.splice(insertAt, 0, field)
  selectedUid.value = field.uid
  resetDrag()
  scrollFieldIntoView(field.uid)
}

function onPaletteClick(item: PaletteItem) {
  if (item.special === 'hidden_location') {
    openLocationDialog()
    return
  }
  addField(item)
}

function selectField(uid: string) {
  selectedUid.value = uid
}

function deselect() {
  selectedUid.value = ''
}

function selectRelative(delta: number) {
  if (!fields.value.length) return
  let index = selectedIndex.value
  if (index < 0) index = delta > 0 ? 0 : fields.value.length - 1
  else index = Math.max(0, Math.min(fields.value.length - 1, index + delta))
  const target = fields.value[index]
  if (target) {
    selectedUid.value = target.uid
    scrollFieldIntoView(target.uid)
  }
}

function moveFieldByIndex(uid: string, delta: number) {
  const index = fields.value.findIndex((field) => field.uid === uid)
  if (index < 0) return
  const target = index + delta
  if (target < 0 || target >= fields.value.length) return
  const [item] = fields.value.splice(index, 1)
  fields.value.splice(target, 0, item)
  selectedUid.value = item.uid
  scrollFieldIntoView(item.uid)
}

function moveSelected(delta: number) {
  if (!selectedUid.value) return
  moveFieldByIndex(selectedUid.value, delta)
}

function moveFieldByUid(uid: string, insertIndex: number) {
  const from = fields.value.findIndex((field) => field.uid === uid)
  if (from < 0) return
  let target = Math.max(0, Math.min(fields.value.length, insertIndex))
  if (target > from) target -= 1
  if (target === from) return
  const [item] = fields.value.splice(from, 1)
  target = Math.max(0, Math.min(fields.value.length, target))
  fields.value.splice(target, 0, item)
  selectedUid.value = item.uid
  scrollFieldIntoView(item.uid)
}

function duplicateSelected() {
  const field = selectedField.value
  if (!field) return
  const index = selectedIndex.value
  if (index < 0) return
  const copy = duplicateDesignerField(field, fields.value)
  fields.value.splice(index + 1, 0, copy)
  selectedUid.value = copy.uid
  scrollFieldIntoView(copy.uid)
}

function removeField(uid: string) {
  const index = fields.value.findIndex((field) => field.uid === uid)
  if (index < 0) return
  fields.value.splice(index, 1)
  if (selectedUid.value === uid) {
    const next = fields.value[index] || fields.value[index - 1]
    selectedUid.value = next ? next.uid : ''
  }
}

function removeSelected() {
  if (!selectedUid.value) return
  removeField(selectedUid.value)
}

function addOption() {
  const field = selectedField.value
  if (!field) return
  if (field.options.length >= 200) {
    ElMessage.warning('每个字段最多配置 200 个选项')
    return
  }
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
}

function removeOption(index: number) {
  const field = selectedField.value
  if (!field) return
  field.options.splice(index, 1)
}

function resetDrag() {
  dragState.value = null
  dropIndex.value = null
}

function onPaletteDragStart(event: DragEvent, item: PaletteItem) {
  dragState.value = { kind: 'palette', key: item.key }
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'copy'
    event.dataTransfer.setData('text/plain', `palette:${item.key}`)
  }
}

function onFieldDragStart(event: DragEvent, field: DesignerField) {
  // 拖拽开始时不改变选中态，避免工具栏插入导致布局跳动而中断拖拽。
  dragState.value = { kind: 'field', uid: field.uid }
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', `field:${field.uid}`)
  }
}

function setDropIndex(index: number) {
  if (!dragState.value) return
  dropIndex.value = index
}

function onShellDragOver(event: DragEvent) {
  if (!dragState.value) return
  event.preventDefault()
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = dragState.value.kind === 'palette' ? 'copy' : 'move'
  }
  dropIndex.value = fields.value.length
}

function onFieldDragOver(event: DragEvent, index: number) {
  if (!dragState.value) return
  event.preventDefault()
  event.stopPropagation()
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = dragState.value.kind === 'palette' ? 'copy' : 'move'
  }
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  dropIndex.value = event.clientY < rect.top + rect.height / 2 ? index : index + 1
}

function onDropAt(index: number) {
  const state = dragState.value
  if (!state) return
  if (state.kind === 'palette') {
    const item = FIELD_PALETTE.find((entry) => entry.key === state.key)
    if (item) addField(item, index)
  } else if (state.uid) {
    moveFieldByUid(state.uid, index)
  }
  resetDrag()
}

function onSlotDrop(event: DragEvent, index: number) {
  event.preventDefault()
  event.stopPropagation()
  onDropAt(index)
}

function onFieldDrop(event: DragEvent, index: number) {
  event.preventDefault()
  event.stopPropagation()
  onDropAt(dropIndex.value === null ? index : dropIndex.value)
}

function onShellDrop(event: DragEvent) {
  event.preventDefault()
  onDropAt(dropIndex.value === null ? fields.value.length : dropIndex.value)
}

function openLocationDialog() {
  locationDialogOpen.value = true
}

function openPreview() {
  error.value = ''
  warningText.value = ''
  const fieldError = validateDesignerFields(fields.value)
  if (fieldError) {
    setError(fieldError)
    return
  }
  try {
    const normalized = buildNormalizedSchema()
    warningText.value = normalized.warnings.join('；')
    previewSchema.value = normalized.schema
    previewName.value = name.value.trim() || '未命名表单'
    previewDescription.value = description.value.trim()
    previewOpen.value = true
  } catch (e) {
    setError(errorText(e, '预览失败'))
  }
}

async function save() {
  if (saving.value || conflictActing.value) return
  error.value = ''
  warningText.value = ''
  if (!name.value.trim()) {
    setError('模板名称不能为空')
    return
  }
  const fieldError = validateDesignerFields(fields.value)
  if (fieldError) {
    setError(fieldError)
    return
  }
  let normalized
  try {
    normalized = buildNormalizedSchema()
  } catch (e) {
    setError(errorText(e, '表单规则校验失败'))
    return
  }
  warningText.value = normalized.warnings.join('；')
  saving.value = true
  try {
    const note = changeNote.value.trim()
    const payload = {
      name: name.value.trim(),
      description: description.value.trim(),
      schema: normalized.schema,
      status: statusEnabled.value ? 1 : 0,
      ...(note ? { changeNote: note } : {}),
    }
    if (isEdit.value) {
      if (!entityId.value) throw new Error('模板 ID 不合法')
      const preserveField = selectedField.value?.field
      const res = await formApi.updateTemplate(entityId.value, {
        ...payload,
        baseVersion: baseVersion.value,
      })
      applyTemplateResult(res.template, { preserveField })
      resetSavedSnapshot()
      changeNote.value = ''
      if (res.changed === false) {
        ElMessage.info('模板内容没有变化，未生成新版本')
      } else {
        ElMessage.success(`模板已保存为 v${res.template.version}`)
      }
    } else {
      const res = await formApi.createTemplate(payload)
      applyTemplateResult(res.template)
      resetSavedSnapshot()
      changeNote.value = ''
      ElMessage.success(`模板已创建为 v${res.template.version}`)
      await router.replace(`/forms/templates/${res.template.id}/design`)
    }
    if (normalized.warnings.length) ElMessage.warning('部分不受支持的校验规则已忽略')
  } catch (e) {
    const current = parseTemplateConflict(e)
    if (current) {
      // 409 冲突：保留本地草稿与旧 baseVersion，弹窗让用户选择加载最新、另存为新模板或取消。
      conflictCurrent.value = current
      conflictOpen.value = true
    } else {
      setError(errorText(e, '保存表单模板失败'))
    }
  } finally {
    saving.value = false
  }
}

// cancelConflict 关闭冲突对话框并继续编辑本地草稿，旧 baseVersion 保持不变。
function cancelConflict() {
  conflictOpen.value = false
}

// loadLatestVersion 二次确认后放弃本地修改，重新拉取服务端最新模板并重置编辑器状态。
async function loadLatestVersion() {
  if (conflictActing.value) return
  try {
    await ElMessageBox.confirm(
      '加载最新版本将放弃你当前未保存的本地修改，确定继续吗？',
      '放弃本地修改',
      { type: 'warning', confirmButtonText: '放弃并加载最新', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  conflictActing.value = true
  try {
    conflictOpen.value = false
    await loadTemplate()
    conflictCurrent.value = null
    ElMessage.success(`已加载最新版本 v${baseVersion.value}`)
  } finally {
    conflictActing.value = false
  }
}

// saveAsNewTemplate 将当前本地草稿另存为一个新模板，原模板保持他人的最新版本。
async function saveAsNewTemplate() {
  if (conflictActing.value) return
  const sourceVersion = baseVersion.value
  const suggestion = `${name.value.trim() || '未命名模板'}-副本`
  let newName = ''
  try {
    const result = await ElMessageBox.prompt(
      '请输入新模板名称，将基于当前本地草稿创建一个新模板，原模板保持不变。',
      '另存为新模板',
      {
        confirmButtonText: '另存为',
        cancelButtonText: '取消',
        inputValue: suggestion,
        inputPlaceholder: '请输入模板名称',
        inputValidator: (value: string) => {
          const text = (value || '').trim()
          if (!text) return '模板名称不能为空'
          if (Array.from(text).length > 100) return '模板名称不能超过 100 字符'
          return true
        },
      },
    )
    newName = String(result.value || '').trim()
  } catch {
    return
  }
  if (!newName) return
  let normalized
  try {
    normalized = buildNormalizedSchema()
  } catch (e) {
    setError(errorText(e, '表单规则校验失败'))
    return
  }
  conflictActing.value = true
  try {
    const localNote = changeNote.value.trim()
    const suffix = `基于 v${sourceVersion} 另存`
    const mergedNote = localNote.includes(suffix)
      ? localNote
      : localNote
        ? `基于 v${sourceVersion} 另存：${localNote}`
        : suffix
    const note = Array.from(mergedNote).slice(0, 200).join('')
    const res = await formApi.createTemplate({
      name: newName,
      description: description.value.trim(),
      schema: normalized.schema,
      status: statusEnabled.value ? 1 : 0,
      changeNote: note,
    })
    conflictOpen.value = false
    conflictCurrent.value = null
    applyTemplateResult(res.template)
    resetSavedSnapshot()
    changeNote.value = ''
    if (normalized.warnings.length) ElMessage.warning('部分不受支持的校验规则已忽略')
    ElMessage.success(`已另存为新模板 v${res.template.version}`)
    if (entityId.value !== res.template.id) {
      await router.replace(`/forms/templates/${res.template.id}/design`)
    }
  } catch (e) {
    if (!parseTemplateConflict(e)) {
      setError(errorText(e, '另存为新模板失败'))
    }
  } finally {
    conflictActing.value = false
  }
}

function goBack() {
  router.push('/forms/templates')
}

function isEditingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable
}

function onKeydown(event: KeyboardEvent) {
  if (!ready.value || loadError.value) return
  if (isEditingTarget(event.target)) return
  if (previewOpen.value || locationDialogOpen.value || conflictOpen.value) return
  const field = selectedField.value
  const mod = event.ctrlKey || event.metaKey
  if (!field) {
    if (event.key === 'Escape') deselect()
    return
  }
  if (mod && event.key.toLowerCase() === 'd') {
    event.preventDefault()
    duplicateSelected()
    return
  }
  if (event.altKey && (event.key === 'ArrowUp' || event.key === 'ArrowLeft')) {
    event.preventDefault()
    moveSelected(-1)
    return
  }
  if (event.altKey && (event.key === 'ArrowDown' || event.key === 'ArrowRight')) {
    event.preventDefault()
    moveSelected(1)
    return
  }
  if (event.key === 'ArrowUp' || event.key === 'ArrowLeft') {
    event.preventDefault()
    selectRelative(-1)
    return
  }
  if (event.key === 'ArrowDown' || event.key === 'ArrowRight') {
    event.preventDefault()
    selectRelative(1)
    return
  }
  if (event.key === 'Delete') {
    event.preventDefault()
    removeSelected()
    return
  }
  if (event.key === 'Escape') {
    event.preventDefault()
    deselect()
  }
}

function onBeforeUnload(event: BeforeUnloadEvent) {
  if (!isDirtyNow()) return
  event.preventDefault()
  event.returnValue = ''
}

function isDirtyNow() {
  if (!ready.value || loading.value || loadError.value) return false
  return rawSnapshot() !== savedRawSnapshot
}

onBeforeRouteLeave(async () => {
  if (!isDirtyNow()) return true
  try {
    await ElMessageBox.confirm('当前模板有未保存的修改，确定离开吗？', '未保存的修改', {
      type: 'warning',
      confirmButtonText: '离开',
      cancelButtonText: '继续编辑',
    })
    return true
  } catch {
    return false
  }
})

watch(
  () => route.params.id,
  () => {
    loadTemplate()
  },
)

watch(
  [
    name,
    description,
    statusEnabled,
    submitText,
    successMessage,
    theme,
    locationEnabled,
    locationField,
    locationTitle,
    locationInfo,
    locationPrecision,
    locationAllowManual,
    extraHiddenLocationRules,
    fields,
  ],
  refreshDirty,
  { deep: true },
)

onMounted(() => {
  window.addEventListener('beforeunload', onBeforeUnload)
  window.addEventListener('keydown', onKeydown)
  loadTemplate()
})

onBeforeUnmount(() => {
  setUnsavedWork('form-designer', false)
  window.removeEventListener('beforeunload', onBeforeUnload)
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div class="designer-page">
    <div class="designer-header card">
      <div class="designer-title-row">
        <div class="designer-title-left">
          <el-button text @click="goBack">
            <el-icon><ArrowLeft /></el-icon>
            返回列表
          </el-button>
          <el-divider direction="vertical" />
          <div class="designer-title-copy">
            <div class="designer-heading">{{ pageTitle }}</div>
            <div v-if="templateMeta" class="muted designer-meta">{{ templateMeta }}</div>
          </div>
          <el-tag v-if="ready" size="small" :type="dirty ? 'warning' : 'success'" effect="plain">
            {{ dirty ? '未保存' : '已保存' }}
          </el-tag>
          <el-tag v-if="ready" size="small" type="info" effect="plain" data-testid="template-version">
            当前 v{{ currentVersion }}
          </el-tag>
        </div>

        <div class="designer-actions">
          <div class="theme-picker">
            <span class="theme-picker-label">表单主题</span>
            <span class="theme-picker-dot" :style="themeSwatchStyle(currentTheme)"></span>
            <el-select
              v-model="theme"
              class="theme-select"
              placeholder="选择主题"
              :disabled="!ready || loading"
              data-testid="theme-select"
            >
              <el-option v-for="item in FORM_THEMES" :key="item.id" :label="item.name" :value="item.id">
                <div class="theme-option">
                  <span class="theme-option-dot" :style="themeSwatchStyle(item)"></span>
                  <span class="theme-option-name">{{ item.name }}</span>
                  <span class="theme-option-desc">{{ item.description }}</span>
                </div>
              </el-option>
            </el-select>
          </div>
          <el-button
            class="location-entry"
            :disabled="!ready || loading"
            data-testid="open-location-dialog"
            @click="openLocationDialog"
          >
            <el-icon><Location /></el-icon>
            隐藏定位
            <span class="location-entry-badge" :class="{ on: locationEnabled }">
              {{ locationEnabled ? '已启用' : '关闭' }}
            </span>
          </el-button>
          <el-button
            :disabled="!ready || loading || saving"
            data-testid="open-preview"
            @click="openPreview"
          >
            <el-icon><View /></el-icon>
            预览
          </el-button>
          <div class="version-note-field">
            <el-input
              v-model="changeNote"
              placeholder="本次修改说明（选填）"
              maxlength="200"
              clearable
              aria-label="版本说明"
              :disabled="!ready || loading || saving"
              data-testid="version-note"
            />
          </div>
          <el-button
            type="primary"
            :loading="saving"
            :disabled="!ready || loading || !!loadError"
            data-testid="save-template"
            @click="save"
          >
            <el-icon><Check /></el-icon>
            保存
          </el-button>
        </div>
      </div>

      <div v-if="!loadError" class="designer-form-row">
        <el-form label-position="top" class="designer-meta-form" @submit.prevent>
          <el-form-item label="模板名称" required>
            <el-input
              v-model="name"
              placeholder="请输入模板名称"
              maxlength="100"
              show-word-limit
              data-testid="template-name"
            />
          </el-form-item>
          <el-form-item label="模板描述">
            <el-input
              v-model="description"
              placeholder="请输入模板描述（可选）"
              maxlength="2000"
              show-word-limit
              data-testid="template-description"
            />
          </el-form-item>
        </el-form>
        <div class="designer-status">
          <div class="muted designer-status-label">模板状态</div>
          <el-switch v-model="statusEnabled" active-text="启用" inactive-text="停用" />
        </div>
      </div>

      <div v-if="error || warningText" class="designer-alerts">
        <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" />
        <el-alert v-if="warningText" :title="warningText" type="warning" show-icon :closable="false" />
      </div>
    </div>

    <div class="designer-workspace" :class="{ 'is-state': loadError || loading || !ready }">
      <div v-if="loadError" class="card designer-state-card">
        <el-alert :title="loadError" type="error" show-icon :closable="false" />
        <el-button style="margin-top: 12px" @click="loadTemplate">重新加载</el-button>
      </div>
      <div v-else-if="loading || !ready" class="card designer-state-card">
        <el-icon class="is-loading"><Loading /></el-icon>
        <span>正在加载表单设计器…</span>
      </div>

      <template v-else>
        <aside class="designer-panel palette-panel">
          <div class="panel-head">
            <div class="panel-head-main">
              <div class="panel-title">组件库</div>
              <div class="panel-sub">拖入手机壳指定位置，或点击添加到末尾</div>
            </div>
          </div>
          <div class="palette-list">
            <div
              v-for="item in FIELD_PALETTE"
              :key="item.key"
              class="palette-item"
              :class="{
                special: item.special === 'hidden_location',
                active: item.special === 'hidden_location' && locationEnabled,
              }"
              :draggable="true"
              :data-palette-key="item.key"
              :title="item.description"
              @dragstart="onPaletteDragStart($event, item)"
              @dragend="resetDrag"
              @click="onPaletteClick(item)"
            >
              <span class="palette-icon">{{ paletteIcon(item) }}</span>
              <span class="palette-text">
                <span class="palette-label">{{ item.label }}</span>
                <span class="palette-desc">{{ item.description }}</span>
              </span>
              <span v-if="item.special === 'hidden_location'" class="palette-badge">
                {{ locationEnabled ? '已启用' : '配置' }}
              </span>
            </div>
          </div>
          <div class="palette-foot">
            支持拖拽排序与点击添加；触屏可用字段工具栏按钮，键盘可用方向键与快捷键操作。
          </div>
        </aside>

        <section class="designer-panel stage-panel">
          <div class="phone-stage">
            <div
              class="phone-shell"
              :data-form-theme="theme"
              data-testid="phone-shell"
              @dragover="onShellDragOver"
              @drop="onShellDrop"
            >
              <div class="phone-device">
                <div class="phone-statusbar">
                  <span class="phone-time">9:41</span>
                  <span class="phone-status-icons">
                    <span class="phone-signal"><i v-for="n in 4" :key="n"></i></span>
                    <span class="phone-wifi"></span>
                    <span class="phone-battery"><i></i></span>
                  </span>
                </div>
                <div class="phone-appbar">
                  <span class="phone-appbar-back">‹</span>
                  <span class="phone-appbar-title">{{ name.trim() || '填写表单' }}</span>
                  <span class="phone-appbar-more">···</span>
                </div>
                <div ref="phoneScreen" class="phone-screen" @click.self="deselect">
                  <div class="phone-page" @click.self="deselect">
                    <div class="phone-form-header" @click.self="deselect">
                      <h1 class="phone-form-title">{{ name.trim() || '未命名表单' }}</h1>
                      <p v-if="description.trim()" class="phone-form-desc">{{ description.trim() }}</p>
                    </div>
                    <div class="phone-card" @click.self="deselect">
                      <div
                        v-if="locationEnabled"
                        class="phone-location-tip"
                        role="button"
                        tabindex="0"
                        @click.stop="openLocationDialog"
                        @keydown.enter.stop="openLocationDialog"
                      >
                        <span class="phone-location-icon">◎</span>
                        <div class="phone-location-copy">
                          <div class="phone-location-title">
                            {{ locationTitle.trim() || '定位信息' }}（隐藏字段）
                          </div>
                          <div class="phone-location-desc">
                            提交时采集定位，经纬度保留 {{ locationPrecision }} 位小数{{
                              locationAllowManual ? '，失败可手动填写' : ''
                            }}。点击配置
                          </div>
                        </div>
                      </div>

                      <div
                        v-if="!fields.length"
                        class="phone-empty"
                        :class="{ compact: locationEnabled }"
                        @dragover.prevent.stop="setDropIndex(0)"
                        @drop.prevent.stop="onSlotDrop($event, 0)"
                      >
                        <div class="phone-empty-icon">＋</div>
                        <div>从左侧拖入或点击组件添加字段</div>
                        <div class="phone-empty-sub">拖到手机壳内任意位置可调整顺序</div>
                      </div>

                      <div v-if="fields.length" class="phone-fields">
                        <template v-for="(field, index) in fields" :key="field.uid">
                          <div
                            class="drop-slot"
                            :class="{ active: dropIndex === index }"
                            @dragover.prevent.stop="setDropIndex(index)"
                            @drop.prevent.stop="onSlotDrop($event, index)"
                          ></div>
                          <div
                            class="phone-field"
                            :class="{
                              selected: field.uid === selectedUid,
                              'drag-source':
                                dragState?.kind === 'field' && dragState.uid === field.uid,
                            }"
                            :data-uid="field.uid"
                            :data-field-key="field.field"
                            :data-field-type="field.type"
                            draggable="true"
                            @dragstart="onFieldDragStart($event, field)"
                            @dragend="resetDrag"
                            @dragover.stop="onFieldDragOver($event, index)"
                            @drop.stop="onFieldDrop($event, index)"
                            @click.stop="selectField(field.uid)"
                          >
                            <div
                              v-if="field.uid === selectedUid"
                              class="phone-field-toolbar"
                              @click.stop
                            >
                              <span class="phone-field-toolbar-tag">已选中</span>
                              <button
                                type="button"
                                class="phone-field-btn"
                                :disabled="index === 0"
                                data-testid="field-move-up"
                                @click.stop="moveFieldByIndex(field.uid, -1)"
                              >
                                ↑ 上移
                              </button>
                              <button
                                type="button"
                                class="phone-field-btn"
                                :disabled="index === fields.length - 1"
                                data-testid="field-move-down"
                                @click.stop="moveFieldByIndex(field.uid, 1)"
                              >
                                ↓ 下移
                              </button>
                              <button
                                type="button"
                                class="phone-field-btn"
                                data-testid="field-duplicate"
                                @click.stop="duplicateSelected"
                              >
                                复制
                              </button>
                              <button
                                type="button"
                                class="phone-field-btn danger"
                                data-testid="field-delete"
                                @click.stop="removeSelected"
                              >
                                删除
                              </button>
                            </div>

                            <div class="phone-field-body">
                              <div class="phone-field-label-wrap">
                                <span v-if="field.required" class="phone-required">*</span>
                                <span class="phone-field-label">{{ fieldDisplayLabel(field) }}</span>
                              </div>
                              <div class="phone-field-control">
                                <template v-if="field.type === 'input'">
                                  <div class="phone-input-box">
                                    <span class="phone-placeholder">{{ fieldPlaceholder(field) }}</span>
                                  </div>
                                </template>
                                <template v-else-if="field.type === 'textarea'">
                                  <div class="phone-textarea-box">
                                    <span class="phone-placeholder">{{ fieldPlaceholder(field) }}</span>
                                  </div>
                                </template>
                                <template v-else-if="field.type === 'number'">
                                  <div class="phone-input-box">
                                    <span class="phone-placeholder">{{ fieldPlaceholder(field) }}</span>
                                  </div>
                                  <div
                                    v-if="field.min !== null || field.max !== null"
                                    class="phone-field-hint"
                                  >
                                    范围：{{ field.min ?? '不限' }} ~ {{ field.max ?? '不限' }}
                                  </div>
                                </template>
                                <template
                                  v-else-if="
                                    field.type === 'select' ||
                                    field.type === 'datePicker' ||
                                    field.type === 'timePicker'
                                  "
                                >
                                  <div class="phone-input-box phone-picker-box">
                                    <span class="phone-placeholder">{{ fieldPlaceholder(field) }}</span>
                                    <span class="phone-picker-arrow">
                                      {{ field.type === 'select' ? '⌄' : '▾' }}
                                    </span>
                                  </div>
                                </template>
                                <template v-else-if="field.type === 'radio' || field.type === 'checkbox'">
                                  <div
                                    class="phone-options"
                                    :class="{ vertical: field.direction === 'vertical' }"
                                  >
                                    <span
                                      v-for="(option, optionIndex) in field.options"
                                      :key="optionIndex"
                                      class="phone-option"
                                      :class="{
                                        checked: optionIndex === 0,
                                        disabled: option.disabled,
                                      }"
                                    >
                                      <span
                                        class="phone-option-mark"
                                        :class="field.type === 'checkbox' ? 'checkbox' : 'radio'"
                                      >
                                        {{ field.type === 'checkbox' && optionIndex === 0 ? '✓' : '' }}
                                      </span>
                                      <span class="phone-option-text">
                                        {{ option.label.trim() || '选项 ' + (optionIndex + 1) }}
                                      </span>
                                    </span>
                                    <span v-if="!field.options.length" class="phone-placeholder">
                                      暂无选项
                                    </span>
                                  </div>
                                </template>
                                <template v-else-if="field.type === 'switch'">
                                  <div class="phone-switch-row">
                                    <span class="phone-switch-text">
                                      {{ field.inactiveText.trim() || '否' }}
                                    </span>
                                    <span class="phone-switch on"><span class="phone-switch-node"></span></span>
                                    <span class="phone-switch-text active">
                                      {{ field.activeText.trim() || '是' }}
                                    </span>
                                  </div>
                                </template>
                              </div>
                            </div>
                            <div v-if="field.info.trim()" class="phone-field-info">
                              {{ field.info.trim() }}
                            </div>
                          </div>
                        </template>
                        <div
                          class="drop-slot end"
                          :class="{ active: dropIndex === fields.length }"
                          @dragover.prevent.stop="setDropIndex(fields.length)"
                          @drop.prevent.stop="onSlotDrop($event, fields.length)"
                        ></div>
                      </div>

                      <div
                        class="phone-submit"
                        :class="{ disabled: !fields.length && !locationEnabled }"
                        aria-hidden="true"
                      >
                        {{ submitText.trim() || '提交' }}
                      </div>
                      <div class="phone-footer-note">CobShortLink 表单</div>
                    </div>
                  </div>
                </div>
                <div class="phone-homebar"><span></span></div>
              </div>
            </div>
            <div class="phone-tip">拖动字段可调整顺序；触屏与键盘可用字段工具栏和快捷键操作</div>
          </div>
        </section>

        <aside class="designer-panel inspector-panel">
          <div class="panel-head">
            <div class="panel-head-main">
              <div class="panel-title">{{ selectedField ? '字段属性' : '表单设置' }}</div>
              <div class="panel-sub">
                {{
                  selectedField
                    ? `${fieldTypeLabel(selectedField)} · 字段 ${selectedField.field || '未命名'}`
                    : '点击手机壳中的字段可编辑属性'
                }}
              </div>
            </div>
            <el-button v-if="selectedField" size="small" text @click="deselect">表单设置</el-button>
          </div>

          <div v-if="!selectedField" class="inspector-body">
            <section class="inspector-section">
              <div class="section-title">提交设置</div>
              <el-form label-position="top" class="inspector-form" @submit.prevent>
                <el-form-item label="提交按钮文案">
                  <el-input v-model="submitText" placeholder="提交" maxlength="100" show-word-limit />
                </el-form-item>
                <el-form-item label="提交成功提示">
                  <el-input
                    v-model="successMessage"
                    type="textarea"
                    :rows="2"
                    placeholder="提交成功"
                    maxlength="500"
                    show-word-limit
                  />
                </el-form-item>
              </el-form>
            </section>

            <section class="inspector-section">
              <div class="section-title">表单主题</div>
              <div class="theme-summary">
                <span class="theme-summary-dot" :style="themeSwatchStyle(currentTheme)"></span>
                <div class="theme-summary-copy">
                  <div class="theme-summary-name">{{ currentTheme.name }}</div>
                  <div class="theme-summary-desc">{{ currentTheme.description }}</div>
                </div>
              </div>
              <div class="theme-chips">
                <button
                  v-for="item in FORM_THEMES"
                  :key="item.id"
                  type="button"
                  class="theme-chip"
                  :class="{ active: theme === item.id }"
                  @click="theme = item.id"
                >
                  <span class="theme-chip-dot" :style="themeSwatchStyle(item)"></span>
                  {{ item.name }}
                </button>
              </div>
              <p class="inspector-tip">顶部主题下拉可快速切换，主题将保存到 settings.theme 并同步到公开填表页。</p>
            </section>

            <section class="inspector-section">
              <div class="section-title">隐藏定位字段</div>
              <div class="location-summary" :class="{ enabled: locationEnabled }">
                <div class="location-summary-row">
                  <span>状态</span>
                  <el-tag
                    size="small"
                    :type="locationEnabled ? 'success' : 'info'"
                    effect="plain"
                  >
                    {{ locationEnabled ? '已启用' : '未启用' }}
                  </el-tag>
                </div>
                <template v-if="locationEnabled">
                  <div class="location-summary-row">
                    <span>字段标题</span>
                    <strong>{{ locationTitle.trim() || '定位信息' }}</strong>
                  </div>
                  <div class="location-summary-row">
                    <span>字段标识</span>
                    <code class="mono">{{ effectiveLocationField }}</code>
                  </div>
                  <div class="location-summary-row">
                    <span>小数位</span>
                    <span>{{ locationPrecision }} 位</span>
                  </div>
                  <div class="location-summary-row">
                    <span>手动填写</span>
                    <span>{{ locationAllowManual ? '允许' : '不允许' }}</span>
                  </div>
                </template>
                <p class="location-summary-desc">
                  默认关闭，开启后公开填表页会在提交时尝试采集定位；字段不在表单中显示，定位失败不阻塞提交。
                </p>
                <el-button size="small" @click="openLocationDialog">
                  {{ locationEnabled ? '编辑配置' : '开启并配置' }}
                </el-button>
              </div>
            </section>

            <section class="inspector-section">
              <div class="section-title">快捷键与操作</div>
              <ul class="shortcut-list">
                <li><kbd>↑</kbd>/<kbd>↓</kbd> 切换选中字段</li>
                <li><kbd>Alt</kbd>+<kbd>↑</kbd>/<kbd>↓</kbd> 调整字段顺序</li>
                <li><kbd>Ctrl/⌘</kbd>+<kbd>D</kbd> 复制选中字段</li>
                <li><kbd>Delete</kbd> 删除选中字段</li>
                <li><kbd>Esc</kbd> 取消选中</li>
              </ul>
              <p class="inspector-tip">
                左侧组件可拖入手机壳指定位置，也可点击添加到末尾；触屏可用字段工具栏按钮排序、复制和删除。
              </p>
            </section>
          </div>

          <div v-else class="inspector-body">
            <el-form label-position="top" class="inspector-form" @submit.prevent>
              <section class="inspector-section">
                <div class="section-title">基础信息</div>
                <el-form-item label="标签名称">
                  <el-input
                    v-model="selectedField.title"
                    maxlength="200"
                    show-word-limit
                    placeholder="字段标签"
                    data-testid="prop-title"
                  />
                </el-form-item>
                <el-form-item label="字段标识（field/name）" :error="fieldKeyError">
                  <el-input
                    v-model="selectedField.field"
                    maxlength="64"
                    placeholder="字母开头，仅字母数字下划线"
                    class="mono-input"
                    data-testid="prop-field"
                  />
                </el-form-item>
                <el-form-item label="字段说明（可选）">
                  <el-input
                    v-model="selectedField.info"
                    maxlength="500"
                    placeholder="显示在字段下方的辅助说明"
                  />
                </el-form-item>
                <el-form-item v-if="supportsPlaceholder(selectedField)" label="占位提示">
                  <el-input
                    v-model="selectedField.placeholder"
                    maxlength="200"
                    :placeholder="fieldPlaceholder(selectedField)"
                  />
                </el-form-item>
              </section>

              <section class="inspector-section">
                <div class="section-title">校验规则</div>
                <el-form-item>
                  <div class="switch-row">
                    <span>必填字段</span>
                    <el-switch v-model="selectedField.required" data-testid="prop-required" />
                  </div>
                </el-form-item>
                <el-form-item v-if="selectedField.required" label="必填提示文案（可选）">
                  <el-input
                    v-model="selectedField.requiredMessage"
                    maxlength="200"
                    :placeholder="`${fieldDisplayLabel(selectedField)}为必填项`"
                  />
                </el-form-item>
                <el-form-item v-if="selectedField.type === 'input'" label="预设校验">
                  <el-select v-model="selectedField.preset" style="width: 100%">
                    <el-option label="无" value="" />
                    <el-option label="手机号（11 位中国大陆手机）" value="phone" />
                    <el-option label="身份证号（18 位校验码）" value="id_card" />
                    <el-option label="邮箱格式" value="email" />
                  </el-select>
                </el-form-item>
                <div
                  v-if="selectedField.type === 'input' || selectedField.type === 'textarea'"
                  class="form-grid-2"
                >
                  <el-form-item label="最小长度">
                    <el-input-number
                      v-model="selectedField.minlength"
                      :min="0"
                      :max="5000"
                      :step="1"
                      :precision="0"
                      controls-position="right"
                      placeholder="不限"
                      style="width: 100%"
                    />
                  </el-form-item>
                  <el-form-item label="最大长度">
                    <el-input-number
                      v-model="selectedField.maxlength"
                      :min="0"
                      :max="5000"
                      :step="1"
                      :precision="0"
                      controls-position="right"
                      placeholder="不限"
                      style="width: 100%"
                    />
                  </el-form-item>
                </div>
                <template v-if="selectedField.type === 'number'">
                  <div class="form-grid-2">
                    <el-form-item label="最小值">
                      <el-input-number
                        v-model="selectedField.min"
                        :step="1"
                        controls-position="right"
                        placeholder="不限"
                        style="width: 100%"
                      />
                    </el-form-item>
                    <el-form-item label="最大值">
                      <el-input-number
                        v-model="selectedField.max"
                        :step="1"
                        controls-position="right"
                        placeholder="不限"
                        style="width: 100%"
                      />
                    </el-form-item>
                  </div>
                  <el-form-item label="小数位数（0-10）">
                    <el-input-number
                      v-model="selectedField.precision"
                      :min="0"
                      :max="10"
                      :step="1"
                      :precision="0"
                      controls-position="right"
                      placeholder="不限"
                      style="width: 100%"
                    />
                  </el-form-item>
                </template>
                <template
                  v-if="selectedField.type === 'input' || selectedField.type === 'textarea'"
                >
                  <el-form-item label="正则校验（可选）" :error="patternError">
                    <el-input
                      v-model="selectedField.pattern"
                      placeholder="例如 ^[A-Za-z0-9]+$"
                      class="mono-input"
                    />
                  </el-form-item>
                  <el-form-item v-if="selectedField.pattern.trim()" label="正则校验失败提示（可选）">
                    <el-input
                      v-model="selectedField.patternMessage"
                      maxlength="200"
                      placeholder="格式不正确"
                    />
                  </el-form-item>
                </template>
              </section>

              <section v-if="isOptionField(selectedField)" class="inspector-section">
                <div class="section-head-row">
                  <div class="section-title">选项设置</div>
                  <el-button size="small" data-testid="add-option" @click="addOption">
                    ＋ 添加选项
                  </el-button>
                </div>
                <div
                  v-if="selectedField.type === 'radio' || selectedField.type === 'checkbox'"
                  class="direction-row"
                >
                  <span>排列方向</span>
                  <el-radio-group v-model="selectedField.direction" size="small">
                    <el-radio-button value="horizontal">横向</el-radio-button>
                    <el-radio-button value="vertical">纵向</el-radio-button>
                  </el-radio-group>
                </div>
                <div class="option-editor-list">
                  <div
                    v-for="(option, optionIndex) in selectedField.options"
                    :key="optionIndex"
                    class="option-editor-row"
                  >
                    <span class="option-index">{{ optionIndex + 1 }}</span>
                    <el-input
                      v-model="option.label"
                      placeholder="选项标签"
                      maxlength="200"
                      data-testid="option-label"
                    />
                    <el-input
                      v-model="option.value"
                      placeholder="选项值"
                      maxlength="100"
                      data-testid="option-value"
                    />
                    <el-checkbox v-model="option.disabled" title="禁用该选项">禁用</el-checkbox>
                    <el-button text type="danger" size="small" @click="removeOption(optionIndex)">
                      删除
                    </el-button>
                  </div>
                </div>
                <div v-if="!selectedField.options.length" class="empty-options">
                  至少添加一个选项，否则无法保存。
                </div>
              </section>

              <section v-if="selectedField.type === 'switch'" class="inspector-section">
                <div class="section-title">开关文案</div>
                <div class="form-grid-2">
                  <el-form-item label="开启文案">
                    <el-input v-model="selectedField.activeText" maxlength="20" placeholder="是" />
                  </el-form-item>
                  <el-form-item label="关闭文案">
                    <el-input v-model="selectedField.inactiveText" maxlength="20" placeholder="否" />
                  </el-form-item>
                </div>
              </section>

              <section class="inspector-section">
                <div class="section-title">布局与样式</div>
                <el-form-item label="字段宽度（可选）">
                  <el-input
                    v-model="selectedField.width"
                    maxlength="32"
                    placeholder="例如 50% 或 240px"
                  />
                </el-form-item>
              </section>
            </el-form>

            <div class="inspector-actions">
              <el-button size="small" :disabled="selectedIndex <= 0" @click="moveSelected(-1)">
                上移
              </el-button>
              <el-button
                size="small"
                :disabled="selectedIndex >= fields.length - 1"
                @click="moveSelected(1)"
              >
                下移
              </el-button>
              <el-button size="small" @click="duplicateSelected">复制</el-button>
              <el-button size="small" type="danger" plain @click="removeSelected">删除</el-button>
            </div>
          </div>
        </aside>
      </template>
    </div>

    <el-dialog
      v-model="locationDialogOpen"
      title="隐藏定位字段配置"
      width="min(560px, 94vw)"
      append-to-body
    >
      <div class="location-dialog">
        <div class="location-dialog-head">
          <div>
            <div class="location-dialog-title">启用隐藏定位字段（hidden_location）</div>
            <p class="muted location-dialog-desc">
              默认关闭，需明确开启。开启后公开填表页会尝试获取浏览器 WGS84 定位并记录经纬度；字段不在表单中显示，定位失败/拒绝/超时/不支持不会阻塞提交，仅记录降级状态。
            </p>
          </div>
          <el-switch
            v-model="locationEnabled"
            active-text="启用"
            inactive-text="关闭"
            data-testid="location-enabled"
          />
        </div>
        <el-form
          v-if="locationEnabled"
          label-position="top"
          class="location-dialog-form"
          @submit.prevent
        >
          <el-form-item label="字段标题">
            <el-input v-model="locationTitle" maxlength="200" placeholder="例如：定位信息" />
          </el-form-item>
          <el-form-item label="字段说明（可选）">
            <el-input
              v-model="locationInfo"
              type="textarea"
              :rows="2"
              maxlength="500"
              show-word-limit
              placeholder="例如：用于记录提交位置，定位失败不影响提交"
            />
          </el-form-item>
          <div class="form-grid-2">
            <el-form-item label="经纬度小数位（0-10）">
              <el-input-number
                v-model="locationPrecision"
                :min="0"
                :max="10"
                :step="1"
                :precision="0"
                controls-position="right"
                style="width: 100%"
              />
            </el-form-item>
            <el-form-item label="定位失败时允许手动填写">
              <el-switch v-model="locationAllowManual" active-text="允许" inactive-text="不允许" />
            </el-form-item>
          </div>
        </el-form>
        <div class="location-dialog-note">
          默认保留 6 位小数（0-10 可调，与后端校验和四舍五入一致）；坐标范围纬度 -90~90、经度 -180~180。关闭“允许手动填写”后，微信等定位失败场景只记录降级状态，仍可提交。字段标识默认使用
          <span class="mono">{{ effectiveLocationField }}</span
          >，如与普通字段冲突会自动避让。
        </div>
        <div v-if="locationEnabled && extraHiddenLocationRules.length" class="location-dialog-extra">
          另有 {{ extraHiddenLocationRules.length }} 个隐藏定位字段会按原配置保留。
        </div>
      </div>
      <template #footer>
        <el-button type="primary" @click="locationDialogOpen = false">完成</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="conflictOpen"
      title="模板版本冲突"
      width="min(560px, 94vw)"
      append-to-body
      :close-on-click-modal="false"
      class="template-conflict-dialog"
      data-testid="template-conflict-dialog"
    >
      <div class="conflict-dialog-body">
        <el-alert
          :title="conflictText"
          type="warning"
          show-icon
          :closable="false"
          data-testid="template-conflict-message"
        />
        <p class="muted conflict-dialog-tip">
          你的本地修改尚未丢失，仍保留在编辑器中。请选择如何处理：
        </p>
        <ul class="conflict-dialog-options">
          <li>
            <strong>加载最新版本：</strong>放弃本地修改并重新加载服务端最新内容（v{{
              conflictCurrent?.currentVersion ?? ''
            }}）。
          </li>
          <li>
            <strong>将我的修改另存为新模板：</strong>基于当前本地草稿创建新模板，原模板保持他人的最新版本。
          </li>
          <li><strong>取消：</strong>关闭弹窗继续编辑本地草稿，之后保存仍会提示冲突。</li>
        </ul>
      </div>
      <template #footer>
        <div class="conflict-dialog-footer">
          <el-button
            :disabled="conflictActing"
            data-testid="template-conflict-cancel"
            @click="cancelConflict"
          >
            取消
          </el-button>
          <el-button
            :loading="conflictActing"
            :disabled="saving"
            data-testid="template-conflict-save-as"
            @click="saveAsNewTemplate"
          >
            将我的修改另存为新模板
          </el-button>
          <el-button
            type="primary"
            :loading="conflictActing"
            :disabled="saving"
            data-testid="template-conflict-load-latest"
            @click="loadLatestVersion"
          >
            加载最新版本
          </el-button>
        </div>
      </template>
    </el-dialog>

    <el-dialog
      v-model="previewOpen"
      title="移动端预览"
      width="min(540px, 94vw)"
      top="4vh"
      destroy-on-close
      append-to-body
      class="designer-preview-dialog"
    >
      <div class="preview-frame">
        <div class="preview-frame-inner" :data-form-theme="theme">
          <MobileFormPreview
            v-if="previewSchema"
            :schema="previewSchema"
            :name="previewName"
            :description="previewDescription"
          />
        </div>
      </div>
      <template #footer>
        <div class="preview-footer">
          <span class="preview-footer-tip">
            预览使用与公开填表页相同的 Vant 渲染器，不会提交或修改真实数据。
          </span>
          <el-button @click="previewOpen = false">关闭</el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.designer-page {
  height: calc(100vh - 64px);
  min-height: 620px;
  padding: 14px 16px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  overflow: hidden;
}

.designer-header {
  flex-shrink: 0;
  padding: 12px 16px;
}

.designer-title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.designer-title-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  min-width: 0;
}

.designer-title-copy {
  min-width: 0;
}

.designer-heading {
  font-size: 16px;
  font-weight: 650;
}

.designer-meta {
  font-size: 12px;
  margin-top: 2px;
}

.designer-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  min-width: 0;
}

.version-note-field {
  width: 190px;
  flex: 0 1 190px;
  min-width: 0;
}

.theme-picker {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 2px 8px 2px 10px;
  border: 1px solid var(--hb-border);
  border-radius: 9px;
  background: #f8fafc;
  height: 32px;
}

.theme-picker-label {
  color: var(--hb-muted);
  font-size: 12px;
  white-space: nowrap;
}

.theme-picker-dot,
.theme-option-dot,
.theme-summary-dot,
.theme-chip-dot {
  display: inline-block;
  width: 14px;
  height: 14px;
  border-radius: 50%;
  border: 1px solid rgba(15, 23, 42, 0.15);
  flex-shrink: 0;
}

.theme-select {
  width: 108px;
}

.theme-select :deep(.el-select__wrapper) {
  box-shadow: none;
  background: transparent;
  padding-left: 0;
  min-height: 28px;
  font-weight: 600;
}

.theme-select :deep(.el-select__suffix) {
  color: var(--hb-text);
}

.theme-option {
  display: flex;
  align-items: center;
  gap: 8px;
}

.theme-option-name {
  font-weight: 600;
}

.theme-option-desc {
  color: var(--hb-muted);
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 210px;
}

.location-entry-badge {
  margin-left: 6px;
  padding: 0 6px;
  border-radius: 999px;
  background: #eef2f7;
  color: var(--hb-muted);
  font-size: 11px;
  line-height: 18px;
}

.location-entry-badge.on {
  background: #dcfce7;
  color: #15803d;
}

.designer-form-row {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  margin-top: 8px;
}

.designer-meta-form {
  display: flex;
  gap: 12px;
  flex: 1;
  min-width: 0;
}

.designer-meta-form :deep(.el-form-item) {
  margin-bottom: 0;
  flex: 1;
  min-width: 0;
}

.designer-status {
  padding-top: 2px;
  flex-shrink: 0;
}

.designer-status-label {
  font-size: 12px;
  margin-bottom: 10px;
}

.designer-alerts {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 10px;
}

.designer-workspace {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 224px minmax(0, 1fr) 336px;
  gap: 12px;
}

.designer-workspace.is-state {
  display: flex;
}

.designer-state-card {
  flex: 1;
  min-height: 320px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  color: var(--hb-muted);
}

.designer-panel {
  min-width: 0;
  min-height: 0;
  background: var(--hb-card);
  border: 1px solid var(--hb-border);
  border-radius: 12px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.panel-head {
  flex-shrink: 0;
  padding: 12px 14px 10px;
  border-bottom: 1px solid var(--hb-border);
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.panel-head > div:first-child,
.panel-head-main {
  flex: 1;
  min-width: 0;
}

.panel-title {
  font-size: 14px;
  font-weight: 650;
  white-space: nowrap;
}

.panel-sub {
  margin-top: 3px;
  color: var(--hb-muted);
  font-size: 12px;
  line-height: 1.5;
}

.palette-panel {
  overflow-y: auto;
}

.palette-list {
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.palette-item {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 8px 9px;
  border: 1px solid var(--hb-border);
  border-radius: 10px;
  background: #fff;
  cursor: grab;
  user-select: none;
  transition: border-color 0.15s ease, box-shadow 0.15s ease, background 0.15s ease;
}

.palette-item:hover {
  border-color: #93c5fd;
  background: #f8fbff;
  box-shadow: 0 2px 8px rgba(37, 99, 235, 0.08);
}

.palette-item:active {
  cursor: grabbing;
}

.palette-item.special {
  border-style: dashed;
}

.palette-item.active {
  border-color: #86efac;
  background: #f0fdf4;
}

.palette-icon {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  background: var(--hb-primary-soft);
  color: var(--hb-primary);
  font-size: 13px;
  font-weight: 700;
}

.palette-text {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.palette-label {
  font-size: 13px;
  font-weight: 600;
  color: var(--hb-text);
}

.palette-desc {
  font-size: 11px;
  color: var(--hb-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.palette-badge {
  flex-shrink: 0;
  padding: 0 6px;
  border-radius: 999px;
  background: #f1f5f9;
  color: var(--hb-muted);
  font-size: 10px;
  line-height: 18px;
}

.palette-item.active .palette-badge {
  background: #dcfce7;
  color: #15803d;
}

.palette-foot {
  margin-top: auto;
  padding: 10px 12px 14px;
  border-top: 1px dashed var(--hb-border);
  color: var(--hb-muted);
  font-size: 11px;
  line-height: 1.65;
}

.stage-panel {
  background: var(--hb-bg);
  border-color: transparent;
  overflow: hidden;
}

.phone-stage {
  flex: 1;
  min-height: 0;
  padding: 14px 12px 10px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  overflow: hidden;
}

.phone-shell {
  width: min(375px, 100%);
  height: 100%;
  min-height: 480px;
  max-height: 820px;
  flex: 1;
  padding: 10px;
  border-radius: 46px;
  background: linear-gradient(155deg, #1f2937 0%, #0f172a 55%, #020617 100%);
  box-shadow:
    0 26px 60px rgba(15, 23, 42, 0.28),
    inset 0 0 0 1px rgba(255, 255, 255, 0.08);
  display: flex;
  min-width: 0;
}

.phone-device {
  flex: 1;
  min-width: 0;
  min-height: 0;
  border-radius: 36px;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  background: var(--form-bg, #f6f8fb);
  color: var(--form-text, #1f2329);
  font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif;
}

.phone-statusbar {
  flex-shrink: 0;
  height: 28px;
  padding: 0 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--form-bg, #f6f8fb);
  color: var(--form-text, #1f2329);
  font-size: 11px;
  font-weight: 700;
}

.phone-status-icons {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.phone-signal {
  display: inline-flex;
  align-items: flex-end;
  gap: 1.5px;
  height: 9px;
}

.phone-signal i {
  display: block;
  width: 2px;
  border-radius: 1px;
  background: currentColor;
}

.phone-signal i:nth-child(1) {
  height: 3px;
}
.phone-signal i:nth-child(2) {
  height: 5px;
}
.phone-signal i:nth-child(3) {
  height: 7px;
}
.phone-signal i:nth-child(4) {
  height: 9px;
}

.phone-wifi {
  width: 9px;
  height: 9px;
  border-radius: 50% 50% 0 0;
  border: 2px solid currentColor;
  border-bottom: none;
}

.phone-battery {
  width: 18px;
  height: 9px;
  border: 1.5px solid currentColor;
  border-radius: 3px;
  padding: 1px;
  position: relative;
}

.phone-battery::after {
  content: '';
  position: absolute;
  right: -3px;
  top: 2px;
  width: 2px;
  height: 4px;
  border-radius: 0 1px 1px 0;
  background: currentColor;
}

.phone-battery i {
  display: block;
  width: 70%;
  height: 100%;
  border-radius: 1px;
  background: currentColor;
}

.phone-appbar {
  flex-shrink: 0;
  height: 42px;
  padding: 0 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--form-card, #fff);
  border-bottom: 1px solid var(--form-divider, #eef0f3);
  color: var(--form-text, #1f2329);
}

.phone-appbar-back,
.phone-appbar-more {
  width: 28px;
  font-size: 20px;
  line-height: 1;
  color: var(--form-muted, #646a73);
}

.phone-appbar-back {
  font-size: 24px;
}

.phone-appbar-more {
  text-align: right;
  letter-spacing: 1px;
}

.phone-appbar-title {
  flex: 1;
  min-width: 0;
  text-align: center;
  font-size: 14px;
  font-weight: 650;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.phone-screen {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  background: var(--form-bg-gradient, linear-gradient(180deg, #eef4ff 0, #f6f8fb 190px, #f6f8fb 100%));
  color: var(--form-text, #1f2329);
  scrollbar-width: thin;
}

.phone-page {
  min-height: 100%;
  padding: 12px 12px 18px;
}

.phone-form-header {
  padding: 2px 2px 10px;
}

.phone-form-title {
  margin: 0 0 5px;
  font-size: 19px;
  line-height: 1.35;
  font-weight: 700;
  word-break: break-word;
  color: var(--form-text, #1f2329);
}

.phone-form-desc {
  margin: 0;
  color: var(--form-muted, #646a73);
  font-size: 12px;
  line-height: 1.65;
  white-space: pre-wrap;
  word-break: break-word;
}

.phone-card {
  padding: 12px 12px 14px;
  border: 1px solid var(--form-card-border, rgba(15, 23, 42, 0.05));
  border-radius: 16px;
  background: var(--form-card, #fff);
  box-shadow: var(--form-shadow, 0 10px 30px rgba(15, 23, 42, 0.06));
}

.phone-location-tip {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  margin-bottom: 8px;
  padding: 9px 10px;
  border-radius: 10px;
  background: var(--form-tip-bg, #eff6ff);
  color: var(--form-tip-text, #1d4ed8);
  cursor: pointer;
  outline: none;
}

.phone-location-tip:hover,
.phone-location-tip:focus-visible {
  box-shadow: 0 0 0 2px var(--form-primary-soft, #eff6ff);
}

.phone-location-icon {
  flex-shrink: 0;
  font-size: 15px;
  line-height: 1.4;
}

.phone-location-copy {
  min-width: 0;
}

.phone-location-title {
  font-size: 12px;
  font-weight: 650;
  line-height: 1.5;
}

.phone-location-desc {
  margin-top: 2px;
  font-size: 11px;
  line-height: 1.55;
  opacity: 0.88;
  word-break: break-word;
}

.phone-empty {
  padding: 26px 10px 18px;
  text-align: center;
  color: var(--form-muted, #646a73);
  font-size: 12px;
  line-height: 1.7;
  border: 1px dashed var(--form-border, #e5e7eb);
  border-radius: 12px;
  background: var(--form-input-bg, #fbfcfe);
}

.phone-empty.compact {
  padding: 14px 8px 10px;
}

.phone-empty-icon {
  width: 38px;
  height: 38px;
  margin: 0 auto 8px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--form-primary-soft, #eff6ff);
  color: var(--form-primary, #2563eb);
  font-size: 20px;
  font-weight: 600;
}

.phone-empty-sub {
  margin-top: 3px;
  font-size: 11px;
  opacity: 0.85;
}

.phone-fields {
  display: flex;
  flex-direction: column;
}

.drop-slot {
  height: 8px;
  margin: 0 -4px;
  display: flex;
  align-items: center;
}

.drop-slot.end {
  height: 12px;
}

/* 高亮条使用绝对定位覆盖在间距中，避免拖拽悬停时改变布局高度导致落点抖动。 */
.drop-slot.active {
  position: relative;
}

.drop-slot.active::before {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  top: 50%;
  height: 3px;
  transform: translateY(-50%);
  border-radius: 999px;
  background: var(--form-primary, #2563eb);
  box-shadow: 0 0 0 3px var(--form-primary-soft, #eff6ff);
  pointer-events: none;
}

.phone-field {
  position: relative;
  padding: 10px 10px 11px;
  border: 1px solid var(--form-divider, #eef0f3);
  border-radius: 12px;
  background: var(--form-option-bg, #fff);
  cursor: pointer;
  transition: border-color 0.15s ease, box-shadow 0.15s ease, opacity 0.15s ease;
  min-width: 0;
}

.phone-field:hover {
  border-color: var(--form-primary, #2563eb);
}

.phone-field.selected {
  border-color: var(--form-primary, #2563eb);
  box-shadow: 0 0 0 2px var(--form-primary-soft, #eff6ff);
}

.phone-field.drag-source {
  opacity: 0.45;
}

.phone-field-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
  margin: -2px 0 8px;
  padding-bottom: 7px;
  border-bottom: 1px dashed var(--form-divider, #eef0f3);
  cursor: default;
}

.phone-field-toolbar-tag {
  margin-right: auto;
  color: var(--form-primary, #2563eb);
  font-size: 10px;
  font-weight: 700;
  white-space: nowrap;
}

.phone-field-btn {
  padding: 3px 7px;
  border: 1px solid var(--form-border, #e5e7eb);
  border-radius: 6px;
  background: var(--form-card, #fff);
  color: var(--form-text, #1f2329);
  font-size: 10px;
  line-height: 1.4;
  cursor: pointer;
  font-family: inherit;
}

.phone-field-btn:hover:not(:disabled) {
  border-color: var(--form-primary, #2563eb);
  color: var(--form-primary, #2563eb);
}

.phone-field-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.phone-field-btn.danger:hover:not(:disabled) {
  border-color: var(--form-danger, #dc2626);
  color: var(--form-danger, #dc2626);
}

.phone-field-body {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  min-width: 0;
}

.phone-field-label-wrap {
  flex: 0 0 36%;
  min-width: 0;
  padding-top: 5px;
  font-size: 12px;
  line-height: 1.45;
  color: var(--form-text, #1f2329);
  word-break: break-word;
}

.phone-required {
  margin-right: 2px;
  color: var(--form-danger, #dc2626);
  font-weight: 700;
}

.phone-field-label {
  font-weight: 600;
}

.phone-field-control {
  flex: 1;
  min-width: 0;
}

.phone-input-box,
.phone-textarea-box {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 30px;
  padding: 5px 8px;
  border: 1px solid var(--form-border, #e5e7eb);
  border-radius: 8px;
  background: var(--form-input-bg, #fbfcfe);
  font-size: 12px;
  line-height: 1.4;
}

.phone-textarea-box {
  min-height: 54px;
  align-items: flex-start;
  padding-top: 7px;
}

.phone-placeholder {
  flex: 1;
  min-width: 0;
  color: var(--form-placeholder, #a8abb2);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.phone-textarea-box .phone-placeholder {
  white-space: normal;
}

.phone-picker-box {
  justify-content: space-between;
}

.phone-picker-arrow {
  color: var(--form-muted, #646a73);
  font-size: 11px;
  flex-shrink: 0;
}

.phone-field-hint {
  margin-top: 3px;
  color: var(--form-muted, #646a73);
  font-size: 10px;
  line-height: 1.4;
}

.phone-field-info {
  margin-top: 5px;
  color: var(--form-muted, #646a73);
  font-size: 11px;
  line-height: 1.55;
  word-break: break-word;
}

.phone-options {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 10px;
  padding-top: 3px;
}

.phone-options.vertical {
  flex-direction: column;
  gap: 6px;
}

.phone-option {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
  color: var(--form-text, #1f2329);
  font-size: 12px;
  line-height: 1.45;
}

.phone-option.disabled {
  opacity: 0.55;
}

.phone-option-mark {
  width: 14px;
  height: 14px;
  border: 1.5px solid var(--form-border, #e5e7eb);
  background: var(--form-card, #fff);
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 10px;
  font-weight: 700;
  color: var(--form-on-primary, #fff);
}

.phone-option-mark.radio {
  border-radius: 50%;
}

.phone-option-mark.checkbox {
  border-radius: 3px;
}

.phone-option.checked .phone-option-mark {
  border-color: var(--form-primary, #2563eb);
  background: var(--form-primary, #2563eb);
}

.phone-option.checked .phone-option-mark.radio {
  box-shadow: inset 0 0 0 3px var(--form-card, #fff);
}

.phone-option.checked .phone-option-text {
  color: var(--form-primary, #2563eb);
  font-weight: 600;
}

.phone-option-text {
  overflow-wrap: anywhere;
}

.phone-switch-row {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding-top: 3px;
  font-size: 11px;
  color: var(--form-muted, #646a73);
}

.phone-switch-text.active {
  color: var(--form-primary, #2563eb);
  font-weight: 600;
}

.phone-switch {
  width: 34px;
  height: 20px;
  border-radius: 999px;
  background: var(--form-border, #e5e7eb);
  padding: 2px;
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
}

.phone-switch.on {
  background: var(--form-primary, #2563eb);
  justify-content: flex-end;
}

.phone-switch-node {
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: #fff;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.22);
}

.phone-submit {
  margin-top: 10px;
  min-height: 40px;
  border-radius: 999px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--form-primary, #2563eb);
  color: var(--form-on-primary, #fff);
  font-size: 14px;
  font-weight: 650;
  letter-spacing: 0.02em;
  cursor: default;
  padding: 0 16px;
}

.phone-submit.disabled {
  opacity: 0.55;
}

.phone-footer-note {
  margin-top: 10px;
  text-align: center;
  color: var(--form-muted, #646a73);
  font-size: 10px;
  letter-spacing: 0.04em;
  opacity: 0.85;
}

.phone-homebar {
  flex-shrink: 0;
  height: 20px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--form-bg, #f6f8fb);
}

.phone-homebar span {
  width: 108px;
  height: 4px;
  border-radius: 999px;
  background: var(--form-text, #1f2329);
  opacity: 0.35;
}

.phone-tip {
  flex-shrink: 0;
  color: var(--hb-muted);
  font-size: 11px;
  text-align: center;
  line-height: 1.5;
}

.inspector-panel {
  min-width: 0;
}

.inspector-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 12px 14px 16px;
}

.inspector-form :deep(.el-form-item) {
  margin-bottom: 14px;
}

.inspector-form :deep(.el-form-item__label) {
  margin-bottom: 4px;
  line-height: 1.4;
  font-size: 12px;
  color: var(--hb-muted);
}

.inspector-section {
  padding-bottom: 14px;
  margin-bottom: 14px;
  border-bottom: 1px solid var(--hb-border);
}

.inspector-section:last-child {
  border-bottom: none;
  margin-bottom: 0;
  padding-bottom: 0;
}

.section-title {
  margin-bottom: 10px;
  font-size: 13px;
  font-weight: 650;
  color: var(--hb-text);
}

.section-head-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
}

.section-head-row .section-title {
  margin-bottom: 0;
}

.switch-row {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  color: var(--hb-text);
}

.form-grid-2 {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 10px;
}

.mono-input :deep(input) {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12.5px;
}

.theme-summary {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px;
  border: 1px solid var(--hb-border);
  border-radius: 10px;
  background: #f8fafc;
}

.theme-summary-dot {
  width: 30px;
  height: 30px;
  border-radius: 50%;
}

.theme-summary-copy {
  min-width: 0;
}

.theme-summary-name {
  font-size: 13px;
  font-weight: 650;
}

.theme-summary-desc {
  margin-top: 2px;
  font-size: 11px;
  color: var(--hb-muted);
  line-height: 1.5;
}

.theme-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 10px;
}

.theme-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 8px;
  border: 1px solid var(--hb-border);
  border-radius: 999px;
  background: #fff;
  color: var(--hb-text);
  font-size: 12px;
  line-height: 1.4;
  cursor: pointer;
  font-family: inherit;
}

.theme-chip:hover {
  border-color: #93c5fd;
}

.theme-chip.active {
  border-color: var(--hb-primary);
  background: var(--hb-primary-soft);
  color: var(--hb-primary);
  font-weight: 600;
}

.theme-chip-dot {
  width: 11px;
  height: 11px;
  border-radius: 50%;
}

.inspector-tip {
  margin: 8px 0 0;
  color: var(--hb-muted);
  font-size: 11px;
  line-height: 1.65;
}

.location-summary {
  padding: 10px;
  border: 1px solid var(--hb-border);
  border-radius: 10px;
  background: #f8fafc;
}

.location-summary.enabled {
  border-color: #bbf7d0;
  background: #f0fdf4;
}

.location-summary-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 3px 0;
  font-size: 12px;
  color: var(--hb-muted);
  min-width: 0;
}

.location-summary-row strong,
.location-summary-row code {
  color: var(--hb-text);
  font-weight: 600;
  overflow-wrap: anywhere;
  text-align: right;
}

.location-summary-desc {
  margin: 7px 0 10px;
  color: var(--hb-muted);
  font-size: 11px;
  line-height: 1.6;
}

.shortcut-list {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
  color: var(--hb-muted);
}

kbd {
  display: inline-block;
  min-width: 20px;
  padding: 1px 5px;
  border: 1px solid var(--hb-border);
  border-bottom-width: 2px;
  border-radius: 5px;
  background: #f8fafc;
  color: var(--hb-text);
  font-size: 11px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  text-align: center;
}

.direction-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--hb-muted);
}

.option-editor-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.option-editor-row {
  display: grid;
  grid-template-columns: 18px minmax(0, 1.15fr) minmax(0, 1fr) auto auto;
  align-items: center;
  gap: 5px;
}

.option-index {
  color: var(--hb-muted);
  font-size: 11px;
  text-align: center;
}

.option-editor-row :deep(.el-checkbox__label) {
  font-size: 12px;
}

.option-editor-row :deep(.el-button) {
  padding-left: 4px;
  padding-right: 4px;
}

.empty-options {
  padding: 8px 10px;
  border: 1px dashed #fca5a5;
  border-radius: 8px;
  color: #b91c1c;
  background: #fef2f2;
  font-size: 12px;
}

.inspector-actions {
  position: sticky;
  bottom: -16px;
  margin: 12px -14px -16px;
  padding: 10px 14px;
  display: flex;
  gap: 8px;
  background: rgba(255, 255, 255, 0.96);
  border-top: 1px solid var(--hb-border);
}

.inspector-actions .el-button {
  flex: 1;
  margin-left: 0;
}

.location-dialog-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
}

.location-dialog-title {
  font-size: 14px;
  font-weight: 650;
}

.location-dialog-desc {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.65;
}

.location-dialog-form {
  margin-top: 12px;
}

.location-dialog-note,
.location-dialog-extra {
  margin-top: 6px;
  padding: 10px 12px;
  border-radius: 8px;
  background: #f8fafc;
  color: var(--hb-muted);
  font-size: 12px;
  line-height: 1.65;
}

.location-dialog-extra {
  background: #eff6ff;
  color: #1d4ed8;
}

.preview-frame {
  max-width: 430px;
  margin: 0 auto;
  padding: 8px;
  border-radius: 34px;
  background: linear-gradient(155deg, #1f2937 0%, #0f172a 55%, #020617 100%);
  box-shadow: 0 18px 45px rgba(15, 23, 42, 0.25);
}

.preview-frame-inner {
  max-height: 68vh;
  border-radius: 27px;
  overflow-y: auto;
  background: var(--form-bg, #f6f8fb);
}

.preview-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.preview-footer-tip {
  color: var(--hb-muted);
  font-size: 12px;
  text-align: left;
  line-height: 1.5;
}

@media (max-width: 1180px) {
  .designer-page {
    height: auto;
    min-height: calc(100vh - 64px);
    overflow: visible;
  }

  .designer-workspace {
    display: flex;
    flex-direction: column;
  }

  .palette-panel {
    overflow: visible;
  }

  .palette-list {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  }

  .palette-foot {
    margin-top: 0;
  }

  .stage-panel {
    min-height: 640px;
  }

  .phone-stage {
    min-height: 0;
  }

  .phone-shell {
    flex: none;
    height: min(700px, 78vh);
    min-height: 540px;
  }

  .inspector-body {
    overflow: visible;
  }

  .inspector-actions {
    position: static;
    bottom: auto;
    margin: 12px 0 0;
  }
}

@media (max-width: 760px) {
  .designer-page {
    padding: 10px;
  }

  .designer-header {
    padding: 10px 12px;
  }

  .designer-actions {
    width: 100%;
  }

  .theme-picker {
    flex: 1 1 100%;
    min-width: 0;
  }

  .theme-select {
    flex: 1;
    width: auto;
    min-width: 80px;
  }

  .phone-stage {
    padding: 10px 6px 8px;
  }

  .designer-form-row {
    flex-direction: column;
    gap: 10px;
  }

  .designer-meta-form {
    flex-direction: column;
    gap: 10px;
    width: 100%;
  }

  .designer-actions .el-button {
    margin-left: 0;
  }

  .version-note-field {
    flex: 1 1 100%;
    width: 100%;
  }

  .stage-panel {
    min-height: 580px;
  }

  .phone-shell {
    height: 620px;
    min-height: 500px;
    padding: 7px;
    border-radius: 38px;
  }

  .phone-device {
    border-radius: 31px;
  }

  .phone-page {
    padding: 10px 10px 16px;
  }

  .phone-card {
    padding: 10px 10px 12px;
  }

  .phone-field-body {
    flex-direction: column;
    gap: 5px;
  }

  .phone-field-label-wrap {
    flex: none;
    padding-top: 0;
  }

  .phone-field-control {
    width: 100%;
  }

  .option-editor-row {
    grid-template-columns: 16px minmax(0, 1fr) minmax(0, 1fr);
  }

  .option-editor-row :deep(.el-checkbox) {
    grid-column: 2;
  }

  .option-editor-row :deep(.el-button) {
    grid-column: 3;
    justify-self: end;
  }
}

.conflict-dialog-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.conflict-dialog-tip {
  margin: 0;
  font-size: 13px;
  line-height: 1.6;
}

.conflict-dialog-options {
  margin: 0;
  padding-left: 18px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--hb-text);
}

.conflict-dialog-footer {
  display: flex;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
