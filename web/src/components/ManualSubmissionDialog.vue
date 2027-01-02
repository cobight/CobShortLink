<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { ApiError } from '@/api'
import { formApi } from '@/api/forms'
import type { FormItem, FormSchemaRule, FormSubmission, FormOption } from '@/types'
import { errorText } from '@/utils/format'
import {
  canonicalFieldType,
  fieldLabel,
  formRuleOptions,
} from '@/utils/form'
import {
  buildSubmissionData,
  hiddenLocationRules,
  isRuleRequired,
  validateFormData,
  visibleRules,
} from '@/public/formEngine'
import {
  validateManualCoordinates,
  type PublicLocationValue,
} from '@/public/location'

const props = defineProps<{
  modelValue: boolean
  form: FormItem | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'created', submission: FormSubmission): void
}>()

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})

const schema = computed(() => props.form?.schema || { version: 1, rules: [], settings: {} })
const settings = computed(() => schema.value.settings || {})
const visibleFields = computed<FormSchemaRule[]>(() =>
  visibleRules(schema.value).filter((rule) => typeof rule.field === 'string' && rule.field !== ''),
)
const locationFields = computed<FormSchemaRule[]>(() =>
  hiddenLocationRules(schema.value).filter((rule) => typeof rule.field === 'string' && rule.field !== ''),
)

const formData = reactive<Record<string, any>>({})
const locationInputs = reactive<Record<string, { lat: string; lng: string }>>({})
const errors = ref<Record<string, string>>({})
const notify = ref(false)
const submitting = ref(false)
const submitError = ref('')

function resetForm() {
  for (const key of Object.keys(formData)) delete formData[key]
  for (const key of Object.keys(locationInputs)) delete locationInputs[key]
  errors.value = {}
  submitError.value = ''
  notify.value = false
  submitting.value = false
  for (const rule of visibleFields.value) {
    const type = canonicalFieldType(rule.type)
    if (type === 'checkbox') formData[rule.field] = []
    else if (type === 'switch') formData[rule.field] = false
    else if (type === 'number') formData[rule.field] = undefined
    else formData[rule.field] = ''
  }
  for (const rule of locationFields.value) {
    locationInputs[rule.field] = { lat: '', lng: '' }
  }
}

watch(
  () => [props.modelValue, props.form?.id, props.form?.version] as const,
  ([open]) => {
    if (open) resetForm()
  },
)

// 用户修改任意字段后清除上一次提交留下的行内错误提示。
watch(
  [formData, locationInputs],
  () => {
    if (Object.keys(errors.value).length) errors.value = {}
  },
  { deep: true },
)

function clearError(field: string) {
  if (errors.value[field]) {
    const next = { ...errors.value }
    delete next[field]
    errors.value = next
  }
}

function numberProp(rule: FormSchemaRule, key: string): number | undefined {
  const value = rule.props?.[key]
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined
}

function stringProp(rule: FormSchemaRule, key: string, fallback = ''): string {
  const value = rule.props?.[key]
  return typeof value === 'string' && value.trim() !== '' ? value : fallback
}

function boolProp(rule: FormSchemaRule, key: string, fallback = false): boolean {
  const value = rule.props?.[key]
  return typeof value === 'boolean' ? value : fallback
}

function inputPlaceholder(rule: FormSchemaRule): string {
  return stringProp(rule, 'placeholder', `请输入${fieldLabel(rule)}`)
}

function inputType(rule: FormSchemaRule): string {
  const configured = stringProp(rule, 'type')
  if (configured === 'email') return 'email'
  if (configured === 'tel') return 'tel'
  const preset = settings.value?.fieldPresets?.[rule.field]
  if (preset === 'email') return 'email'
  if (preset === 'phone') return 'tel'
  return 'text'
}

function inputMaxLength(rule: FormSchemaRule): number | undefined {
  const configured = numberProp(rule, 'maxlength')
  if (configured !== undefined) return configured
  const preset = settings.value?.fieldPresets?.[rule.field]
  if (preset === 'phone' || stringProp(rule, 'type') === 'tel') return 11
  if (preset === 'id_card') return 18
  return undefined
}

function optionsOf(rule: FormSchemaRule): FormOption[] {
  return formRuleOptions(rule)
}

function textareaRows(rule: FormSchemaRule): number {
  const configured = numberProp(rule, 'rows')
  return configured && configured > 0 ? configured : 3
}

function requiredMessage(rule: FormSchemaRule): string {
  const list = Array.isArray(rule.validate) ? rule.validate : []
  for (const item of list) {
    if (item && typeof item === 'object' && (item as any).required === true) {
      const custom = (item as any).message
      if (typeof custom === 'string' && custom.trim()) return custom
    }
  }
  return `${fieldLabel(rule)}为必填项`
}

