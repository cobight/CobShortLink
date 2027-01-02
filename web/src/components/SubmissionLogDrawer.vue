<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ApiError } from '@/api'
import { formApi } from '@/api/forms'
import type { FormSubmissionLog, FormSubmissionLogChange } from '@/types'
import { errorText, formatUnixTime } from '@/utils/format'

const props = defineProps<{
  modelValue: boolean
  formId: number
  submissionId: number | null
  title?: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
}>()

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})

const logs = ref<FormSubmissionLog[]>([])
const loading = ref(false)
const error = ref('')
let requestSeq = 0

function actionLabel(action: string): string {
  switch (action) {
    case 'create':
      return '创建'
    case 'update':
      return '修改'
    case 'delete':
      return '删除'
    case 'restore':
      return '恢复'
    default:
      return action || '操作'
  }
}

function actionType(action: string): 'primary' | 'success' | 'info' | 'warning' | 'danger' {
  switch (action) {
    case 'create':
      return 'success'
    case 'update':
      return 'primary'
    case 'delete':
      return 'danger'
    case 'restore':
      return 'warning'
    default:
      return 'info'
  }
}

function actorTypeLabel(actorType: string): string {
  if (actorType === 'public') return '公开填写'
  if (actorType === 'admin') return '管理员'
  return actorType || '未知'
}

function actorDisplay(log: FormSubmissionLog): string {
  const name = (log.actorName || '').trim()
  if (name) return name
  return actorTypeLabel(log.actorType)
}

function changedFields(log: FormSubmissionLog): FormSubmissionLogChange[] {
  const raw = log.detail?.changed
  if (!Array.isArray(raw)) return []
  return raw
    .filter((item) => item && typeof item === 'object')
    .map((item: any) => ({
      field: String(item.field || ''),
      label: typeof item.label === 'string' ? item.label : String(item.field || ''),
      before: item.before === undefined || item.before === null ? '' : String(item.before),
      after: item.after === undefined || item.after === null ? '' : String(item.after),
    }))
}

function hasExtraDetail(log: FormSubmissionLog): boolean {
  if (!log.detail || typeof log.detail !== 'object') return false
  return Object.keys(log.detail).some((key) => key !== 'changed')
}

async function loadLogs() {
  const sid = props.submissionId
  if (!Number.isFinite(props.formId) || props.formId <= 0 || !sid || sid <= 0) {
    logs.value = []
    error.value = ''
    return
  }
  const seq = ++requestSeq
  loading.value = true
  error.value = ''
  try {
    const res = await formApi.listSubmissionLogs(props.formId, sid)
    if (seq !== requestSeq) return
    logs.value = Array.isArray(res.items) ? res.items : []
  } catch (e) {
    if (seq !== requestSeq) return
    logs.value = []
    error.value = e instanceof ApiError ? e.message : errorText(e, '加载操作日志失败')
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function reload() {
  return loadLogs()
}

watch(
  () => [props.modelValue, props.submissionId, props.formId] as const,
  ([open]) => {
    if (open) loadLogs()
  },
)

defineExpose({ reload })
</script>

<template>
  <el-drawer
    v-model="visible"
    :title="title || '操作日志'"
    size="min(540px, 94vw)"
    destroy-on-close
    data-testid="submission-log-drawer"
  >
    <div v-loading="loading" class="log-body">
      <el-alert
        v-if="error"
        :title="error"
        type="error"
        :closable="false"
        show-icon
        data-testid="submission-log-error"
      />
      <el-empty
        v-else-if="!loading && logs.length === 0"
        description="暂无操作日志（旧数据可能无日志记录）"
        data-testid="submission-log-empty"
      />
      <el-timeline v-else class="log-timeline" data-testid="submission-log-timeline">
        <el-timeline-item
          v-for="log in logs"
          :key="log.id"
          :timestamp="formatUnixTime(log.createdAt)"
          placement="top"
          :type="actionType(log.action)"
          :hollow="false"
        >
          <div class="log-card" :data-testid="`submission-log-item-${log.action}`">
            <div class="log-head">
              <el-tag size="small" :type="actionType(log.action)" effect="light">
                {{ actionLabel(log.action) }}
              </el-tag>
              <span class="log-actor" data-testid="submission-log-actor">{{ actorDisplay(log) }}</span>
              <span class="muted log-actor-type">{{ actorTypeLabel(log.actorType) }}</span>
            </div>
            <div v-if="log.summary" class="log-summary" data-testid="submission-log-summary">
              {{ log.summary }}
            </div>
            <div v-if="changedFields(log).length" class="log-changes">
              <div
                v-for="(change, index) in changedFields(log)"
                :key="`${change.field}-${index}`"
                class="log-change"
                data-testid="submission-log-change"
              >
                <span class="log-change-label">{{ change.label || change.field }}</span>
                <span class="log-change-value">
                  <span class="muted">原值：</span>{{ change.before || '（空）' }}
                </span>
                <span class="log-change-arrow">→</span>
                <span class="log-change-value">
                  <span class="muted">新值：</span>{{ change.after || '（空）' }}
                </span>
              </div>
            </div>
            <details v-if="hasExtraDetail(log)" class="log-raw">
              <summary>更多明细</summary>
              <pre>{{ JSON.stringify(log.detail, null, 2) }}</pre>
            </details>
          </div>
        </el-timeline-item>
      </el-timeline>
    </div>
  </el-drawer>
</template>

<style scoped>
.log-body {
  min-height: 200px;
}

.log-timeline {
  padding-left: 4px;
}

.log-card {
  padding: 10px 12px;
  border: 1px solid var(--hb-border);
  border-radius: 8px;
  background: var(--el-fill-color-blank);
}

.log-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 8px;
}

.log-actor {
  font-weight: 600;
  font-size: 13px;
  word-break: break-word;
}

.log-actor-type {
  font-size: 12px;
}

.log-summary {
  margin-top: 6px;
  font-size: 13px;
  line-height: 1.6;
  word-break: break-word;
}

.log-changes {
  margin-top: 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.log-change {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px 6px;
  padding: 6px 8px;
  border-radius: 6px;
  background: #f8fafc;
  font-size: 12px;
  line-height: 1.6;
  word-break: break-word;
}

.log-change-label {
  font-weight: 600;
}

.log-change-arrow {
  color: var(--hb-muted);
}

.log-raw {
  margin-top: 8px;
  font-size: 12px;
}

.log-raw summary {
  cursor: pointer;
  color: var(--hb-muted);
}

.log-raw pre {
  margin: 6px 0 0;
  padding: 8px;
  max-height: 180px;
  overflow: auto;
  border-radius: 6px;
  background: #f6f8fa;
  border: 1px solid var(--hb-border);
  font-size: 12px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
