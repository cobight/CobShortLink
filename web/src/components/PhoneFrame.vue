<script setup lang="ts">
// PhoneFrame 是设计器画布、预览弹窗与模板查看弹框共用的手机外框，固定 9:16 比例并内置状态栏、导航栏与安全区。
import { ref } from 'vue'
import '@/styles/phonePreview.css'

withDefaults(
  defineProps<{
    theme?: string
    title?: string
    screenClass?: string
  }>(),
  {
    theme: 'blue',
    title: '填写表单',
    screenClass: '',
  },
)

// screenEl 暴露滚动容器节点，供设计器画布按 data-uid 定位并滚动到选中字段。
const screenEl = ref<HTMLElement | null>(null)
defineExpose({ screenEl })
</script>

<template>
  <div class="phone-frame phone-shell" :data-form-theme="theme">
    <div class="phone-frame-device phone-device">
      <div class="phone-frame-statusbar phone-statusbar" aria-hidden="true">
        <span class="phone-frame-time phone-time">9:41</span>
        <span class="phone-frame-status-icons phone-status-icons">
          <span class="phone-frame-signal phone-signal"><i v-for="n in 4" :key="n"></i></span>
          <span class="phone-frame-wifi phone-wifi"></span>
          <span class="phone-frame-battery phone-battery"><i></i></span>
        </span>
      </div>
      <div class="phone-frame-appbar phone-appbar">
        <span class="phone-frame-appbar-back phone-appbar-back" aria-hidden="true">‹</span>
        <span class="phone-frame-appbar-title phone-appbar-title">{{ title }}</span>
        <span class="phone-frame-appbar-more phone-appbar-more" aria-hidden="true">···</span>
      </div>
      <div ref="screenEl" class="phone-frame-screen phone-screen" :class="screenClass">
        <slot />
      </div>
      <div class="phone-frame-homebar phone-homebar" aria-hidden="true"><span></span></div>
    </div>
  </div>
</template>
