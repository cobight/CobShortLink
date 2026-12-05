<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

interface NavItem {
  path: string
  label: string
  icon: string
  perm?: string
  superOnly?: boolean
}

const navItems: NavItem[] = [
  { path: '/links', label: '链接', icon: 'Link', perm: 'link:read' },
  { path: '/operations', label: '操作记录', icon: 'Document', perm: 'link:audit' },
  { path: '/media', label: '媒体库', icon: 'Picture', perm: 'media:read' },
  { path: '/visits', label: '访问日志', icon: 'DataLine', perm: 'visit:read' },
  { path: '/domains', label: '短链域名', icon: 'Connection', perm: 'domain:read' },
  { path: '/settings', label: '系统设置', icon: 'Setting', perm: 'settings:read' },
  { path: '/users', label: '用户管理', icon: 'User', superOnly: true },
  { path: '/roles', label: '角色管理', icon: 'Avatar', superOnly: true },
]

const visibleItems = computed(() => navItems.filter((n) => (n.superOnly ? auth.isSuper : auth.can(n.perm || ''))))

const activePath = computed(() => {
  if (route.path.startsWith('/links')) return '/links'
  return route.path
})

const currentTitle = computed(() => (route.meta.title as string) || '链接')

async function onLogout() {
  await auth.logout()
  router.push('/login')
}
</script>

<template>
  <el-container class="layout">
    <el-aside width="224px" class="sidebar">
      <div class="sidebar-brand">
        <div class="brand-mark">h</div>
        <div>
          <div class="brand-name" style="color: #fff">CobShortLink</div>
          <div class="brand-sub">短链管理后台</div>
        </div>
      </div>
      <el-menu :default-active="activePath" router class="side-menu" background-color="transparent" text-color="#cbd5e1" active-text-color="#ffffff">
        <el-menu-item v-for="item in visibleItems" :key="item.path" :index="item.path">
          <el-icon><component :is="item.icon" /></el-icon>
          <span>{{ item.label }}</span>
        </el-menu-item>
      </el-menu>
      <div class="sidebar-footer">v1 · 单机部署</div>
    </el-aside>

    <el-container>
      <el-header class="topbar">
        <div>
          <div class="topbar-title">{{ currentTitle }}</div>
        </div>
        <div class="topbar-right">
          <el-tag v-if="auth.isSuper" size="small" type="warning" effect="plain">超级管理员</el-tag>
          <el-tag v-else size="small" effect="plain">{{ auth.user?.role?.name }}</el-tag>
          <el-dropdown trigger="click" @command="(c: string) => c === 'logout' && onLogout()">
            <span class="user-chip">
              <el-avatar :size="28">{{ (auth.user?.displayName || auth.user?.username || '?').slice(0, 1) }}</el-avatar>
              <span>{{ auth.user?.displayName || auth.user?.username }}</span>
              <el-icon><ArrowDown /></el-icon>
            </span>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item disabled>{{ auth.user?.username }}</el-dropdown-item>
                <el-dropdown-item command="logout" divided>退出登录</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </el-header>
      <el-main class="main-area">
        <router-view />
      </el-main>
    </el-container>
  </el-container>
</template>

<style scoped>
.layout {
  height: 100%;
}

.sidebar {
  background: var(--hb-sidebar);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.sidebar-brand {
  height: 72px;
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 0 20px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.07);
}

.brand-sub {
  color: #94a3b8;
  font-size: 11px;
  margin-top: 2px;
}

.side-menu {
  border-right: none;
  padding: 12px 10px;
  flex: 1;
}

.side-menu :deep(.el-menu-item) {
  border-radius: 8px;
  margin-bottom: 4px;
  height: 44px;
}

.side-menu :deep(.el-menu-item.is-active) {
  background: linear-gradient(90deg, rgba(37, 99, 235, 0.95), rgba(37, 99, 235, 0.7));
}

.side-menu :deep(.el-menu-item:hover) {
  background: rgba(255, 255, 255, 0.06);
}

.sidebar-footer {
  padding: 16px 20px;
  color: #64748b;
  font-size: 11px;
  border-top: 1px solid rgba(255, 255, 255, 0.07);
}

.topbar {
  height: 64px;
  background: #fff;
  border-bottom: 1px solid var(--hb-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 24px;
}

.topbar-title {
  font-size: 15px;
  font-weight: 600;
}

.topbar-right {
  display: flex;
  align-items: center;
  gap: 14px;
}

.user-chip {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  font-size: 13px;
  color: var(--hb-text);
  outline: none;
}

.main-area {
  padding: 0;
  overflow-y: auto;
  background: var(--hb-bg);
}

@media (max-width: 860px) {
  .sidebar {
    width: 72px !important;
  }
  .sidebar-brand {
    padding: 0;
    justify-content: center;
  }
  .sidebar-brand > div:last-child,
  .sidebar-footer,
  .side-menu :deep(.el-menu-item span) {
    display: none;
  }
}
</style>
