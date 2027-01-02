<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { ApiError } from '@/api'
import { formApi } from '@/api/forms'
import type { FormItem, GeofenceCenterDraft } from '@/types'
import GeofenceMapPickerDialog from '@/components/GeofenceMapPickerDialog.vue'
import ClientRestrictionCard from '@/components/ClientRestrictionCard.vue'
import {
  buildClientRestrictionSetting,
  emptyClientRestrictionState,
  normalizeClientRestrictionState,
  type ClientRestrictionState,
} from '@/utils/clientRestriction'

const props = withDefaults(
  defineProps<{ modelValue: boolean; form?: FormItem | null }>(),
  { form: null },
)
const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved', form: FormItem): void
  (e: 'open-notification', form: FormItem): void
}>()

const saving = ref(false)
const error = ref('')
const mapPickerOpen = ref(false)

interface GeofenceFormState {
  enabled: boolean
  centerLat: number | undefined
  centerLng: number | undefined
  centerName: string
  centerAddress: string
  radiusMeters: number
  maxAccuracyMeters: number
}

const state = reactive({
  name: '',
  description: '',
  allowEdit: true,
  status: 1,
  geofence: {
    enabled: false,
    centerLat: undefined,
    centerLng: undefined,
    centerName: '',
    centerAddress: '',
    radiusMeters: 500,
    maxAccuracyMeters: 100,
  } as GeofenceFormState,
  clientRestriction: emptyClientRestrictionState() as ClientRestrictionState,
})

function isPlainObject(value: any): value is Record<string, any> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function finiteNumber(value: any): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function resetGeofence(raw: any) {
  const g = isPlainObject(raw) ? raw : {}
  state.geofence.enabled = g.enabled === true
  state.geofence.centerLat = finiteNumber(g.centerLat) ? g.centerLat : undefined
  state.geofence.centerLng = finiteNumber(g.centerLng) ? g.centerLng : undefined
  state.geofence.centerName = typeof g.centerName === 'string' ? g.centerName : ''
  state.geofence.centerAddress = typeof g.centerAddress === 'string' ? g.centerAddress : ''
  state.geofence.radiusMeters = finiteNumber(g.radiusMeters) ? g.radiusMeters : 500
  state.geofence.maxAccuracyMeters = finiteNumber(g.maxAccuracyMeters) ? g.maxAccuracyMeters : 100
}

function resetFromForm(form: FormItem | null) {
  state.name = form?.name || ''
  state.description = form?.description || ''
  state.allowEdit = form?.allowEdit ?? true
  state.status = form?.status ?? 1
  resetGeofence(form?.schema?.settings?.geofence)
  state.clientRestriction = normalizeClientRestrictionState(form?.schema?.settings?.clientRestriction)
  error.value = ''
  mapPickerOpen.value = false
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) resetFromForm(props.form)
  },
  { immediate: true },
)

const mapPickerCenter = computed<GeofenceCenterDraft>(() => ({
  centerLat: state.geofence.centerLat ?? null,
  centerLng: state.geofence.centerLng ?? null,
  centerName: state.geofence.centerName,
  centerAddress: state.geofence.centerAddress,
}))

function onMapConfirm(value: GeofenceCenterDraft) {
  if (typeof value.centerLat === 'number') state.geofence.centerLat = value.centerLat
  if (typeof value.centerLng === 'number') state.geofence.centerLng = value.centerLng
  state.geofence.centerName = value.centerName
  state.geofence.centerAddress = value.centerAddress
  state.geofence.enabled = true
  error.value = ''
}

