<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ApiError } from '@/api'
import { formApi } from '@/api/forms'
import FormTemplatePreview from '@/components/FormTemplatePreview.vue'
import type {
  FormTemplate,
  FormTemplateVersion,
  FormTemplateVersionSummary,
} from '@/types'
import { useAuthStore } from '@/stores/auth'
import { getFormTheme } from '@/utils/formThemes'
import { errorText, formatUnixTime } from '@/utils/format'
import { parseTemplateConflict, templateConflictMessage } from '@/utils/templateConflict'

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
const detailTab = ref<'preview' | 'json' | 'history'>('preview')
const copied = ref(false)
let copyTimer: number | undefined

const versions = ref<FormTemplateVersionSummary[]>([])
const versionsLoading = ref(false)
const versionsError = ref('')
const versionPreview = ref<FormTemplateVersion | null>(null)
const previewLoadingVersion = ref<number | null>(null)
const restoringVersion = ref<number | null>(null)

// activePreview 返回当前用于手机预览/JSON 展示的快照：预览历史版本时取历史快照，否则取当前模板。
const activePreview = computed(() => versionPreview.value ?? detail.value)
const activeSchema = computed(
  () => activePreview.value?.schema ?? { version: 1, rules: [], settings: {} },
)
// activeTheme 为当前预览快照对应的主题标识，用于右侧预览舞台背景与版本标签。
const activeTheme = computed(() => getFormTheme(activeSchema.value.settings?.theme).id)
const previewKey = computed(() => {
  if (versionPreview.value) {
    return `history-${versionPreview.value.templateId}-${versionPreview.value.version}`
  }
  return `${detail.value?.id ?? 0}-${detail.value?.updatedAt ?? 0}`
})
const detailSchemaJson = computed(() => JSON.stringify(activeSchema.value, null, 2))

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

async function loadVersions(templateId: number) {
  versionsLoading.value = true
  versionsError.value = ''
  try {
    const res = await formApi.listTemplateVersions(templateId)
    if (detail.value?.id === templateId) {
      versions.value = res.items
    }
  } catch (e) {
    versions.value = []
    versionsError.value = errorText(e, '加载版本历史失败')
  } finally {
    versionsLoading.value = false
  }
}

async function openDetail(tpl: FormTemplate) {
  detailOpen.value = true
  detailLoading.value = true
  detailError.value = ''
  detailTab.value = 'preview'
  copied.value = false
  detail.value = tpl
  versions.value = []
  versionsError.value = ''
  versionPreview.value = null
  previewLoadingVersion.value = null
  restoringVersion.value = null
  const templateId = tpl.id
  void loadVersions(templateId)
  try {
    const res = await formApi.getTemplate(templateId)
    if (detail.value?.id === templateId) {
      detail.value = res.template
    }
  } catch (e) {
    detailError.value = errorText(e, '读取模板详情失败')
  } finally {
    detailLoading.value = false
  }
}

async function previewVersion(item: FormTemplateVersionSummary) {
  if (!detail.value || previewLoadingVersion.value !== null) return
  if (item.current) {
    versionPreview.value = null
    detailTab.value = 'preview'
    return
  }
  const templateId = detail.value.id
  previewLoadingVersion.value = item.version
  try {
    const res = await formApi.getTemplateVersion(templateId, item.version)
    if (detail.value?.id !== templateId) return
    versionPreview.value = res.version
    detailTab.value = 'preview'
  } catch (e) {
    ElMessage.error(errorText(e, '加载历史版本失败'))
  } finally {
    previewLoadingVersion.value = null
  }
}

function backToCurrentVersion() {
  versionPreview.value = null
}

async function refreshDetail(templateId: number) {
  try {
    const [tplRes, verRes] = await Promise.all([
      formApi.getTemplate(templateId),
      formApi.listTemplateVersions(templateId),
    ])
    if (detail.value?.id === templateId) {
      detail.value = tplRes.template
      versions.value = verRes.items
      versionPreview.value = null
    }
  } catch (e) {
    ElMessage.error(errorText(e, '刷新模板详情失败'))
  }
}

