import { reactive } from 'vue'
import { appURL } from '@/api'

export interface PingInfo {
  status: string
  time: number
  version: string
  buildId: string
}

function readGlobalString(key: '__COB_SHORT_LINK_VERSION__' | '__COB_SHORT_LINK_BUILD_ID__'): string {
  if (typeof window === 'undefined') return ''
  const value = window[key]
  return typeof value === 'string' ? value.trim() : ''
}

// appVersionState 保存当前页面加载到的版本与构建标识；生产环境由 index.html 注入，
// 开发环境或未注入时通过 /api/v1/ping 获取。
export const appVersionState = reactive({
  version: readGlobalString('__COB_SHORT_LINK_VERSION__') || 'dev',
  buildId: readGlobalString('__COB_SHORT_LINK_BUILD_ID__'),
})

let inFlight: Promise<PingInfo | null> | null = null

// fetchPingInfo 请求匿名探针与版本接口，附带 cache-buster 并禁用缓存。
export function fetchPingInfo(): Promise<PingInfo | null> {
  if (inFlight) return inFlight
  const url = `${appURL('/api/v1/ping')}?_=${Date.now()}`
  inFlight = fetch(url, {
    method: 'GET',
    credentials: 'same-origin',
    cache: 'no-store',
    headers: {
      Accept: 'application/json',
      'X-Requested-With': 'fetch',
    },
  })
    .then(async (res) => {
      if (!res.ok) return null
      const data = await res.json()
      return {
        status: typeof data?.status === 'string' ? data.status : '',
        time: typeof data?.time === 'number' ? data.time : 0,
        version: typeof data?.version === 'string' ? data.version : '',
        buildId: typeof data?.buildId === 'string' ? data.buildId : '',
      }
    })
    .catch(() => null)
    .finally(() => {
      inFlight = null
    })
  return inFlight
}

// refreshAppVersion 在页面未获得入口注入信息时，用接口返回补齐版本显示。
export async function refreshAppVersion(): Promise<PingInfo | null> {
  const info = await fetchPingInfo()
  if (info && info.version && !appVersionState.buildId) {
    appVersionState.version = info.version
    appVersionState.buildId = info.buildId
  }
  return info
}

// ensureAppVersion 仅在缺少注入构建标识时请求一次版本接口，避免正常页面重复请求。
export function ensureAppVersion(): Promise<PingInfo | null> {
  if (appVersionState.version && appVersionState.buildId) return Promise.resolve(null)
  return refreshAppVersion()
}
