import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import * as ElementPlusIconsVue from '@element-plus/icons-vue'
import 'element-plus/dist/index.css'
import App from './App.vue'
import router from './router'
import { useAuthStore } from './stores/auth'
import './styles.css'

const app = createApp(App)
app.use(createPinia())
app.use(router)
app.use(ElementPlus, { locale: zhCn })

for (const [key, component] of Object.entries(ElementPlusIconsVue)) {
  app.component(key, component)
}

// Vite 在动态导入的 chunk 加载失败时会派发该事件。常见于发版后旧页面
// 仍在引用上一版本的哈希资源；此时强制刷新一次以获取新的 index.html。
const chunkReloadKey = 'cob-short-link:chunk-reload-at'
window.addEventListener('vite:preloadError', (event) => {
  event.preventDefault()
  let last = 0
  try {
    last = Number(sessionStorage.getItem(chunkReloadKey) || '0')
  } catch {
    // 隐私模式等场景下 sessionStorage 可能不可用，忽略即可。
  }
  if (Date.now() - last < 10_000) return
  try {
    sessionStorage.setItem(chunkReloadKey, String(Date.now()))
  } catch {
    // 无法记录防抖时间时不阻断刷新。
  }
  window.location.reload()
})

window.addEventListener('cob-short-link:unauthorized', () => {
  const auth = useAuthStore()
  auth.reset()
  if (router.currentRoute.value.path !== '/login') {
    router.push({ path: '/login', query: { redirect: router.currentRoute.value.fullPath } })
  }
})

window.addEventListener('cob-short-link:force-password', () => {
  if (router.currentRoute.value.path !== '/force-password') {
    router.push('/force-password')
  }
})

app.mount('#app')
