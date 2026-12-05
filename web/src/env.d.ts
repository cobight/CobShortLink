/// <reference types="vite/client" />

interface Window {
  __COB_SHORT_LINK_BASE_PATH__?: string
}

declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent<{}, {}, any>
  export default component
}
