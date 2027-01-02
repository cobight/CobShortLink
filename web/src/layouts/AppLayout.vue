<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { appVersionState } from '@/utils/appVersion'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

interface NavEntry {
  key: string
  label: string
  icon: string
  path?: string
  perm?: string
  superOnly?: boolean
  children?: NavEntry[]
}

const navEntries: NavEntry[] = [
  { key: 'links', path: '/links', label: '链接', icon: 'Link', perm: 'link:read' },
  { key: 'operations', path: '/operations', label: '操作记录', icon: 'Document', perm: 'link:audit' },
  { key: 'media', path: '/media', label: '媒体库', icon: 'Picture', perm: 'media:read' },
  { key: 'visits', path: '/visits', label: '访问日志', icon: 'DataLine', perm: 'visit:read' },
  { key: 'domains', path: '/domains', label: '短链域名', icon: 'Connection', perm: 'domain:read' },
  {
    key: 'forms',
    label: '表单',
    icon: 'Collection',
    children: [
      { key: 'form-templates', path: '/forms/templates', label: '表单模板', icon: 'Files', perm: 'form:template:read' },
      { key: 'forms', path: '/forms', label: '表单管理', icon: 'Tickets', perm: 'form:read' },
    ],
  },
  { key: 'settings', path: '/settings', label: '系统设置', icon: 'Setting', perm: 'settings:read' },
  { key: 'users', path: '/users', label: '用户管理', icon: 'User', superOnly: true },
  { key: 'roles', path: '/roles', label: '角色管理', icon: 'Avatar', superOnly: true },
]

function canSeeNav(entry: NavEntry) {
  if (entry.superOnly) return auth.isSuper
  return auth.can(entry.perm || '')
}

const visibleNav = computed<NavEntry[]>(() => {
  const out: NavEntry[] = []
  for (const entry of navEntries) {
    if (entry.children?.length) {
      const children = entry.children.filter(canSeeNav)
      if (children.length) out.push({ ...entry, children })
    } else if (canSeeNav(entry)) {
      out.push(entry)
    }
  }
  return out
})

const openMenus = computed(() =>
  visibleNav.value.some((entry) => entry.key === 'forms') ? ['forms'] : [],
)

const activePath = computed(() => {
  if (route.path.startsWith('/links')) return '/links'
  if (route.path.startsWith('/forms/templates')) return '/forms/templates'
  if (route.path === '/forms' || /^\/forms\/\d+\/submissions$/.test(route.path)) return '/forms'
  return route.path
})

const currentTitle = computed(() => (route.meta.title as string) || '链接')
const isDesignerRoute = computed(
  () => route.name === 'form-template-new' || route.name === 'form-template-design',
)

async function onLogout() {
  await auth.logout()
  router.push('/login')
}
</script>

<template>
  <el-container class="layout" :class="{ 'layout-designer': isDesignerRoute }">
    <el-aside width="224px" class="sidebar">
      <div class="sidebar-brand">
        <div class="brand-mark">h</div>
        <div>
          <div class="brand-name" style="color: #fff">CobShortLink</div>
          <div class="brand-sub">短链管理后台</div>
        </div>
      </div>
      <el-menu
        :default-active="activePath"
        :default-openeds="openMenus"
        router
        class="side-menu"
        background-color="transparent"
        text-color="#cbd5e1"
        active-text-color="#ffffff"
      >
        <template v-for="entry in visibleNav" :key="entry.key">
          <el-sub-menu v-if="entry.children && entry.children.length" :index="entry.key">
            <template #title>
              <el-icon><component :is="entry.icon" /></el-icon>
              <span>{{ entry.label }}</span>
            </template>
            <el-menu-item v-for="child in entry.children" :key="child.key" :index="child.path || ''">
              <el-icon><component :is="child.icon" /></el-icon>
              <span>{{ child.label }}</span>
            </el-menu-item>
          </el-sub-menu>
          <el-menu-item v-else :index="entry.path || ''">
            <el-icon><component :is="entry.icon" /></el-icon>
            <span>{{ entry.label }}</span>
          </el-menu-item>
        </template>
      </el-menu>
      <div
        class="sidebar-footer"
        :title="'构建标识：' + (appVersionState.buildId || 'dev')"
      >
        {{ appVersionState.version }} · 单机部署
      </div>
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

.side-menu :deep(.el-menu-item),
.side-menu :deep(.el-sub-menu__title) {
  border-radius: 8px;
  margin-bottom: 4px;
  height: 44px;
}

.side-menu :deep(.el-menu-item.is-active) {
  background: linear-gradient(90deg, rgba(37, 99, 235, 0.95), rgba(37, 99, 235, 0.7));
}

.side-menu :deep(.el-menu-item:hover),
.side-menu :deep(.el-sub-menu__title:hover) {
  background: rgba(255, 255, 255, 0.06);
}

.side-menu :deep(.el-sub-menu .el-menu) {
  background: transparent;
}

.side-menu :deep(.el-sub-menu .el-menu-item) {
  padding-left: 44px;
  height: 40px;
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
  .layout-designer .sidebar {
    display: none;
  }

  .sidebar {
    width: 72px !important;
  }
  .sidebar-brand {
    padding: 0;
    justify-content: center;
  }
  .sidebar-brand > div:last-child,
  .sidebar-footer,
  .side-menu :deep(.el-menu-item span),
  .side-menu :deep(.el-sub-menu__title span) {
    display: none;
  }
}
</style>
