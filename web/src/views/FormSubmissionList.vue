<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ApiError, download } from '@/api'
import { formApi, type SubmissionStatusFilter } from '@/api/forms'
import type { FormItem, FormSchemaRule, FormSubmission } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { errorText, formatUnixTime } from '@/utils/format'
import { fieldLabel, formatSubmissionValue, schemaRules } from '@/utils/form'
import ManualSubmissionDialog from '@/components/ManualSubmissionDialog.vue'
import SubmissionLogDrawer from '@/components/SubmissionLogDrawer.vue'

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
const actionBusyId = ref<number | null>(null)
const exporting = ref(false)
const retryBusy = ref(false)
const filters = reactive<{ keyword: string; status: SubmissionStatusFilter }>({
  keyword: '',
  status: 'active',
})
const range = ref<[Date, Date] | null>(null)

const manualOpen = ref(false)
const logOpen = ref(false)
const logSubmission = ref<FormSubmission | null>(null)
const logDrawerRef = ref<InstanceType<typeof SubmissionLogDrawer> | null>(null)

const detailOpen = ref(false)
const detailLoading = ref(false)
const detail = ref<FormSubmission | null>(null)
const detailError = ref('')

// 手动录入与恢复强制要求当前用户是表单创建者（后端仍会再次校验）。
const isFormCreator = computed(() => {
  const uid = auth.user?.id
  const ownerId = formDetail.value?.createdBy
  return typeof uid === 'number' && typeof ownerId === 'number' && uid === ownerId
})
const canManualCreate = computed(() => isFormCreator.value && canWrite.value)
const canRestore = computed(() => isFormCreator.value && canWrite.value)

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

function isDeleted(row?: FormSubmission | null): boolean {
  return !!row && typeof row.deletedAt === 'number' && row.deletedAt > 0
}

function sourceLabel(row?: FormSubmission | null): string {
  return row?.source === 'manual' ? '手动录入' : '公开填写'
}

function rowClassName({ row }: { row: FormSubmission }) {
  return isDeleted(row) ? 'row-deleted' : ''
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

function buildQuery(): Record<string, unknown> {
  const query: Record<string, unknown> = {
    keyword: filters.keyword.trim(),
    status: filters.status,
    page: page.value,
    pageSize: pageSize.value,
  }
  if (range.value?.[0]) query.from = Math.floor(range.value[0].getTime() / 1000)
  if (range.value?.[1]) {
    query.to = Math.floor(new Date(range.value[1]).setHours(23, 59, 59, 999) / 1000)
  }
  return query
}

async function load() {
  if (!Number.isFinite(formId.value) || formId.value <= 0) {
    ElMessage.error('表单 ID 不合法')
    return
  }
  loading.value = true
  try {
    const res = await formApi.listSubmissions(formId.value, buildQuery() as any)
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
  filters.status = 'active'
  range.value = null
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
    await download(formApi.exportSubmissionsPath(formId.value, filters.status))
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
    detailError.value = e instanceof ApiError ? e.message : errorText(e, '读取提交详情失败')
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
    await ElMessageBox.confirm(
      `确定删除提交记录 #${row.id} 吗？记录将逻辑删除并保留操作日志，可在「已删除」筛选中由表单创建者恢复。`,
      '删除提交记录',
      {
        type: 'warning',
        confirmButtonText: '删除',
        cancelButtonText: '取消',
      },
    )
    await formApi.deleteSubmission(formId.value, row.id)
    ElMessage.success('提交记录已删除')
    if (detail.value?.id === row.id) detailOpen.value = false
    if (items.value.length === 1 && page.value > 1) page.value -= 1
    await load()
    if (logOpen.value && logSubmission.value?.id === row.id) {
      await logDrawerRef.value?.reload()
    }
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '删除提交记录失败'))
    }
  } finally {
    busy.value = false
  }
}

