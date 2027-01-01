<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { formApi } from '@/api/forms'
import type { FormItem } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { errorText, formatUnixTime } from '@/utils/format'

const auth = useAuthStore()
const router = useRouter()
const canSubmissionRead = computed(() => auth.can('form:submission:read'))

const items = ref<FormItem[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const filters = reactive({ keyword: '', status: '' })

const detailOpen = ref(false)
const detailLoading = ref(false)
const detail = ref<FormItem | null>(null)
const detailError = ref('')

async function load() {
  loading.value = true
  try {
    const res = await formApi.listForms({
      keyword: filters.keyword.trim(),
      status: filters.status,
      page: page.value,
      pageSize: pageSize.value,
    })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    ElMessage.error(errorText(e, '加载表单列表失败'))
  } finally {
    loading.value = false
  }
}

function search() {
  page.value = 1
  load()
}

function reset() {
  filters.keyword = ''
  filters.status = ''
  search()
}

function fieldCount(row: FormItem) {
  return Array.isArray(row.schema?.rules) ? row.schema.rules.length : 0
}

function goSubmissions(row: FormItem) {
  router.push(`/forms/${row.id}/submissions`)
}

async function openDetail(row: FormItem) {
  detailOpen.value = true
  detailLoading.value = true
  detailError.value = ''
  detail.value = row
  try {
    const res = await formApi.getForm(row.id)
    detail.value = res.form
  } catch (e) {
    detailError.value = errorText(e, '读取表单详情失败')
  } finally {
    detailLoading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">表单管理</h1>
        <p class="page-subtitle">表单保存创建时的字段快照；公开访问地址、密码与提交记录均按表单独立维护。</p>
      </div>
    </div>

    <div class="card">
      <div class="toolbar filter-bar">
        <el-input
          v-model="filters.keyword"
          placeholder="搜索表单名称或描述"
          clearable
          @keyup.enter="search"
        />
        <el-select v-model="filters.status" placeholder="全部状态" clearable>
          <el-option label="启用" value="1" />
          <el-option label="停用" value="0" />
        </el-select>
        <el-button type="primary" @click="search">
          <el-icon><Search /></el-icon>
          搜索
        </el-button>
        <el-button @click="reset">重置</el-button>
      </div>

      <el-table v-loading="loading" :data="items" stripe empty-text="还没有表单">
        <el-table-column label="名称" min-width="180">
          <template #default="{ row }">
            <div class="link-cell-main">{{ row.name }}</div>
            <div class="muted" style="font-size: 12px">{{ row.description || '—' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="公开标识" min-width="160">
          <template #default="{ row }">
            <span class="mono">{{ row.publicId }}</span>
          </template>
        </el-table-column>
        <el-table-column label="来源模板" min-width="140">
          <template #default="{ row }">
            <span class="muted">{{ row.templateName || '自定义' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="字段数" width="90" align="center">
          <template #default="{ row }">{{ fieldCount(row) }}</template>
        </el-table-column>
        <el-table-column label="版本" width="80" align="center" prop="version" />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'" effect="light">
              {{ row.status === 1 ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="提交数" width="90" align="center">
          <template #default="{ row }">{{ row.submissionCount || 0 }}</template>
        </el-table-column>
        <el-table-column label="更新时间" width="170">
          <template #default="{ row }">{{ formatUnixTime(row.updatedAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="180" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button size="small" text @click="openDetail(row)">查看</el-button>
              <el-button
                v-if="canSubmissionRead"
                size="small"
                text
                type="primary"
                @click="goSubmissions(row)"
              >
                提交记录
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

    <el-dialog v-model="detailOpen" title="表单详情" width="720px">
      <div v-loading="detailLoading">
        <el-alert v-if="detailError" :title="detailError" type="error" :closable="false" show-icon />
        <template v-else-if="detail">
          <el-descriptions :column="2" border size="small">
            <el-descriptions-item label="名称">{{ detail.name }}</el-descriptions-item>
            <el-descriptions-item label="状态">
              {{ detail.status === 1 ? '启用' : '停用' }}
            </el-descriptions-item>
            <el-descriptions-item label="公开标识">
              <span class="mono">{{ detail.publicId }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="来源模板">{{ detail.templateName || '自定义' }}</el-descriptions-item>
            <el-descriptions-item label="版本">v{{ detail.version }}</el-descriptions-item>
            <el-descriptions-item label="访问密码">{{ detail.hasPassword ? '已设置' : '未设置' }}</el-descriptions-item>
            <el-descriptions-item label="允许修改提交">{{ detail.allowEdit ? '允许' : '不允许' }}</el-descriptions-item>
            <el-descriptions-item label="提交数">{{ detail.submissionCount || 0 }}</el-descriptions-item>
            <el-descriptions-item label="创建时间">{{ formatUnixTime(detail.createdAt) }}</el-descriptions-item>
            <el-descriptions-item label="更新时间">{{ formatUnixTime(detail.updatedAt) }}</el-descriptions-item>
            <el-descriptions-item label="描述" :span="2">{{ detail.description || '—' }}</el-descriptions-item>
          </el-descriptions>
          <div class="muted" style="margin: 16px 0 8px; font-size: 12px">规则 JSON</div>
          <pre class="schema-preview">{{ JSON.stringify(detail.schema, null, 2) }}</pre>
        </template>
      </div>
      <template #footer>
        <el-button @click="detailOpen = false">关闭</el-button>
        <el-button
          v-if="canSubmissionRead && detail"
          type="primary"
          @click="goSubmissions(detail)"
        >
          查看提交记录
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.schema-preview {
  margin: 0;
  padding: 12px;
  max-height: 360px;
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
