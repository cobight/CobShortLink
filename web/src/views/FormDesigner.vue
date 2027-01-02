<script setup lang="ts">
import { computed, getCurrentInstance, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import 'vant/lib/index.css'
import '@/styles/formThemes.css'
import DesignerHeader from '@/components/form-designer/DesignerHeader.vue'
import DesignerPhoneCanvas from '@/components/form-designer/DesignerPhoneCanvas.vue'
import FieldPalette from '@/components/form-designer/FieldPalette.vue'
import FieldPropertyPanel from '@/components/form-designer/FieldPropertyPanel.vue'
import HiddenLocationDialog from '@/components/form-designer/HiddenLocationDialog.vue'
import PreviewDialog from '@/components/form-designer/PreviewDialog.vue'
import TemplateSettingsPanel from '@/components/form-designer/TemplateSettingsPanel.vue'
import VersionConflictDialog from '@/components/form-designer/VersionConflictDialog.vue'
import type { FormSchema } from '@/types'
import { errorText } from '@/utils/format'
import {
  fieldKeyError as computeFieldKeyError,
  fieldTypeLabel,
  patternError as computePatternError,
  validateDesignerFields,
} from '@/utils/formDesigner'
import { ensureMobileRenderer } from '@/utils/mobileRenderer'
import { useDesignerDocument } from '@/composables/useDesignerDocument'
import { useDesignerFields } from '@/composables/useDesignerFields'
import { useDesignerSaveConflict } from '@/composables/useDesignerSaveConflict'
import { useDesignerShortcuts } from '@/composables/useDesignerShortcuts'
import { useFieldDragSort } from '@/composables/useFieldDragSort'
import { useHiddenLocationConfig } from '@/composables/useHiddenLocationConfig'
import { useUnsavedGuard } from '@/composables/useUnsavedGuard'

ensureMobileRenderer(getCurrentInstance()?.appContext.app)

const router = useRouter()

const canvasRef = ref<InstanceType<typeof DesignerPhoneCanvas> | null>(null)
function scrollFieldTo(uid: string) {
  canvasRef.value?.scrollToField(uid)
}

// 预览弹窗状态：打开时冻结当前草稿 schema 快照，后续编辑不影响已打开的预览。
const previewOpen = ref(false)
const previewSchema = ref<FormSchema | null>(null)
const previewName = ref('')
const previewDescription = ref('')

// 以下回调引用在组合式函数创建后回填，用于打破字段、拖拽、文档与冲突之间的循环依赖。
let openLocationDialogRef = () => {}
let resetDragRef = () => {}
let markSavedRef = () => {}
let resetConflictRef = () => {}

const fieldsApi = useDesignerFields({
  scrollToField: scrollFieldTo,
  openLocationDialog: () => openLocationDialogRef(),
  resetDrag: () => resetDragRef(),
})

const hidden = useHiddenLocationConfig(fieldsApi.fields)
openLocationDialogRef = hidden.openLocationDialog

const drag = useFieldDragSort({
  fields: fieldsApi.fields,
  addField: fieldsApi.addField,
  moveFieldByUid: fieldsApi.moveFieldByUid,
})
resetDragRef = drag.resetDrag

const documentApi = useDesignerDocument({
  fields: fieldsApi.fields,
  selectedUid: fieldsApi.selectedUid,
  hidden: {
    hiddenConfig: hidden.hiddenConfig,
    applyFromSchema: hidden.applyFromSchema,
    reset: hidden.reset,
  },
  resetDrag: drag.resetDrag,
  previewOpen,
  locationDialogOpen: hidden.locationDialogOpen,
  resetConflict: () => resetConflictRef(),
  markSaved: () => markSavedRef(),
})

const unsaved = useUnsavedGuard({
  snapshot: () => documentApi.rawSnapshot(),
  enabled: () =>
    documentApi.ready.value && !documentApi.loading.value && !documentApi.loadError.value,
})
markSavedRef = unsaved.markSaved

const conflict = useDesignerSaveConflict({
  document: documentApi,
  fields: fieldsApi.fields,
  selectedField: fieldsApi.selectedField,
  markSaved: unsaved.markSaved,
})
resetConflictRef = conflict.resetConflict

useDesignerShortcuts({
  ready: documentApi.ready,
  loadError: documentApi.loadError,
  previewOpen,
  locationDialogOpen: hidden.locationDialogOpen,
  conflictOpen: conflict.conflictOpen,
  selectedField: fieldsApi.selectedField,
  deselect: fieldsApi.deselect,
  selectRelative: fieldsApi.selectRelative,
  moveSelected: fieldsApi.moveSelected,
  duplicateSelected: fieldsApi.duplicateSelected,
  removeSelected: fieldsApi.removeSelected,
})

const {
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
  changeNote,
  pageTitle,
  templateMeta,
  currentVersion,
  currentTheme,
  setError,
  buildNormalizedSchema,
  loadTemplate,
} = documentApi

const {
  fields,
  selectedUid,
  selectedField,
  selectedIndex,
  onPaletteClick,
  selectField,
  deselect,
  moveFieldByIndex,
  moveSelected,
  duplicateSelected,
  removeSelected,
} = fieldsApi

const {
  locationEnabled,
  locationField,
  locationTitle,
  locationInfo,
  locationPrecision,
  locationAllowManual,
  extraHiddenLocationRules,
  locationDialogOpen,
  effectiveLocationField,
  openLocationDialog,
} = hidden

const {
  dragState,
  dropIndex,
  resetDrag,
  onPaletteDragStart,
  onFieldDragStart,
  setDropIndex,
  onShellDragOver,
  onFieldDragOver,
  onSlotDrop,
  onFieldDrop,
  onShellDrop,
} = drag

const {
  conflictOpen,
  conflictCurrent,
  conflictActing,
  conflictText,
  save,
  cancelConflict,
  loadLatestVersion,
  saveAsNewTemplate,
} = conflict

const dirty = unsaved.dirty
const refreshDirty = unsaved.refreshDirty

const fieldKeyError = computed(() => computeFieldKeyError(selectedField.value, fields.value))
const patternError = computed(() => computePatternError(selectedField.value))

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

function goBack() {
  router.push('/forms/templates')
}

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
  loadTemplate()
})
</script>