async function restore(row: FormSubmission) {
  if (actionBusyId.value !== null || !canRestore.value) return
  actionBusyId.value = row.id
  try {
    await ElMessageBox.confirm(
      `确定恢复提交记录 #${row.id} 吗？恢复后公开接口将按原编辑凭证与表单规则恢复可用。`,
      '恢复提交记录',
      {
        type: 'info',
        confirmButtonText: '恢复',
        cancelButtonText: '取消',
      },
    )
    const res = await formApi.restoreSubmission(formId.value, row.id)
    ElMessage.success('提交记录已恢复')
    if (detail.value?.id === row.id) detail.value = { ...detail.value, ...res.submission }
    if (items.value.length === 1 && page.value > 1 && filters.status === 'deleted') {
      page.value -= 1
    }
    await load()
    if (logOpen.value && logSubmission.value?.id === row.id) {
      await logDrawerRef.value?.reload()
    }
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '恢复提交记录失败'))
    }
  } finally {
    actionBusyId.value = null
  }
}

function openManual() {
  if (!canManualCreate.value) return
  manualOpen.value = true
}

async function onManualCreated(_submission: FormSubmission) {
  // 新记录为正常状态，切回正常筛选并回到第一页以便立即看到。
  filters.status = 'active'
  page.value = 1
  await load()
}

function openLogs(row: FormSubmission) {
  logSubmission.value = row
  logOpen.value = true
}

