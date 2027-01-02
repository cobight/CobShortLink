<script setup lang="ts">
import {
  fieldDisplayLabel,
  fieldPlaceholder,
  type DesignerField,
} from '@/utils/formDesigner'

// DesignerFieldCard 渲染设计器画布中的单个字段卡片，包含选中工具栏与各类型静态预览控件。
const props = defineProps<{
  field: DesignerField
  index: number
  total: number
  selected: boolean
  dragging: boolean
}>()

const emit = defineEmits<{
  (e: 'select', uid: string): void
  (e: 'drag-start', event: DragEvent, field: DesignerField): void
  (e: 'drag-end'): void
  (e: 'drag-over', event: DragEvent, index: number): void
  (e: 'drop', event: DragEvent, index: number): void
  (e: 'move', uid: string, delta: number): void
  (e: 'duplicate'): void
  (e: 'remove'): void
}>()
</script>

<template>
  <div
    class="phone-field"
    :class="{
      selected,
      'drag-source': dragging,
    }"
    :data-uid="field.uid"
    :data-field-key="field.field"
    :data-field-type="field.type"
    draggable="true"
    @dragstart="emit('drag-start', $event, field)"
    @dragend="emit('drag-end')"
    @dragover.stop="emit('drag-over', $event, index)"
    @drop.stop="emit('drop', $event, index)"
    @click.stop="emit('select', field.uid)"
  >
    <div v-if="selected" class="phone-field-toolbar" @click.stop>
      <span class="phone-field-toolbar-tag">已选中</span>
      <button
        type="button"
        class="phone-field-btn"
        :disabled="index === 0"
        data-testid="field-move-up"
        @click.stop="emit('move', field.uid, -1)"
      >
        ↑ 上移
      </button>
      <button
        type="button"
        class="phone-field-btn"
        :disabled="index === total - 1"
        data-testid="field-move-down"
        @click.stop="emit('move', field.uid, 1)"
      >
        ↓ 下移
      </button>
      <button
        type="button"
        class="phone-field-btn"
        data-testid="field-duplicate"
        @click.stop="emit('duplicate')"
      >
        复制
      </button>
      <button
        type="button"
        class="phone-field-btn danger"
        data-testid="field-delete"
        @click.stop="emit('remove')"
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

<style scoped>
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

@media (max-width: 760px) {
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
