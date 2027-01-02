<script setup lang="ts">
import { computed } from 'vue'
import MobileFormPreview from '@/components/MobileFormPreview.vue'
import PhoneFrame from '@/components/PhoneFrame.vue'
import type { FormSchema } from '@/types'

// PreviewDialog 展示当前草稿快照的移动端预览，关闭时销毁内容。
const props = withDefaults(
  defineProps<{
    modelValue: boolean
    schema: FormSchema | null
    name?: string
    description?: string
    theme?: string
  }>(),
  {
    name: '',
    description: '',
    theme: 'blue',
  },
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
}>()

const open = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})
</script>

<template>
  <el-dialog
    v-model="open"
    title="移动端预览"
    width="min(540px, 94vw)"
    top="4vh"
    destroy-on-close
    append-to-body
    class="designer-preview-dialog"
  >
    <div class="preview-frame-wrap">
      <PhoneFrame
        v-if="schema"
        class="preview-frame"
        :theme="theme"
        :title="name"
        screen-class="preview-frame-inner"
        data-testid="designer-preview-phone"
      >
        <MobileFormPreview :schema="schema" :name="name" :description="description" />
      </PhoneFrame>
    </div>
    <template #footer>
      <div class="preview-footer">
        <span class="preview-footer-tip">
          预览使用与公开填表页相同的 Vant 渲染器，不会提交或修改真实数据。
        </span>
        <el-button @click="open = false">关闭</el-button>
      </div>
    </template>
  </el-dialog>
</template>

<style scoped>
/* 预览弹窗手机外框固定 9:16，高度受弹窗内容宽度与视口高度共同约束。 */
.preview-frame-wrap {
  width: 100%;
  min-width: 0;
  display: flex;
  justify-content: center;
  container-type: inline-size;
}

.preview-frame-wrap :deep(.preview-frame) {
  --phone-frame-height: min(640px, calc(100dvh - 200px), calc(100cqi * 16 / 9));
}

.preview-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.preview-footer-tip {
  color: var(--hb-muted);
  font-size: 12px;
  text-align: left;
  line-height: 1.5;
}
</style>
