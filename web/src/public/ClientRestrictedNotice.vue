<script setup lang="ts">
import { computed } from 'vue'
import { Icon as VanIcon } from 'vant'
import { clientRestrictedTitle, type ClientRestrictedState } from '@/utils/clientRestriction'

const props = defineProps<{ state: ClientRestrictedState }>()

const title = computed(() => clientRestrictedTitle(props.state.allowedLabels))
</script>

<template>
  <section class="state-card client-restricted-card" role="alert" data-testid="client-restricted">
    <div class="client-restricted-icon">
      <VanIcon name="warning-o" size="36" />
    </div>
    <h1 class="form-title" data-testid="client-restricted-title">{{ title }}</h1>
    <p class="client-restricted-tip" data-testid="client-restricted-message">{{ state.message }}</p>
    <div class="client-restricted-clients" data-testid="client-restricted-clients">
      <span v-for="label in state.allowedLabels" :key="label" class="client-restricted-chip">
        {{ label }}
      </span>
    </div>
    <div class="client-restricted-hint" data-testid="client-restricted-hint">
      该表单仅允许在指定客户端中打开。请使用手机在对应客户端内扫描表单二维码或打开链接；
      当前浏览器无法填写、提交或修改。
    </div>
  </section>
</template>

<style scoped>
.client-restricted-card {
  align-items: stretch;
  text-align: left;
  gap: 10px;
}
.client-restricted-icon {
  width: 58px;
  height: 58px;
  margin: 0 auto 2px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--form-warning-bg, rgba(245, 158, 11, 0.14));
  color: #d97706;
}
.client-restricted-card .form-title {
  text-align: center;
  margin-bottom: 0;
}
.client-restricted-tip {
  margin: 0;
  text-align: center;
  color: var(--form-muted);
  font-size: 14px;
  line-height: 1.7;
}
.client-restricted-clients {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
}
.client-restricted-chip {
  padding: 6px 14px;
  border-radius: 999px;
  border: 1px solid var(--form-border);
  background: var(--form-input-bg);
  color: var(--form-text);
  font-size: 14px;
  font-weight: 600;
  line-height: 1.4;
}
.client-restricted-hint {
  padding: 12px 14px;
  border-radius: 12px;
  border: 1px solid var(--form-border);
  background: var(--form-tip-bg, var(--form-meta-bg));
  color: var(--form-muted);
  font-size: 13px;
  line-height: 1.7;
  word-break: break-word;
}
</style>
