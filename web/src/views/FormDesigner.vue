<script setup lang="ts">
import { computed, getCurrentInstance, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import 'vant/lib/index.css'
import '@/styles/formThemes.css'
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
import { FORM_THEMES, themeSwatchStyle } from '@/utils/formThemes'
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
}
</style>
