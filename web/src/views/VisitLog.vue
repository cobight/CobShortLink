<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, ApiError, download } from '@/api'
import type { Paged, Visit } from '@/types'
import { useAuthStore } from '@/stores/auth'
import DomainSelect from '@/components/DomainSelect.vue'

const auth = useAuthStore()
const canExport = computed(() => auth.can('visit:export'))
const canClear = computed(() => auth.can('visit:delete'))

const items = ref<Visit[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const exporting = ref(false)
const clearing = ref(false)
const range = ref<[Date, Date] | null>(null)
const filters = reactive({ domainId: null as number | null, ip: '', country: '', result: '' })

interface Query {
  domainId?: number | null
  ip?: string
  country?: string
  result?: string
  from?: number
  to?: number
  page?: number
  pageSize?: number
}

function query(): Query {
  const q: Query = {
    domainId: filters.domainId,
    ip: filters.ip.trim(),
    country: filters.country.trim().toUpperCase(),
    result: filters.result,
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
    const res = await api.get<Paged<Visit>>('/api/v1/visits', query() as Record<string, unknown>)
    items.value = res.items
    total.value = res.total
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '加载访问日志失败')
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
  filters.ip = ''
  filters.country = ''
  filters.result = ''
  range.value = null
  search()
}

function fmt(ts: number) {
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}

function resultText(r: string) {
  return { hit: '成功', blocked: '国家拦截', disabled: '已停用', expired: '已过期', error: '错误' }[r] || r
}

function resultType(r: string) {
  return r === 'hit' ? 'success' : r === 'blocked' ? 'warning' : r === 'error' ? 'danger' : 'info'
}

async function exportCSV() {
  if (exporting.value) return
  exporting.value = true
  try {
    const q: Record<string, unknown> = { ...query() }
    delete q.page
    delete q.pageSize
    await download('/api/v1/visits/export', q)
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '导出失败')
  } finally {
    exporting.value = false
  }
}

async function clear() {
  if (clearing.value) return
  clearing.value = true
  try {
    await ElMessageBox.confirm('将删除当前筛选范围内的访问日志，此操作不可恢复。', '清空访问日志', {
      type: 'warning',
      confirmButtonText: '清空',
      cancelButtonText: '取消',
    })
    const q: Record<string, unknown> = { ...query() }
    delete q.page
    delete q.pageSize
    const res = await api.post('/api/v1/visits/clear', q)
    ElMessage.success(`已删除 ${res.removed} 条日志`)
    load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(e instanceof ApiError ? e.message : '清空失败')
  } finally {
    clearing.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">访问日志</h1>
        <p class="page-subtitle">记录每一次短链请求的 IP、来源、国家、UA 与结果；IP 为空时记为“未知”。</p>
      </div>
      <div style="display: flex; gap: 8px">
        <el-button v-if="canExport" :loading="exporting" @click="exportCSV"><el-icon><Download /></el-icon>导出 CSV</el-button>
        <el-button v-if="canClear" type="danger" plain :loading="clearing" @click="clear"><el-icon><Delete /></el-icon>清空</el-button>
      </div>
    </div>

    <div class="card">
      <div class="filter-bar" style="margin-bottom: 16px">
        <DomainSelect v-model="filters.domainId" include-all style="width: 180px" @change="search" />
        <el-input v-model="filters.ip" placeholder="精确 IP" clearable style="width: 160px" @keyup.enter="search" />
        <el-input v-model="filters.country" placeholder="国家代码，如 CN" clearable style="width: 150px" @keyup.enter="search" />
        <el-select v-model="filters.result" placeholder="全部结果" clearable style="width: 130px" @change="search">
          <el-option value="hit" label="成功" />
          <el-option value="blocked" label="国家拦截" />
          <el-option value="disabled" label="已停用" />
          <el-option value="expired" label="已过期" />
          <el-option value="error" label="错误" />
        </el-select>
        <el-date-picker v-model="range" type="daterange" start-placeholder="开始日期" end-placeholder="结束日期" style="width: 250px" @change="search" />
        <el-button @click="search"><el-icon><Search /></el-icon>查询</el-button>
        <el-button text @click="reset">重置</el-button>
      </div>

      <el-table v-loading="loading" :data="items" stripe empty-text="没有访问记录">
        <el-table-column label="时间" width="170">
          <template #default="{ row }">{{ fmt(row.visitedAt) }}</template>
        </el-table-column>
        <el-table-column label="域名 / 短码" min-width="180">
          <template #default="{ row }">
            <div class="mono">{{ row.domainHost }}</div>
            <div class="muted mono" style="font-size: 12px">/{{ row.linkCode }}</div>
          </template>
        </el-table-column>
        <el-table-column label="IP" min-width="130">
          <template #default="{ row }">{{ row.ip || '未知' }}</template>
        </el-table-column>
        <el-table-column label="来源" width="150">
          <template #default="{ row }"><span class="mono" style="font-size: 12px">{{ row.ipSource || 'none' }}</span></template>
        </el-table-column>
        <el-table-column label="国家/地区" width="130">
          <template #default="{ row }">{{ row.country || '未知' }} <span class="muted">{{ row.countryCode }}</span></template>
        </el-table-column>
        <el-table-column label="结果" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="resultType(row.result)" effect="light">{{ resultText(row.result) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="返回码" width="78" prop="statusCode" />
        <el-table-column label="User-Agent" min-width="200" show-overflow-tooltip prop="ua" />
        <el-table-column label="Referer" min-width="160" show-overflow-tooltip prop="referer" />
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
  </div>
</template>
