<script setup lang="ts">
import { computed } from 'vue'
import 'vant/lib/index.css'
import '@/styles/formThemes.css'
import MobileFormPreview from '@/components/MobileFormPreview.vue'
import type { FormSchema, FormSchemaRule } from '@/types'
import { normalizeFormTheme } from '@/utils/formThemes'

// FormTemplatePreview 以手机外形壳展示表单模板/表单规则，复用公开填表页的 Vant 渲染器。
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
    <div class="phone-shell">
      <div class="phone-device">
        <div class="phone-statusbar" aria-hidden="true">
          <span class="phone-time">9:41</span>
          <span class="phone-status-icons">
            <span class="phone-signal"><i v-for="n in 4" :key="n"></i></span>
            <span class="phone-wifi"></span>
            <span class="phone-battery"><i></i></span>
          </span>
        </div>
        <div class="phone-appbar">
          <span class="phone-appbar-back" aria-hidden="true">‹</span>
          <span class="phone-appbar-title">{{ displayName }}</span>
          <span class="phone-appbar-more" aria-hidden="true">···</span>
        </div>
        <div class="phone-screen">
          <MobileFormPreview :schema="schema" :name="name" :description="description" />
        </div>
        <div class="phone-homebar" aria-hidden="true"><span></span></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.template-preview {
  display: flex;
  justify-content: center;
  width: 100%;
  min-width: 0;
}

.phone-shell {
  width: min(375px, 100%);
  max-width: 100%;
  padding: 10px;
  border-radius: 46px;
  background: linear-gradient(155deg, #1f2937 0%, #0f172a 55%, #020617 100%);
  box-shadow:
    0 26px 60px rgba(15, 23, 42, 0.28),
    inset 0 0 0 1px rgba(255, 255, 255, 0.08);
  display: flex;
  min-width: 0;
}

.phone-device {
  flex: 1;
  min-width: 0;
  height: clamp(380px, 48vh, 620px);
  border-radius: 36px;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  background: var(--form-bg, #f6f8fb);
  color: var(--form-text, #1f2329);
  font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif;
}

.phone-statusbar {
  flex-shrink: 0;
  height: 28px;
  padding: 0 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--form-bg, #f6f8fb);
  color: var(--form-text, #1f2329);
  font-size: 11px;
  font-weight: 700;
}

.phone-status-icons {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.phone-signal {
  display: inline-flex;
  align-items: flex-end;
  gap: 1.5px;
  height: 9px;
}

.phone-signal i {
  display: block;
  width: 2px;
  border-radius: 1px;
  background: currentColor;
}

.phone-signal i:nth-child(1) {
  height: 3px;
}

.phone-signal i:nth-child(2) {
  height: 5px;
}

.phone-signal i:nth-child(3) {
  height: 7px;
}

.phone-signal i:nth-child(4) {
  height: 9px;
}

.phone-wifi {
  width: 9px;
  height: 9px;
  border-radius: 50% 50% 0 0;
  border: 2px solid currentColor;
  border-bottom: none;
}

.phone-battery {
  width: 18px;
  height: 9px;
  border: 1.5px solid currentColor;
  border-radius: 3px;
  padding: 1px;
  position: relative;
}

.phone-battery::after {
  content: '';
  position: absolute;
  right: -3px;
  top: 2px;
  width: 2px;
  height: 4px;
  border-radius: 0 1px 1px 0;
  background: currentColor;
}

.phone-battery i {
  display: block;
  width: 70%;
  height: 100%;
  border-radius: 1px;
  background: currentColor;
}

.phone-appbar {
  flex-shrink: 0;
  height: 42px;
  padding: 0 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: var(--form-card, #fff);
  border-bottom: 1px solid var(--form-divider, #eef0f3);
  color: var(--form-text, #1f2329);
}

.phone-appbar-back,
.phone-appbar-more {
  width: 28px;
  font-size: 20px;
  line-height: 1;
  color: var(--form-muted, #646a73);
}

.phone-appbar-back {
  font-size: 24px;
}

.phone-appbar-more {
  text-align: right;
  letter-spacing: 1px;
}

.phone-appbar-title {
  flex: 1;
  min-width: 0;
  text-align: center;
  font-size: 14px;
  font-weight: 650;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.phone-screen {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  overscroll-behavior: contain;
  background: var(--form-bg-gradient, linear-gradient(180deg, #eef4ff 0, #f6f8fb 190px, #f6f8fb 100%));
  color: var(--form-text, #1f2329);
  scrollbar-width: thin;
  -webkit-overflow-scrolling: touch;
}

.phone-homebar {
  flex-shrink: 0;
  min-height: 20px;
  padding-bottom: env(safe-area-inset-bottom, 0px);
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--form-bg, #f6f8fb);
}

.phone-homebar span {
  width: 108px;
  height: 4px;
  border-radius: 999px;
  background: var(--form-text, #1f2329);
  opacity: 0.35;
}

@media (max-width: 420px) {
  .phone-shell {
    padding: 8px;
    border-radius: 38px;
  }

  .phone-device {
    border-radius: 30px;
  }
}
</style>
