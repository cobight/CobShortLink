<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api } from '@/api'

const props = withDefaults(
  defineProps<{ modelValue?: string[]; disabled?: boolean; placeholder?: string }>(),
  { modelValue: () => [], disabled: false, placeholder: '留空表示不限国家/地区' },
)
const emit = defineEmits<{ (e: 'update:modelValue', v: string[]): void }>()

interface Country {
  code: string
  name: string
}
const countries = ref<Country[]>([])
const presets = ref<Record<string, string[]>>({})

const value = computed({
  get: () => props.modelValue || [],
  set: (v: string[]) => emit('update:modelValue', v),
})

function applyPreset(key: string) {
  value.value = [...(presets.value[key] || [])]
}

onMounted(async () => {
  const res = await api.get<{ items: Country[]; presets: Record<string, string[]> }>('/api/v1/countries')
  countries.value = res.items
  presets.value = res.presets
})
</script>

<template>
  <div>
    <el-select v-model="value" multiple filterable clearable :disabled="disabled" :placeholder="placeholder" style="width: 100%">
      <el-option v-for="c in countries" :key="c.code" :value="c.code" :label="`${c.name} (${c.code})`" />
    </el-select>
    <div v-if="!disabled" style="margin-top: 8px; display: flex; gap: 8px; flex-wrap: wrap">
      <el-button size="small" text bg @click="value = []">不限</el-button>
      <el-button size="small" text bg @click="applyPreset('mainland')">仅中国大陆</el-button>
      <el-button size="small" text bg @click="applyPreset('greaterChina')">大中华区</el-button>
    </div>
  </div>
</template>
