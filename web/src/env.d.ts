/// <reference types="vite/client" />

interface Window {
  __COB_SHORT_LINK_BASE_PATH__?: string
  __COB_SHORT_LINK_VERSION__?: string
  __COB_SHORT_LINK_BUILD_ID__?: string
}

declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent<{}, {}, any>
  export default component
}

declare module '@form-create/designer/locale/zh-cn.es.js' {
  const locale: Record<string, any>
  export default locale
}