// handleTemplateConflict 处理列表/历史面板的 409 版本冲突：
// 先刷新模板列表与正在查看的详情/历史，再明确提示最新版本、操作人与时间。
async function handleTemplateConflict(e: unknown, templateId?: number): Promise<boolean> {
  const current = parseTemplateConflict(e)
  if (!current) return false
  await load()
  if (detailOpen.value && detail.value && (!templateId || detail.value.id === templateId)) {
    await refreshDetail(detail.value.id)
  }
  await ElMessageBox.alert(
    `${templateConflictMessage(current)}。已为你刷新最新数据，请基于最新版本重试。`,
    '模板版本冲突',
    { type: 'warning', confirmButtonText: '知道了', confirmButtonClass: 'el-button--primary' },
  ).catch(() => {})
  return true
}

async function restoreVersion(item: FormTemplateVersionSummary) {
  if (!detail.value || restoringVersion.value !== null) return
  const templateId = detail.value.id
  const baseVersion = detail.value.version
  try {
    await ElMessageBox.confirm(
      `确定将模板恢复到 v${item.version} 吗？恢复会生成一个新版本并保留全部历史版本，已创建的表单不受影响。`,
      `恢复到 v${item.version}`,
      { type: 'warning', confirmButtonText: '恢复到此版本', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  restoringVersion.value = item.version
  try {
    const res = await formApi.restoreTemplateVersion(templateId, item.version, baseVersion)
    if (detail.value?.id !== templateId) return
    detail.value = res.template
    versionPreview.value = null
    ElMessage.success(`已恢复到 v${item.version}，当前版本为 v${res.template.version}`)
    await Promise.all([loadVersions(templateId), load()])
  } catch (e) {
    if (await handleTemplateConflict(e, templateId)) {
      // 冲突已提示并刷新最新列表/详情/历史，用户可基于最新版本重试。
    } else {
      ElMessage.error(errorText(e, '恢复历史版本失败'))
    }
  } finally {
    restoringVersion.value = null
  }
}

// fallbackCopyText 在非安全上下文或 clipboard 不可用时通过隐藏文本域复制文本。
function fallbackCopyText(text: string) {
  const textarea = document.createElement('textarea')
  textarea.value = text
  textarea.setAttribute('readonly', '')
  textarea.style.position = 'fixed'
  textarea.style.top = '-9999px'
  textarea.style.opacity = '0'
  document.body.appendChild(textarea)
  textarea.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } finally {
    document.body.removeChild(textarea)
  }
  if (!ok) throw new Error('copy failed')
}

async function copySchemaJson() {
  const text = detailSchemaJson.value
  try {
    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(text)
      } catch {
        // clipboard API 被权限或焦点策略拒绝时回退到文本域复制。
        fallbackCopyText(text)
      }
    } else {
      fallbackCopyText(text)
    }
    copied.value = true
    ElMessage.success('规则 JSON 已复制到剪贴板')
    if (copyTimer !== undefined) window.clearTimeout(copyTimer)
    copyTimer = window.setTimeout(() => {
      copied.value = false
    }, 2000)
  } catch {
    ElMessage.error('复制失败，请手动选中文本后复制')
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
    await formApi.deleteTemplate(tpl.id, tpl.version)
    ElMessage.success('模板已删除')
    if (items.value.length === 1 && page.value > 1) page.value -= 1
    load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      if (await handleTemplateConflict(e, tpl.id)) {
        // 冲突已提示并刷新列表/详情，用户可基于最新版本重新删除。
      } else {
        ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '删除表单模板失败'))
      }
    }
  } finally {
    busy.value = false
  }
}

onMounted(load)

