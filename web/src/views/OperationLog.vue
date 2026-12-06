<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, ApiError, download } from '@/api'
import type { LinkOperation, LinkSnapshot, Paged } from '@/types'
import { useAuthStore } from '@/stores/auth'
import DomainSelect from '@/components/DomainSelect.vue'

const auth = useAuthStore()
const canRestore = computed(() => auth.can('link:restore'))

const items = ref<LinkOperation[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const range = ref<[Date, Date] | null>(null)
const filters = reactive({ action: '', keyword: '', domainId: null as number | null })

const detail = ref<LinkOperation | null>(null)
const detailOpen = ref(false)
const restoringId = ref(0)
const exportingId = ref(0)

interface Query {
  action?: string
  keyword?: string
  domainId?: number | null
  from?: number
  to?: number
  page?: number
  pageSize?: number
}

function query(): Query {
  const q: Query = {
    action: filters.action,
    keyword: filters.keyword.trim(),
    domainId: filters.domainId,
    page: page.value,
    pageSize: pageSize.value,
  }
  if (range.value?.[0]) q.from = Math.floor(range.value[0].getTime() / 1000)
  if (range.value?.[1]) q.to = Math.floor(new Date(range.value[1]).setHours(23, 59, 59, 999) / 1000)
  return q
}

async function load() {
  loading.value = true
  try {
    const res = await api.get<Paged<LinkOperation>>('/api/v1/link-operations', query() as Record<string, unknown>)
    items.value = res.items
    total.value = res.total
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '加载操作记录失败')
  } finally {
    loading.value = false
  }
}

function search() {
  page.value = 1
  load()
}

function reset() {
  filters.action = ''
  filters.keyword = ''
  filters.domainId = null
  range.value = null
  search()
}

function fmt(ts?: number) {
  if (!ts) return '—'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}

const actionText: Record<string, string> = { create: '新增', update: '修改', delete: '删除', restore: '恢复' }
const actionType: Record<string, string> = { create: 'success', update: 'warning', delete: 'danger', restore: 'primary' }

function actionLabel(action: string) {
  return actionText[action] || action
}

function actionTag(action: string) {
  return actionType[action] || 'info'
}

function modeText(mode?: string) {
  if (mode === 'image') return '图片'
  if (mode === 'redirect') return '跳转'
  return '—'
}

function statusText(status?: number) {
  return status === 1 ? '启用' : '停用'
}

function codeLabel(op: LinkOperation) {
  if (op.code) return op.code
  if (op.itemCount > 1) return `批量 × ${op.itemCount}`
  return '—'
}

function targetLabel(op: LinkOperation) {
  const target = op.targetUrl || op.after?.targetUrl || op.before?.targetUrl || ''
  if ((op.mode || op.after?.mode || op.before?.mode) === 'image') return '本地图片'
  return target || '—'
}

function openDetail(op: LinkOperation) {
  detail.value = op
  detailOpen.value = true
}

function snapshotValue(snap: LinkSnapshot | undefined, key: keyof LinkSnapshot): string {
  if (!snap) return '—'
  const value = snap[key]
  if (value === undefined || value === null || value === '') return '—'
  if (key === 'mode') return modeText(String(value))
  if (key === 'status') return statusText(Number(value))
  if (key === 'expiresAt') return fmt(Number(value))
  if (key === 'countryAllow') {
    const list = value as string[]
    return list.length ? list.join('、') : '不限'
  }
  return String(value)
}

interface DiffRow {
  label: string
  before: string
  after: string
}

const diffRows = computed<DiffRow[]>(() => {
  const op = detail.value
  if (!op || op.action !== 'update') return []
  const fields: [string, keyof LinkSnapshot][] = [
    ['短码', 'code'],
    ['域名', 'domainHost'],
    ['类型', 'mode'],
    ['目标地址', 'targetUrl'],
    ['标题', 'title'],
    ['状态', 'status'],
    ['过期时间', 'expiresAt'],
    ['国家/地区', 'countryAllow'],
  ]
  return fields.map(([label, key]) => ({
    label,
    before: snapshotValue(op.before, key),
    after: snapshotValue(op.after, key),
  }))
})

