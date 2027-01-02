import { ApiError } from '@/api'
import { settingsApi } from '@/api/settings'
import type { AmapClientSettings } from '@/types'

// 高德 JS API 2.0 的加载结果：仅在打开地图选点弹窗时按需加载。
export interface AmapLoadResult {
  ok: boolean
  AMap?: any
  config?: AmapClientSettings
  reason?: 'not_configured' | 'forbidden' | 'load_failed' | 'network'
  message?: string
}

const AMAP_SCRIPT_ID = 'cob-amap-jsapi'
const AMAP_PLUGINS = [
  'AMap.AutoComplete',
  'AMap.PlaceSearch',
  'AMap.Geocoder',
  'AMap.GeometryUtil',
  'AMap.CircleEditor',
].join(',')

let pendingLoad: Promise<AmapLoadResult> | null = null

function amapScriptURL(key: string): string {
  return `https://webapi.amap.com/maps?v=2.0&key=${encodeURIComponent(key)}&plugin=${encodeURIComponent(AMAP_PLUGINS)}`
}

// loadAmap 动态加载高德 JS API 2.0；已注入 window.AMap（例如测试 mock）时直接复用。
export function loadAmap(): Promise<AmapLoadResult> {
  if (pendingLoad) return pendingLoad
  pendingLoad = (async (): Promise<AmapLoadResult> => {
    let config: AmapClientSettings
    try {
      config = await settingsApi.getAmap()
    } catch (e) {
      if (e instanceof ApiError && e.status === 403) {
        return { ok: false, reason: 'forbidden', message: '当前账号无权读取高德地图配置' }
      }
      if (e instanceof ApiError && e.status === 401) {
        return { ok: false, reason: 'forbidden', message: '登录状态已失效，请重新登录后再试' }
      }
      return { ok: false, reason: 'network', message: '读取高德地图配置失败，请检查网络后重试' }
    }
    if (!config || !config.configured || !config.jsApiKey) {
      return { ok: false, reason: 'not_configured' }
    }
    const w = window as any
    // 高德 JS API 2.0 必须在脚本加载前设置安全密钥。
    w._AMapSecurityConfig = { securityJsCode: config.securityJsCode || '' }
    if (w.AMap && typeof w.AMap.Map === 'function') {
      return { ok: true, AMap: w.AMap, config }
    }
    try {
      const AMap = await new Promise<any>((resolve, reject) => {
        const existing = document.getElementById(AMAP_SCRIPT_ID) as HTMLScriptElement | null
        if (existing) {
          existing.addEventListener('load', () => resolve((window as any).AMap))
              existing.addEventListener('error', () => reject(new Error('load_failed')))
          return
        }
        const script = document.createElement('script')
        script.id = AMAP_SCRIPT_ID
        script.async = true
        script.src = amapScriptURL(config.jsApiKey)
        let settled = false
        const timer = window.setTimeout(() => {
          if (settled) return
          settled = true
          script.remove()
          reject(new Error('load_timeout'))
        }, 15000)
        script.onload = () => {
          if (settled) return
          settled = true
          window.clearTimeout(timer)
          if ((window as any).AMap) resolve((window as any).AMap)
          else reject(new Error('load_failed'))
        }
        script.onerror = () => {
          if (settled) return
          settled = true
          window.clearTimeout(timer)
          script.remove()
          reject(new Error('load_failed'))
        }
        document.head.appendChild(script)
      })
      return { ok: true, AMap, config }
    } catch {
      return { ok: false, reason: 'load_failed', message: '高德地图脚本加载失败，请检查 Key、安全密钥与域名白名单配置' }
    }
  })()
  // 加载失败时允许下次打开弹窗重试。
  void pendingLoad.then((result) => {
    if (!result.ok) pendingLoad = null
  })
  return pendingLoad
}

// resetAmapLoaderForTest 仅用于测试或需要强制重载时清空缓存状态。
export function resetAmapLoader() {
  pendingLoad = null
}
