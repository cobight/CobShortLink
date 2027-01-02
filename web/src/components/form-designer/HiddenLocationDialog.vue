<script setup lang="ts">
import { computed } from 'vue'

// HiddenLocationDialog 配置隐藏定位字段的开关、标题、说明、小数位与手动填写策略。
const props = withDefaults(
  defineProps<{
    modelValue: boolean
    locationEnabled: boolean
    locationTitle: string
    locationInfo: string
    locationPrecision: number
    locationAllowManual: boolean
    effectiveLocationField: string
    extraRulesCount: number
  }>(),
  {
    extraRulesCount: 0,
  },
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'update:locationEnabled', value: boolean): void
  (e: 'update:locationTitle', value: string): void
  (e: 'update:locationInfo', value: string): void
  (e: 'update:locationPrecision', value: number): void
  (e: 'update:locationAllowManual', value: boolean): void
}>()

const open = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})
const enabled = computed({
  get: () => props.locationEnabled,
  set: (value: boolean) => emit('update:locationEnabled', value),
})
const title = computed({
  get: () => props.locationTitle,
  set: (value: string) => emit('update:locationTitle', value),
})
const info = computed({
  get: () => props.locationInfo,
  set: (value: string) => emit('update:locationInfo', value),
})
const precision = computed({
  get: () => props.locationPrecision,
  set: (value: number) => emit('update:locationPrecision', value),
})
const allowManual = computed({
  get: () => props.locationAllowManual,
  set: (value: boolean) => emit('update:locationAllowManual', value),
})
</script>

<template>
  <el-dialog
    v-model="open"
    title="隐藏定位字段配置"
    width="min(560px, 94vw)"
    append-to-body
  >
    <div class="location-dialog">
      <div class="location-dialog-head">
        <div>
          <div class="location-dialog-title">启用隐藏定位字段（hidden_location）</div>
          <p class="muted location-dialog-desc">
            默认关闭，需明确开启。开启后公开填表页会尝试获取浏览器 WGS84 定位并记录经纬度；字段不在表单中显示，定位失败/拒绝/超时/不支持不会阻塞提交，仅记录降级状态。
          </p>
        </div>
        <el-switch
          v-model="enabled"
          active-text="启用"
          inactive-text="关闭"
          data-testid="location-enabled"
        />
      </div>
      <el-form
        v-if="enabled"
        label-position="top"
        class="location-dialog-form"
        @submit.prevent
      >
        <el-form-item label="字段标题">
          <el-input v-model="title" maxlength="200" placeholder="例如：定位信息" />
        </el-form-item>
        <el-form-item label="字段说明（可选）">
          <el-input
            v-model="info"
            type="textarea"
            :rows="2"
            maxlength="500"
            show-word-limit
            placeholder="例如：用于记录提交位置，定位失败不影响提交"
          />
        </el-form-item>
        <div class="form-grid-2">
          <el-form-item label="经纬度小数位（0-10）">
            <el-input-number
              v-model="precision"
              :min="0"
              :max="10"
              :step="1"
              :precision="0"
              controls-position="right"
              style="width: 100%"
            />
          </el-form-item>
          <el-form-item label="定位失败时允许手动填写">
            <el-switch v-model="allowManual" active-text="允许" inactive-text="不允许" />
          </el-form-item>
        </div>
      </el-form>
      <div class="location-dialog-note">
        默认保留 6 位小数（0-10 可调，与后端校验和四舍五入一致）；坐标范围纬度 -90~90、经度 -180~180。关闭“允许手动填写”后，微信等定位失败场景只记录降级状态，仍可提交。字段标识默认使用
        <span class="mono">{{ effectiveLocationField }}</span
        >，如与普通字段冲突会自动避让。
      </div>
      <div v-if="enabled && extraRulesCount" class="location-dialog-extra">
        另有 {{ extraRulesCount }} 个隐藏定位字段会按原配置保留。
      </div>
    </div>
    <template #footer>
      <el-button type="primary" @click="open = false">完成</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.location-dialog-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
}

.location-dialog-title {
  font-size: 14px;
  font-weight: 650;
}

.location-dialog-desc {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.65;
}

.location-dialog-form {
  margin-top: 12px;
}

.form-grid-2 {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 10px;
}

.location-dialog-note,
.location-dialog-extra {
  margin-top: 6px;
  padding: 10px 12px;
  border-radius: 8px;
  background: #f8fafc;
  color: var(--hb-muted);
  font-size: 12px;
  line-height: 1.65;
}

.location-dialog-extra {
  background: #eff6ff;
  color: #1d4ed8;
}
</style>
