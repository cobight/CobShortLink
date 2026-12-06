<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, ApiError } from '@/api'
import type { Paged, Role, User } from '@/types'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const items = ref<User[]>([])
const roles = ref<Role[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const filters = reactive({ keyword: '', roleId: null as number | null, status: '' })

const createOpen = ref(false)
const editOpen = ref(false)
const editing = ref<User | null>(null)
const saving = ref(false)
const busy = ref(false)
const error = ref('')
const tempPassword = ref('')
const tempOpen = ref(false)

const createForm = reactive({ username: '', displayName: '', roleId: null as number | null, password: '' })
const editForm = reactive({ displayName: '', roleId: null as number | null, status: 1 })

const assignableRoles = computed(() => roles.value)

async function load() {
  loading.value = true
  try {
    const res = await api.get<Paged<User>>('/api/v1/users', {
      page: page.value,
      pageSize: pageSize.value,
      keyword: filters.keyword,
      roleId: filters.roleId,
      status: filters.status,
    })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '加载用户失败')
  } finally {
    loading.value = false
  }
}

async function loadRoles() {
  try {
    const res = await api.get('/api/v1/roles')
    roles.value = res.items
  } catch {
    // 仅超管可访问；加载失败说明没有权限
  }
}

function openCreate() {
  Object.assign(createForm, { username: '', displayName: '', roleId: roles.value.find((r) => r.code === 'viewer')?.id ?? null, password: '' })
  error.value = ''
  createOpen.value = true
}

async function create() {
  if (saving.value) return
  error.value = ''
  if (!createForm.username.trim()) {
    error.value = '请输入用户名'
    return
  }
  if (!createForm.roleId) {
    error.value = '请选择角色'
    return
  }
  saving.value = true
  try {
    const res = await api.post('/api/v1/users', {
      username: createForm.username.trim(),
      displayName: createForm.displayName.trim(),
      roleId: createForm.roleId,
      password: createForm.password,
    })
    createOpen.value = false
    if (res.temporaryPassword) {
      tempPassword.value = res.temporaryPassword
      tempOpen.value = true
    }
    ElMessage.success('用户已创建，首次登录需修改密码')
    load()
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '创建失败'
  } finally {
    saving.value = false
  }
}

function openEdit(u: User) {
  editing.value = u
  Object.assign(editForm, { displayName: u.displayName, roleId: u.roleId, status: u.status })
  error.value = ''
  editOpen.value = true
}

async function saveEdit() {
  if (!editing.value || saving.value) return
  error.value = ''
  saving.value = true
  try {
    await api.patch(`/api/v1/users/${editing.value.id}`, {
      displayName: editForm.displayName.trim(),
      roleId: editForm.roleId,
      status: editForm.status,
    })
    editOpen.value = false
    ElMessage.success('用户已更新')
    load()
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '保存失败'
  } finally {
    saving.value = false
  }
}

async function resetPassword(u: User) {
  if (busy.value) return
  busy.value = true
  try {
    await ElMessageBox.confirm(`将为 ${u.username} 生成新的临时密码，其所有会话将立即失效。`, '重置密码', {
      type: 'warning',
      confirmButtonText: '重置',
      cancelButtonText: '取消',
    })
    const res = await api.post(`/api/v1/users/${u.id}/reset-password`)
    tempPassword.value = res.temporaryPassword
    tempOpen.value = true
    load()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(e instanceof ApiError ? e.message : '重置失败')
  } finally {
    busy.value = false
  }
}

async function toggleStatus(u: User) {
  if (busy.value) return
  busy.value = true
  try {
    await api.patch(`/api/v1/users/${u.id}`, { status: u.status === 1 ? 0 : 1 })
    ElMessage.success(u.status === 1 ? '已停用' : '已启用')
    load()
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '操作失败')
  } finally {
    busy.value = false
  }
}

async function copyTemp() {
  try {
    await navigator.clipboard.writeText(tempPassword.value)
    ElMessage.success('已复制临时密码')
  } catch {
    ElMessage.warning('浏览器不允许自动复制')
  }
}

function isSelf(u: User) {
  return u.id === auth.user?.id
}

