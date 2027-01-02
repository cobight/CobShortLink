<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ApiError, appURL, download } from '@/api'
import { formApi } from '@/api/forms'
import type { FormItem } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { errorText, formatUnixTime } from '@/utils/format'
import { validateFormPassword } from '@/utils/form'
import FormCreateDialog from '@/components/FormCreateDialog.vue'
import FormEditDialog from '@/components/FormEditDialog.vue'
import FormNotificationDialog from '@/components/FormNotificationDialog.vue'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const canWrite = computed(() => auth.can('form:write'))
const canSubmissionRead = computed(() => auth.can('form:submission:read'))

const items = ref<FormItem[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const actionBusy = ref(false)
const filters = reactive({ keyword: '', status: '' })

const createOpen = ref(false)
const presetTemplateId = ref<number | null>(null)

const editOpen = ref(false)
const editing = ref<FormItem | null>(null)

const notifOpen = ref(false)
const notifTarget = ref<FormItem | null>(null)
const exportingId = ref<number | null>(null)

const detailOpen = ref(false)
const detailLoading = ref(false)
const detail = ref<FormItem | null>(null)
const detailError = ref('')

const pwdOpen = ref(false)
const pwdTarget = ref<FormItem | null>(null)
const pwdSaving = ref(false)
const pwdState = reactive({ password: '', confirm: '', error: '' })
const pwdEnabled = computed(() => {
  const target = pwdTarget.value
  return !!(target?.passwordEnabled || target?.hasPassword)
})

const shareForm = ref<FormItem | null>(null)
const shareNonce = ref(0)
const shareOpen = computed({
  get: () => !!shareForm.value,
  set: (value: boolean) => {
    if (!value) shareForm.value = null
  },
})

function fieldCount(row: FormItem) {
  return Array.isArray(row.schema?.rules) ? row.schema.rules.length : 0
}

function isPasswordSet(row: FormItem) {
  return !!(row.passwordEnabled || row.hasPassword)
}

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

function goSubmissions(row: FormItem) {
  router.push(`/forms/${row.id}/submissions`)
}

function syncUpdatedForm(updated: FormItem) {
  const index = items.value.findIndex((item) => item.id === updated.id)
  if (index >= 0) items.value[index] = updated
  if (detail.value?.id === updated.id) detail.value = updated
  if (shareForm.value?.id === updated.id) shareForm.value = updated
  if (editing.value?.id === updated.id) editing.value = updated
}

function openCreate(presetTemplateIdValue: number | null = null) {
  presetTemplateId.value = presetTemplateIdValue
  createOpen.value = true
}

function onCreated(form: FormItem) {
  load()
  openShare(form)
}

function openEdit(row: FormItem) {
  editing.value = row
  editOpen.value = true
}

function onFormSaved(updated: FormItem) {
  syncUpdatedForm(updated)
  load()
}

function openNotification(row: FormItem) {
  notifTarget.value = row
  notifOpen.value = true
}

function openNotificationFromEdit(row: FormItem) {
  editOpen.value = false
  openNotification(row)
}

async function exportSubmissions(row: FormItem) {
  if (exportingId.value !== null) return
  exportingId.value = row.id
  try {
    await download(formApi.exportSubmissionsPath(row.id))
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '导出提交记录失败'))
  } finally {
    if (exportingId.value === row.id) exportingId.value = null
  }
}

function handleRowCommand(command: string, row: FormItem) {
  switch (command) {
    case 'share':
      openShare(row)
      break
    case 'export':
      void exportSubmissions(row)
      break
    case 'notification':
      openNotification(row)
      break
    case 'password':
      openPassword(row)
      break
    case 'toggle-status':
      void toggleStatus(row)
      break
    case 'delete':
      void remove(row)
      break
  }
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

function openShare(row: FormItem) {
  shareNonce.value += 1
  shareForm.value = row
}

function qrURL(form: FormItem, size: number) {
  return `${appURL(formApi.qrcodeUrl(form.id, size))}&t=${shareNonce.value}`
}

const sharePreviewURL = computed(() => (shareForm.value ? qrURL(shareForm.value, 512) : ''))
const shareDownloadURL = computed(() => (shareForm.value ? qrURL(shareForm.value, 1024) : ''))
const shareDownloadName = computed(() => `qrcode-form-${shareForm.value?.id ?? ''}.png`)

async function copyText(text: string | undefined, label: string) {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success(`已复制${label}`)
  } catch {
    ElMessage.warning('浏览器不允许自动复制，请手动选择复制')
  }
}