async function exportCSV(op: LinkOperation) {
  if (exportingId.value) return
  exportingId.value = op.id
  try {
    await download(`/api/v1/link-operations/${op.id}/csv`)
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '导出失败')
  } finally {
    exportingId.value = 0
  }
}

async function restore(op: LinkOperation) {
  if (restoringId.value) return
  restoringId.value = op.id
  try {
    await ElMessageBox.confirm(
      `将按删除前快照重新创建 ${op.domainHost}/${op.code}。若短码已被占用，恢复会失败且不会覆盖现有链接。`,
      '尝试恢复',
      { type: 'warning', confirmButtonText: '恢复', cancelButtonText: '取消' },
    )
    const res = await api.post(`/api/v1/link-operations/${op.id}/restore`)
    ElMessage.success(`已恢复：${res.link.shortUrl}`)
    detailOpen.value = false
    load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(e instanceof ApiError ? e.message : '恢复失败')
  } finally {
    restoringId.value = 0
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">操作记录</h1>
        <p class="page-subtitle">记录链接的新增、修改与删除；批量创建可导出 CSV，单条删除可尝试恢复。</p>
      </div>
    </div>

    <div class="card">
      <div class="filter-bar" style="margin-bottom: 16px">
        <DomainSelect v-model="filters.domainId" include-all style="width: 180px" @change="search" />
        <el-select v-model="filters.action" placeholder="全部操作" clearable style="width: 130px" @change="search">
          <el-option value="create" label="新增" />
          <el-option value="update" label="修改" />
          <el-option value="delete" label="删除" />
          <el-option value="restore" label="恢复" />
        </el-select>
        <el-input v-model="filters.keyword" placeholder="搜索短码 / 标题 / 操作人 / 批次" clearable style="width: 260px" @keyup.enter="search" />
        <el-date-picker v-model="range" type="daterange" start-placeholder="开始日期" end-placeholder="结束日期" style="width: 250px" @change="search" />
        <el-button @click="search"><el-icon><Search /></el-icon>查询</el-button>
        <el-button text @click="reset">重置</el-button>
      </div>

      <el-table v-loading="loading" :data="items" stripe empty-text="没有操作记录">
        <el-table-column label="时间" width="170">
          <template #default="{ row }">{{ fmt(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="86">
          <template #default="{ row }">
            <el-tag size="small" :type="actionTag(row.action)" effect="light">{{ actionLabel(row.action) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作人" width="120" show-overflow-tooltip prop="actorName" />
        <el-table-column label="域名 / 短码" min-width="210">
          <template #default="{ row }">
            <div class="mono">{{ row.domainHost }}</div>
            <div class="muted mono" style="font-size: 12px">{{ codeLabel(row) }}</div>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="76">
          <template #default="{ row }">{{ modeText(row.mode || row.after?.mode || row.before?.mode) }}</template>
        </el-table-column>
        <el-table-column label="目标 / 标题" min-width="230">
          <template #default="{ row }">
            <div class="mono" style="word-break: break-all">{{ targetLabel(row) }}</div>
            <div v-if="row.title" class="muted" style="font-size: 12px">{{ row.title }}</div>
          </template>
        </el-table-column>
        <el-table-column label="数量" width="70" prop="itemCount" />
        <el-table-column label="操作" width="250" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button size="small" text @click="openDetail(row)">详情</el-button>
              <el-button v-if="row.action === 'create' && row.items?.length" size="small" text type="primary" :loading="exportingId === row.id" @click="exportCSV(row)">
                下载 CSV
              </el-button>
              <el-button v-if="row.canRestore && canRestore" size="small" text type="warning" :loading="restoringId === row.id" @click="restore(row)">尝试恢复</el-button>
              <el-tag v-else-if="row.action === 'delete' && row.restoredAt" size="small" type="success" effect="plain">已恢复</el-tag>
            </div>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination-row">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[20, 50, 100, 200]"
          layout="total, sizes, prev, pager, next"
          background
          @current-change="load"
          @size-change="() => { page = 1; load() }"
        />
      </div>
    </div>

    <el-dialog v-model="detailOpen" title="操作详情" width="760px">
      <template v-if="detail">
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item label="操作">{{ actionLabel(detail.action) }}</el-descriptions-item>
          <el-descriptions-item label="操作人">{{ detail.actorName || '—' }}</el-descriptions-item>
          <el-descriptions-item label="时间">{{ fmt(detail.createdAt) }}</el-descriptions-item>
          <el-descriptions-item label="数量">{{ detail.itemCount }}</el-descriptions-item>
          <el-descriptions-item label="域名">{{ detail.domainHost || '—' }}</el-descriptions-item>
          <el-descriptions-item label="短码">{{ codeLabel(detail) }}</el-descriptions-item>
          <el-descriptions-item label="类型">{{ modeText(detail.mode || detail.after?.mode || detail.before?.mode) }}</el-descriptions-item>
          <el-descriptions-item label="状态">{{ statusText(detail.status || detail.after?.status || detail.before?.status) }}</el-descriptions-item>
          <el-descriptions-item label="批次" :span="2">{{ detail.batchId || '—' }}</el-descriptions-item>
          <el-descriptions-item v-if="detail.restoredAt" label="恢复时间" :span="2">{{ fmt(detail.restoredAt) }}</el-descriptions-item>
        </el-descriptions>

        <template v-if="detail.action === 'update'">
          <h4 style="margin: 18px 0 10px">修改对比</h4>
          <el-table :data="diffRows" border size="small">
            <el-table-column label="字段" width="120" prop="label" />
            <el-table-column label="修改前" prop="before" />
            <el-table-column label="修改后" prop="after" />
          </el-table>
        </template>

        <template v-else-if="detail.items?.length">
          <h4 style="margin: 18px 0 10px">链接明细</h4>
          <el-table :data="detail.items" stripe size="small" max-height="320">
            <el-table-column label="短码" width="140">
              <template #default="{ row }"><span class="mono">{{ row.code }}</span></template>
            </el-table-column>
            <el-table-column label="短链" min-width="240">
              <template #default="{ row }"><span class="mono">{{ row.shortUrl }}</span></template>
            </el-table-column>
            <el-table-column label="状态" width="80">
              <template #default="{ row }">{{ statusText(row.status) }}</template>
            </el-table-column>
          </el-table>
        </template>

        <template v-else-if="detail.before">
          <h4 style="margin: 18px 0 10px">删除前快照</h4>
          <el-descriptions :column="2" border size="small">
            <el-descriptions-item label="短码">{{ snapshotValue(detail.before, 'code') }}</el-descriptions-item>
            <el-descriptions-item label="类型">{{ snapshotValue(detail.before, 'mode') }}</el-descriptions-item>
            <el-descriptions-item label="目标地址" :span="2">{{ snapshotValue(detail.before, 'targetUrl') }}</el-descriptions-item>
            <el-descriptions-item label="标题" :span="2">{{ snapshotValue(detail.before, 'title') }}</el-descriptions-item>
            <el-descriptions-item label="状态">{{ snapshotValue(detail.before, 'status') }}</el-descriptions-item>
            <el-descriptions-item label="过期时间">{{ snapshotValue(detail.before, 'expiresAt') }}</el-descriptions-item>
          </el-descriptions>
        </template>
      </template>
      <template #footer>
        <el-button v-if="detail?.action === 'create' && detail.items?.length" :loading="exportingId === detail?.id" @click="exportCSV(detail!)">下载 CSV</el-button>
        <el-button v-if="detail?.canRestore && canRestore" type="warning" :loading="restoringId === detail?.id" @click="restore(detail!)">尝试恢复</el-button>
        <el-button type="primary" @click="detailOpen = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>
