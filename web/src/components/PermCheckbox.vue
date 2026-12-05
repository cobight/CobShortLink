<script setup lang="ts">
import { computed } from 'vue'
import type { PermissionDef } from '@/types'

const props = withDefaults(
  defineProps<{
    modelValue: string[]
    permissions: PermissionDef[]
    disabled?: boolean
    fixed?: boolean
  }>(),
  { disabled: false, fixed: false },
)
const emit = defineEmits<{ (e: 'update:modelValue', v: string[]): void }>()

const value = computed({
  get: () => props.modelValue || [],
  set: (v: string[]) => emit('update:modelValue', v),
})

const groups = computed(() => {
  const map = new Map<string, PermissionDef[]>()
  for (const p of props.permissions) {
    const list = map.get(p.group) || []
    list.push(p)
    map.set(p.group, list)
  }
  return Array.from(map.entries())
})
</script>

<template>
  <div class="perm-groups">
    <div v-for="[group, items] in groups" :key="group" class="perm-group">
      <div class="perm-group-title">{{ group }}</div>
      <el-checkbox-group v-model="value" :disabled="disabled">
        <el-checkbox v-for="p in items" :key="p.code" :value="p.code" :disabled="fixed">
          {{ p.name }} <span class="mono muted">{{ p.code }}</span>
        </el-checkbox>
      </el-checkbox-group>
    </div>
  </div>
</template>

<style scoped>
.perm-groups {
  display: grid;
  gap: 16px;
}
.perm-group {
  border: 1px solid var(--hb-border);
  border-radius: 10px;
  padding: 14px 16px 6px;
}
.perm-group-title {
  font-weight: 600;
  font-size: 13px;
  margin-bottom: 8px;
}
.perm-group :deep(.el-checkbox) {
  min-width: 220px;
  margin-right: 18px;
}
</style>
