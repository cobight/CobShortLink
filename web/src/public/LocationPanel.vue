<script setup lang="ts">
import { Field as VanField } from 'vant'
import type { PublicLocationFieldState } from './location'
import {
  isLocationFieldDegraded,
  locationActionLabel,
  locationAttemptNote,
  locationFieldStatusText,
} from './location'

defineProps<{ fields: PublicLocationFieldState[] }>()
const emit = defineEmits<{
  (e: 'retry'): void
  (e: 'update-manual', payload: { state: PublicLocationFieldState; key: 'lat' | 'lng'; value: string }): void
  (e: 'toggle-manual', state: PublicLocationFieldState): void
  (e: 'clear-manual', state: PublicLocationFieldState): void
  (e: 'focus-input', event: Event): void
}>()

function fieldTitle(state: PublicLocationFieldState): string {
  const title = typeof state.rule.title === 'string' ? state.rule.title.trim() : ''
  return title || state.field
}

function fieldDescription(state: PublicLocationFieldState): string {
  return typeof state.rule.info === 'string' ? state.rule.info.trim() : ''
}
</script>

<template>
  <section v-if="fields.length" class="location-panel" aria-label="隐藏定位字段">
    <div v-for="state in fields" :key="state.field" class="location-item">
      <div class="location-head">
        <div class="location-title-wrap">
          <div class="location-title">{{ fieldTitle(state) }}</div>
          <div v-if="fieldDescription(state)" class="location-desc">{{ fieldDescription(state) }}</div>
        </div>
        <button
          type="button"
          class="location-link-btn location-retry"
          :disabled="state.status === 'loading'"
          @click="emit('retry')"
        >
          {{ locationActionLabel(state) }}
        </button>
      </div>

      <div
        class="location-status"
        :class="{ degraded: isLocationFieldDegraded(state), error: !!state.manualError }"
        role="status"
      >
        {{ locationFieldStatusText(state) }}
      </div>
      <div v-if="locationAttemptNote(state)" class="location-note">{{ locationAttemptNote(state) }}</div>

      <div v-if="state.config.allowManual" class="location-manual">
        <div v-if="!state.manualOpen" class="location-manual-toggle">
          <button type="button" class="location-link-btn" @click="emit('toggle-manual', state)">
            手动填写经纬度（可选）
          </button>
        </div>
        <div v-else class="location-manual-box">
          <div class="location-manual-head">
            <span>手动填写经纬度（可选）</span>
            <span class="location-manual-actions">
              <button
                v-if="state.manualLat || state.manualLng"
                type="button"
                class="location-link-btn"
                @click="emit('clear-manual', state)"
              >
                清空
              </button>
              <button type="button" class="location-link-btn" @click="emit('toggle-manual', state)">
                收起
              </button>
            </span>
          </div>
          <VanField
            :model-value="state.manualLat"
            class="location-input"
            type="number"
            inputmode="decimal"
            label="纬度"
            placeholder="-90 ~ 90"
            :maxlength="16"
            clearable
            @update:model-value="(value: string) => emit('update-manual', { state, key: 'lat', value: String(value ?? '') })"
            @focus="emit('focus-input', $event)"
          />
          <VanField
            :model-value="state.manualLng"
            class="location-input"
            type="number"
            inputmode="decimal"
            label="经度"
            placeholder="-180 ~ 180"
            :maxlength="16"
            clearable
            @update:model-value="(value: string) => emit('update-manual', { state, key: 'lng', value: String(value ?? '') })"
            @focus="emit('focus-input', $event)"
          />
          <div v-if="state.manualError" class="form-alert location-manual-error" role="alert">
            {{ state.manualError }}
          </div>
          <div class="location-hint">
            不填也可提交；填写后将按“手动填写”记录。纬度 -90~90，经度 -180~180。
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.location-panel {
  margin: 14px 0 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.location-item {
  padding: 12px;
  border: 1px solid var(--form-border);
  border-radius: 12px;
  background: var(--form-input-bg);
  scroll-margin-top: 16px;
  scroll-margin-bottom: 160px;
}

.location-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.location-title-wrap {
  min-width: 0;
}

.location-title {
  color: var(--form-text);
  font-size: 14px;
  font-weight: 600;
  line-height: 1.5;
  word-break: break-word;
}

.location-desc {
  margin-top: 2px;
  color: var(--form-muted);
  font-size: 12px;
  line-height: 1.6;
  word-break: break-word;
}

.location-link-btn {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--form-primary);
  font-size: 12px;
  line-height: 1.6;
  cursor: pointer;
  white-space: nowrap;
}

.location-link-btn:disabled {
  color: var(--form-placeholder);
  cursor: default;
}

.location-status {
  margin-top: 8px;
  color: var(--form-text);
  font-size: 13px;
  line-height: 1.65;
  word-break: break-word;
}

.location-status.degraded {
  color: var(--form-warning-text);
}

.location-status.error {
  color: var(--form-danger-text);
}

.location-note {
  margin-top: 4px;
  color: var(--form-warning-text);
  font-size: 12px;
  line-height: 1.6;
}

.location-manual {
  margin-top: 8px;
}

.location-manual-box {
  padding: 10px 10px 8px;
  border-radius: 10px;
  border: 1px solid var(--form-border);
  background: var(--form-card);
}

.location-manual-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 2px;
  color: var(--form-text);
  font-size: 13px;
  font-weight: 600;
}

.location-manual-actions {
  display: flex;
  gap: 10px;
}

.location-input {
  padding: 10px 0;
}

.location-manual-error {
  margin-top: 6px;
}

.location-hint {
  margin-top: 4px;
  color: var(--form-muted);
  font-size: 12px;
  line-height: 1.6;
}
</style>