function validateGeofence(): string {
  const g = state.geofence
  if (!g.enabled) return ''
  if (!finiteNumber(g.centerLat) || g.centerLat < -90 || g.centerLat > 90) {
    return '启用位置范围限制时请填写合法的中心纬度（-90 到 90）'
  }
  if (!finiteNumber(g.centerLng) || g.centerLng < -180 || g.centerLng > 180) {
    return '启用位置范围限制时请填写合法的中心经度（-180 到 180）'
  }
  if (!finiteNumber(g.radiusMeters) || g.radiusMeters < 10 || g.radiusMeters > 100000) {
    return '允许半径需为 10 到 100000 米之间的数字'
  }
  if (!finiteNumber(g.maxAccuracyMeters) || g.maxAccuracyMeters < 10 || g.maxAccuracyMeters > 2000) {
    return '最大允许定位精度需为 10 到 2000 米之间的数字'
  }
  if (Array.from(g.centerName).length > 200) return '中心点名称不能超过 200 个字符'
  if (Array.from(g.centerAddress).length > 500) return '中心点地址不能超过 500 个字符'
  return ''
}

function buildSchemaWithGeofence(): Record<string, any> {
  const base = props.form?.schema
  const schema: Record<string, any> = base
    ? JSON.parse(JSON.stringify(base))
    : { version: 1, rules: [], settings: {} }
  const settings = isPlainObject(schema.settings) ? schema.settings : {}
  const g = state.geofence
  if (g.enabled) {
    settings.geofence = {
      enabled: true,
      centerLat: Math.round(Number(g.centerLat) * 1e6) / 1e6,
      centerLng: Math.round(Number(g.centerLng) * 1e6) / 1e6,
      centerName: g.centerName.trim(),
      centerAddress: g.centerAddress.trim(),
      radiusMeters: Number(g.radiusMeters),
      maxAccuracyMeters: Number(g.maxAccuracyMeters),
    }
  } else {
    settings.geofence = { enabled: false }
  }
  // 关闭开关或未勾选任何客户端时按不限制保存；启用时必须至少选择一种客户端。
  settings.clientRestriction = buildClientRestrictionSetting(state.clientRestriction)
  schema.settings = settings
  return schema
}

