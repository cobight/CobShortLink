<script setup lang="ts">
import { nextTick, ref } from 'vue'
import PhoneFrame from '@/components/PhoneFrame.vue'
import DesignerFieldCard from '@/components/form-designer/DesignerFieldCard.vue'
import type { DesignerField } from '@/utils/formDesigner'
import '@/styles/phonePreview.css'

// DesignerPhoneCanvas 渲染设计器中间舞台与手机壳，复用 PhoneFrame 保持 9:16 比例和统一外框样式。
interface DragState {
  kind: 'palette' | 'field'
  key?: string
  uid?: string
}

const props = defineProps<{
  theme: string
  name: string
  description: string
  submitText: string
  fields: DesignerField[]
  selectedUid: string
  locationEnabled: boolean
  locationTitle: string
  locationPrecision: number
  locationAllowManual: boolean
  dragState: DragState | null
  dropIndex: number | null
}>()

const emit = defineEmits<{
  (e: 'select', uid: string): void
  (e: 'deselect'): void
  (e: 'open-location'): void
  (e: 'drag-field-start', event: DragEvent, field: DesignerField): void
  (e: 'drag-field-over', event: DragEvent, index: number): void
  (e: 'drop-field', event: DragEvent, index: number): void
  (e: 'set-drop-index', index: number): void
  (e: 'drop-slot', event: DragEvent, index: number): void
  (e: 'shell-dragover', event: DragEvent): void
  (e: 'drop-shell', event: DragEvent): void
  (e: 'drag-end'): void
  (e: 'move-field', uid: string, delta: number): void
  (e: 'duplicate-selected'): void
  (e: 'remove-selected'): void
}>()

const frameRef = ref<InstanceType<typeof PhoneFrame> | null>(null)

// onFrameClick 模拟原手机屏空白处点击取消选中，仅当点击目标为滚动容器本身时触发。
function onFrameClick(event: MouseEvent) {
  if (event.target === frameRef.value?.screenEl) emit('deselect')
}

// scrollToField 在 DOM 更新后按 data-uid 定位字段并滚动到可见区域。
function scrollToField(uid: string) {
  nextTick(() => {
    const screen = frameRef.value?.screenEl
    const el = screen?.querySelector(`[data-uid="${uid}"]`) as HTMLElement | null
    el?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  })
}

defineExpose({ scrollToField })
</script>

<template>
  <section class="designer-panel stage-panel">
    <div class="phone-stage">
      <div class="phone-stage-viewport">
        <PhoneFrame
          ref="frameRef"
          :theme="theme"
          :title="name.trim() || '填写表单'"
          data-testid="phone-shell"
          @dragover="emit('shell-dragover', $event)"
          @drop="emit('drop-shell', $event)"
          @click="onFrameClick"
        >
          <div class="phone-page" @click.self="emit('deselect')">
            <div class="phone-form-header" @click.self="emit('deselect')">
              <h1 class="phone-form-title">{{ name.trim() || '未命名表单' }}</h1>
              <p v-if="description.trim()" class="phone-form-desc">{{ description.trim() }}</p>
            </div>
            <div class="phone-card" @click.self="emit('deselect')">
              <div
                v-if="locationEnabled"
                class="phone-location-tip"
                role="button"
                tabindex="0"
                @click.stop="emit('open-location')"
                @keydown.enter.stop="emit('open-location')"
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
                @dragover.prevent.stop="emit('set-drop-index', 0)"
                @drop.prevent.stop="emit('drop-slot', $event, 0)"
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
                    @dragover.prevent.stop="emit('set-drop-index', index)"
                    @drop.prevent.stop="emit('drop-slot', $event, index)"
                  ></div>
                  <DesignerFieldCard
                    :field="field"
                    :index="index"
                    :total="fields.length"
                    :selected="field.uid === selectedUid"
                    :dragging="dragState?.kind === 'field' && dragState.uid === field.uid"
                    @select="emit('select', $event)"
                    @drag-start="(event, item) => emit('drag-field-start', event, item)"
                    @drag-end="emit('drag-end')"
                    @drag-over="(event, targetIndex) => emit('drag-field-over', event, targetIndex)"
                    @drop="(event, targetIndex) => emit('drop-field', event, targetIndex)"
                    @move="(uid, delta) => emit('move-field', uid, delta)"
                    @duplicate="emit('duplicate-selected')"
                    @remove="emit('remove-selected')"
                  />
                </template>
                <div
                  class="drop-slot end"
                  :class="{ active: dropIndex === fields.length }"
                  @dragover.prevent.stop="emit('set-drop-index', fields.length)"
                  @drop.prevent.stop="emit('drop-slot', $event, fields.length)"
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
        </PhoneFrame>
      </div>
      <div class="phone-tip">拖动字段可调整顺序；触屏与键盘可用字段工具栏和快捷键操作</div>
    </div>
  </section>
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

.phone-stage-viewport :deep(.phone-frame) {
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

.phone-tip {
  flex-shrink: 0;
  color: var(--hb-muted);
  font-size: 11px;
  text-align: center;
  line-height: 1.5;
}

@media (max-width: 1180px) {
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
  .phone-stage {
    padding: 10px 6px 8px;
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
}
</style>
