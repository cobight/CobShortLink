import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import * as ElementPlusIconsVue from '@element-plus/icons-vue'
import 'element-plus/dist/index.css'
import App from '@/App.vue'
import router from '@/router'
import { useAuthStore } from '@/stores/auth'
import { ensureAppVersion } from '@/utils/appVersion'
import { startUpdateWatcher } from '@/utils/appUpdate'
import '@/styles.css'

const app = createApp(App)
app.use(createPinia())
app.use(router)
app.use(ElementPlus, { locale: zhCn })
void ensureAppVersion()
startUpdateWatcher(router)

for (const [key, component] of Object.entries(ElementPlusIconsVue)) {
  app.component(key, component)
}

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
