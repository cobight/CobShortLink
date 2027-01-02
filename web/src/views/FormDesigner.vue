<script setup lang="ts">
import { computed, getCurrentInstance, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import 'vant/lib/index.css'
import '@/styles/formThemes.css'
import PhoneFrame from '@/components/PhoneFrame.vue'
import FieldPalette from '@/components/form-designer/FieldPalette.vue'
import FieldPropertyPanel from '@/components/form-designer/FieldPropertyPanel.vue'
import HiddenLocationDialog from '@/components/form-designer/HiddenLocationDialog.vue'
import PreviewDialog from '@/components/form-designer/PreviewDialog.vue'
import TemplateSettingsPanel from '@/components/form-designer/TemplateSettingsPanel.vue'
import VersionConflictDialog from '@/components/form-designer/VersionConflictDialog.vue'
import { formApi } from '@/api/forms'
import type { FormSchema, FormSchemaRule, FormTemplate, FormTemplateConflictCurrent } from '@/types'
import { errorText, formatUnixTime } from '@/utils/format'
import { parseTemplateConflict, templateConflictMessage } from '@/utils/templateConflict'
import { setUnsavedWork } from '@/utils/appUpdate'
import {
  FIELD_PALETTE,
  createDesignerField,
  designerFieldFromRule,
  duplicateDesignerField,
  fieldDisplayLabel,
  fieldKeyError as computeFieldKeyError,
  fieldPlaceholder,
  fieldTypeLabel,
  patternError as computePatternError,
  validateDesignerFields,
  type DesignerField,
  type PaletteItem,
} from '@/utils/formDesigner'
import {
  defaultHiddenLocationConfig,
  effectiveHiddenLocationField,
  parseHiddenLocationConfig,
  type HiddenLocationConfig,
} from '@/utils/formDesignerHiddenLocation'
import {
  buildDesignerSettings,
  buildDesignerSnapshot,
  buildNormalizedDesignerSchema,
  buildTemplatePayload,
  mergeSaveAsNote,
  type DesignerDocumentState,
} from '@/utils/formDesignerSchema'
import {
  FORM_THEMES,
  getFormTheme,
  normalizeFormTheme,
  themeSwatchStyle,
  type FormThemeOption,
} from '@/utils/formThemes'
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
const currentTheme = computed<FormThemeOption>(() => getFormTheme(theme.value))

const fieldKeyError = computed(() => computeFieldKeyError(selectedField.value, fields.value))
const patternError = computed(() => computePatternError(selectedField.value))

const hiddenLocationConfig = computed<HiddenLocationConfig>(() => ({
  enabled: locationEnabled.value,
  field: locationField.value,
  title: locationTitle.value,
  info: locationInfo.value,
  precision: locationPrecision.value,
  allowManual: locationAllowManual.value,
  extras: extraHiddenLocationRules.value,
}))

const designerDocument = computed<DesignerDocumentState>(() => ({
  name: name.value,
  description: description.value,
  statusEnabled: statusEnabled.value,
  submitText: submitText.value,
  successMessage: successMessage.value,
  theme: theme.value,
  loadedSettings: loadedSettings.value,
}))

const effectiveLocationField = computed(() =>
  effectiveHiddenLocationField(fields.value, locationField.value),
)

function rawSnapshot() {
  return buildDesignerSnapshot(fields.value, designerDocument.value, hiddenLocationConfig.value)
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

function resetHiddenLocationConfig() {
  const config = defaultHiddenLocationConfig()
  locationEnabled.value = config.enabled
  locationField.value = config.field
  locationTitle.value = config.title
  locationInfo.value = config.info
  locationPrecision.value = config.precision
  locationAllowManual.value = config.allowManual
  extraHiddenLocationRules.value = config.extras
}

function applyHiddenLocationConfig(schema?: { rules?: FormSchemaRule[] } | null) {
  const config = parseHiddenLocationConfig(schema)
  locationEnabled.value = config.enabled
  locationField.value = config.field
  locationTitle.value = config.title
  locationInfo.value = config.info
  locationPrecision.value = config.precision
  locationAllowManual.value = config.allowManual
  extraHiddenLocationRules.value = config.extras
}

function buildNormalizedSchema() {
  return buildNormalizedDesignerSchema(
    fields.value,
    designerDocument.value,
    hiddenLocationConfig.value,
  )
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
    const payload = buildTemplatePayload(designerDocument.value, normalized.schema, {
      changeNote: note,
    })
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
    const note = mergeSaveAsNote(localNote, sourceVersion)
    const res = await formApi.createTemplate(
      buildTemplatePayload(designerDocument.value, normalized.schema, {
        name: newName,
        changeNote: note,
      }),
    )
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
        <FieldPalette
          :location-enabled="locationEnabled"
          @add="onPaletteClick"
          @drag-start="onPaletteDragStart"
          @drag-end="resetDrag"
        />

        <section class="designer-panel stage-panel">
          <div class="phone-stage">
            <div class="phone-stage-viewport">
              <div
                class="phone-shell phone-frame"
                :data-form-theme="theme"
                data-testid="phone-shell"
                @dragover="onShellDragOver"
                @drop="onShellDrop"
              >
                <div class="phone-device phone-frame-device">
                  <div class="phone-statusbar phone-frame-statusbar">
                    <span class="phone-time phone-frame-time">9:41</span>
                    <span class="phone-status-icons phone-frame-status-icons">
                      <span class="phone-signal phone-frame-signal"><i v-for="n in 4" :key="n"></i></span>
                      <span class="phone-wifi phone-frame-wifi"></span>
                      <span class="phone-battery phone-frame-battery"><i></i></span>
                    </span>
                  </div>
                  <div class="phone-appbar phone-frame-appbar">
                    <span class="phone-appbar-back phone-frame-appbar-back">‹</span>
                    <span class="phone-appbar-title phone-frame-appbar-title">
                      {{ name.trim() || '填写表单' }}
                    </span>
                    <span class="phone-appbar-more phone-frame-appbar-more">···</span>
                  </div>
                  <div
                    ref="phoneScreen"
                    class="phone-screen phone-frame-screen"
                    @click.self="deselect"
                  >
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
                  <div class="phone-homebar phone-frame-homebar"><span></span></div>
                </div>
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

          <TemplateSettingsPanel
            v-if="!selectedField"
            :submit-text="submitText"
            :success-message="successMessage"
            :theme="theme"
            :location-enabled="locationEnabled"
            :location-title="locationTitle"
            :effective-location-field="effectiveLocationField"
            :location-precision="locationPrecision"
            :location-allow-manual="locationAllowManual"
            @update:submit-text="submitText = $event"
            @update:success-message="successMessage = $event"
            @update:theme="theme = $event"
            @open-location="openLocationDialog"
          />

          <FieldPropertyPanel
            v-else
            :field="selectedField"
            :index="selectedIndex"
            :total="fields.length"
            :field-key-error="fieldKeyError"
            :pattern-error="patternError"
            @move="moveSelected"
            @duplicate="duplicateSelected"
            @remove="removeSelected"
          />
        </aside>
      </template>
    </div>

    <HiddenLocationDialog
      v-model="locationDialogOpen"
      :location-enabled="locationEnabled"
      :location-title="locationTitle"
      :location-info="locationInfo"
      :location-precision="locationPrecision"
      :location-allow-manual="locationAllowManual"
      :effective-location-field="effectiveLocationField"
      :extra-rules-count="extraHiddenLocationRules.length"
      @update:location-enabled="locationEnabled = $event"
      @update:location-title="locationTitle = $event"
      @update:location-info="locationInfo = $event"
      @update:location-precision="locationPrecision = $event"
      @update:location-allow-manual="locationAllowManual = $event"
    />

    <VersionConflictDialog
      v-model="conflictOpen"
      :message="conflictText"
      :current-version="conflictCurrent?.currentVersion ?? null"
      :acting="conflictActing"
      :saving="saving"
      @cancel="cancelConflict"
      @load-latest="loadLatestVersion"
      @save-as-new="saveAsNewTemplate"
    />

    <PreviewDialog
      v-model="previewOpen"
      :schema="previewSchema"
      :name="previewName"
      :description="previewDescription"
      :theme="theme"
    />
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
.theme-option-dot {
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

/* 用容器查询单位同时约束高度与宽度，确保设计器手机壳始终为 9:16 且不超出舞台。 */
.phone-stage-viewport {
  flex: 1;
  min-height: 0;
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  container-type: size;
}

.phone-stage-viewport .phone-frame {
  --phone-frame-height: min(760px, 100cqh, calc(100cqw * 16 / 9));
}

.phone-page {
  min-height: 100%;
  padding: 12px 12px 20px;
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
  padding: 14px 12px 16px;
  border: 1px solid var(--form-card-border, rgba(15, 23, 42, 0.05));
  border-radius: 16px;
  background: var(--form-card, #fff);
  box-shadow: var(--form-shadow, 0 10px 30px rgba(15, 23, 42, 0.06));
}

.phone-location-tip {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  margin-bottom: 12px;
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
  height: 12px;
  margin: 0 -4px;
  display: flex;
  align-items: center;
}

.drop-slot.end {
  height: 14px;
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
  padding: 11px 11px 12px;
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
  gap: 8px 12px;
  padding-top: 3px;
}

.phone-options.vertical {
  flex-direction: column;
  gap: 8px;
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
  margin-top: 14px;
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
  margin-top: 12px;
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
  .stage-panel {
    min-height: 640px;
  }

  .phone-stage {
    min-height: 0;
  }

  .phone-stage-viewport {
    flex: 0 0 auto;
    height: min(640px, 68vh);
    min-height: 320px;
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

  .phone-page {
    padding: 10px 10px 18px;
  }

  .phone-card {
    padding: 10px 10px 12px;
  }

  .phone-field-body {
    flex-direction: column;
    gap: 6px;
  }

  .phone-field-label-wrap {
    flex: none;
    padding-top: 0;
  }

  .phone-field-control {
    width: 100%;
  }
}
</style>
