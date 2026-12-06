<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, ApiError } from '@/api'
import type { Domain } from '@/types'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const canWrite = computed(() => auth.can('domain:write'))

const items = ref<Domain[]>([])
const loading = ref(false)
const dialogOpen = ref(false)
const editing = ref<Domain | null>(null)
const saving = ref(false)
const busy = ref(false)
const error = ref('')
const state: any = reactive({ host: '', baseUrl: '', name: '', status: 1 })

async function load() {
  loading.value = true
  try {
    const res = await api.get('/api/v1/domains')
    items.value = res.items
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '加载域名失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  Object.assign(state, { host: '', baseUrl: '', name: '', status: 1 })
  error.value = ''
  dialogOpen.value = true
}

function openEdit(d: Domain) {
  editing.value = d
  Object.assign(state, { host: d.host, baseUrl: d.baseUrl, name: d.name, status: d.status })
  error.value = ''
  dialogOpen.value = true
}

async function save() {
  if (saving.value) return
  error.value = ''
  if (!state.host.trim() || !state.baseUrl.trim()) {
    error.value = '域名与 baseUrl 不能为空'
    return
  }
  saving.value = true
  try {
    const payload = { host: state.host.trim(), baseUrl: state.baseUrl.trim().replace(/\/+$/, ''), name: state.name.trim(), status: state.status }
    if (editing.value) await api.patch(`/api/v1/domains/${editing.value.id}`, payload)
    else await api.post('/api/v1/domains', payload)
    ElMessage.success('已保存')
    dialogOpen.value = false
    load()
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '保存失败'
  } finally {
    saving.value = false
  }
}

async function setDefault(d: Domain) {
  if (busy.value) return
  busy.value = true
  try {
    await api.post(`/api/v1/domains/${d.id}/default`)
    ElMessage.success('已设为默认域名')
    load()
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '操作失败')
  } finally {
    busy.value = false
  }
}

async function remove(d: Domain) {
  if (busy.value) return
  busy.value = true
  try {
    await ElMessageBox.prompt(`该操作不可恢复。如确认删除，请输入域名 ${d.host}：`, '删除域名', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
      inputValidator: (v: string) => v === d.host || '输入的域名不一致',
    })
    await api.delete(`/api/v1/domains/${d.id}`)
    ElMessage.success('已删除')
    load()
  } catch (e: any) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(e instanceof ApiError ? e.message : '删除失败')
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
        <h1 class="page-title">短链域名</h1>
        <p class="page-subtitle">短链端口按 Host 头路由；每个域名需在 DNS / Ingress 中指向短链端口。</p>
      </div>
      <el-button v-if="canWrite" type="primary" @click="openCreate"><el-icon><Plus /></el-icon>新增域名</el-button>
    </div>

    <div class="card">
      <el-table v-loading="loading" :data="items" stripe empty-text="还没有短链域名">
        <el-table-column label="域名" min-width="220">
          <template #default="{ row }">
            <div class="link-cell-main">
              <span class="mono">{{ row.host }}</span>
              <el-tag v-if="row.isDefault" size="small" type="warning" effect="plain">默认</el-tag>
            </div>
            <div class="muted" style="font-size: 12px">{{ row.name || '—' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="Base URL" min-width="220">
          <template #default="{ row }"><span class="mono">{{ row.baseUrl }}</span></template>
        </el-table-column>
        <el-table-column label="链接数" width="90" prop="linkCount" />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'" effect="light">{{ row.status === 1 ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column v-if="canWrite" label="操作" width="250" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button v-if="!row.isDefault" size="small" text type="primary" @click="setDefault(row)">设为默认</el-button>
              <el-button size="small" text @click="openEdit(row)">编辑</el-button>
              <el-tooltip :disabled="row.linkCount === 0 && !row.isDefault" :content="row.isDefault ? '默认域名不能删除' : '仍有链接，不能删除'" placement="top">
                <span>
                  <el-button size="small" text type="danger" :disabled="row.linkCount > 0 || row.isDefault" @click="remove(row)">删除</el-button>
                </span>
              </el-tooltip>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <el-dialog v-model="dialogOpen" :title="editing ? '编辑域名' : '新增域名'" width="560px">
      <el-form label-position="top">
        <el-form-item label="域名（Host）" required>
          <el-input v-model="state.host" placeholder="s1.example.com" :disabled="!!editing" />
          <div class="muted" style="font-size: 12px; margin-top: 4px">仅 ASCII 域名，不含协议、端口或路径；创建后不建议修改。</div>
        </el-form-item>
        <el-form-item label="Base URL" required>
          <el-input v-model="state.baseUrl" placeholder="https://s1.example.com" />
          <div class="muted" style="font-size: 12px; margin-top: 4px">协议与主机名必须与域名一致，用于拼接完整短链。</div>
        </el-form-item>
        <el-form-item label="名称（可选）">
          <el-input v-model="state.name" placeholder="例如：主站短链" maxlength="80" />
        </el-form-item>
        <el-form-item label="状态">
          <el-switch v-model="state.status" :active-value="1" :inactive-value="0" active-text="启用" inactive-text="停用" />
        </el-form-item>
        <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
      </el-form>
      <template #footer>
        <el-button @click="dialogOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>
