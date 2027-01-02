<script setup lang="ts">
import {
  fieldPlaceholder,
  type DesignerField,
} from '@/utils/formDesigner'

// DesignerFieldPreview 渲染设计器字段卡片中的静态预览控件，覆盖全部受支持字段类型。
defineProps<{
  field: DesignerField
}>()
</script>

<template>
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
</template>

<style scoped>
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
  .phone-field-control {
    width: 100%;
  }
}
</style>
