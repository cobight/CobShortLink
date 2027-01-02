<script setup lang="ts">
import { computed } from 'vue'
import { FORM_THEMES, themeSwatchStyle, type FormThemeOption } from '@/utils/formThemes'

// DesignerHeader 渲染设计器顶部栏、模板元信息表单、主题与隐藏定位入口、告警提示。
const props = defineProps<{
  pageTitle: string
  templateMeta: string
  ready: boolean
  dirty: boolean
  currentVersion: number
  currentTheme: FormThemeOption
  theme: string
  loading: boolean
  saving: boolean
  loadError: string
  locationEnabled: boolean
  changeNote: string
  name: string
  description: string
  statusEnabled: boolean
  error: string
  warningText: string
}>()

const emit = defineEmits<{
  (e: 'back'): void
  (e: 'update:theme', value: string): void
  (e: 'open-location'): void
  (e: 'open-preview'): void
  (e: 'update:changeNote', value: string): void
  (e: 'save'): void
  (e: 'update:name', value: string): void
  (e: 'update:description', value: string): void
  (e: 'update:statusEnabled', value: boolean): void
}>()

const themeModel = computed({
  get: () => props.theme,
  set: (value: string) => emit('update:theme', value),
})
const changeNoteModel = computed({
  get: () => props.changeNote,
  set: (value: string) => emit('update:changeNote', value),
})
const nameModel = computed({
  get: () => props.name,
  set: (value: string) => emit('update:name', value),
})
const descriptionModel = computed({
  get: () => props.description,
  set: (value: string) => emit('update:description', value),
})
const statusModel = computed({
  get: () => props.statusEnabled,
  set: (value: boolean) => emit('update:statusEnabled', value),
})
</script>

<template>
  <div class="designer-header card">
    <div class="designer-title-row">
      <div class="designer-title-left">
        <el-button text @click="emit('back')">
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
            v-model="themeModel"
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
          @click="emit('open-location')"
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
          @click="emit('open-preview')"
        >
          <el-icon><View /></el-icon>
          预览
        </el-button>
        <div class="version-note-field">
          <el-input
            v-model="changeNoteModel"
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
          @click="emit('save')"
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
            v-model="nameModel"
            placeholder="请输入模板名称"
            maxlength="100"
            show-word-limit
            data-testid="template-name"
          />
        </el-form-item>
        <el-form-item label="模板描述">
          <el-input
            v-model="descriptionModel"
            placeholder="请输入模板描述（可选）"
            maxlength="2000"
            show-word-limit
            data-testid="template-description"
          />
        </el-form-item>
      </el-form>
      <div class="designer-status">
        <div class="muted designer-status-label">模板状态</div>
        <el-switch v-model="statusModel" active-text="启用" inactive-text="停用" />
      </div>
    </div>

    <div v-if="error || warningText" class="designer-alerts">
      <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" />
      <el-alert v-if="warningText" :title="warningText" type="warning" show-icon :closable="false" />
    </div>
  </div>
</template>

<style scoped>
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

@media (max-width: 760px) {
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
