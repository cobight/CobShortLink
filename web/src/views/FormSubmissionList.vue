<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ApiError, download } from '@/api'
import { formApi } from '@/api/forms'
import type { FormItem, FormSchemaRule, FormSubmission } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { errorText, formatUnixTime } from '@/utils/format'
import { fieldLabel, formatSubmissionValue, schemaRules } from '@/utils/form'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const canFormRead = computed(() => auth.can('form:read'))
const canSubmissionRead = computed(() => auth.can('form:submission:read'))
const canWrite = computed(() => auth.can('form:write'))
const canDelete = computed(() => auth.can('form:submission:delete'))

const formId = computed(() => Number(route.params.id))
const formDetail = ref<FormItem | null>(null)
const items = ref<FormSubmission[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const busy = ref(false)
const exporting = ref(false)
const retryBusy = ref(false)
const filters = reactive({ keyword: '' })

const detailOpen = ref(false)
const detailLoading = ref(false)
const detail = ref<FormSubmission | null>(null)
const detailError = ref('')

// tableColumns 优先按首条提交快照的 schema 生成动态列；
// 没有提交时退回表单当前 schema，若仍无规则则按提交数据字段兜底。
const tableColumns = computed<FormSchemaRule[]>(() => {
  const rules = schemaRules(items.value[0]?.schema || formDetail.value?.schema).filter(
    (rule) => typeof rule.field === 'string' && rule.field !== '',
  )
  if (rules.length) return rules
  const firstData = items.value[0]?.data
  if (!firstData) return []
  return Object.keys(firstData).map((field) => ({ type: 'input', field, title: field }))
})

function columnLabel(column: FormSchemaRule) {
  return fieldLabel(column) || column.field
}

function rowValue(row: FormSubmission, column: FormSchemaRule) {
  const rule = schemaRules(row.schema).find((item) => item.field === column.field) || column
  return formatSubmissionValue(rule, row.data?.[column.field])
}

const detailEntries = computed(() => {
  const current = detail.value
  if (!current) return []
  const entries: { field: string; label: string; value: string }[] = []
  const seen = new Set<string>()
  for (const rule of schemaRules(current.schema)) {
    if (typeof rule.field !== 'string' || !rule.field) continue
    seen.add(rule.field)
    entries.push({
      field: rule.field,
      label: fieldLabel(rule) || rule.field,
      value: formatSubmissionValue(rule, current.data?.[rule.field]),
    })
  }
  // 兼容提交快照中可能存在但 schema 未声明的字段。
  for (const field of Object.keys(current.data || {})) {
    if (seen.has(field)) continue
    entries.push({
      field,
      label: field,
      value: formatSubmissionValue(undefined, current.data?.[field]),
    })
  }
  return entries
})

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

async function exportXLSX() {
  if (exporting.value || !Number.isFinite(formId.value) || formId.value <= 0) return
  exporting.value = true
  try {
    await download(formApi.exportSubmissionsPath(formId.value))
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '导出提交记录失败'))
  } finally {
    exporting.value = false
  }
}

function notificationStatusLabel(status?: string) {
  switch (status) {
    case 'pending':
      return '待发送'
    case 'success':
      return '已发送'
    case 'failed':
      return '发送失败'
    default:
      return status || '未知状态'
  }
}

function notificationStatusType(status?: string): 'primary' | 'success' | 'info' | 'warning' | 'danger' {
  switch (status) {
    case 'success':
      return 'success'
    case 'failed':
      return 'danger'
    case 'pending':
      return 'warning'
    default:
      return 'info'
  }
}

async function openDetail(row: FormSubmission) {
  detailOpen.value = true
  detailLoading.value = true
  detailError.value = ''
  detail.value = { ...row, notification: row.notification ?? null }
  try {
    const res = await formApi.getSubmission(formId.value, row.id)
    detail.value = { ...res.submission, notification: res.notification ?? null }
  } catch (e) {
    detailError.value = errorText(e, '读取提交详情失败')
  } finally {
    detailLoading.value = false
  }
}

