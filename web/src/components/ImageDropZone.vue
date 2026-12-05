<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'

const props = withDefaults(defineProps<{ multiple?: boolean; disabled?: boolean }>(), { multiple: true, disabled: false })
const emit = defineEmits<{ (e: 'files', files: File[]): void }>()
const dragging = ref(false)
const inputRef = ref<HTMLInputElement>()

function pick() {
  if (!props.disabled) inputRef.value?.click()
}

function emitFiles(list: FileList | null) {
  if (!list || props.disabled) return
  const files: File[] = []
  for (const f of Array.from(list)) {
    if (!f.type.startsWith('image/')) {
      ElMessage.warning(`已忽略非图片文件：${f.name}`)
      continue
    }
    files.push(f)
  }
  if (files.length) emit('files', props.multiple ? files : files.slice(0, 1))
}

function onDrop(e: DragEvent) {
  dragging.value = false
  emitFiles(e.dataTransfer?.files || null)
}

function onPaste(e: ClipboardEvent) {
  if (props.disabled) return
  const items = e.clipboardData?.items
  if (!items) return
  const files: File[] = []
  for (const item of Array.from(items)) {
    if (item.kind === 'file') {
      const f = item.getAsFile()
      if (f && f.type.startsWith('image/')) files.push(f)
    }
  }
  if (files.length) {
    e.preventDefault()
    emit('files', files)
  }
}

onMounted(() => document.addEventListener('paste', onPaste))
onBeforeUnmount(() => document.removeEventListener('paste', onPaste))
</script>

<template>
  <div
    class="dropzone"
    :class="{ dragging }"
    @click="pick"
    @dragover.prevent="dragging = true"
    @dragleave.prevent="dragging = false"
    @drop.prevent="onDrop"
  >
    <el-icon style="font-size: 32px; margin-bottom: 8px"><UploadFilled /></el-icon>
    <div style="font-weight: 600; color: inherit">拖拽图片到此处，或点击选择</div>
    <div style="font-size: 12px; margin-top: 6px">也支持直接 Ctrl+V 粘贴；支持 PNG / JPEG / GIF / WebP，单张不超过 10MB</div>
    <input ref="inputRef" type="file" accept="image/png,image/jpeg,image/gif,image/webp" :multiple="multiple" hidden @change="emitFiles(($event.target as HTMLInputElement).files)" />
  </div>
</template>