onMounted(() => {
  load()
  loadRoles()
})
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">用户管理</h1>
        <p class="page-subtitle">仅超级管理员可见。系统不提供删除用户，只能停用；停用后会话立即失效。</p>
      </div>
      <el-button type="primary" @click="openCreate"><el-icon><Plus /></el-icon>新建用户</el-button>
    </div>

    <div class="card">
      <div class="filter-bar" style="margin-bottom: 16px">
        <el-input v-model="filters.keyword" placeholder="用户名 / 显示名" clearable style="width: 200px" @keyup.enter="() => { page = 1; load() }" />
        <el-select v-model="filters.roleId" placeholder="全部角色" clearable style="width: 160px" @change="() => { page = 1; load() }">
          <el-option v-for="r in assignableRoles" :key="r.id" :value="r.id" :label="r.name" />
        </el-select>
        <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 130px" @change="() => { page = 1; load() }">
          <el-option value="1" label="启用" />
          <el-option value="0" label="停用" />
        </el-select>
        <el-button @click="() => { page = 1; load() }"><el-icon><Search /></el-icon>查询</el-button>
      </div>

      <el-table v-loading="loading" :data="items" stripe empty-text="没有用户">
        <el-table-column label="用户" min-width="180">
          <template #default="{ row }">
            <div class="link-cell-main">
              {{ row.displayName || row.username }}
              <el-tag v-if="isSelf(row)" size="small" effect="plain">当前账号</el-tag>
            </div>
            <div class="muted mono" style="font-size: 12px">{{ row.username }}</div>
          </template>
        </el-table-column>
        <el-table-column label="角色" width="140">
          <template #default="{ row }">
            <el-tag size="small" :type="row.role?.code === 'super_admin' ? 'warning' : 'primary'" effect="light">{{ row.role?.name }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'">{{ row.status === 1 ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="需改密" width="90">
          <template #default="{ row }"><el-tag v-if="row.mustChangePassword" size="small" type="warning" effect="plain">是</el-tag><span v-else class="muted">否</span></template>
        </el-table-column>
        <el-table-column label="最近登录" width="170">
          <template #default="{ row }">
            <span class="muted" style="font-size: 12px">{{ row.lastLoginAt ? new Date(row.lastLoginAt * 1000).toLocaleString('zh-CN', { hour12: false }) : '从未登录' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="230" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button size="small" text @click="openEdit(row)">编辑</el-button>
              <el-button size="small" text type="primary" @click="resetPassword(row)">重置密码</el-button>
              <el-button size="small" text :type="row.status === 1 ? 'warning' : 'success'" :disabled="isSelf(row)" @click="toggleStatus(row)">
                {{ row.status === 1 ? '停用' : '启用' }}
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
          :page-sizes="[10, 20, 50]"
          layout="total, sizes, prev, pager, next"
          background
          @current-change="load"
          @size-change="() => { page = 1; load() }"
        />
      </div>
    </div>

    <el-dialog v-model="createOpen" title="新建用户" width="520px">
      <el-form label-position="top">
        <el-form-item label="用户名" required>
          <el-input v-model="createForm.username" placeholder="3-32 位字母、数字或 _ . -" />
        </el-form-item>
        <el-form-item label="显示名">
          <el-input v-model="createForm.displayName" placeholder="可选，默认与用户名一致" />
        </el-form-item>
        <el-form-item label="角色" required>
          <el-select v-model="createForm.roleId" style="width: 100%">
            <el-option v-for="r in assignableRoles" :key="r.id" :value="r.id" :label="`${r.name}（${r.code}）`" />
          </el-select>
        </el-form-item>
        <el-form-item label="初始密码">
          <el-input v-model="createForm.password" placeholder="留空自动生成临时密码（仅显示一次）" show-password />
          <div class="muted" style="font-size: 12px; margin-top: 4px">新用户首次登录必须修改密码。</div>
        </el-form-item>
        <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="create">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editOpen" title="编辑用户" width="520px">
      <el-form v-if="editing" label-position="top">
        <el-form-item label="用户名">
          <el-input :model-value="editing.username" disabled />
        </el-form-item>
        <el-form-item label="显示名">
          <el-input v-model="editForm.displayName" />
        </el-form-item>
        <el-form-item label="角色">
          <el-select v-model="editForm.roleId" style="width: 100%" :disabled="isSelf(editing)">
            <el-option v-for="r in assignableRoles" :key="r.id" :value="r.id" :label="r.name" />
          </el-select>
          <div v-if="isSelf(editing)" class="muted" style="font-size: 12px; margin-top: 4px">不能修改自己的角色。</div>
        </el-form-item>
        <el-form-item label="状态">
          <el-switch v-model="editForm.status" :active-value="1" :inactive-value="0" active-text="启用" inactive-text="停用" :disabled="isSelf(editing)" />
        </el-form-item>
        <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
      </el-form>
      <template #footer>
        <el-button @click="editOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveEdit">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="tempOpen" title="临时密码（只显示一次）" width="480px">
      <el-alert type="warning" :closable="false" show-icon title="请立即复制并通过安全渠道交给用户；关闭后无法再次查看。" />
      <div class="temp-box">
        <span class="mono">{{ tempPassword }}</span>
      </div>
      <template #footer>
        <el-button type="primary" @click="copyTemp">复制临时密码</el-button>
        <el-button @click="tempOpen = false">我已保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.temp-box {
  margin-top: 16px;
  padding: 18px;
  border-radius: 10px;
  background: #f5f7fa;
  border: 1px dashed #c9cdd4;
  text-align: center;
  font-size: 18px;
  letter-spacing: 0.06em;
}
</style>
