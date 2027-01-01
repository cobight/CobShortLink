import { createRouter, createWebHistory } from 'vue-router'
import { appBasePath } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { isChunkLoadError, recoverFromChunkLoadFailure } from '@/utils/chunkRecovery'

const router = createRouter({
  history: createWebHistory(appBasePath()),
  routes: [
    { path: '/login', name: 'login', component: () => import('@/views/Login.vue'), meta: { public: true, guestOnly: true } },
    { path: '/force-password', name: 'force-password', component: () => import('@/views/ForcePassword.vue'), meta: { authOnly: true } },
    {
      path: '/',
      component: () => import('@/layouts/AppLayout.vue'),
      children: [
        { path: '', redirect: '/links' },
        { path: 'links', name: 'links', component: () => import('@/views/LinkList.vue'), meta: { perm: 'link:read', title: '链接' } },
        { path: 'links/:id', name: 'link-detail', component: () => import('@/views/LinkDetail.vue'), meta: { perm: 'link:read', title: '链接详情' } },
        { path: 'operations', name: 'operations', component: () => import('@/views/OperationLog.vue'), meta: { perm: 'link:audit', title: '操作记录' } },
        { path: 'media', name: 'media', component: () => import('@/views/MediaLibrary.vue'), meta: { perm: 'media:read', title: '媒体库' } },
        { path: 'domains', name: 'domains', component: () => import('@/views/DomainList.vue'), meta: { perm: 'domain:read', title: '短链域名' } },
        { path: 'forms/templates', name: 'form-templates', component: () => import('@/views/FormTemplateList.vue'), meta: { perm: 'form:template:read', title: '表单模板' } },
        { path: 'forms/templates/new', name: 'form-template-new', component: () => import('@/views/FormDesigner.vue'), meta: { perm: 'form:template:write', title: '新建表单模板' } },
        { path: 'forms/templates/:id/design', name: 'form-template-design', component: () => import('@/views/FormDesigner.vue'), meta: { perm: 'form:template:write', title: '表单设计器' } },
        { path: 'forms', name: 'forms', component: () => import('@/views/FormList.vue'), meta: { perm: 'form:read', title: '表单管理' } },
        { path: 'forms/:id/submissions', name: 'form-submissions', component: () => import('@/views/FormSubmissionList.vue'), meta: { perm: 'form:submission:read', title: '表单提交记录' } },
        { path: 'visits', name: 'visits', component: () => import('@/views/VisitLog.vue'), meta: { perm: 'visit:read', title: '访问日志' } },
        { path: 'settings', name: 'settings', component: () => import('@/views/Settings.vue'), meta: { perm: 'settings:read', title: '系统设置' } },
        { path: 'users', name: 'users', component: () => import('@/views/UserList.vue'), meta: { perm: '__super', title: '用户管理' } },
        { path: 'roles', name: 'roles', component: () => import('@/views/RoleList.vue'), meta: { perm: '__super', title: '角色管理' } },
        { path: '403', name: 'forbidden', component: () => import('@/views/Forbidden.vue'), meta: { title: '无权访问' } },
      ],
    },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})

router.beforeEach(async (to) => {
  // meta.public 表示无需登录即可访问的页面（例如公开表单独立入口），
  // 不加载管理端会话、不跳登录；meta.guestOnly 表示仅未登录可见（登录页），
  // 已登录时回到管理首页。
  if (to.meta.public && !to.meta.guestOnly) {
    return true
  }
  const auth = useAuthStore()
  if (!auth.initialized) {
    await auth.fetchMe()
  }
  if (to.meta.guestOnly) {
    return auth.isLoggedIn ? { path: '/links' } : true
  }
  if (!auth.isLoggedIn) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }
  if (auth.mustChangePassword && to.path !== '/force-password') {
    return { path: '/force-password' }
  }
  if (to.meta.perm === '__super') {
    return auth.isSuper ? true : { path: '/403' }
  }
  const perm = to.meta.perm as string | undefined
  if (perm && !auth.can(perm)) {
    return { path: '/403' }
  }
  return true
})

// 路由懒加载 chunk 失败时尝试刷新一次恢复；冷却窗口防止循环刷新。
router.onError((error) => {
  if (isChunkLoadError(error)) recoverFromChunkLoadFailure()
})

export default router
