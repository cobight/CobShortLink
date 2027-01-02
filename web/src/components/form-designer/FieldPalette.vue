<script setup lang="ts">
import { FIELD_PALETTE, paletteIcon, type PaletteItem } from '@/utils/formDesigner'

// FieldPalette 渲染左侧组件库，支持点击添加与拖拽到手机壳指定位置。
const props = withDefaults(
  defineProps<{
    locationEnabled: boolean
    palette?: PaletteItem[]
  }>(),
  {
    palette: () => FIELD_PALETTE,
  },
)

const emit = defineEmits<{
  (e: 'add', item: PaletteItem): void
  (e: 'drag-start', event: DragEvent, item: PaletteItem): void
  (e: 'drag-end'): void
}>()
</script>

<template>
  <aside class="designer-panel palette-panel">
    <div class="panel-head">
      <div class="panel-head-main">
        <div class="panel-title">组件库</div>
        <div class="panel-sub">拖入手机壳指定位置，或点击添加到末尾</div>
      </div>
    </div>
    <div class="palette-list">
      <div
        v-for="item in props.palette"
        :key="item.key"
        class="palette-item"
        :class="{
          special: item.special === 'hidden_location',
          active: item.special === 'hidden_location' && locationEnabled,
        }"
        :draggable="true"
        :data-palette-key="item.key"
        :title="item.description"
        @dragstart="emit('drag-start', $event, item)"
        @dragend="emit('drag-end')"
        @click="emit('add', item)"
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
</template>

<style scoped>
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

@media (max-width: 1180px) {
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
}
</style>
