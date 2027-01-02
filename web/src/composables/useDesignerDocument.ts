import { computed, ref, watch, type ComputedRef, type Ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import { formApi } from '@/api/forms'
import type { FormSchema, FormSchemaRule, FormTemplate } from '@/types'
import { errorText, formatUnixTime } from '@/utils/format'
import {
  designerFieldFromRule,
  type DesignerField,
} from '@/utils/formDesigner'
import type { HiddenLocationConfig } from '@/utils/formDesignerHiddenLocation'
import {
  buildDesignerSnapshot,
  buildNormalizedDesignerSchema,
  type DesignerDocumentState,
} from '@/utils/formDesignerSchema'
import {
  getFormTheme,
  normalizeFormTheme,
  type FormThemeOption,
} from '@/utils/formThemes'

export interface UseDesignerDocumentOptions {
  fields: Ref<DesignerField[]>
  selectedUid: Ref<string>
  hidden: {
    hiddenConfig: ComputedRef<HiddenLocationConfig>
    applyFromSchema: (schema?: { rules?: FormSchemaRule[] } | null) => void
    reset: () => void
  }
  resetDrag: () => void
  previewOpen: Ref<boolean>
  locationDialogOpen: Ref<boolean>
  resetConflict: () => void
  markSaved: () => void
}

// useDesignerDocument 管理模板文档状态、路由加载与回填，以及快照与 schema 构建。
export function useDesignerDocument(options: UseDesignerDocumentOptions) {
  const route = useRoute()

  const loading = ref(false)
  const saving = ref(false)
  const ready = ref(false)
  const loadError = ref('')
  const error = ref('')
  const warningText = ref('')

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
  const currentTheme = computed<FormThemeOption>(() => getFormTheme(theme.value))
  const documentState = computed<DesignerDocumentState>(() => ({
    name: name.value,
    description: description.value,
    statusEnabled: statusEnabled.value,
    submitText: submitText.value,
    successMessage: successMessage.value,
    theme: theme.value,
    loadedSettings: loadedSettings.value,
  }))

  function setError(message: string) {
    error.value = message
    if (message) ElMessage.error(message)
  }

  function rawSnapshot() {
    return buildDesignerSnapshot(
      options.fields.value,
      documentState.value,
      options.hidden.hiddenConfig.value,
    )
  }

  function buildNormalizedSchema() {
    return buildNormalizedDesignerSchema(
      options.fields.value,
      documentState.value,
      options.hidden.hiddenConfig.value,
    )
  }

  function applyTemplateResult(tpl: FormTemplate, config: { preserveField?: string } = {}) {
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
    options.hidden.applyFromSchema(schema)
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
    options.fields.value = nextFields
    if (config.preserveField) {
      const matched = nextFields.find((field) => field.field === config.preserveField)
      options.selectedUid.value = matched ? matched.uid : ''
    } else {
      options.selectedUid.value = ''
    }
    options.resetDrag()
  }

  async function loadTemplate() {
    error.value = ''
    warningText.value = ''
    loadError.value = ''
    changeNote.value = ''
    options.resetConflict()
    ready.value = false
    loading.value = true
    options.resetDrag()
    options.previewOpen.value = false
    options.locationDialogOpen.value = false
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
        options.fields.value = []
        options.selectedUid.value = ''
        options.hidden.reset()
        ready.value = true
        options.markSaved()
        return
      }
      if (!entityId.value) {
        loadError.value = '模板 ID 不合法'
        return
      }
      const res = await formApi.getTemplate(entityId.value)
      applyTemplateResult(res.template)
      ready.value = true
      options.markSaved()
    } catch (e) {
      loadError.value = errorText(e, '加载表单模板失败')
      ElMessage.error(loadError.value)
    } finally {
      loading.value = false
    }
  }

  watch(
    () => route.params.id,
    () => {
      loadTemplate()
    },
  )

  return {
    loading,
    saving,
    ready,
    loadError,
    error,
    warningText,
    name,
    description,
    statusEnabled,
    submitText,
    successMessage,
    theme,
    loadedSettings,
    loadedTemplate,
    changeNote,
    baseVersion,
    isEdit,
    entityId,
    pageTitle,
    templateMeta,
    currentVersion,
    currentTheme,
    documentState,
    setError,
    rawSnapshot,
    buildNormalizedSchema,
    applyTemplateResult,
    loadTemplate,
  }
}

export type UseDesignerDocumentReturn = ReturnType<typeof useDesignerDocument>
