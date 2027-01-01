<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import FcDesigner from '@form-create/designer'
import zhCn from '@form-create/designer/locale/zh-cn.es.js'
import formCreate from '@form-create/element-ui'
import { formApi } from '@/api/forms'
import type { FormSchemaRule, FormTemplate } from '@/types'
import { errorText, formatUnixTime } from '@/utils/format'
import { normalizeFormSchema, toDesignerRules } from '@/utils/formSchema'

const route = useRoute()
const router = useRouter()

const PreviewForm = (formCreate as any).$form()

const designerRef = ref<any>(null)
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
const loadedSettings = ref<Record<string, any>>({})
const hiddenLocationRules = ref<FormSchemaRule[]>([])
const loadedTemplate = ref<FormTemplate | null>(null)
let savedRawSnapshot = ''
let dirtyTimer: number | undefined

const previewOpen = ref(false)
const previewRules = ref<FormSchemaRule[]>([])
const previewKey = ref(0)
const previewOption = ref<Record<string, any>>({})

const isEdit = computed(() => route.params.id !== undefined && route.params.id !== '')
const entityId = computed(() => {
  const id = Number(route.params.id)
  return Number.isFinite(id) && id > 0 ? id : 0
})
const pageTitle = computed(() => (isEdit.value ? '编辑表单模板' : '新建表单模板'))

const allowedItems = new Set([
  'input',
  'textarea',
  'inputNumber',
  'radio',
  'checkbox',
  'select',
  'switch',
  'datePicker',
  'timePicker',
])
const allDesignerItems = [
  'input',
  'textarea',
  'password',
  'inputNumber',
  'radio',
  'checkbox',
  'select',
  'switch',
  'rate',
  'timePicker',
  'timeRange',
  'slider',
  'datePicker',
  'dateRange',
  'colorPicker',
  'cascader',
  'upload',
  'transfer',
  'tree',
  'elTreeSelect',
  'fcEditor',
  'signaturePad',
  'group',
  'subForm',
  'tableForm',
  'tableFormColumn',
  'elAlert',
  'elButton',
  'elButtonGroup',
  'text',
  'fcTitle',
  'html',
  'elDivider',
  'elTag',
  'elImage',
  'fcRow',
  'fcTable',
  'elTabs',
  'space',
  'elCard',
  'elCollapse',
  'col',
  'elTabPane',
  'elCollapseItem',
]

// 只暴露后端规则白名单支持的组件与属性，避免用户编辑后无法保存。
const designerConfig: Record<string, any> = {
  exitConfirm: false,
  showLanguage: false,
  showJsonPreview: false,
  showAi: false,
  showInputData: false,
  showDevice: false,
  showSaveBtn: false,
  showPreviewBtn: false,
  showFormConfig: false,
  showStyleForm: false,
  showEventForm: false,
  showControl: false,
  showCustomProps: false,
  showComponentName: false,
  switchType: false,
  fieldReadonly: false,
  hiddenMenu: ['subform', 'aide', 'layout'],
  hiddenItem: allDesignerItems.filter((item) => !allowedItems.has(item)),
  hiddenItemConfig: {
    default: ['formCreateWrap>labelWidth', '_control'],
    inputNumber: ['stepStrictly', 'controlsPosition'],
    select: [
      'multipleLimit',
      'remote',
      'remoteMethod',
      'noMatchText',
      'noDataText',
      'reserveKeyword',
      'defaultFirstOption',
    ],
    radio: ['input', 'textColor', 'fill'],
    checkbox: ['input', 'textColor', 'fill'],
    switch: ['width', 'activeColor', 'inactiveColor'],
    datePicker: [
      'editable',
      'startPlaceholder',
      'endPlaceholder',
      'rangeSeparator',
      'unlinkPanels',
    ],
    timePicker: [
      'isRange',
      'editable',
      'startPlaceholder',
      'endPlaceholder',
      'arrowControl',
    ],
  },
}

const templateMeta = computed(() => {
  const tpl = loadedTemplate.value
  if (!tpl) return ''
  return `ID #${tpl.id} · 创建于 ${formatUnixTime(tpl.createdAt)} · 更新于 ${formatUnixTime(tpl.updatedAt)}`
})

function rawRulesSnapshot() {
  const rules = designerRef.value?.getRule ? designerRef.value.getRule() : []
  return JSON.stringify(rules)
}

function rawSnapshot() {
  return JSON.stringify({
    name: name.value.trim(),
    description: description.value.trim(),
    statusEnabled: statusEnabled.value,
    submitText: submitText.value.trim(),
    successMessage: successMessage.value.trim(),
    rules: rawRulesSnapshot(),
  })
}