onBeforeUnmount(() => {
  if (copyTimer !== undefined) window.clearTimeout(copyTimer)
})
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
        <el-table-column label="版本" width="80" align="center">
          <template #default="{ row }">
            <el-tag size="small" type="info" effect="plain">v{{ row.version || 1 }}</el-tag>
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

    <el-dialog
      v-model="detailOpen"
      title="模板详情"
      width="min(1120px, 94vw)"
      top="8vh"
      destroy-on-close
      append-to-body
      class="template-detail-dialog"
    >
      <div v-loading="detailLoading" class="template-detail">
        <el-alert v-if="detailError" :title="detailError" type="error" :closable="false" show-icon />
        <div v-else-if="detail" class="detail-layout">
          <!-- 左侧：模板元信息，右侧内容滚动时保持固定可见 -->
          <aside class="detail-info-col" data-testid="template-info-panel">
            <div class="info-head">
              <h2 class="info-name">{{ detail.name }}</h2>
              <el-tag size="small" :type="detail.status === 1 ? 'success' : 'info'" effect="light">
                {{ detail.status === 1 ? '启用' : '停用' }}
              </el-tag>
            </div>
            <p class="info-desc">{{ detail.description || '暂无描述' }}</p>
            <dl class="info-list">
              <div class="info-row">
                <dt>当前版本</dt>
                <dd>v{{ detail.version || 1 }}</dd>
              </div>
              <div class="info-row">
                <dt>主题</dt>
                <dd>{{ getFormTheme(detail.schema?.settings?.theme).name }}</dd>
              </div>
              <div class="info-row">
                <dt>字段数</dt>
                <dd>{{ fieldCount(detail) }}</dd>
              </div>
              <div class="info-row">
                <dt>引用数</dt>
                <dd>{{ detail.formCount || 0 }}</dd>
              </div>
              <div class="info-row">
                <dt>更新时间</dt>
                <dd>{{ formatUnixTime(detail.updatedAt) }}</dd>
              </div>
              <div class="info-row">
                <dt>创建时间</dt>
                <dd>{{ formatUnixTime(detail.createdAt) }}</dd>
              </div>
            </dl>
            <p class="info-tip muted">
              预览使用与公开填表页相同的渲染器与主题，仅演示外观和校验交互，不会提交或修改真实数据。
            </p>
          </aside>

          <!-- 右侧：手机预览 / 规则 JSON / 历史版本，内容占主要宽高并可独立滚动 -->
          <section class="detail-content-col" :class="{ 'has-history-banner': !!versionPreview }">
            <div
              v-if="versionPreview"
              class="history-preview-banner"
              role="status"
              data-testid="history-preview-banner"
            >
              <el-icon class="history-preview-icon"><WarningFilled /></el-icon>
              <div class="history-preview-copy">
                <strong>正在预览历史版本 v{{ versionPreview.version }}</strong>
                <span class="muted">
                  保存于 {{ formatUnixTime(versionPreview.createdAt) }}
                  <template v-if="versionPreview.createdByName">
                    · {{ versionPreview.createdByName }}
                  </template>
                </span>
              </div>
              <el-button
                size="small"
                type="primary"
                plain
                data-testid="back-to-current-version"
                @click="backToCurrentVersion"
              >
                回到当前版本 v{{ detail.version || 1 }}
              </el-button>
            </div>

            <el-tabs v-model="detailTab" class="template-tabs">
              <el-tab-pane label="手机预览" name="preview">
                <div
                  class="preview-pane"
                  :data-form-theme="activeTheme"
                  data-testid="template-preview-stage"
                >
                  <span
                    class="preview-version-tag"
                    :class="{ history: !!versionPreview }"
                    data-testid="preview-version-tag"
                  >
                    {{
                      versionPreview
                        ? `历史版本 v${versionPreview.version}`
                        : `当前版本 v${detail.version || 1}`
                    }}
                  </span>
                  <FormTemplatePreview
                    :key="previewKey"
                    :rules="activeSchema.rules ?? []"
                    :settings="activeSchema.settings ?? {}"
                    :version="activeSchema.version ?? 1"
                    :name="activePreview?.name ?? ''"
                    :description="activePreview?.description ?? ''"
                  />
                </div>
              </el-tab-pane>
              <el-tab-pane label="规则 JSON" name="json">
                <div class="json-pane">
                  <div class="json-toolbar">
                    <span class="muted json-caption">
                      {{
                        versionPreview
                          ? `历史版本 v${versionPreview.version} 的 rules 与 settings（格式化展示）`
                          : '模板 rules 与 settings（格式化展示）'
                      }}
                    </span>
                    <el-button
                      size="small"
                      type="primary"
                      plain
                      data-testid="copy-template-json"
                      @click="copySchemaJson"
                    >
                      <el-icon><CopyDocument /></el-icon>
                      {{ copied ? '已复制' : '复制 JSON' }}
                    </el-button>
                  </div>
                  <pre class="schema-preview" data-testid="template-schema-json">{{ detailSchemaJson }}</pre>
                </div>
              </el-tab-pane>
              <el-tab-pane label="历史版本" name="history">
                <div v-loading="versionsLoading" class="history-pane" data-testid="template-version-history">
                  <el-alert
                    v-if="versionsError"
                    :title="versionsError"
                    type="error"
                    :closable="false"
                    show-icon
                  />
                  <div v-else-if="!versions.length && !versionsLoading" class="history-empty muted">
                    暂无历史版本
                  </div>
                  <el-timeline v-else class="version-timeline">
                    <el-timeline-item
                      v-for="item in versions"
                      :key="item.version"
                      :timestamp="formatUnixTime(item.createdAt)"
                      placement="top"
                      :type="item.current ? 'primary' : undefined"
                      :hollow="!item.current"
                    >
                      <div
                        class="version-item"
                        :class="{ current: item.current }"
                        :data-testid="`version-item-${item.version}`"
                      >
                        <div class="version-head">
                          <div class="version-title">
                            <span class="version-number">v{{ item.version }}</span>
                            <el-tag
                              v-if="item.current"
                              size="small"
                              type="success"
                              effect="light"
                            >
                              当前版本
                            </el-tag>
                          </div>
                          <div class="version-actions">
                            <el-button
                              size="small"
                              text
                              type="primary"
                              :loading="previewLoadingVersion === item.version"
                              :disabled="
                                previewLoadingVersion !== null &&
                                previewLoadingVersion !== item.version
                              "
                              :data-testid="`version-preview-${item.version}`"
                              @click="previewVersion(item)"
                            >
                              预览
                            </el-button>
                            <el-button
                              v-if="canWrite && !item.current"
                              size="small"
                              text
                              type="warning"
                              :loading="restoringVersion === item.version"
                              :disabled="
                                restoringVersion !== null && restoringVersion !== item.version
                              "
                              :data-testid="`version-restore-${item.version}`"
                              @click="restoreVersion(item)"
                            >
                              恢复到此版本
                            </el-button>
                          </div>
                        </div>
                        <div class="version-meta muted">
                          <span>操作人：{{ item.createdByName || '系统' }}</span>
                          <span>{{ item.fieldCount }} 个字段</span>
                        </div>
                        <div class="version-note">
                          {{ item.changeNote || '未填写版本说明' }}
                        </div>
                      </div>
                    </el-timeline-item>
                  </el-timeline>
                </div>
              </el-tab-pane>
            </el-tabs>
          </section>
        </div>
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
/* 查看弹框：固定宽高并采用自定义 flex 布局，头部/底部定高，主体与右侧内容区独立滚动。 */
:global(.template-detail-dialog) {
  display: flex;
  flex-direction: column;
  height: min(840px, 84vh);
  max-height: 84vh;
  padding: 0;
  overflow: hidden;
  border-radius: 14px;
}