watch(
  () => route.params.id,
  () => {
    page.value = 1
    formDetail.value = null
    logOpen.value = false
    logSubmission.value = null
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
          {{ formDetail ? `表单「${formDetail.name}」` : `表单 #${route.params.id}` }} 的提交记录；支持手动录入、逻辑删除/恢复与操作日志，表头与详情按提交时的字段快照展示。
        </p>
      </div>
      <div class="header-actions">
        <el-button
          v-if="canManualCreate"
          type="primary"
          data-testid="manual-entry"
          @click="openManual"
        >
          <el-icon><Plus /></el-icon>
          手动录入
        </el-button>
        <el-button @click="goBack">返回</el-button>
      </div>
    </div>

    <div class="card">
      <div class="toolbar filter-bar">
        <el-input
          v-model="filters.keyword"
          placeholder="搜索提交内容"
          clearable
          data-testid="submission-keyword"
          @keyup.enter="search"
        />
        <el-select
          v-model="filters.status"
          data-testid="submission-status-filter"
          aria-label="记录状态筛选"
          @change="search"
        >
          <el-option label="正常记录" value="active" />
          <el-option label="已删除" value="deleted" />
          <el-option label="全部记录" value="all" />
        </el-select>
        <el-date-picker
          v-model="range"
          type="daterange"
          start-placeholder="提交开始日期"
          end-placeholder="提交结束日期"
          style="width: 250px"
          data-testid="submission-date-range"
          @change="search"
        />
        <el-button type="primary" data-testid="submission-search" @click="search">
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

      <el-table
        v-loading="loading"
        :data="items"
        stripe
        :row-class-name="rowClassName"
        empty-text="还没有提交记录"
      >
        <el-table-column label="记录 ID" width="96" prop="id" />
        <el-table-column label="来源" width="120">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.source === 'manual' ? 'warning' : 'info'"
              effect="plain"
            >
              {{ sourceLabel(row) }}
            </el-tag>
            <div v-if="row.source === 'manual' && row.createdByName" class="cell-meta muted">
              录入人：{{ row.createdByName }}
            </div>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="190">
          <template #default="{ row }">
            <template v-if="isDeleted(row)">
              <el-tag size="small" type="danger" effect="light" data-testid="deleted-tag">
                已删除
              </el-tag>
              <div class="cell-meta deleted-meta">
                <div v-if="row.deletedByName">删除人：{{ row.deletedByName }}</div>
                <div>删除时间：{{ formatUnixTime(row.deletedAt) }}</div>
              </div>
            </template>
            <el-tag v-else size="small" type="success" effect="plain">正常</el-tag>
          </template>
        </el-table-column>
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
        <el-table-column label="操作" width="230" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button size="small" text @click="openDetail(row)">查看</el-button>
              <el-button
                v-if="canSubmissionRead"
                size="small"
                text
                data-testid="submission-logs-btn"
                @click="openLogs(row)"
              >
                操作日志
              </el-button>
              <template v-if="isDeleted(row)">
                <el-button
                  v-if="canRestore"
                  size="small"
                  text
                  type="primary"
                  :loading="actionBusyId === row.id"
                  data-testid="restore-submission"
                  @click="restore(row)"
                >
                  恢复
                </el-button>
              </template>
              <template v-else>
                <el-button
                  v-if="canDelete"
                  size="small"
                  text
                  type="danger"
                  :disabled="busy"
                  data-testid="delete-submission"
                  @click="remove(row)"
                >
                  删除
                </el-button>
              </template>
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

    <el-dialog v-model="detailOpen" title="提交详情" width="min(800px, 94vw)">
      <div v-loading="detailLoading">
        <el-alert v-if="detailError" :title="detailError" type="error" :closable="false" show-icon />
        <template v-else-if="detail">
          <el-alert
            v-if="isDeleted(detail)"
            title="该提交记录已逻辑删除，公开接口不可访问；表单创建者可在「已删除」筛选中恢复。"
            type="error"
            :closable="false"
            show-icon
            class="deleted-alert"
            data-testid="detail-deleted-alert"
          />
          <el-descriptions :column="2" border size="small">
            <el-descriptions-item label="记录 ID">{{ detail.id }}</el-descriptions-item>
            <el-descriptions-item label="表单版本">v{{ detail.formVersion }}</el-descriptions-item>
            <el-descriptions-item label="修订">{{ detail.revision }}</el-descriptions-item>
            <el-descriptions-item label="来源">{{ sourceLabel(detail) }}</el-descriptions-item>
            <el-descriptions-item label="录入人">
              {{ detail.createdByName || '—' }}
            </el-descriptions-item>
            <el-descriptions-item label="来源 IP">
              <span class="mono">{{ detail.ip || '—' }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="提交时间">{{ formatUnixTime(detail.createdAt) }}</el-descriptions-item>
            <el-descriptions-item label="更新时间">{{ formatUnixTime(detail.updatedAt) }}</el-descriptions-item>
            <el-descriptions-item v-if="isDeleted(detail)" label="删除信息" :span="2">
              <el-tag size="small" type="danger" effect="light">已删除</el-tag>
              <span class="deleted-detail-text">
                删除人：{{ detail.deletedByName || '—' }} · 删除时间：{{ formatUnixTime(detail.deletedAt) }}
              </span>
            </el-descriptions-item>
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
            该提交未触发企业微信通知（未启用通知、手动录入未勾选或历史提交）。仅新增提交可触发通知，修改提交不会重复发送。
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

    <ManualSubmissionDialog v-model="manualOpen" :form="formDetail" @created="onManualCreated" />
    <SubmissionLogDrawer
      ref="logDrawerRef"
      v-model="logOpen"
      :form-id="formId"
      :submission-id="logSubmission?.id ?? null"
      :title="logSubmission ? `操作日志 · 记录 #${logSubmission.id}` : '操作日志'"
    />
  </div>
</template>

<style scoped>
.header-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.cell-meta {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
}

.deleted-meta {
  color: #b91c1c;
}

.deleted-alert {
  margin-bottom: 12px;
}

.deleted-detail-text {
  margin-left: 8px;
  font-size: 12px;
}

:deep(.row-deleted) {
  --el-table-tr-bg-color: #fff7f7;
}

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

@media (max-width: 720px) {
  .filter-bar .el-input,
  .filter-bar .el-select,
  .filter-bar :deep(.el-date-editor) {
    width: 100% !important;
  }
}
</style>