function resetSavedSnapshot() {
  savedRawSnapshot = rawSnapshot()
  dirty.value = false
}

function isDirtyNow() {
  if (!ready.value || loading.value || loadError.value) return false
  return rawSnapshot() !== savedRawSnapshot
}

function buildSettings() {
  const settings: Record<string, any> = { ...(loadedSettings.value || {}) }
  delete settings.submitText
  delete settings.successMessage
  if (submitText.value.trim()) settings.submitText = submitText.value.trim()
  if (successMessage.value.trim()) settings.successMessage = successMessage.value.trim()
  return settings
}

function buildNormalizedSchema() {
  if (!designerRef.value) throw new Error('表单设计器尚未加载完成')
  const rawRules = designerRef.value.getRule()
  return normalizeFormSchema(rawRules, buildSettings(), hiddenLocationRules.value)
}

function setError(message: string) {
  error.value = message
  if (message) ElMessage.error(message)
}

function applyTemplateResult(tpl: FormTemplate) {
  loadedTemplate.value = tpl
  name.value = tpl.name
  description.value = tpl.description
  statusEnabled.value = tpl.status === 1
  loadedSettings.value = { ...(tpl.schema?.settings || {}) }
  submitText.value =
    typeof loadedSettings.value.submitText === 'string' ? loadedSettings.value.submitText : ''
  successMessage.value =
    typeof loadedSettings.value.successMessage === 'string'
      ? loadedSettings.value.successMessage
      : ''
}

function applyDesignerRules(rules: Record<string, any>[]) {
  return nextTick().then(() => {
    designerRef.value?.setRule(rules)
    return nextTick()
  })
}

async function loadTemplate() {
  error.value = ''
  warningText.value = ''
  loadError.value = ''
  ready.value = false
  loading.value = true
  try {
    if (!isEdit.value) {
      loadedTemplate.value = null
      name.value = ''
      description.value = ''
      statusEnabled.value = true
      submitText.value = ''
      successMessage.value = ''
      loadedSettings.value = {}
      hiddenLocationRules.value = []
      ready.value = true
      await applyDesignerRules([])
      resetSavedSnapshot()
      return
    }
    if (!entityId.value) {
      loadError.value = '模板 ID 不合法'
      return
    }
    const res = await formApi.getTemplate(entityId.value)
    const tpl = res.template
    applyTemplateResult(tpl)
    const converted = toDesignerRules(tpl.schema)
    hiddenLocationRules.value = converted.hiddenLocationRules
    ready.value = true
    await applyDesignerRules(converted.rules)
    resetSavedSnapshot()
  } catch (e) {
    loadError.value = errorText(e, '加载表单模板失败')
    ElMessage.error(loadError.value)
  } finally {
    loading.value = false
  }
}

async function save() {
  if (saving.value) return
  error.value = ''
  warningText.value = ''
  if (!name.value.trim()) {
    setError('模板名称不能为空')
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
    const payload = {
      name: name.value.trim(),
      description: description.value.trim(),
      schema: normalized.schema,
      status: statusEnabled.value ? 1 : 0,
    }
    if (isEdit.value) {
      if (!entityId.value) throw new Error('模板 ID 不合法')
      const res = await formApi.updateTemplate(entityId.value, payload)
      applyTemplateResult(res.template)
      resetSavedSnapshot()
      ElMessage.success('模板已保存')
    } else {
      const res = await formApi.createTemplate(payload)
      applyTemplateResult(res.template)
      resetSavedSnapshot()
      ElMessage.success('模板已创建')
      await router.replace(`/forms/templates/${res.template.id}/design`)
    }
    if (normalized.warnings.length) ElMessage.warning('部分不受支持的校验规则已忽略')
  } catch (e) {
    setError(errorText(e, '保存表单模板失败'))
  } finally {
    saving.value = false
  }
}

function openPreview() {
  error.value = ''
  warningText.value = ''
  try {
    const normalized = buildNormalizedSchema()
    previewRules.value = JSON.parse(JSON.stringify(normalized.schema.rules))
    previewOption.value = {
      form: { labelPosition: 'right', labelWidth: '140px' },
      submitBtn: { show: false },
      resetBtn: { show: false },
    }
    warningText.value = normalized.warnings.join('；')
    previewKey.value += 1
    previewOpen.value = true
  } catch (e) {
    setError(errorText(e, '预览失败'))
  }
}

function goBack() {
  router.push('/forms/templates')
}