:global(.template-detail-dialog .el-dialog__header) {
  display: flex;
  align-items: center;
  flex: 0 0 auto;
  height: 40px;
  margin: 0;
  padding: 0 18px;
  border-bottom: 1px solid var(--hb-border);
  box-sizing: border-box;
}

:global(.template-detail-dialog .el-dialog__title) {
  font-size: 15px;
  font-weight: 650;
  line-height: 40px;
}

:global(.template-detail-dialog .el-dialog__headerbtn) {
  top: 0;
  width: 40px;
  height: 40px;
}

:global(.template-detail-dialog .el-dialog__body) {
  flex: 1 1 auto;
  min-height: 0;
  padding: 8px 16px;
  overflow: hidden;
}

:global(.template-detail-dialog .el-dialog__footer) {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex: 0 0 auto;
  gap: 8px;
  padding: 6px 16px;
  border-top: 1px solid var(--hb-border);
  box-sizing: border-box;
}

:global(.template-detail-dialog .el-dialog__footer .el-button + .el-button) {
  margin-left: 0;
}

.template-detail {
  height: 100%;
  min-height: 0;
  overflow: hidden;
}

.detail-layout {
  display: grid;
  grid-template-columns: minmax(220px, 272px) minmax(0, 1fr);
  gap: 16px;
  height: 100%;
  min-height: 0;
}