async function toggleStatus(row: FormItem) {
  if (actionBusy.value) return
  const nextStatus = row.status === 1 ? 0 : 1
  actionBusy.value = true
  try {
    if (nextStatus === 0) {
      await ElMessageBox.confirm(
        `停用表单「${row.name}」后，公开页与公开接口将返回 410；关联短链会保留，重新启用后可恢复访问。确定停用吗？`,
        '停用表单',
        { type: 'warning', confirmButtonText: '停用', cancelButtonText: '取消' },
      )
    } else {
      await ElMessageBox.confirm(`确定启用表单「${row.name}」吗？启用后公开页将恢复访问。`, '启用表单', {
        type: 'info',
        confirmButtonText: '启用',
        cancelButtonText: '取消',
      })
    }
    const res = await formApi.updateForm(row.id, { status: nextStatus })
    syncUpdatedForm(res.form)
    ElMessage.success(nextStatus === 1 ? '表单已启用' : '表单已停用')
    await load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '更新表单状态失败'))
    }
  } finally {
    actionBusy.value = false
  }
}

async function remove(row: FormItem) {
  if (actionBusy.value) return
  actionBusy.value = true
  try {
    const shortLinkHint = row.shortUrl ? `与关联短链 ${row.shortUrl}` : ''
    await ElMessageBox.confirm(
      `确定删除表单「${row.name}」吗？删除后将同时删除全部 ${row.submissionCount || 0} 条提交记录${shortLinkHint}，且不可恢复。`,
      '删除表单',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
    )
    await formApi.deleteForm(row.id)
    ElMessage.success('表单已删除')
    if (detail.value?.id === row.id) detailOpen.value = false
    if (shareForm.value?.id === row.id) shareForm.value = null
    if (items.value.length === 1 && page.value > 1) page.value -= 1
    await load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') {
      ElMessage.error(e instanceof ApiError ? e.message : errorText(e, '删除表单失败'))
    }
  } finally {
    actionBusy.value = false
  }
}

function openPassword(row: FormItem) {
  pwdTarget.value = row
  pwdState.password = ''
  pwdState.confirm = ''
  pwdState.error = ''
  pwdOpen.value = true
}

async function setPassword() {
  if (pwdSaving.value || !pwdTarget.value) return
  pwdState.error = ''
  const passwordError = validateFormPassword(pwdState.password)
  if (passwordError) {
    pwdState.error = passwordError
    return
  }
  if (pwdState.password !== pwdState.confirm) {
    pwdState.error = '两次输入的密码不一致'
    return
  }
  pwdSaving.value = true
  try {
    const wasSet = pwdEnabled.value
    const res = await formApi.setFormPassword(pwdTarget.value.id, pwdState.password)
    pwdState.password = ''
    pwdState.confirm = ''
    syncUpdatedForm(res.form)
    ElMessage.success(wasSet ? '访问密码已重置' : '访问密码已设置')
    pwdOpen.value = false
    await load()
  } catch (e) {
    pwdState.error = e instanceof ApiError ? e.message : errorText(e, '保存访问密码失败')
  } finally {
    pwdSaving.value = false
  }
}

