<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ApiError } from '@/api'
import { formApi } from '@/api/forms'
import type { FormTemplate } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { errorText, formatUnixTime } from '@/utils/format'

const auth = useAuthStore()
const router = useRouter()
const canWrite = computed(() => auth.can('form:template:write'))
const canCreateForm = computed(() => auth.can('form:write'))

const items = ref<FormTemplate[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const busy = ref(false)
const filters = reactive({ keyword: '', status: '' })

const detailOpen = ref(false)
const detailLoading = ref(false)
const detail = ref<FormTemplate | null>(null)
const detailError = ref('')

async function load() {
  loading.value = true
  try {
    const res = await formApi.listTemplates({
      keyword: filters.keyword.trim(),
      status: filters.status,
      page: page.value,
      pageSize: pageSize.value,
    })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    ElMessage.error(errorText(e, '加载表单模板失败'))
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

function fieldCount(tpl: FormTemplate) {
  return Array.isArray(tpl.schema?.rules) ? tpl.schema.rules.length : 0
}

function goCreate() {
  router.push('/forms/templates/new')
}

function goDesign(tpl: FormTemplate) {
  router.push(`/forms/templates/${tpl.id}/design`)
}

function createFromTemplate(tpl: FormTemplate) {
  if (tpl.status !== 1) return
  router.push({ path: '/forms', query: { createTemplateId: String(tpl.id) } })
}

async function openDetail(tpl: FormTemplate) {
  detailOpen.value = true
  detailLoading.value = true
  detailError.value = ''
  detail.value = tpl
  try {
    const res = await formApi.getTemplate(tpl.id)
    detail.value = res.template
  } catch (e) {
    detailError.value = errorText(e, '读取模板详情失败')
  } finally {
    detailLoading.value = false
  }
}

async function remove(tpl: FormTemplate) {
  if (busy.value) return
  busy.value = true
  try {
    await ElMessageBox.confirm(
      `删除模板「${tpl.name}」后不可恢复，确定继续吗？`,
      '删除表单模板',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
    )
    await formApi.deleteTemplate(tpl.id)
    ElMessage.success('模板已删除')
    if (items.value.length === 1 && page.value > 1) page.value -= 1
    load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '删除表单模板失败'))
    }
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">表单模板</h1>
        <p class="page-subtitle">模板可在多个表单之间复用；编辑模板不会改动已创建表单的字段快照。</p>
      </div>
      <el-button v-if="canWrite" type="primary" @click="goCreate">
        <el-icon><Plus /></el-icon>
        新建模板
      </el-button>
    </div>

    <div class="card">
      <div class="toolbar filter-bar">
        <el-input
          v-model="filters.keyword"
          placeholder="搜索模板名称或描述"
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

      <el-table v-loading="loading" :data="items" stripe empty-text="还没有表单模板">
        <el-table-column label="名称" min-width="180">
          <template #default="{ row }">
            <div class="link-cell-main">{{ row.name }}</div>
          </template>
        </el-table-column>
        <el-table-column label="描述" min-width="220">
          <template #default="{ row }">
            <span class="muted">{{ row.description || '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="字段数" width="90" align="center">
          <template #default="{ row }">{{ fieldCount(row) }}</template>
        </el-table-column>
        <el-table-column label="引用数" width="90" align="center">
          <template #default="{ row }">{{ row.formCount || 0 }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'" effect="light">
              {{ row.status === 1 ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="更新时间" width="170">
          <template #default="{ row }">{{ formatUnixTime(row.updatedAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="300" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button size="small" text @click="openDetail(row)">查看</el-button>
              <el-tooltip
                v-if="canCreateForm"
                :disabled="row.status === 1"
                content="停用模板不能用于创建表单，请先启用模板"
                placement="top"
              >
                <span>
                  <el-button
                    size="small"
                    text
                    type="primary"
                    :disabled="row.status !== 1"
                    @click="createFromTemplate(row)"
                  >
                    创建表单
                  </el-button>
                </span>
              </el-tooltip>
              <el-button v-if="canWrite" size="small" text type="primary" @click="goDesign(row)">
                设计
              </el-button>
              <el-tooltip
                v-if="canWrite"
                :disabled="(row.formCount || 0) === 0"
                content="仍有表单引用，不能删除"
                placement="top"
              >
                <span>
                  <el-button
                    size="small"
                    text
                    type="danger"
                    :disabled="(row.formCount || 0) > 0 || busy"
                    @click="remove(row)"
                  >
                    删除
                  </el-button>
                </span>
              </el-tooltip>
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

    <el-dialog v-model="detailOpen" title="模板详情" width="720px">
      <div v-loading="detailLoading">
        <el-alert v-if="detailError" :title="detailError" type="error" :closable="false" show-icon />
        <template v-else-if="detail">
          <el-descriptions :column="2" border size="small">
            <el-descriptions-item label="名称">{{ detail.name }}</el-descriptions-item>
            <el-descriptions-item label="状态">
              {{ detail.status === 1 ? '启用' : '停用' }}
            </el-descriptions-item>
            <el-descriptions-item label="字段数">{{ fieldCount(detail) }}</el-descriptions-item>
            <el-descriptions-item label="引用数">{{ detail.formCount || 0 }}</el-descriptions-item>
            <el-descriptions-item label="更新时间">{{ formatUnixTime(detail.updatedAt) }}</el-descriptions-item>
            <el-descriptions-item label="创建时间">{{ formatUnixTime(detail.createdAt) }}</el-descriptions-item>
            <el-descriptions-item label="描述" :span="2">
              {{ detail.description || '—' }}
            </el-descriptions-item>
          </el-descriptions>
          <div class="muted" style="margin: 16px 0 8px; font-size: 12px">规则 JSON</div>
          <pre class="schema-preview">{{ JSON.stringify(detail.schema, null, 2) }}</pre>
        </template>
      </div>
      <template #footer>
        <el-button @click="detailOpen = false">关闭</el-button>
        <el-tooltip
          v-if="canCreateForm && detail"
          :disabled="detail.status === 1"
          content="停用模板不能用于创建表单，请先启用模板"
          placement="top"
        >
          <span>
            <el-button :disabled="detail.status !== 1" @click="createFromTemplate(detail)">创建表单</el-button>
          </span>
        </el-tooltip>
        <el-button v-if="canWrite && detail" type="primary" @click="goDesign(detail)">去设计</el-button>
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
