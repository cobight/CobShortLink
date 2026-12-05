<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { api } from '@/api'
import type { Domain } from '@/types'

const props = withDefaults(
  defineProps<{
    modelValue?: number | null
    includeAll?: boolean
    onlyEnabled?: boolean
    placeholder?: string
  }>(),
  { modelValue: null, includeAll: false, onlyEnabled: false, placeholder: '选择域名' },
)
const emit = defineEmits<{ (e: 'update:modelValue', v: number | null): void; (e: 'change', v: Domain | null): void }>()

const domains = ref<Domain[]>([])
const loading = ref(false)

async function load() {
  loading.value = true
  try {
    const res = await api.get<{ items: Domain[] }>('/api/v1/domains')
    domains.value = props.onlyEnabled ? res.items.filter((d) => d.status === 1) : res.items
  } finally {
    loading.value = false
  }
}

function onChange(v: number | null) {
  emit('update:modelValue', v)
  emit('change', domains.value.find((d) => d.id === v) || null)
}

watch(
  () => props.modelValue,
  () => undefined,
)
onMounted(load)
defineExpose({ reload: load })
</script>

<template>
  <el-select :model-value="modelValue" :placeholder="placeholder" :loading="loading" clearable filterable style="width: 100%" @update:model-value="onChange">
    <el-option v-if="includeAll" :value="null" label="全部域名" />
    <el-option v-for="d in domains" :key="d.id" :value="d.id" :label="`${d.host}${d.isDefault ? '（默认）' : ''}`">
      <span>{{ d.host }}</span>
      <span v-if="d.isDefault" class="muted" style="float: right; font-size: 12px">默认</span>
    </el-option>
  </el-select>
</template>
