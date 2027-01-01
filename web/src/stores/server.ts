import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api } from '@/api'

export interface ServerStatus {
  status: string
  version: string
  buildId?: string
  buildTime?: string
  startedAt: number
  uptimeSec: number
  dbReady: boolean
  geoReady: boolean
  geoError: string
  adminAddr: string
  shortAddr: string
}

export const useServerStore = defineStore('server', () => {
  const status = ref<ServerStatus | null>(null)
  const config = ref<Record<string, any>>({})
  const loading = ref(false)

  async function fetchStatus() {
    loading.value = true
    try {
      const [s, cfg] = await Promise.all([
        api.get('/api/v1/server/status'),
        api.get('/api/v1/settings'),
      ])
      status.value = s
      config.value = cfg.config || {}
    } finally {
      loading.value = false
    }
  }

  return { status, config, loading, fetchStatus }
})
