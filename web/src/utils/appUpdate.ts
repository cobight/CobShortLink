import { reactive } from 'vue'
import type { Router } from 'vue-router'
import { appVersionState, fetchPingInfo } from '@/utils/appVersion'

export interface AppUpdateState {
  available: boolean
  latestVersion: string
  latestBuildId: string
}

// updateState 驱动管理端「发现新版本」提示。
export const updateState = reactive<AppUpdateState>({
  available: false,
  latestVersion: '',
  latestBuildId: '',
})

const AUTO_RELOAD_DELAY_MS = 4000
const AUTO_RELOAD_STORAGE_KEY = 'cob-short-link:auto-update-reload'
const DESIGNER_ROUTE_NAMES = new Set(['form-template-new', 'form-template-design'])
const unsavedWorkKeys = new Set<string>()

let started = false
let routerRef: Router | null = null
let checkInFlight: Promise<void> | null = null
let autoReloadTimer: number | undefined
let baselineVersion = appVersionState.version
let baselineBuildId = appVersionState.buildId

// setUnsavedWork 供编辑类页面登记未保存状态；存在未保存状态时只提示不自动刷新。
export function setUnsavedWork(key: string, active: boolean) {
  if (active) unsavedWorkKeys.add(key)
  else unsavedWorkKeys.delete(key)
}

function isVisibleElement(el: Element): boolean {
  if (!(el instanceof HTMLElement)) return false
  const style = window.getComputedStyle(el)
  if (style.display === 'none' || style.visibility === 'hidden' || style.opacity === '0') return false
  const rect = el.getBoundingClientRect()
  return rect.width > 0 && rect.height > 0
}

function hasVisibleDialog(): boolean {
  return Array.from(document.querySelectorAll('.el-overlay, .el-message-box, .el-dialog')).some(isVisibleElement)
}

function hasFocusedEditable(): boolean {
  const active = document.activeElement
  if (!(active instanceof HTMLElement)) return false
  if (active.isContentEditable) return true
  if (active.tagName === 'INPUT' || active.tagName === 'TEXTAREA' || active.tagName === 'SELECT') {
    const control = active as HTMLInputElement
    if (control.disabled || control.readOnly) return false
    return !['checkbox', 'radio', 'button', 'submit', 'reset', 'file'].includes(control.type || '')
  }
  return false
}

function hasBlockingWork(): boolean {
  if (unsavedWorkKeys.size > 0) return true
  const routeName = routerRef?.currentRoute.value.name
  if (typeof routeName === 'string' && DESIGNER_ROUTE_NAMES.has(routeName)) return true
  if (hasVisibleDialog()) return true
  if (hasFocusedEditable()) return true
  return false
}

function readAutoReloadTarget(): string {
  try {
    const raw = sessionStorage.getItem(AUTO_RELOAD_STORAGE_KEY)
    if (!raw) return ''
    const parsed = JSON.parse(raw)
    return typeof parsed?.to === 'string' ? parsed.to : ''
  } catch {
    return ''
  }
}

function markAutoReloadTarget(buildId: string) {
  try {
    sessionStorage.setItem(
      AUTO_RELOAD_STORAGE_KEY,
      JSON.stringify({ to: buildId, at: Date.now() }),
    )
  } catch {
    // 隐私模式等场景下 sessionStorage 不可用时仅跳过防循环记录。
  }
}

function autoReloadOnce() {
  if (!updateState.latestBuildId) return
  if (readAutoReloadTarget() === updateState.latestBuildId) return
  markAutoReloadTarget(updateState.latestBuildId)
  window.location.reload()
}

function scheduleAutoReload() {
  if (autoReloadTimer !== undefined) return
  autoReloadTimer = window.setTimeout(() => {
    autoReloadTimer = undefined
    if (!updateState.available) return
    if (document.visibilityState !== 'visible') return
    if (hasBlockingWork()) return
    autoReloadOnce()
  }, AUTO_RELOAD_DELAY_MS)
}

function applyPingResult(info: { version: string; buildId: string }) {
  if (!info.buildId) return
  if (!baselineBuildId) {
    baselineBuildId = info.buildId
    baselineVersion = info.version || baselineVersion
    if (!appVersionState.buildId) {
      appVersionState.version = info.version || appVersionState.version
      appVersionState.buildId = info.buildId
    }
    return
  }
  if (info.buildId !== baselineBuildId) {
    updateState.available = true
    updateState.latestVersion = info.version || baselineVersion
    updateState.latestBuildId = info.buildId
    scheduleAutoReload()
    return
  }
  if (updateState.available && updateState.latestBuildId === info.buildId) {
    scheduleAutoReload()
  }
}

// checkForUpdate 请求最新构建标识，发现变化时展示提示并在安全场景下延迟自动刷新。
export function checkForUpdate(): Promise<void> {
  if (checkInFlight) return checkInFlight
  checkInFlight = (async () => {
    try {
      const info = await fetchPingInfo()
      if (info) applyPingResult(info)
    } catch {
      // 网络异常或服务重启期间忽略检测失败，等待下一次触发重试。
    } finally {
      checkInFlight = null
    }
  })()
  return checkInFlight
}

function onWindowFocus() {
  void checkForUpdate()
}

function onVisibilityChange() {
  if (document.visibilityState === 'visible') void checkForUpdate()
}

// startUpdateWatcher 在管理端启动后监听定时、聚焦、可见性变化与路由切换。
export function startUpdateWatcher(router: Router) {
  if (started) return
  started = true
  routerRef = router
  void checkForUpdate()
  window.setInterval(() => {
    if (document.visibilityState !== 'hidden') void checkForUpdate()
  }, 60_000)
  window.addEventListener('focus', onWindowFocus)
  document.addEventListener('visibilitychange', onVisibilityChange)
  router.afterEach(() => {
    void checkForUpdate()
  })
}

// reloadNow 立即刷新页面加载最新构建。
export function reloadNow() {
  window.location.reload()
}