async function submit() {
  if (saving.value || !props.form) return
  error.value = ''
  const name = state.name.trim()
  if (!name) {
    error.value = '请输入表单名称'
    return
  }
  if (Array.from(name).length > 100) {
    error.value = '表单名称不能超过 100 个字符'
    return
  }
  const description = state.description.trim()
  if (Array.from(description).length > 2000) {
    error.value = '表单描述不能超过 2000 个字符'
    return
  }
  const geofenceError = validateGeofence()
  if (geofenceError) {
    error.value = geofenceError
    return
  }
  saving.value = true
  try {
    const res = await formApi.updateForm(props.form.id, {
      name,
      description,
      allowEdit: state.allowEdit,
      status: state.status,
      schema: buildSchemaWithGeofence() as any,
    })
    ElMessage.success('表单设置已保存')
    emit('saved', res.form)
    emit('update:modelValue', false)
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '保存表单设置失败'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="编辑表单"
    width="660px"
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <el-form label-position="top">
      <el-form-item label="表单名称" required>
        <el-input v-model="state.name" maxlength="100" show-word-limit placeholder="请输入表单名称" />
      </el-form-item>
      <el-form-item label="表单描述">
        <el-input
          v-model="state.description"
          type="textarea"
          :rows="4"
          maxlength="2000"
          show-word-limit
          placeholder="可选，展示在公开填表页顶部和后台列表中"
        />
      </el-form-item>
      <el-form-item label="允许修改提交">
        <el-switch v-model="state.allowEdit" active-text="允许" inactive-text="不允许" />
      </el-form-item>
      <el-form-item label="表单状态">
        <el-switch v-model="state.status" :active-value="1" :inactive-value="0" active-text="启用" inactive-text="停用" />
        <div v-if="state.status === 0" class="muted status-hint">
          停用后公开页与公开接口将返回 410；关联短链会保留，重新启用后恢复访问。
        </div>
      </el-form-item>

      <el-divider content-position="left">客户端限制</el-divider>
      <ClientRestrictionCard v-model="state.clientRestriction" />

      <el-divider content-position="left">位置范围限制（geofence）</el-divider>
      <div class="geofence-card" data-testid="form-geofence-settings">
        <el-form-item label="启用位置范围限制">
          <el-switch
            v-model="state.geofence.enabled"
            active-text="启用"
            inactive-text="关闭"
            data-testid="geofence-enabled"
          />
          <div class="muted geofence-hint">
            启用后公开页先完成访问密码校验（如有），再要求填写者开启浏览器定位并位于中心点允许半径内；
            需要 HTTPS（localhost 开发除外）。坐标统一使用高德 GCJ-02，定位验证后 30 分钟内有效。
          </div>
        </el-form-item>

        <template v-if="state.geofence.enabled">
          <div class="geofence-center-head">
            <div class="geofence-center-title">中心点（高德 GCJ-02）</div>
            <el-button
              type="primary"
              plain
              size="small"
              data-testid="geofence-open-map"
              @click="mapPickerOpen = true"
            >
              地图选点
            </el-button>
          </div>
          <el-form-item label="中心点名称 / 地名">
            <el-input
              v-model="state.geofence.centerName"
              maxlength="200"
              placeholder="例如：人民广场"
              data-testid="geofence-center-name"
            />
          </el-form-item>
          <el-form-item label="中心点地址（可选）">
            <el-input
              v-model="state.geofence.centerAddress"
              maxlength="500"
              placeholder="详细地址，例如：上海市黄浦区人民大道"
              data-testid="geofence-center-address"
            />
          </el-form-item>
          <div class="geofence-grid">
            <el-form-item label="中心纬度（GCJ-02）" required>
              <el-input-number
                v-model="state.geofence.centerLat"
                :min="-90"
                :max="90"
                :precision="6"
                :step="0.0001"
                controls-position="right"
                placeholder="例如 31.230416"
                data-testid="geofence-center-lat"
              />
            </el-form-item>
            <el-form-item label="中心经度（GCJ-02）" required>
              <el-input-number
                v-model="state.geofence.centerLng"
                :min="-180"
                :max="180"
                :precision="6"
                :step="0.0001"
                controls-position="right"
                placeholder="例如 121.473701"
                data-testid="geofence-center-lng"
              />
            </el-form-item>
            <el-form-item label="允许半径（米）" required>
              <el-input-number
                v-model="state.geofence.radiusMeters"
                :min="10"
                :max="100000"
                :step="50"
                controls-position="right"
                data-testid="geofence-radius"
              />
            </el-form-item>
            <el-form-item label="最大允许定位精度（米）" required>
              <el-input-number
                v-model="state.geofence.maxAccuracyMeters"
                :min="10"
                :max="2000"
                :step="10"
                controls-position="right"
                data-testid="geofence-max-accuracy"
              />
            </el-form-item>
          </div>
          <div class="muted geofence-hint">
            可点击「地图选点」通过高德地图搜索地名/POI 选点或使用当前位置，也可直接手动输入 GCJ-02 经纬度。
            未配置高德 Key 时地图弹窗会提示前往「系统设置 → 全局集成配置」，手动输入经纬度仍可用。
          </div>
        </template>
      </div>

      <div class="muted" style="font-size: 12px; line-height: 1.7">
        表单字段来自创建时的模板快照，编辑元数据与位置范围设置不会改变字段结构；密码、二维码与企业微信通知请在列表操作中单独维护。
      </div>
      <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon style="margin-top: 12px" />
    </el-form>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button v-if="props.form" data-testid="edit-open-notification" @click="emit('open-notification', props.form)">
        企业微信通知
      </el-button>
      <el-button type="primary" :loading="saving" data-testid="form-edit-save" @click="submit">保存</el-button>
    </template>
  </el-dialog>

  <GeofenceMapPickerDialog
    v-model="mapPickerOpen"
    :center="mapPickerCenter"
    :radius-meters="state.geofence.radiusMeters"
    @confirm="onMapConfirm"
  />
</template>

<style scoped>
.status-hint {
  width: 100%;
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.6;
}
.geofence-card {
  padding: 12px 14px 4px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 10px;
  background: var(--el-fill-color-blank);
  margin-bottom: 12px;
}
.geofence-hint {
  width: 100%;
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.65;
}
.geofence-center-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
}
.geofence-center-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.geofence-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}
.geofence-grid :deep(.el-input-number) {
  width: 100%;
}
</style>
