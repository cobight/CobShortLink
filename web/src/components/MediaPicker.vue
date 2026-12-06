<script setup lang="ts">
import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api, ApiError, appURL } from '@/api'
import type { Media } from '@/types'
import ImageDropZone from './ImageDropZone.vue'

const props = withDefaults(defineProps<{ modelValue: boolean; selectedId?: number | null }>(), { selectedId: null })
const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void; (e: 'select', m: Media): void }>()

const items = ref<Media[]>([])
const loading = ref(false)
const uploading = ref(0)
const total = ref(0)
const page = ref(1)

async function load() {
  loading.value = true
  try {
    const res = await api.get('/api/v1/media', { page: page.value, pageSize: 40 })
    items.value = res.items
    total.value = res.total
  } finally {
    loading.value = false
  }
}

async function upload(files: File[]) {
  if (uploading.value > 0) {
    ElMessage.warning('正在上传，请等待当前批次完成')
    return
  }
  uploading.value = files.length
  for (const file of files) {
    try {
      const res = await api.upload('/api/v1/media', file)
      if (res.reused) ElMessage.info('该图片已存在，已直接复用')
      else ElMessage.success('上传成功')
    } catch (e) {
      ElMessage.error(e instanceof ApiError ? e.message : '上传失败')
    } finally {
      uploading.value--
    }
  }
  await load()
}

function choose(m: Media) {
  emit('select', m)
  emit('update:modelValue', false)
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      page.value = 1
      load()
    }
  },
)
</script>

<template>
  <el-dialog :model-value="modelValue" title="选择我的图片" width="900px" top="6vh" @update:model-value="emit('update:modelValue', $event)">
    <ImageDropZone :disabled="uploading > 0" @files="upload" />
    <div v-if="uploading" class="muted" style="margin-top: 10px">正在上传 {{ uploading }} 张图片…</div>
    <div v-loading="loading" style="margin-top: 18px; min-height: 160px">
      <div v-if="!items.length" class="empty-hint">媒体库还没有图片，先上传一张吧。</div>
      <div v-else class="media-grid">
        <div
          v-for="m in items"
          :key="m.id"
          class="media-card"
          style="cursor: pointer"
          :style="m.id === selectedId ? 'outline: 2px solid var(--hb-primary)' : ''"
          @click="choose(m)"
        >
          <img :src="appURL(m.previewUrl)" :alt="m.publicId" loading="lazy" />
          <div class="media-meta">
            <span>{{ m.width }}×{{ m.height }}</span>
            <span>{{ (m.sizeBytes / 1024).toFixed(0) }} KB</span>
          </div>
        </div>
      </div>
    </div>
    <div class="pagination-row">
      <el-pagination
        v-model:current-page="page"
        :page-size="40"
        :total="total"
        layout="prev, pager, next"
        background
        @current-change="load"
      />
    </div>
  </el-dialog>
</template>
