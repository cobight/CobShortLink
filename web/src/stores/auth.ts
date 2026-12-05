import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api } from '@/api'
import type { User } from '@/types'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<User | null>(null)
  const permissions = ref<string[]>([])
  const initialized = ref(false)
  const mustChangePassword = ref(false)

  const isLoggedIn = computed(() => !!user.value)
  const isSuper = computed(() => user.value?.role?.code === 'super_admin')

  function can(perm: string): boolean {
    if (!perm) return true
    return isSuper.value || permissions.value.includes('*') || permissions.value.includes(perm)
  }

  async function login(username: string, password: string) {
    const res = await api.post('/auth/login', { username, password })
    apply(res)
    initialized.value = true
  }

  function apply(res: any) {
    user.value = res.user
    permissions.value = res.permissions || res.user?.role?.permissions || []
    mustChangePassword.value = !!res.mustChangePassword || !!res.user?.mustChangePassword
  }

  async function fetchMe() {
    try {
      const res = await api.get('/auth/me')
      apply(res)
    } catch {
      reset()
    } finally {
      initialized.value = true
    }
  }

  async function logout() {
    try {
      await api.post('/auth/logout')
    } finally {
      reset()
    }
  }

  function reset() {
    user.value = null
    permissions.value = []
    mustChangePassword.value = false
  }

  return {
    user,
    permissions,
    initialized,
    mustChangePassword,
    isLoggedIn,
    isSuper,
    can,
    login,
    fetchMe,
    logout,
    reset,
  }
})
