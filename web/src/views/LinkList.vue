<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, ApiError, appURL } from '@/api'
import type { Link, Paged } from '@/types'
import { useAuthStore } from '@/stores/auth'
import DomainSelect from '@/components/DomainSelect.vue'
import ModeTag from '@/components/ModeTag.vue'
import LinkFormDialog from '@/components/LinkFormDialog.vue'

const auth = useAuthStore()
const router = useRouter()
const canWrite = computed(() => auth.can('link:write'))
const canDelete = computed(() => auth.can('link:delete'))

const loading = ref(false)
const items = ref<Link[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const filters = reactive({ domainId: null as number | null, keyword: '', status: '', mode: '' })

const dialogOpen = ref(false)
const editing = ref<Link | null>(null)
const qrLink = ref<Link | null>(null)
const actionBusy = ref(false)

async function load() {
  loading.value = true
  try {
    const res = await api.get<Paged<Link>>('/api/v1/links', {
      page: page.value,
      pageSize: pageSize.value,
      domainId: filters.domainId,
      keyword: filters.keyword,
      status: filters.status,
      mode: filters.mode,
    })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '加载链接失败')
  } finally {
    loading.value = false
  }
}

function search() {
  page.value = 1
  load()
}

function reset() {
  filters.domainId = null
  filters.keyword = ''
  filters.status = ''
  filters.mode = ''
  search()
}

function openCreate() {
  editing.value = null
  dialogOpen.value = true
}

function openEdit(link: Link) {
  editing.value = link
  dialogOpen.value = true
}

function onSaved() {
  load()
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('已复制短链')
  } catch {
    ElMessage.warning('浏览器不允许自动复制，请手动选择复制')
  }
}

async function toggle(link: Link) {
  if (actionBusy.value) return
  actionBusy.value = true
  try {
    await api.post(`/api/v1/links/${link.id}/status`, { status: link.status === 1 ? 0 : 1 })
    ElMessage.success(link.status === 1 ? '链接已停用' : '链接已启用')
    load()
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '操作失败')
  } finally {
    actionBusy.value = false
  }
}

async function remove(link: Link) {
  if (actionBusy.value) return
  actionBusy.value = true
  try {
    await ElMessageBox.confirm(`确定删除短链 ${link.shortUrl} 吗？删除后访问将返回 404，可在「操作记录」中尝试恢复；若短码已被重新占用则无法恢复。`, '删除链接', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
    await api.delete(`/api/v1/links/${link.id}`)
    ElMessage.success('已删除')
    load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(e instanceof ApiError ? e.message : '删除失败')
  } finally {
    actionBusy.value = false
  }
}

function fmtTime(ts?: number) {
  if (!ts) return '—'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">链接</h1>
        <p class="page-subtitle">按域名管理短链；同一短码可在不同域名下重复使用。</p>
      </div>
      <el-button v-if="canWrite" type="primary" @click="openCreate"><el-icon><Plus /></el-icon>新建链接</el-button>
    </div>

    <div class="card">
      <div class="filter-bar" style="margin-bottom: 16px">
        <DomainSelect v-model="filters.domainId" include-all style="width: 200px" @change="search" />
        <el-input v-model="filters.keyword" placeholder="搜索短码 / 目标 / 标题" clearable style="width: 220px" @keyup.enter="search" />
        <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 130px" @change="search">
          <el-option value="1" label="已启用" />
          <el-option value="0" label="已停用" />
        </el-select>
        <el-select v-model="filters.mode" placeholder="全部类型" clearable style="width: 130px" @change="search">
          <el-option value="redirect" label="跳转" />
          <el-option value="image" label="图片" />
        </el-select>
        <el-button @click="search"><el-icon><Search /></el-icon>筛选</el-button>
        <el-button text @click="reset">重置</el-button>
      </div>

      <el-table v-loading="loading" :data="items" stripe empty-text="还没有链接">
        <el-table-column label="短链" min-width="230">
          <template #default="{ row }">
            <div class="link-cell-main">
              <span class="mono">{{ row.code }}</span>
              <el-tag v-if="row.domain?.isDefault" size="small" effect="plain">默认域名</el-tag>
            </div>
            <div class="muted mono" style="font-size: 12px; margin-top: 2px">{{ row.shortUrl }}</div>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="76">
          <template #default="{ row }"><ModeTag :mode="row.mode" /></template>
        </el-table-column>
        <el-table-column label="目标" min-width="220">
          <template #default="{ row }">
            <div v-if="row.mode === 'image' && row.media" style="display: flex; gap: 10px; align-items: center">
              <img class="thumb" :src="appURL(row.media.previewUrl || `/_media/${row.media.publicId}`)" alt="" />
              <span class="muted">本地图片 · {{ row.media.width }}×{{ row.media.height }}</span>
            </div>
            <span v-else class="mono" style="word-break: break-all">{{ row.targetUrl }}</span>
          </template>
        </el-table-column>
        <el-table-column label="国家/地区" width="140">
          <template #default="{ row }">
            <span v-if="!row.countryAllow?.length" class="muted">不限</span>
            <template v-else>
              <el-tag v-for="c in row.countryAllow.slice(0, 3)" :key="c" size="small" effect="plain" style="margin-right: 4px">{{ c }}</el-tag>
              <span v-if="row.countryAllow.length > 3" class="muted">+{{ row.countryAllow.length - 3 }}</span>
            </template>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'" effect="light">{{ row.status === 1 ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="访问量" width="86" prop="hitCount" />
        <el-table-column label="最近访问" width="160">
          <template #default="{ row }"><span class="muted" style="font-size: 12px">{{ fmtTime(row.lastHitAt) }}</span></template>
        </el-table-column>
        <el-table-column label="操作" width="250" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button size="small" text type="primary" @click="copy(row.shortUrl)">复制</el-button>
              <el-button size="small" text @click="qrLink = row">二维码</el-button>
              <el-button size="small" text @click="router.push(`/links/${row.id}`)">详情</el-button>
              <el-button v-if="canWrite" size="small" text @click="openEdit(row)">编辑</el-button>
              <el-button v-if="canWrite" size="small" text :type="row.status === 1 ? 'warning' : 'success'" @click="toggle(row)">
                {{ row.status === 1 ? '停用' : '启用' }}
              </el-button>
              <el-button v-if="canDelete" size="small" text type="danger" @click="remove(row)">删除</el-button>
            </div>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination-row">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          background
          @current-change="load"
          @size-change="() => { page = 1; load() }"
        />
      </div>
    </div>

    <LinkFormDialog v-model="dialogOpen" :link="editing" @saved="onSaved" />

    <el-dialog :model-value="!!qrLink" title="二维码" width="380px" @update:model-value="qrLink = null">
      <div v-if="qrLink" style="text-align: center">
        <img :src="appURL(`/api/v1/links/${qrLink.id}/qrcode?size=512`)" alt="二维码" style="width: 100%; max-width: 300px" />
        <div class="mono muted" style="margin-top: 10px; word-break: break-all">{{ qrLink.shortUrl }}</div>
        <a :href="appURL(`/api/v1/links/${qrLink.id}/qrcode?size=1024`)" :download="`qrcode-${qrLink.code}.png`">
          <el-button style="margin-top: 14px">下载 PNG</el-button>
        </a>
      </div>
    </el-dialog>
  </div>
</template>
