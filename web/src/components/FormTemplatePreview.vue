<script setup lang="ts">
import { computed } from 'vue'
import 'vant/lib/index.css'
import '@/styles/formThemes.css'
import '@/styles/phonePreview.css'
import MobileFormPreview from '@/components/MobileFormPreview.vue'
import PhoneFrame from '@/components/PhoneFrame.vue'
import type { FormSchema, FormSchemaRule } from '@/types'
import { normalizeFormTheme } from '@/utils/formThemes'

// FormTemplatePreview 以固定 9:16 的手机外形壳展示表单模板/表单规则，复用公开填表页的 Vant 渲染器。
// 只做本地预览与校验演示，不会提交或修改任何真实数据；独立组件便于历史版本预览等场景复用。
const props = withDefaults(
  defineProps<{
    rules?: FormSchemaRule[]
    settings?: Record<string, any>
    version?: number
    name?: string
    description?: string
  }>(),
  {
    rules: () => [],
    settings: () => ({}),
    version: 1,
    name: '',
    description: '',
  },
)

const theme = computed(() => normalizeFormTheme(props.settings?.theme))
const schema = computed<FormSchema>(() => ({
  version: props.version || 1,
  rules: Array.isArray(props.rules) ? props.rules : [],
  settings: props.settings && typeof props.settings === 'object' ? props.settings : {},
}))
const displayName = computed(() => props.name.trim() || '未命名表单')
</script>

<template>
  <div class="template-preview" :data-form-theme="theme" data-testid="template-phone-preview">
    <PhoneFrame
      class="template-phone-frame"
      :theme="theme"
      :title="displayName"
      data-testid="template-phone-shell"
    >
      <MobileFormPreview :schema="schema" :name="name" :description="description" />
    </PhoneFrame>
  </div>
</template>

<style scoped>
/* 模板查看弹框：手机外框高度同时受弹窗宽度、视口高度与列宽约束，保持 9:16 且完整可见。 */
.template-preview {
  display: flex;
  justify-content: center;
  width: 100%;
  min-width: 0;
  container-type: inline-size;
}

/* 父级可通过 --template-phone-frame-height 覆盖手机外框高度（如模板查看弹框左右布局）；未覆盖时沿用默认自适应规则。 */
.template-preview :deep(.template-phone-frame) {
  --phone-frame-height: var(
    --template-phone-frame-height,
    min(580px, calc(100dvh - 440px), calc(100cqi * 16 / 9))
  );
}

@media (max-width: 760px) {
  .template-preview :deep(.template-phone-frame) {
    --phone-frame-height: var(
      --template-phone-frame-height,
      min(540px, calc(100dvh - 376px), calc(100cqi * 16 / 9))
    );
  }
}
</style>
