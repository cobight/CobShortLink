const CHUNK_RELOAD_KEY = 'cob-short-link:chunk-reload-at'
const CHUNK_RELOAD_COOLDOWN_MS = 15_000

// isChunkLoadError 识别浏览器 / Vite 动态导入失败的常见错误文案。
export function isChunkLoadError(error: unknown): boolean {
  if (!error) return false
  const name = typeof (error as any).name === 'string' ? (error as any).name : ''
  const message =
    typeof (error as any).message === 'string' ? (error as any).message : String(error)
  return /Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Loading chunk .* failed|ChunkLoadError|Unable to preload CSS/i.test(
    `${name} ${message}`,
  )
}

// recoverFromChunkLoadFailure 在冷却时间内只自动刷新一次，防止持续循环刷新。
export function recoverFromChunkLoadFailure(): boolean {
  let last = 0
  try {
    last = Number(sessionStorage.getItem(CHUNK_RELOAD_KEY) || '0')
  } catch {
    // 隐私模式等场景下 sessionStorage 不可用时忽略防抖记录。
  }
  if (Number.isFinite(last) && Date.now() - last < CHUNK_RELOAD_COOLDOWN_MS) return false
  try {
    sessionStorage.setItem(CHUNK_RELOAD_KEY, String(Date.now()))
  } catch {
    // 无法记录防抖时间时仍允许刷新一次恢复。
  }
  window.location.reload()
  return true
}

// installChunkRecovery 监听 Vite 预加载错误并触发一次性自动恢复。
export function installChunkRecovery() {
  window.addEventListener('vite:preloadError', (event) => {
    event.preventDefault()
    recoverFromChunkLoadFailure()
  })
}
