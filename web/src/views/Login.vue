<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '@/stores/auth'
import { ApiError } from '@/api'
import { appVersionState } from '@/utils/appVersion'

const auth = useAuthStore()
const router = useRouter()
const route = useRoute()
const loading = ref(false)
const error = ref('')
const form = reactive({ username: '', password: '' })

async function submit() {
  if (loading.value) return
  if (!form.username || !form.password) {
    error.value = '请输入用户名和密码'
    return
  }
  loading.value = true
  error.value = ''
  try {
    await auth.login(form.username.trim(), form.password)
    if (auth.mustChangePassword) {
      router.push('/force-password')
      return
    }
    const redirect = (route.query.redirect as string) || '/links'
    router.push(redirect)
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '登录失败，请稍后重试'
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
      <h1 class="auth-title">登录管理后台</h1>
      <p class="auth-subtitle">使用管理员创建的账号登录，系统不开放注册。</p>

      <el-form @submit.prevent="submit" label-position="top">
        <el-form-item label="用户名" class="login-field">
          <el-input v-model="form.username" size="large" placeholder="请输入用户名" autocomplete="username" @keyup.enter="submit">
            <template #prefix><el-icon><User /></el-icon></template>
          </el-input>
        </el-form-item>
        <el-form-item label="密码" class="login-field">
          <el-input
            v-model="form.password"
            size="large"
            type="password"
            show-password
            placeholder="请输入密码"
            autocomplete="current-password"
            @keyup.enter="submit"
          >
            <template #prefix><el-icon><Lock /></el-icon></template>
          </el-input>
        </el-form-item>
        <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon style="margin-bottom: 16px" />
        <el-button type="primary" size="large" style="width: 100%" :loading="loading" @click="submit">登录</el-button>
      </el-form>

      <div class="auth-footer">
        登录失败会按 IP 与用户名限流；忘记密码请联系超级管理员重置。<br />
        首次部署会自动生成主密钥并写入 <span class="mono">config.json</span>（已有配置始终以
        <span class="mono">config.json</span> 为准，环境变量不同仅告警忽略，请妥善备份），并通过
        <span class="mono">COB_SHORT_LINK_INIT_ADMIN_USERNAME</span> /
        <span class="mono">COB_SHORT_LINK_INIT_ADMIN_PASSWORD</span> 注入初始超管账号。
        <div class="auth-version" :title="'构建标识：' + (appVersionState.buildId || 'dev')">
          CobShortLink {{ appVersionState.version }} · 单机部署
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.auth-version {
  margin-top: 8px;
  font-size: 11px;
  color: #94a3b8;
  letter-spacing: 0.02em;
}
</style>
