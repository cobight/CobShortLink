<script setup lang="ts">
import DesignerFieldPreview from '@/components/form-designer/DesignerFieldPreview.vue'
import {
  fieldDisplayLabel,
  type DesignerField,
} from '@/utils/formDesigner'

// DesignerFieldCard 渲染设计器画布中的单个字段卡片，包含选中工具栏、字段标签与静态预览控件。
defineProps<{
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
      <DesignerFieldPreview :field="field" />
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

.phone-field-info {
  margin-top: 5px;
  color: var(--form-muted, #646a73);
  font-size: 11px;
  line-height: 1.55;
  word-break: break-word;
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
}
</style>