function buildSubmitData() {
  const validation = validateFormData(schema.value, settings.value, formData)
  const nextErrors: Record<string, string> = { ...validation.errors }
  let firstError = validation.firstError?.message || ''
  const locationValues: Record<string, PublicLocationValue> = {}
  for (const rule of locationFields.value) {
    const input = locationInputs[rule.field] || { lat: '', lng: '' }
    const result = validateManualCoordinates(rule, input.lat, input.lng)
    if (result.error) {
      nextErrors[rule.field] = result.error
      if (!firstError) firstError = result.error
      continue
    }
    if (result.value) {
      locationValues[rule.field] = result.value
    } else if (isRuleRequired(rule)) {
      const message = requiredMessage(rule)
      nextErrors[rule.field] = message
      if (!firstError) firstError = message
    }
  }
  errors.value = nextErrors
  if (Object.keys(nextErrors).length > 0) {
    ElMessage.error(firstError || '请检查表单字段填写')
    return null
  }
  return buildSubmissionData(schema.value, formData, locationValues)
}

async function submit() {
  if (submitting.value || !props.form) return
  submitError.value = ''
  const data = buildSubmitData()
  if (!data) return
  submitting.value = true
  try {
    const res = await formApi.createManualSubmission(props.form.id, {
      data,
      notify: notify.value,
    })
    ElMessage.success('手动录入成功，可在列表操作列查看操作日志')
    visible.value = false
    emit('created', res.submission)
  } catch (e) {
    submitError.value = e instanceof ApiError ? e.message : errorText(e, '手动录入提交记录失败')
    ElMessage.error(submitError.value)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <el-dialog
    v-model="visible"
    title="手动录入提交记录"
    width="min(720px, 94vw)"
    :close-on-click-modal="false"
    destroy-on-close
    data-testid="manual-submission-dialog"
  >
    <div v-loading="submitting" class="manual-dialog-body">
      <p class="manual-tip muted">
        使用表单当前字段规则校验并保存当前版本快照；手动录入记录来源标记为「手动录入」，仅表单创建者可操作。
      </p>
      <el-alert
        v-if="submitError"
        :title="submitError"
        type="error"
        :closable="false"
        show-icon
        class="manual-alert"
        data-testid="manual-submit-error"
      />
      <el-form label-position="top" class="manual-form" @submit.prevent>
        <el-form-item
          v-for="rule in visibleFields"
          :key="rule.field"
          :label="fieldLabel(rule)"
          :required="isRuleRequired(rule)"
          :error="errors[rule.field]"
        >
          <el-input
            v-if="canonicalFieldType(rule.type) === 'input'"
            v-model="formData[rule.field]"
            :type="inputType(rule)"
            :placeholder="inputPlaceholder(rule)"
            :maxlength="inputMaxLength(rule)"
            :show-word-limit="boolProp(rule, 'showWordLimit') && inputMaxLength(rule) !== undefined"
            clearable
            :data-testid="`manual-field-${rule.field}`"
            @input="clearError(rule.field)"
          />
          <el-input
            v-else-if="canonicalFieldType(rule.type) === 'textarea'"
            v-model="formData[rule.field]"
            type="textarea"
            :rows="textareaRows(rule)"
            :placeholder="inputPlaceholder(rule)"
            :maxlength="numberProp(rule, 'maxlength')"
            :show-word-limit="boolProp(rule, 'showWordLimit') && numberProp(rule, 'maxlength') !== undefined"
            :data-testid="`manual-field-${rule.field}`"
            @input="clearError(rule.field)"
          />
          <el-input-number
            v-else-if="canonicalFieldType(rule.type) === 'number'"
            v-model="formData[rule.field]"
            :min="numberProp(rule, 'min')"
            :max="numberProp(rule, 'max')"
            :precision="numberProp(rule, 'precision')"
            :step="numberProp(rule, 'step')"
            controls-position="right"
            :data-testid="`manual-field-${rule.field}`"
            @change="clearError(rule.field)"
          />
          <el-select
            v-else-if="canonicalFieldType(rule.type) === 'select'"
            v-model="formData[rule.field]"
            :placeholder="inputPlaceholder(rule) || `请选择${fieldLabel(rule)}`"
            :clearable="boolProp(rule, 'clearable', true)"
            :filterable="boolProp(rule, 'filterable')"
            :data-testid="`manual-field-${rule.field}`"
            @change="clearError(rule.field)"
          >
            <el-option
              v-for="option in optionsOf(rule)"
              :key="`${typeof option.value}:${String(option.value)}`"
              :label="option.label"
              :value="option.value"
              :disabled="option.disabled"
            />
          </el-select>
          <el-radio-group
            v-else-if="canonicalFieldType(rule.type) === 'radio'"
            v-model="formData[rule.field]"
            :data-testid="`manual-field-${rule.field}`"
            @change="clearError(rule.field)"
          >
            <el-radio
              v-for="option in optionsOf(rule)"
              :key="`${typeof option.value}:${String(option.value)}`"
              :value="option.value"
              :disabled="option.disabled"
            >
              {{ option.label }}
            </el-radio>
          </el-radio-group>
          <el-checkbox-group
            v-else-if="canonicalFieldType(rule.type) === 'checkbox'"
            v-model="formData[rule.field]"
            :data-testid="`manual-field-${rule.field}`"
            @change="clearError(rule.field)"
          >
            <el-checkbox
              v-for="option in optionsOf(rule)"
              :key="`${typeof option.value}:${String(option.value)}`"
              :value="option.value"
              :disabled="option.disabled"
            >
              {{ option.label }}
            </el-checkbox>
          </el-checkbox-group>
          <el-switch
            v-else-if="canonicalFieldType(rule.type) === 'switch'"
            v-model="formData[rule.field]"
            :active-text="stringProp(rule, 'activeText')"
            :inactive-text="stringProp(rule, 'inactiveText')"
            :data-testid="`manual-field-${rule.field}`"
            @change="clearError(rule.field)"
          />
          <el-date-picker
            v-else-if="canonicalFieldType(rule.type) === 'datePicker'"
            v-model="formData[rule.field]"
            type="date"
            value-format="YYYY-MM-DD"
            :placeholder="inputPlaceholder(rule) || `请选择${fieldLabel(rule)}`"
            :data-testid="`manual-field-${rule.field}`"
            @change="clearError(rule.field)"
          />
          <el-time-picker
            v-else-if="canonicalFieldType(rule.type) === 'timePicker'"
            v-model="formData[rule.field]"
            value-format="HH:mm:ss"
            :placeholder="inputPlaceholder(rule) || `请选择${fieldLabel(rule)}`"
            :data-testid="`manual-field-${rule.field}`"
            @change="clearError(rule.field)"
          />
          <el-input
            v-else
            v-model="formData[rule.field]"
            :placeholder="inputPlaceholder(rule)"
            :data-testid="`manual-field-${rule.field}`"
            @input="clearError(rule.field)"
          />
          <div v-if="rule.info" class="field-hint muted">{{ rule.info }}</div>
        </el-form-item>

        <el-form-item
          v-for="rule in locationFields"
          :key="`loc-${rule.field}`"
          :label="fieldLabel(rule)"
          :required="isRuleRequired(rule)"
          :error="errors[rule.field]"
        >
          <div class="location-grid">
            <el-input
              v-model="locationInputs[rule.field].lat"
              placeholder="纬度（-90 到 90，可留空）"
              clearable
              :data-testid="`manual-location-lat-${rule.field}`"
              @input="clearError(rule.field)"
            />
            <el-input
              v-model="locationInputs[rule.field].lng"
              placeholder="经度（-180 到 180，可留空）"
              clearable
              :data-testid="`manual-location-lng-${rule.field}`"
              @input="clearError(rule.field)"
            />
          </div>
          <div class="field-hint muted">
            隐藏定位字段：可选手动填写经纬度并同时填写，留空则不采集定位；坐标按字段精度四舍五入。
          </div>
        </el-form-item>
      </el-form>

      <div class="notify-row">
        <el-checkbox v-model="notify" data-testid="manual-notify">
          触发企微通知
        </el-checkbox>
        <span class="muted notify-hint">
          默认不勾选；仅当该表单企业微信通知已启用时异步发送，不阻塞录入响应。
        </span>
      </div>
    </div>
    <template #footer>
      <el-button :disabled="submitting" @click="visible = false">取消</el-button>
      <el-button
        type="primary"
        :loading="submitting"
        data-testid="manual-submit"
        @click="submit"
      >
        {{ submitting ? '提交中…' : '提交录入' }}
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.manual-dialog-body {
  max-height: min(68vh, 640px);
  overflow-y: auto;
  padding-right: 4px;
}

.manual-tip {
  margin: 0 0 12px;
  font-size: 12px;
  line-height: 1.6;
}

.manual-alert {
  margin-bottom: 12px;
}

.manual-form :deep(.el-form-item) {
  margin-bottom: 16px;
}

.manual-form :deep(.el-select),
.manual-form :deep(.el-date-editor),
.manual-form :deep(.el-input-number) {
  max-width: 100%;
  width: 100%;
}

.field-hint {
  width: 100%;
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
}

.location-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  width: 100%;
}

.notify-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 10px 12px;
  border: 1px dashed var(--hb-border);
  border-radius: 8px;
  background: #fafbfc;
}

.notify-hint {
  font-size: 12px;
  line-height: 1.5;
}

@media (max-width: 560px) {
  .location-grid {
    grid-template-columns: 1fr;
  }
}
</style>
