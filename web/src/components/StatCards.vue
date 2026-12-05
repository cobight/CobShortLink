<script setup lang="ts">
export interface StatItem {
  label: string
  value: number | string
  hint?: string
}
defineProps<{ items: StatItem[] }>()
</script>

<template>
  <div class="stat-grid">
    <div v-for="item in items" :key="item.label" class="stat-card">
      <div class="stat-label">{{ item.label }}</div>
      <div class="stat-value">{{ item.value }}</div>
      <div v-if="item.hint" class="muted" style="font-size: 12px; margin-top: 4px">{{ item.hint }}</div>
    </div>
  </div>
</template>