.detail-info-col {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
  min-height: 0;
  padding: 14px;
  border: 1px solid var(--hb-border);
  border-radius: 12px;
  background: #f8fafc;
  overflow-y: auto;
  scrollbar-width: thin;
}

.info-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.info-name {
  margin: 0;
  font-size: 16px;
  line-height: 1.4;
  font-weight: 650;
  color: var(--hb-text);
  word-break: break-word;
}

.info-head .el-tag {
  flex-shrink: 0;
}

.info-desc {
  margin: 0;
  padding-bottom: 10px;
  border-bottom: 1px dashed var(--hb-border);
  color: var(--hb-muted);
  font-size: 12px;
  line-height: 1.6;
  word-break: break-word;
  overflow-wrap: anywhere;
}

.info-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin: 0;
}

.info-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
  font-size: 12px;
  line-height: 1.5;
}

.info-row dt {
  flex-shrink: 0;
  color: var(--hb-muted);
}

.info-row dd {
  margin: 0;
  min-width: 0;
  color: var(--hb-text);
  font-weight: 500;
  text-align: right;
  word-break: break-word;
  overflow-wrap: anywhere;
}

.info-tip {
  margin: auto 0 0;
  padding-top: 10px;
  border-top: 1px dashed var(--hb-border);
  font-size: 12px;
  line-height: 1.6;
}

.detail-content-col {
  --template-phone-frame-height: min(640px, calc(84vh - 150px), calc((94vw - 64px) * 16 / 9));
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
  min-height: 0;
}

.detail-content-col.has-history-banner {
  --template-phone-frame-height: min(640px, calc(84vh - 190px), calc((94vw - 64px) * 16 / 9));
}

.history-preview-banner {
  display: flex;
  align-items: center;
  flex: 0 0 auto;
  gap: 10px;
  flex-wrap: wrap;
  padding: 7px 12px;
  border-radius: 8px;
  border: 1px solid #f3d19e;
  background: #fdf6ec;
  color: #8a5a00;
  font-size: 13px;
}

.history-preview-icon {
  flex-shrink: 0;
  color: #e6a23c;
  font-size: 16px;
}

.history-preview-copy {
  display: flex;
  flex-direction: row;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 1px 8px;
  flex: 1;
  min-width: 160px;
  line-height: 1.45;
  word-break: break-word;
}

.history-preview-copy strong {
  color: #7a4d00;
  font-size: 13px;
}

.template-tabs {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  min-height: 0;
  min-width: 0;
}

.template-tabs :deep(.el-tabs__header) {
  flex: 0 0 auto;
  margin-bottom: 6px;
}

.template-tabs :deep(.el-tabs__item) {
  height: 32px;
  line-height: 32px;
}

.template-tabs :deep(.el-tabs__content) {
  flex: 1 1 auto;
  min-height: 0;
  overflow: hidden;
}

.template-tabs :deep(.el-tab-pane) {
  height: 100%;
  overflow-y: auto;
  overflow-x: hidden;
  scrollbar-width: thin;
}

