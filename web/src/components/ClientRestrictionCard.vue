<script setup lang="ts">
import { computed } from 'vue'
import {
  CLIENT_RESTRICTION_OPTIONS,
  type ClientRestrictionState,
} from '@/utils/clientRestriction'

const props = defineProps<{ modelValue: ClientRestrictionState }>()
const emit = defineEmits<{ (e: 'update:modelValue', value: ClientRestrictionState): void }>()

const enabled = computed({
  get: () => props.modelValue.enabled,
  set: (value: boolean) => emit('update:modelValue', { ...props.modelValue, enabled: value }),
})

const allowed = computed({
  get: () => props.modelValue.allowed,
  set: (value: string[]) => emit('update:modelValue', { ...props.modelValue, allowed: value }),
})
</script>

<template>
  <div class="client-restriction-card" data-testid="form-client-restriction-settings">
    <el-form-item label="启用客户端限制">
      <el-switch
        v-model="enabled"
        active-text="启用"
        inactive-text="关闭"
        data-testid="client-restriction-enabled"
      />
      <div class="muted client-restriction-hint">
        仅对扫码打开公开表单页面的浏览器 User-Agent 生效，用于限制填写客户端（例如要求在微信或抖音中打开）；
        关闭或未勾选任何客户端时不限制。按客户端 User-Agent 识别，可被伪造，仅作为使用范围与体验门槛，不是强安全认证。
      </div>
    </el-form-item>
    <el-form-item v-if="enabled" label="允许的客户端">
      <el-checkbox-group
        v-model="allowed"
        class="client-restriction-options"
        data-testid="client-restriction-options"
      >
        <el-checkbox
          v-for="option in CLIENT_RESTRICTION_OPTIONS"
          :key="option.value"
          :value="option.value"
          :data-testid="`client-restriction-${option.value}`"
        >
          {{ option.label }}
        </el-checkbox>
      </el-checkbox-group>
      <div v-if="allowed.length === 0" class="muted client-restriction-hint">
        未勾选任何客户端时保存将不启用限制；需要限制时请至少勾选微信或抖音。
      </div>
    </el-form-item>
  </div>
</template>

<style scoped>
.client-restriction-card {
  padding: 12px 14px 4px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 10px;
  background: var(--el-fill-color-blank);
  margin-bottom: 12px;
}
.client-restriction-hint {
  width: 100%;
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.65;
}
.client-restriction-options {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 18px;
}
</style>