async function clearPassword() {
  if (pwdSaving.value || !pwdTarget.value || !pwdEnabled.value) return
  try {
    await ElMessageBox.confirm(
      '清除密码后，任何获得公开链接的人都可以直接填写表单，旧的公开访问令牌也会失效。确定清除吗？',
      '清除访问密码',
      { type: 'warning', confirmButtonText: '清除', cancelButtonText: '取消' },
    )
  } catch (e) {
    return
  }
  pwdSaving.value = true
  try {
    const res = await formApi.clearFormPassword(pwdTarget.value.id)
    pwdState.password = ''
    pwdState.confirm = ''
    pwdState.error = ''
    syncUpdatedForm(res.form)
    ElMessage.success('访问密码已清除')
    pwdOpen.value = false
    await load()
  } catch (e) {
    pwdState.error = e instanceof ApiError ? e.message : errorText(e, '清除访问密码失败')
  } finally {
    pwdSaving.value = false
  }
}

watch(
  () => pwdOpen.value,
  (open) => {
    if (!open) {
      pwdState.password = ''
      pwdState.confirm = ''
      pwdState.error = ''
    }
  },
)

onMounted(async () => {
  await load()
  const raw = route.query.createTemplateId
  const value = Array.isArray(raw) ? raw[0] : raw
  if (typeof value === 'string' && /^\d+$/.test(value)) {
    openCreate(Number(value))
    router.replace({ path: '/forms' })
  }
})
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">表单管理</h1>
        <p class="page-subtitle">表单保存创建时的字段快照；公开访问地址、密码、短链与二维码均按表单独立维护。</p>
      </div>
      <el-button v-if="canWrite" type="primary" @click="openCreate()">
        <el-icon><Plus /></el-icon>
        新建表单
      </el-button>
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
            <div class="link-cell-main">
              <span>{{ row.name }}</span>
              <el-tag v-if="isPasswordSet(row)" size="small" effect="plain">密码</el-tag>
            </div>
            <div class="muted" style="font-size: 12px">{{ row.description || '—' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="公开访问" min-width="260">
          <template #default="{ row }">
            <div class="mono">{{ row.publicId }}</div>
            <div v-if="row.shortUrl" class="mono" style="margin-top: 2px; word-break: break-all">
              {{ row.shortUrl }}
            </div>
            <div v-else class="muted" style="font-size: 12px; margin-top: 2px; word-break: break-all">
              {{ row.publicUrl || '—' }}
            </div>
            <div class="muted" style="font-size: 12px; margin-top: 2px">
              {{ row.shortUrl ? '短链指向公开页' : '未生成短链' }}
              <template v-if="row.domain"> · {{ row.domain.host }}</template>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="来源模板" min-width="130">
          <template #default="{ row }">
            <span class="muted">{{ row.templateName || '自定义' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="字段数" width="80" align="center">
          <template #default="{ row }">{{ fieldCount(row) }}</template>
        </el-table-column>
        <el-table-column label="版本" width="70" align="center" prop="version" />
        <el-table-column label="状态" width="86">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'" effect="light">
              {{ row.status === 1 ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="提交数" width="80" align="center">
          <template #default="{ row }">{{ row.submissionCount || 0 }}</template>
        </el-table-column>
        <el-table-column label="更新时间" width="166">
          <template #default="{ row }">{{ formatUnixTime(row.updatedAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="240" fixed="right">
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
              <el-button v-if="canWrite" size="small" text @click="openEdit(row)">编辑</el-button>
              <el-dropdown trigger="click" @command="(cmd: string) => handleRowCommand(cmd, row)">
                <el-button size="small" text>
                  更多
                  <el-icon><ArrowDown /></el-icon>
                </el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="share">二维码与链接</el-dropdown-item>
                    <el-dropdown-item
                      v-if="canSubmissionRead"
                      command="export"
                      :disabled="exportingId === row.id"
                    >
                      {{ exportingId === row.id ? '正在导出…' : '导出 XLSX' }}
                    </el-dropdown-item>
                    <el-dropdown-item v-if="canWrite" command="notification">企微通知</el-dropdown-item>
                    <el-dropdown-item v-if="canWrite" command="password">
                      {{ isPasswordSet(row) ? '改密码' : '设密码' }}
                    </el-dropdown-item>
                    <el-dropdown-item
                      v-if="canWrite"
                      command="toggle-status"
                      :disabled="actionBusy"
                    >
                      {{ row.status === 1 ? '停用' : '启用' }}
                    </el-dropdown-item>
                    <el-dropdown-item
                      v-if="canWrite"
                      command="delete"
                      divided
                      :disabled="actionBusy"
                    >
                      删除
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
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

    <FormCreateDialog v-model="createOpen" :preset-template-id="presetTemplateId" @created="onCreated" />
    <FormEditDialog
      v-model="editOpen"
      :form="editing"
      @saved="onFormSaved"
      @open-notification="openNotificationFromEdit"
    />
    <FormNotificationDialog v-model="notifOpen" :form="notifTarget" />

    <el-dialog v-model="detailOpen" title="表单详情" width="760px">
      <div v-loading="detailLoading">
        <el-alert v-if="detailError" :title="detailError" type="error" :closable="false" show-icon />
        <template v-else-if="detail">
          <el-descriptions :column="2" border size="small">
            <el-descriptions-item label="名称">{{ detail.name }}</el-descriptions-item>
            <el-descriptions-item label="状态">
              <el-tag size="small" :type="detail.status === 1 ? 'success' : 'info'" effect="light">
                {{ detail.status === 1 ? '启用' : '停用' }}
              </el-tag>
            </el-descriptions-item>
            <el-descriptions-item label="公开标识">
              <span class="mono">{{ detail.publicId }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="来源模板">{{ detail.templateName || '自定义' }}</el-descriptions-item>
            <el-descriptions-item label="版本">v{{ detail.version }}</el-descriptions-item>
            <el-descriptions-item label="访问密码">
              {{ isPasswordSet(detail) ? '已设置' : '未设置' }}
            </el-descriptions-item>
            <el-descriptions-item label="允许修改提交">{{ detail.allowEdit ? '允许' : '不允许' }}</el-descriptions-item>
            <el-descriptions-item label="提交数">{{ detail.submissionCount || 0 }}</el-descriptions-item>
            <el-descriptions-item label="创建时间">{{ formatUnixTime(detail.createdAt) }}</el-descriptions-item>
            <el-descriptions-item label="更新时间">{{ formatUnixTime(detail.updatedAt) }}</el-descriptions-item>
            <el-descriptions-item label="短链">
              <span v-if="detail.shortUrl" class="mono" style="word-break: break-all">{{ detail.shortUrl }}</span>
              <span v-else class="muted">未生成</span>
            </el-descriptions-item>
            <el-descriptions-item label="短链域名">{{ detail.domain?.host || '—' }}</el-descriptions-item>
            <el-descriptions-item label="公开页地址" :span="2">
              <span class="mono" style="word-break: break-all">{{ detail.publicUrl || '—' }}</span>
            </el-descriptions-item>
            <el-descriptions-item label="描述" :span="2">{{ detail.description || '—' }}</el-descriptions-item>
          </el-descriptions>
          <div class="muted" style="margin: 16px 0 8px; font-size: 12px">规则 JSON</div>
          <pre class="schema-preview">{{ JSON.stringify(detail.schema, null, 2) }}</pre>
        </template>
      </div>
      <template #footer>
        <el-button @click="detailOpen = false">关闭</el-button>
        <el-button v-if="detail" @click="openShare(detail)">链接与二维码</el-button>
        <el-button v-if="canWrite && detail" @click="openNotification(detail)">企微通知</el-button>
        <el-button v-if="canWrite && detail" @click="openEdit(detail)">编辑</el-button>
        <el-button v-if="canSubmissionRead && detail" type="primary" @click="goSubmissions(detail)">
          查看提交记录
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="shareOpen" title="表单链接与二维码" width="500px">
      <div v-if="shareForm" class="share-body">
        <div class="share-qr">
          <img :src="sharePreviewURL" alt="表单二维码" />
        </div>
        <div class="share-links">
          <div v-if="shareForm.shortUrl" class="share-row">
            <div class="share-meta">
              <div class="share-label">短链</div>
              <div class="share-value mono">{{ shareForm.shortUrl }}</div>
            </div>
            <el-button size="small" text type="primary" @click="copyText(shareForm.shortUrl, '短链')">
              复制
            </el-button>
          </div>
          <div v-else class="share-tip muted">该表单未关联短链，二维码使用公开页地址。</div>
          <div class="share-row">
            <div class="share-meta">
              <div class="share-label">公开页地址</div>
              <div class="share-value mono">{{ shareForm.publicUrl || '—' }}</div>
            </div>
            <el-button size="small" text type="primary" @click="copyText(shareForm.publicUrl, '公开页地址')">
              复制
            </el-button>
          </div>
          <div class="muted" style="font-size: 12px; line-height: 1.7">
            二维码优先编码有效短链；若短链已停用或不存在，则自动编码公开页地址。
          </div>
        </div>
        <div class="share-actions">
          <a :href="shareDownloadURL" :download="shareDownloadName">
            <el-button type="primary">下载 PNG（1024）</el-button>
          </a>
          <el-button v-if="shareForm.shortUrl" @click="copyText(shareForm.shortUrl, '短链')">复制短链</el-button>
          <el-button @click="copyText(shareForm.publicUrl, '公开页地址')">复制公开页地址</el-button>
        </div>
      </div>
    </el-dialog>

    <el-dialog v-model="pwdOpen" title="访问密码" width="480px" :close-on-click-modal="false">
      <div v-if="pwdTarget">
        <el-alert
          :title="pwdEnabled ? '当前已设置访问密码' : '当前未设置访问密码'"
          :type="pwdEnabled ? 'success' : 'info'"
          :closable="false"
          show-icon
          style="margin-bottom: 14px"
        />
        <el-form label-position="top">
          <el-form-item label="新访问密码">
            <el-input
              v-model="pwdState.password"
              type="password"
              show-password
              autocomplete="new-password"
              maxlength="72"
              placeholder="至少 6 位，最多 72 字节"
            />
          </el-form-item>
          <el-form-item label="确认新访问密码">
            <el-input
              v-model="pwdState.confirm"
              type="password"
              show-password
              autocomplete="new-password"
              maxlength="72"
              placeholder="再次输入密码"
              @keyup.enter="setPassword"
            />
          </el-form-item>
        </el-form>
        <div class="muted" style="font-size: 12px; line-height: 1.7">
          后台只保存密码哈希，不会回显已设置的明文；设置或清除密码会使旧的公开访问令牌失效。
        </div>
        <el-alert
          v-if="pwdState.error"
          :title="pwdState.error"
          type="error"
          :closable="false"
          show-icon
          style="margin-top: 12px"
        />
      </div>
      <template #footer>
        <el-button @click="pwdOpen = false">取消</el-button>
        <el-button v-if="pwdEnabled" type="danger" plain :loading="pwdSaving" @click="clearPassword">
          清除密码
        </el-button>
        <el-button type="primary" :loading="pwdSaving" :disabled="pwdSaving" @click="setPassword">
          {{ pwdEnabled ? '重置密码' : '设置密码' }}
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

.share-body {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 16px;
}

.share-qr {
  width: 220px;
  flex: 0 0 auto;
  text-align: center;
}

.share-qr img {
  width: 100%;
  border: 1px solid var(--hb-border);
  border-radius: 10px;
  background: #fff;
  display: block;
}

.share-links {
  flex: 1 1 200px;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.share-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--hb-border);
  border-radius: 8px;
  background: #fafbfc;
}

.share-meta {
  min-width: 0;
}

.share-label {
  font-size: 12px;
  color: var(--hb-muted);
  margin-bottom: 4px;
}

.share-value {
  word-break: break-all;
  line-height: 1.6;
}

.share-tip {
  font-size: 12px;
  line-height: 1.6;
  padding: 8px 10px;
  border-radius: 8px;
  background: #f6f8fa;
}

.share-actions {
  width: 100%;
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
  margin-top: 4px;
}

.share-actions a {
  text-decoration: none;
}
</style>
