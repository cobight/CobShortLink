<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ApiError } from '@/api'
import { formApi } from '@/api/forms'
import type { FormItem, FormSubmission } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { errorText, formatUnixTime } from '@/utils/format'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const canFormRead = computed(() => auth.can('form:read'))
const canDelete = computed(() => auth.can('form:submission:delete'))

const formId = computed(() => Number(route.params.id))
const formDetail = ref<FormItem | null>(null)
const items = ref<FormSubmission[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const busy = ref(false)
const filters = reactive({ keyword: '' })

const detailOpen = ref(false)
const detailLoading = ref(false)
const detail = ref<FormSubmission | null>(null)
const detailError = ref('')

function fieldTitle(row: FormSubmission, field: string) {
  const rule = row.schema?.rules?.find((item) => item.field === field)
  return (rule?.title as string) || field
}

function formatValue(value: any): string {
  if (value === undefined || value === null) return '—'
  if (typeof value === 'boolean') return value ? '是' : '否'
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}

function summary(row: FormSubmission) {
  const entries = Object.entries(row.data || {})
  if (!entries.length) return '（空）'
  const labels = entries.slice(0, 3).map(([key, value]) => {
    return `${fieldTitle(row, key)}：${formatValue(value)}`
  })
  return entries.length > 3 ? `${labels.join('；')} 等 ${entries.length} 项` : labels.join('；')
}

async function load() {
  if (!Number.isFinite(formId.value) || formId.value <= 0) {
    ElMessage.error('表单 ID 不合法')
    return
  }
  loading.value = true
  try {
    const res = await formApi.listSubmissions(formId.value, {
      keyword: filters.keyword.trim(),
      page: page.value,
      pageSize: pageSize.value,
    })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    ElMessage.error(errorText(e, '加载提交记录失败'))
  } finally {
    loading.value = false
  }
}

async function loadForm() {
  if (!canFormRead.value || !Number.isFinite(formId.value) || formId.value <= 0) return
  try {
    const res = await formApi.getForm(formId.value)
    formDetail.value = res.form
  } catch {
    formDetail.value = null
  }
}

function search() {
  page.value = 1
  load()
}

function reset() {
  filters.keyword = ''
  search()
}

function goBack() {
  if (canFormRead.value) router.push('/forms')
  else router.back()
}

async function openDetail(row: FormSubmission) {
  detailOpen.value = true
  detailLoading.value = true
  detailError.value = ''
  detail.value = row
  try {
    const res = await formApi.getSubmission(formId.value, row.id)
    detail.value = res.submission
  } catch (e) {
    detailError.value = errorText(e, '读取提交详情失败')
  } finally {
    detailLoading.value = false
  }
}

async function remove(row: FormSubmission) {
  if (busy.value) return
  busy.value = true
  try {
    await ElMessageBox.confirm(`确定删除提交记录 #${row.id} 吗？此操作不可恢复。`, '删除提交记录', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
    await formApi.deleteSubmission(formId.value, row.id)
    ElMessage.success('提交记录已删除')
    if (items.value.length === 1 && page.value > 1) page.value -= 1
    load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '删除提交记录失败'))
    }
  } finally {
    busy.value = false
  }
}

watch(
  () => route.params.id,
  () => {
    page.value = 1
    formDetail.value = null
    load()
    loadForm()
  },
)

onMounted(() => {
  load()
  loadForm()
})
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">提交记录</h1>
        <p class="page-subtitle">
          {{ formDetail ? `表单「${formDetail.name}」` : `表单 #${route.params.id}` }} 的公开提交记录；修改或删除前请核对记录内容。
        </p>
      </div>
      <el-button @click="goBack">返回</el-button>
    </div>

    <div class="card">
      <div class="toolbar filter-bar">
        <el-input
          v-model="filters.keyword"
          placeholder="搜索提交内容"
          clearable
          @keyup.enter="search"
        />
        <el-button type="primary" @click="search">
          <el-icon><Search /></el-icon>
          搜索
        </el-button>
        <el-button @click="reset">重置</el-button>
      </div>

      <el-table v-loading="loading" :data="items" stripe empty-text="还没有提交记录">
        <el-table-column label="记录 ID" width="100" prop="id" />
        <el-table-column label="提交内容" min-width="260">
          <template #default="{ row }">
            <span>{{ summary(row) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="表单版本" width="100" align="center">
          <template #default="{ row }">v{{ row.formVersion }}</template>
        </el-table-column>
        <el-table-column label="修订" width="80" align="center" prop="revision" />
        <el-table-column label="来源 IP" width="150">
          <template #default="{ row }">
            <span class="mono">{{ row.ip || '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="提交时间" width="170">
          <template #default="{ row }">{{ formatUnixTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button size="small" text @click="openDetail(row)">查看</el-button>
              <el-button v-if="canDelete" size="small" text type="danger" :disabled="busy" @click="remove(row)">
                删除
              </el-button>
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
          @size-change="search"
          @current-change="load"
        />
      </div>
    </div>

    <el-dialog v-model="detailOpen" title="提交详情" width="720px">
      <div v-loading="detailLoading">
        <el-alert v-if="detailError" :title="detailError" type="error" :closable="false" show-icon />
        <template v-else-if="detail">
          <el-descriptions :column="2" border size="small">
            <el-descriptions-item label="记录 ID">{{ detail.id }}</el-descriptions-item>
            <el-descriptions-item label="表单版本">v{{ detail.formVersion }}</el-descriptions-item>
            <el-descriptions-item label="修订">{{ detail.revision }}</el-descriptions-item>
            <el-descriptions-item label="提交时间">{{ formatUnixTime(detail.createdAt) }}</el-descriptions-item>
            <el-descriptions-item label="更新时间">{{ formatUnixTime(detail.updatedAt) }}</el-descriptions-item>
            <el-descriptions-item label="来源 IP">
              <span class="mono">{{ detail.ip || '—' }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="User-Agent" :span="2">
              <span style="word-break: break-all">{{ detail.ua || '—' }}</span>
            </el-descriptions-item>
          </el-descriptions>
          <div class="muted" style="margin: 16px 0 8px; font-size: 12px">提交内容</div>
          <el-descriptions :column="1" border size="small">
            <el-descriptions-item
              v-for="[key, value] in Object.entries(detail.data || {})"
              :key="key"
              :label="fieldTitle(detail, key)"
            >
              {{ formatValue(value) }}
            </el-descriptions-item>
          </el-descriptions>
          <div v-if="!Object.keys(detail.data || {}).length" class="muted">（无字段数据）</div>
          <div class="muted" style="margin: 16px 0 8px; font-size: 12px">原始数据 JSON</div>
          <pre class="schema-preview">{{ JSON.stringify(detail.data, null, 2) }}</pre>
        </template>
      </div>
      <template #footer>
        <el-button @click="detailOpen = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.schema-preview {
  margin: 0;
  padding: 12px;
  max-height: 260px;
  overflow: auto;
  border-radius: 8px;
  background: #f6f8fa;
  border: 1px solid var(--hb-border);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
