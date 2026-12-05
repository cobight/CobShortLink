<script setup lang="ts">
import { useRouter } from 'vue-router'
const router = useRouter()
</script>

<template>
  <div class="auth-shell">
    <div class="auth-card" style="text-align: center">
      <div style="font-size: 52px">🔒</div>
      <h1 class="auth-title">无权限访问</h1>
      <p class="auth-subtitle">当前账号没有访问该页面的权限。如需开通，请联系超级管理员调整角色。</p>
      <el-button type="primary" @click="router.push('/links')">返回链接列表</el-button>
    </div>
  </div>
</template>
