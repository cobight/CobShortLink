<script setup lang="ts">
import { updateState, reloadNow } from '@/utils/appUpdate'
</script>

<template>
  <transition name="update-notice">
    <div v-if="updateState.available" class="update-notice" role="status" aria-live="polite">
      <div class="update-notice-icon">
        <el-icon><Refresh /></el-icon>
      </div>
      <div class="update-notice-body">
        <div class="update-notice-title">发现新版本</div>
        <div class="update-notice-desc">
          <span v-if="updateState.latestVersion" class="mono">{{ updateState.latestVersion }}</span>
          已就绪，点击刷新加载最新版本。
        </div>
      </div>
      <el-button type="primary" size="small" @click="reloadNow">点击刷新</el-button>
    </div>
  </transition>
</template>

<style scoped>
.update-notice {
  position: fixed;
  right: 22px;
  bottom: 22px;
  z-index: 3000;
  display: flex;
  align-items: center;
  gap: 10px;
  max-width: min(420px, calc(100vw - 24px));
  padding: 12px 14px;
  border: 1px solid #bfdbfe;
  border-radius: 12px;
  background: #ffffff;
  box-shadow: 0 12px 32px rgba(15, 23, 42, 0.16);
}

.update-notice-icon {
  width: 30px;
  height: 30px;
  flex: 0 0 auto;
  display: grid;
  place-items: center;
  border-radius: 9px;
  background: #eff6ff;
  color: #2563eb;
  font-size: 16px;
}

.update-notice-body {
  min-width: 0;
  flex: 1;
}

.update-notice-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--hb-text);
  line-height: 1.4;
}

.update-notice-desc {
  margin-top: 2px;
  color: var(--hb-muted);
  font-size: 12px;
  line-height: 1.55;
  word-break: break-word;
}

.update-notice-enter-active,
.update-notice-leave-active {
  transition: opacity 0.18s ease, transform 0.18s ease;
}

.update-notice-enter-from,
.update-notice-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

@media (max-width: 640px) {
  .update-notice {
    left: 12px;
    right: 12px;
    bottom: 12px;
    max-width: none;
  }
}
</style>