function onBeforeUnload(event: BeforeUnloadEvent) {
  if (!isDirtyNow()) return
  event.preventDefault()
  event.returnValue = ''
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

onMounted(() => {
  window.addEventListener('beforeunload', onBeforeUnload)
  loadTemplate()
  dirtyTimer = window.setInterval(() => {
    if (ready.value && !loading.value && !loadError.value) {
      dirty.value = isDirtyNow()
    }
  }, 1000)
})

onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', onBeforeUnload)
  if (dirtyTimer !== undefined) window.clearInterval(dirtyTimer)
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
          <div>
            <div class="designer-heading">{{ pageTitle }}</div>
            <div v-if="templateMeta" class="muted designer-meta">{{ templateMeta }}</div>
          </div>
          <el-tag v-if="ready" size="small" :type="dirty ? 'warning' : 'success'" effect="plain">
            {{ dirty ? '未保存' : '已保存' }}
          </el-tag>
        </div>
        <div class="designer-actions">
          <el-button :disabled="!ready || loading || saving" @click="openPreview">
            <el-icon><View /></el-icon>
            预览
          </el-button>
          <el-button
            type="primary"
            :loading="saving"
            :disabled="!ready || loading || !!loadError"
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
            <el-input v-model="name" placeholder="请输入模板名称" maxlength="100" show-word-limit />
          </el-form-item>
          <el-form-item label="模板描述">
            <el-input
              v-model="description"
              placeholder="请输入模板描述（可选）"
              maxlength="2000"
              show-word-limit
            />
          </el-form-item>
        </el-form>
        <el-form label-position="top" class="designer-meta-form designer-settings-form" @submit.prevent>
          <el-form-item label="提交按钮文案">
            <el-input v-model="submitText" placeholder="例如：提交" maxlength="100" />
          </el-form-item>
          <el-form-item label="提交成功提示">
            <el-input v-model="successMessage" placeholder="例如：提交成功" maxlength="500" />
          </el-form-item>
        </el-form>
        <div class="designer-status">
          <div class="muted" style="font-size: 12px; margin-bottom: 8px">模板状态</div>
          <el-switch v-model="statusEnabled" active-text="启用" inactive-text="停用" />
        </div>
      </div>

      <el-alert
        v-if="error"
        :title="error"
        type="error"
        show-icon
        :closable="false"
        style="margin-top: 10px"
      />
      <el-alert
        v-if="warningText"
        :title="warningText"
        type="warning"
        show-icon
        :closable="false"
        style="margin-top: 10px"
      />
      <div v-if="!loadError" class="muted designer-tip">
        可用字段：单行文本、多行文本、数字、单选、多选、下拉选择、开关、日期、时间；隐藏定位字段暂不支持在界面中编辑。
      </div>
    </div>

    <div class="designer-body card">
      <el-alert
        v-if="loadError"
        :title="loadError"
        type="error"
        show-icon
        :closable="false"
        style="margin: 24px"
      />
      <div v-else-if="loading" class="empty-hint">正在加载表单设计器…</div>
      <FcDesigner
        v-else-if="ready"
        ref="designerRef"
        :locale="zhCn"
        :config="designerConfig"
        height="100%"
      />
    </div>

    <el-dialog
      v-model="previewOpen"
      title="表单预览"
      width="760px"
      destroy-on-close
      append-to-body
    >
      <div v-if="!previewRules.length" class="empty-hint">还没有添加任何字段，请先从左侧拖入字段。</div>
      <div v-else class="preview-form-wrap">
        <component :is="PreviewForm" :key="previewKey" :rule="previewRules" :option="previewOption" />
      </div>
      <template #footer>
        <el-button @click="previewOpen = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.designer-page {
  height: calc(100vh - 64px);
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.designer-header {
  flex-shrink: 0;
  padding: 14px 18px;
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
  gap: 8px;
}

.designer-form-row {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  margin-top: 10px;
  flex-wrap: wrap;
}

.designer-meta-form {
  display: flex;
  gap: 12px;
  flex: 1;
  min-width: 260px;
}

.designer-meta-form :deep(.el-form-item) {
  margin-bottom: 0;
  flex: 1;
  min-width: 0;
}

.designer-settings-form {
  max-width: 460px;
}

.designer-status {
  padding-top: 4px;
  flex-shrink: 0;
}

.designer-tip {
  margin-top: 8px;
  font-size: 12px;
}

.designer-body {
  flex: 1;
  min-height: 480px;
  padding: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.designer-body :deep(._fc-designer) {
  width: 100%;
  height: 100% !important;
  border: none;
  flex: 1;
}

.designer-body :deep(._fc-designer > .el-main) {
  padding: 0;
}

.preview-form-wrap {
  padding: 8px 12px;
}

@media (max-width: 960px) {
  .designer-page {
    height: auto;
    min-height: calc(100vh - 64px);
  }
  .designer-body {
    height: 70vh;
  }
  .designer-meta-form {
    flex-direction: column;
    gap: 10px;
  }
}
</style>
