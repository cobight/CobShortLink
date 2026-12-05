import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath, URL } from 'node:url'

const target = process.env.VITE_API_TARGET || 'http://localhost:8080'

// 开发环境把 Origin 改写成后端地址，避免本地 5173 端口被 CSRF 同源校验拒绝。
function proxyOptions() {
  return {
    target,
    changeOrigin: true,
    configure(proxy: any) {
      proxy.on('proxyReq', (proxyReq: any) => {
        proxyReq.setHeader('Origin', target)
      })
    },
  }
}

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': proxyOptions(),
      '/auth': proxyOptions(),
      '/_media': { target, changeOrigin: true },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    chunkSizeWarningLimit: 1200,
  },
})
