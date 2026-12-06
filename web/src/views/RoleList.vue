<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, ApiError } from '@/api'
import type { PermissionDef, Role } from '@/types'
import PermCheckbox from '@/components/PermCheckbox.vue'

const items = ref<Role[]>([])
const permissions = ref<PermissionDef[]>([])
const loading = ref(false)
const dialogOpen = ref(false)
const editing = ref<Role | null>(null)
const saving = ref(false)
const busy = ref(false)
const error = ref('')

const form = reactive({ code: '', name: '', description: '', permissions: [] as string[] })
const fixed = ref(false)

async function load() {
  loading.value = true
  try {
    const res = await api.get('/api/v1/roles')
    items.value = res.items
    permissions.value = res.permissions
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '加载角色失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  fixed.value = false
  Object.assign(form, { code: '', name: '', description: '', permissions: [] })
  error.value = ''
  dialogOpen.value = true
}

function openEdit(r: Role) {
  editing.value = r
  fixed.value = r.code === 'super_admin'
  Object.assign(form, {
    code: r.code,
    name: r.name,
    description: r.description,
    permissions: r.permissions.includes('*') ? [] : [...r.permissions],
  })
  error.value = ''
  dialogOpen.value = true
}

async function save() {
  if (saving.value) return
  error.value = ''
  if (!form.name.trim()) {
    error.value = '角色名称不能为空'
    return
  }
  if (!editing.value && !/^[a-z][a-z0-9_]{1,31}$/.test(form.code)) {
    error.value = '角色编码需为 2-32 位小写字母、数字或下划线，且以字母开头'
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      await api.patch(`/api/v1/roles/${editing.value.id}`, {
        name: form.name.trim(),
        description: form.description.trim(),
        permissions: fixed.value ? undefined : form.permissions,
      })
    } else {
      await api.post('/api/v1/roles', {
        code: form.code.trim(),
        name: form.name.trim(),
        description: form.description.trim(),
        permissions: form.permissions,
      })
    }
    ElMessage.success('已保存')
    dialogOpen.value = false
    load()
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '保存失败'
  } finally {
    saving.value = false
  }
}

async function remove(r: Role) {
  if (busy.value) return
  busy.value = true
  try {
    await ElMessageBox.confirm(`确定删除角色「${r.name}」吗？仍有用户使用时会被拒绝。`, '删除角色', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
    await api.delete(`/api/v1/roles/${r.id}`)
    ElMessage.success('已删除')
    load()
  } catch (e) {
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
        <h1 class="page-title">角色管理</h1>
        <p class="page-subtitle">权限使用细粒度 code；用户/角色管理永远只对超级管理员开放，不能通过角色授予。</p>
      </div>
      <el-button type="primary" @click="openCreate"><el-icon><Plus /></el-icon>新建角色</el-button>
    </div>

    <div class="card">
      <el-table v-loading="loading" :data="items" stripe>
        <el-table-column label="角色" min-width="180">
          <template #default="{ row }">
            <div class="link-cell-main">
              {{ row.name }}
              <el-tag v-if="row.isSystem" size="small" effect="plain">内置</el-tag>
            </div>
            <div class="muted mono" style="font-size: 12px">{{ row.code }}</div>
          </template>
        </el-table-column>
        <el-table-column label="说明" min-width="220" prop="description" show-overflow-tooltip />
        <el-table-column label="权限数" width="90">
          <template #default="{ row }">{{ row.code === 'super_admin' ? '全部' : row.permissions.length }}</template>
        </el-table-column>
        <el-table-column label="用户数" width="90" prop="userCount" />
        <el-table-column label="操作" width="180" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button size="small" text @click="openEdit(row)">编辑</el-button>
              <el-tooltip :disabled="!row.isSystem && row.userCount === 0" :content="row.isSystem ? '内置角色不可删除' : '仍有用户使用'" placement="top">
                <span>
                  <el-button size="small" text type="danger" :disabled="row.isSystem || row.userCount > 0" @click="remove(row)">删除</el-button>
                </span>
              </el-tooltip>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <el-dialog v-model="dialogOpen" :title="editing ? '编辑角色' : '新建角色'" width="720px" top="5vh">
      <el-form label-position="top">
        <el-row :gutter="16">
          <el-col :span="12">
            <el-form-item label="角色编码" required>
              <el-input v-model="form.code" :disabled="!!editing" placeholder="例如 content_manager" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="角色名称" required>
              <el-input v-model="form.name" placeholder="例如 内容运营" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="说明">
          <el-input v-model="form.description" type="textarea" :rows="2" maxlength="200" />
        </el-form-item>
        <el-form-item label="业务权限">
          <el-alert
            v-if="fixed"
            type="info"
            :closable="false"
            show-icon
            title="超级管理员固定拥有全部权限，不可修改。"
            style="margin-bottom: 10px"
          />
          <PermCheckbox v-model="form.permissions" :permissions="permissions" :disabled="fixed" :fixed="fixed" />
          <div class="muted" style="font-size: 12px; margin-top: 8px">用户管理与角色管理不在权限列表中，仅超级管理员可用。</div>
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