<template>
  <div class="designer-page">
    <DesignerHeader
      :page-title="pageTitle"
      :template-meta="templateMeta"
      :ready="ready"
      :dirty="dirty"
      :current-version="currentVersion"
      :current-theme="currentTheme"
      :theme="theme"
      :loading="loading"
      :saving="saving"
      :load-error="loadError"
      :location-enabled="locationEnabled"
      :change-note="changeNote"
      :name="name"
      :description="description"
      :status-enabled="statusEnabled"
      :error="error"
      :warning-text="warningText"
      @back="goBack"
      @update:theme="theme = $event"
      @open-location="openLocationDialog"
      @open-preview="openPreview"
      @update:change-note="changeNote = $event"
      @save="save"
      @update:name="name = $event"
      @update:description="description = $event"
      @update:status-enabled="statusEnabled = $event"
    />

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

        <DesignerPhoneCanvas
          ref="canvasRef"
          :theme="theme"
          :name="name"
          :description="description"
          :submit-text="submitText"
          :fields="fields"
          :selected-uid="selectedUid"
          :location-enabled="locationEnabled"
          :location-title="locationTitle"
          :location-precision="locationPrecision"
          :location-allow-manual="locationAllowManual"
          :drag-state="dragState"
          :drop-index="dropIndex"
          @select="selectField"
          @deselect="deselect"
          @open-location="openLocationDialog"
          @drag-field-start="onFieldDragStart"
          @drag-field-over="onFieldDragOver"
          @drop-field="onFieldDrop"
          @set-drop-index="setDropIndex"
          @drop-slot="onSlotDrop"
          @shell-dragover="onShellDragOver"
          @drop-shell="onShellDrop"
          @drag-end="resetDrag"
          @move-field="moveFieldByIndex"
          @duplicate-selected="duplicateSelected"
          @remove-selected="removeSelected"
        />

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
}

@media (max-width: 760px) {
  .designer-page {
    padding: 10px;
  }
}
</style>
