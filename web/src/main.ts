// 入口只在运行时按路径决定加载管理端还是公开填表端，
// 避免公开页面加载 Element Plus、设计器和后台代码。
import {
  installChunkRecovery,
  isChunkLoadError,
  recoverFromChunkLoadFailure,
} from '@/utils/chunkRecovery'

function isPublicFormPath(pathname: string): boolean {
  return pathname === '/form' || pathname === '/form/' || pathname.startsWith('/form/')
}

// Vite 在动态导入 chunk 失败时派发 vite:preloadError；自动刷新一次以获取新入口。
installChunkRecovery()

const loading = isPublicFormPath(window.location.pathname)
  ? import('./public/main')
  : import('./admin/main')

loading.catch((error) => {
  if (isChunkLoadError(error) && recoverFromChunkLoadFailure()) return
  const root = document.getElementById('app')
  if (root && !root.childElementCount) {
    root.textContent = '页面加载失败，请检查网络后刷新重试。'
  }
})
