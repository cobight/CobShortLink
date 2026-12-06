<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, ApiError, appURL } from '@/api'
import type { Media, Paged } from '@/types'
import { useAuthStore } from '@/stores/auth'
import ImageDropZone from '@/components/ImageDropZone.vue'

const auth = useAuthStore()
const canWrite = computed(() => auth.can('media:write'))
const canDelete = computed(() => auth.can('media:delete'))

const items = ref<Media[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(40)
const loading = ref(false)
const uploading = ref(0)
const busy = ref(false)
const preview = ref<Media | null>(null)

async function load() {
  loading.value = true
  try {
    const res = await api.get<Paged<Media>>('/api/v1/media', { page: page.value, pageSize: pageSize.value })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '加载媒体库失败')
  } finally {
    loading.value = false
  }
}

async function upload(files: File[]) {
  if (uploading.value > 0) {
    ElMessage.warning('正在上传，请等待当前批次完成')
    return
  }
  uploading.value += files.length
  let reused = 0
  for (const f of files) {
    try {
      const res = await api.upload('/api/v1/media', f)
      if (res.reused) reused++
    } catch (e) {
      ElMessage.error(e instanceof ApiError ? e.message : '上传失败')
    } finally {
      uploading.value--
    }
  }
  if (reused) ElMessage.info(`${reused} 张图片已存在，已复用`)
  if (files.length) ElMessage.success('上传完成')
  page.value = 1
  load()
}

async function remove(m: Media) {
  if (busy.value) return
  busy.value = true
  try {
    await ElMessageBox.confirm(`确定从你的媒体库移除图片 ${m.publicId} 吗？已被短链引用的图片仍会继续正常访问，文件会在无任何关联和引用后由清理任务删除。`, '移除图片', {
      type: 'warning',
      confirmButtonText: '移除',
      cancelButtonText: '取消',
    })
    await api.delete(`/api/v1/media/${m.id}`)
    ElMessage.success('已从你的媒体库移除')
    load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(e instanceof ApiError ? e.message : '删除失败')
  } finally {
    busy.value = false
  }
}

async function cleanup() {
  if (busy.value) return
  busy.value = true
  try {
    await ElMessageBox.confirm('将删除所有没有用户关联且未被任何链接引用的图片及其文件，此操作不可恢复。', '清理无主图片', {
      type: 'warning',
      confirmButtonText: '开始清理',
      cancelButtonText: '取消',
    })
    const res = await api.post('/api/v1/media/cleanup')
    ElMessage.success(`已清理 ${res.removed} 张无主图片`)
    load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(e instanceof ApiError ? e.message : '清理失败')
  } finally {
    busy.value = false
  }
}

function fmtSize(n: number) {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(2)} MB`
}

async function copy(m: Media) {
  try {
    await navigator.clipboard.writeText(`${location.origin}${appURL(m.previewUrl)}`)
    ElMessage.success('已复制预览地址（签名 1 小时内有效）')
  } catch {
    ElMessage.warning('浏览器不允许自动复制')
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">媒体库</h1>
        <p class="page-subtitle">只显示当前账号上传的图片；相同内容全局只存一份，图片被短链引用时删除仅解除你的关联。</p>
      </div>
      <el-button v-if="canDelete" :loading="busy" @click="cleanup"><el-icon><Delete /></el-icon>清理无主图片</el-button>
    </div>

    <div v-if="canWrite" class="card" style="margin-bottom: 18px">
      <ImageDropZone :disabled="uploading > 0" @files="upload" />
      <div v-if="uploading" class="muted" style="margin-top: 10px">正在上传 {{ uploading }} 张图片…</div>
    </div>

    <div v-loading="loading" class="card" style="min-height: 240px">
      <div v-if="!items.length && !loading" class="empty-hint">媒体库还没有图片</div>
      <div class="media-grid">
        <div v-for="m in items" :key="m.id" class="media-card">
          <img :src="appURL(m.previewUrl)" :alt="m.publicId" loading="lazy" style="cursor: zoom-in" @click="preview = m" />
          <div class="media-actions">
            <el-button size="small" circle @click="copy(m)"><el-icon><CopyDocument /></el-icon></el-button>
            <el-button v-if="canDelete" size="small" circle type="danger" @click="remove(m)">
              <el-icon><Delete /></el-icon>
            </el-button>
          </div>
          <div class="media-meta">
            <span>{{ m.width }}×{{ m.height }} · {{ fmtSize(m.sizeBytes) }}</span>
            <el-tag v-if="m.refCount > 0" size="small" type="warning" effect="plain">{{ m.refCount }} 引用</el-tag>
            <el-tag v-else size="small" type="info" effect="plain">未引用</el-tag>
          </div>
        </div>
      </div>
      <div class="pagination-row">
        <el-pagination
          v-model:current-page="page"
          :page-size="pageSize"
          :total="total"
          layout="total, prev, pager, next"
          background
          @current-change="load"
        />
      </div>
    </div>

    <el-dialog :model-value="!!preview" title="图片预览" width="720px" @update:model-value="preview = null">
      <div v-if="preview" style="text-align: center">
        <img :src="appURL(preview.previewUrl)" :alt="preview.publicId" style="max-width: 100%; max-height: 60vh; border-radius: 8px" />
        <div class="muted mono" style="margin-top: 12px">{{ preview.publicId }} · {{ preview.width }}×{{ preview.height }} · {{ fmtSize(preview.sizeBytes) }}</div>
      </div>
    </el-dialog>
  </div>
</template>
