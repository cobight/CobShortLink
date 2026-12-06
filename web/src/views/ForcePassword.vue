<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { api, ApiError } from '@/api'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const router = useRouter()
const loading = ref(false)
const error = ref('')
const form = reactive({ oldPassword: '', newPassword: '', confirm: '' })

async function submit() {
  if (loading.value) return
  error.value = ''
  if (!form.oldPassword || !form.newPassword) {
    error.value = '请填写当前密码与新密码'
    return
  }
  if (form.newPassword.length < 10) {
    error.value = '新密码至少需要 10 位'
    return
  }
  if (form.newPassword !== form.confirm) {
    error.value = '两次输入的新密码不一致'
    return
  }
  loading.value = true
  try {
    await api.post('/auth/password', { oldPassword: form.oldPassword, newPassword: form.newPassword })
    ElMessage.success('密码已更新，其他设备的会话已退出')
    await auth.fetchMe()
    router.push('/links')
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '修改失败，请稍后重试'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="auth-shell">
    <div class="auth-card">
      <div class="brand">
        <div class="brand-mark">h</div>
        <div class="brand-name">CobShortLink</div>
      </div>
      <h1 class="auth-title">修改密码</h1>
      <p class="auth-subtitle">当前账号需要修改密码后才能继续使用。修改后其他会话会立即失效。</p>
      <el-form label-position="top" @submit.prevent="submit">
        <el-form-item label="当前密码">
          <el-input v-model="form.oldPassword" type="password" show-password size="large" autocomplete="current-password" />
        </el-form-item>
        <el-form-item label="新密码">
          <el-input v-model="form.newPassword" type="password" show-password size="large" autocomplete="new-password" placeholder="至少 10 位，且不能与用户名相同" />
        </el-form-item>
        <el-form-item label="确认新密码">
          <el-input v-model="form.confirm" type="password" show-password size="large" autocomplete="new-password" @keyup.enter="submit" />
        </el-form-item>
        <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon style="margin-bottom: 16px" />
        <el-button type="primary" size="large" style="width: 100%" :loading="loading" @click="submit">保存新密码</el-button>
      </el-form>
    </div>
  </div>
</template>