.preview-pane {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 100%;
  padding: 4px 8px 6px;
  border: 1px solid color-mix(in srgb, var(--form-primary) 16%, var(--hb-border));
  border-radius: 12px;
  background:
    radial-gradient(
      circle at 50% 18%,
      color-mix(in srgb, var(--form-primary) 14%, transparent) 0%,
      transparent 62%
    ),
    var(--form-stage-bg, #eef2f7);
  box-sizing: border-box;
  transition: background-color 0.2s ease, border-color 0.2s ease;
}

/* 预览舞台上的手机外框加强一圈浅色描边，暗黑主题下也能与深色背景区分。 */
.preview-pane :deep(.phone-frame) {
  box-shadow:
    0 22px 50px rgba(2, 6, 23, 0.38),
    0 0 0 1px rgba(148, 163, 184, 0.3),
    inset 0 0 0 1px rgba(255, 255, 255, 0.1);
}

.preview-version-tag {
  position: absolute;
  top: 8px;
  left: 10px;
  z-index: 2;
  max-width: calc(100% - 20px);
  padding: 1px 8px;
  border-radius: 999px;
  border: 1px solid color-mix(in srgb, var(--form-primary) 30%, transparent);
  background: color-mix(in srgb, var(--form-primary-soft) 88%, #ffffff);
  color: var(--form-primary-strong);
  font-size: 12px;
  line-height: 1.5;
  white-space: nowrap;
  pointer-events: none;
}

.preview-version-tag.history {
  border-color: #f3d19e;
  background: #fdf6ec;
  color: #8a5a00;
}

.json-pane {
  min-width: 0;
  padding-bottom: 4px;
}

.json-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 8px;
}

.json-caption {
  font-size: 12px;
  line-height: 1.5;
}

.schema-preview {
  margin: 0;
  padding: 12px;
  overflow: visible;
  border-radius: 8px;
  background: #f6f8fa;
  border: 1px solid var(--hb-border);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
  overflow-wrap: anywhere;
}

.history-pane {
  min-height: 120px;
  min-width: 0;
  padding-bottom: 4px;
}

.history-empty {
  padding: 32px 0;
  text-align: center;
  font-size: 13px;
}

.version-timeline {
  padding: 4px 0 0 2px;
}

.version-timeline :deep(.el-timeline-item__timestamp) {
  margin-bottom: 6px;
  font-size: 12px;
}

.version-item {
  min-width: 0;
  padding: 10px 12px;
  border: 1px solid var(--hb-border);
  border-radius: 8px;
  background: #fff;
}

.version-item.current {
  border-color: #b3d8ff;
  background: #f4f9ff;
}

.version-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.version-title {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.version-number {
  font-size: 14px;
  font-weight: 650;
  color: var(--hb-text);
}

.version-actions {
  display: flex;
  align-items: center;
  gap: 2px;
  flex-wrap: wrap;
}

.version-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 14px;
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
}

.version-note {
  margin-top: 6px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--hb-text);
  word-break: break-word;
  overflow-wrap: anywhere;
}

/* 窄屏（<900px）：上下堆叠并优先展示手机预览选项卡，元信息排在下方；弹窗主体可滚动且无横向溢出。 */
@media (max-width: 900px) {
  :global(.template-detail-dialog) {
    height: 88vh;
    max-height: 88vh;
    margin-top: 6vh !important;
    border-radius: 12px;
  }

  :global(.template-detail-dialog .el-dialog__header) {
    height: 38px;
    padding: 0 14px;
  }

  :global(.template-detail-dialog .el-dialog__title) {
    line-height: 38px;
  }

  :global(.template-detail-dialog .el-dialog__headerbtn) {
    width: 38px;
    height: 38px;
  }

  :global(.template-detail-dialog .el-dialog__body) {
    padding: 8px 12px;
  }

  :global(.template-detail-dialog .el-dialog__footer) {
    padding: 6px 12px;
  }

  .template-detail {
    overflow-y: auto;
    scrollbar-width: thin;
  }

  .detail-layout {
    display: flex;
    flex-direction: column;
    gap: 10px;
    height: auto;
    min-height: 0;
  }

  .detail-content-col,
  .detail-content-col.has-history-banner {
    --template-phone-frame-height: min(640px, calc((94vw - 60px) * 16 / 9));
    order: 1;
    flex: none;
  }

  .detail-info-col {
    order: 2;
    flex: none;
    overflow: visible;
    padding: 12px;
  }

  .template-tabs {
    display: block;
  }

  .template-tabs :deep(.el-tabs__content) {
    overflow: visible;
  }

  .template-tabs :deep(.el-tab-pane) {
    height: auto;
    overflow: visible;
  }

  .preview-pane {
    min-height: 0;
    justify-content: flex-start;
    gap: 8px;
    padding: 8px 8px 10px;
  }

  .history-preview-copy {
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
  }

  .preview-version-tag {
    position: static;
    align-self: flex-start;
  }

  .history-preview-banner {
    padding: 6px 10px;
    gap: 8px;
    font-size: 12px;
  }

  .history-preview-copy {
    min-width: 120px;
    line-height: 1.4;
  }

  .history-preview-copy strong {
    font-size: 12px;
  }
}
</style>