async function retryNotification() {
  const current = detail.value
  if (!current || retryBusy.value) return
  retryBusy.value = true
  try {
    const res = await formApi.retrySubmissionNotification(formId.value, current.id)
    detail.value = { ...current, notification: res.notification }
    if (res.notification.status === 'success') {
      ElMessage.success('企业微信通知已重新发送')
    } else {
      ElMessage.warning(
        res.notification.lastError
          ? `重试发送失败：${res.notification.lastError}`
          : '重试发送失败，请稍后再试',
      )
    }
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '重试发送企业微信通知失败'))
  } finally {
    retryBusy.value = false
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
    if (detail.value?.id === row.id) detailOpen.value = false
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
          {{ formDetail ? `表单「${formDetail.name}」` : `表单 #${route.params.id}` }} 的公开提交记录；表头与详情按提交时的字段快照展示，修改或删除前请核对记录内容。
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
        <el-button
          v-if="canSubmissionRead"
          :loading="exporting"
          data-testid="export-submissions"
          @click="exportXLSX"
        >
          <el-icon><Download /></el-icon>
          导出 XLSX
        </el-button>
      </div>

      <el-table v-loading="loading" :data="items" stripe empty-text="还没有提交记录">
        <el-table-column label="记录 ID" width="96" prop="id" />
        <el-table-column
          v-for="col in tableColumns"
          :key="col.field"
          :label="columnLabel(col)"
          :min-width="col.type === 'hidden_location' ? 360 : 160"
          show-overflow-tooltip
        >
          <template #default="{ row }">{{ rowValue(row, col) }}</template>
        </el-table-column>
        <el-table-column label="表单版本" width="96" align="center">
          <template #default="{ row }">v{{ row.formVersion }}</template>
        </el-table-column>
        <el-table-column label="修订" width="76" align="center" prop="revision" />
        <el-table-column label="来源 IP" width="140">
          <template #default="{ row }">
            <span class="mono">{{ row.ip || '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="提交时间" width="166">
          <template #default="{ row }">{{ formatUnixTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="更新时间" width="166">
          <template #default="{ row }">{{ formatUnixTime(row.updatedAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="140" fixed="right">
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

    <el-dialog v-model="detailOpen" title="提交详情" width="760px">
      <div v-loading="detailLoading">
        <el-alert v-if="detailError" :title="detailError" type="error" :closable="false" show-icon />
        <template v-else-if="detail">
          <el-descriptions :column="2" border size="small">
            <el-descriptions-item label="记录 ID">{{ detail.id }}</el-descriptions-item>
            <el-descriptions-item label="表单版本">v{{ detail.formVersion }}</el-descriptions-item>
            <el-descriptions-item label="修订">{{ detail.revision }}</el-descriptions-item>
            <el-descriptions-item label="来源 IP">
              <span class="mono">{{ detail.ip || '—' }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="提交时间">{{ formatUnixTime(detail.createdAt) }}</el-descriptions-item>
            <el-descriptions-item label="更新时间">{{ formatUnixTime(detail.updatedAt) }}</el-descriptions-item>
            <el-descriptions-item label="User-Agent" :span="2">
              <span style="word-break: break-all">{{ detail.ua || '—' }}</span>
            </el-descriptions-item>
          </el-descriptions>
          <div class="muted" style="margin: 16px 0 8px; font-size: 12px">企业微信通知</div>
          <div v-if="detail.notification" class="notification-status-card">
            <div class="notification-status-row">
              <el-tag
                size="small"
                :type="notificationStatusType(detail.notification.status)"
                effect="light"
                data-testid="notification-status-tag"
              >
                {{ notificationStatusLabel(detail.notification.status) }}
              </el-tag>
              <span class="muted">
                发送尝试 {{ detail.notification.attempts }} 次
                <template v-if="detail.notification.responseCode">
                  · 响应码 {{ detail.notification.responseCode }}
                </template>
              </span>
              <span class="muted">更新于 {{ formatUnixTime(detail.notification.updatedAt) }}</span>
              <el-button
                v-if="canWrite && detail.notification.status === 'failed'"
                size="small"
                type="primary"
                plain
                :loading="retryBusy"
                data-testid="retry-notification"
                @click="retryNotification"
              >
                重试发送
              </el-button>
            </div>
            <div
              v-if="detail.notification.lastError"
              class="notification-error-text"
              data-testid="notification-last-error"
            >
              失败原因：{{ detail.notification.lastError }}
            </div>
          </div>
          <div v-else class="notification-empty muted" data-testid="notification-empty">
            该提交未触发企业微信通知（未启用通知或历史提交）。仅新增提交会触发通知，修改提交不会重复发送。
          </div>
          <div class="muted" style="margin: 16px 0 8px; font-size: 12px">位置范围验证</div>
          <div v-if="detail.locationVerification" class="location-verification-card" data-testid="submission-location-verification">
            <div class="notification-status-row">
              <el-tag type="success" size="small" effect="light">已验证</el-tag>
              <span class="muted">
                验证坐标（GCJ-02）：{{ detail.locationVerification.lat }}, {{ detail.locationVerification.lng }}
              </span>
            </div>
            <div class="muted" style="margin-top: 6px; font-size: 12px; line-height: 1.8">
              定位精度：±{{ detail.locationVerification.accuracyMeters }} 米 ·
              距中心点约 {{ detail.locationVerification.distanceMeters }} 米 ·
              验证时间：{{ formatUnixTime(detail.locationVerification.verifiedAt) }} ·
              凭证过期：{{ formatUnixTime(detail.locationVerification.expiresAt) }}
            </div>
          </div>
          <div v-else class="notification-empty muted" data-testid="submission-location-verification-empty">
            该提交未经过位置范围验证（表单未启用位置门禁或历史提交）。
          </div>
          <div class="muted" style="margin: 16px 0 8px; font-size: 12px">提交内容（按提交时的字段顺序展示）</div>
          <el-descriptions v-if="detailEntries.length" :column="1" border size="small">
            <el-descriptions-item v-for="entry in detailEntries" :key="entry.field" :label="entry.label">
              <span style="white-space: pre-wrap; word-break: break-word">{{ entry.value }}</span>
            </el-descriptions-item>
          </el-descriptions>
          <div v-else class="muted">（无字段数据）</div>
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
.notification-status-card {
  padding: 10px 12px;
  border: 1px solid var(--hb-border);
  border-radius: 8px;
  background: #f8fafc;
}

.notification-status-row {
  display: flex;
  align-items: center;
  gap: 8px 12px;
  flex-wrap: wrap;
  font-size: 12px;
}

.notification-status-row .el-button {
  margin-left: auto;
}

.notification-error-text {
  margin-top: 8px;
  color: #b91c1c;
  font-size: 12px;
  line-height: 1.6;
  word-break: break-word;
}

.location-verification-card {
  padding: 10px 12px;
  border: 1px solid var(--hb-border);
  border-radius: 8px;
  background: var(--el-fill-color-blank);
}
.notification-empty {
  padding: 10px 12px;
  border: 1px dashed var(--hb-border);
  border-radius: 8px;
  background: #fafbfc;
  font-size: 12px;
  line-height: 1.6;
}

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
