<script setup lang="ts">
import { computed, getCurrentInstance, ref } from 'vue'
import { Button as VanButton } from 'vant'
import formCreateMobile from '@form-create/vant'
import type { FormSchema } from '@/types'
import { normalizeFormTheme } from '@/utils/formThemes'
import { ensureMobileRenderer } from '@/utils/mobileRenderer'
import { buildVantRules, hiddenLocationRules, validateFormData } from '@/public/formEngine'

const props = withDefaults(
  defineProps<{
    schema: FormSchema
    name?: string
    description?: string
  }>(),
  { name: '', description: '' },
)

ensureMobileRenderer(getCurrentInstance()?.appContext.app)
const FormRenderer = formCreateMobile

const formApi = ref<any>(null)
const previewData = ref<Record<string, any>>({})
const previewMessage = ref('')
const previewError = ref('')
const submitted = ref(false)
const theme = computed(() => normalizeFormTheme(props.schema?.settings?.theme))
const settings = computed(() =>
  props.schema && props.schema.settings && typeof props.schema.settings === 'object'
    ? props.schema.settings
    : {},
)
const formRules = computed(() => {
  const sch: FormSchema = {
    version: props.schema?.version || 1,
    rules: Array.isArray(props.schema?.rules) ? props.schema.rules : [],
    settings: settings.value,
  }
  return buildVantRules(sch, settings.value, previewData.value).rules
})
const locationRules = computed(() => {
  const sch: FormSchema = {
    version: props.schema?.version || 1,
    rules: Array.isArray(props.schema?.rules) ? props.schema.rules : [],
    settings: settings.value,
  }
  return hiddenLocationRules(sch)
})
const summaryItems = computed(() => {
  const sch = props.schema
  if (!sch) return []
  return validatePreviewSummary(sch, previewData.value)
})
const submitText = computed(() => {
  const value = settings.value.submitText
  return typeof value === 'string' && value.trim() ? value.trim() : '提交'
})
const successMessage = computed(() => {
  const value = settings.value.successMessage
  return typeof value === 'string' && value.trim() ? value.trim() : '提交成功'
})
const formOption = {
  submitBtn: { show: false },
  resetBtn: { show: false },
  form: {
    labelAlign: 'left',
    inputAlign: 'right',
    errorMessageAlign: 'right',
    showErrorMessage: true,
    validateTrigger: ['onBlur', 'onChange'],
  },
  row: { show: true },
}

function validatePreviewSummary(schema: FormSchema, data: Record<string, any>) {
  const rules = Array.isArray(schema.rules) ? schema.rules : []
  return rules
    .filter((rule) => rule && rule.type !== 'hidden_location' && typeof rule.field === 'string')
    .map((rule) => ({
      field: rule.field,
      label: typeof rule.title === 'string' && rule.title.trim() ? rule.title.trim() : rule.field,
      value:
        data[rule.field] === undefined || data[rule.field] === null || data[rule.field] === ''
          ? '未填写'
          : typeof data[rule.field] === 'object'
            ? JSON.stringify(data[rule.field])
            : String(data[rule.field]),
    }))
}

async function previewSubmit() {
  previewMessage.value = ''
  previewError.value = ''
  const sch: FormSchema = {
    version: props.schema?.version || 1,
    rules: Array.isArray(props.schema?.rules) ? props.schema.rules : [],
    settings: settings.value,
  }
  const raw = (formApi.value?.formData?.() || {}) as Record<string, any>
  const validation = validateFormData(sch, settings.value, raw)
  if (validation.firstError) {
    previewError.value = validation.firstError.message
    try {
      await formApi.value?.validate?.()
    } catch {
      // 字段级校验提示已由渲染器展示。
    }
    return
  }
  previewData.value = raw
  submitted.value = true
  previewMessage.value = successMessage.value
}

function resetPreview() {
  submitted.value = false
  previewMessage.value = ''
  previewError.value = ''
  previewData.value = {}
  formApi.value?.resetFields?.()
}
</script>

<template>
  <div class="mobile-preview-page" :data-form-theme="theme">
    <div class="mobile-preview-shell">
      <div class="preview-brand">
        <span class="preview-brand-mark">C</span>
        <span class="preview-brand-name">CobShortLink 表单</span>
        <span class="preview-badge">预览</span>
      </div>

      <template v-if="!submitted">
        <div class="preview-form-header">
          <h1 class="preview-form-title">{{ name.trim() || '未命名表单' }}</h1>
          <p v-if="description.trim()" class="preview-form-desc">{{ description.trim() }}</p>
        </div>
        <section class="preview-card">
          <div v-if="formRules.length" class="preview-form-renderer">
            <component
              :is="FormRenderer"
              v-model:api="formApi"
              :rule="formRules"
              :option="formOption"
            />
          </div>
          <div v-else class="preview-empty">
            <div class="preview-empty-icon" aria-hidden="true">＋</div>
            <div class="preview-empty-title">该模板暂未配置可填写字段</div>
            <div class="preview-empty-desc">添加字段后即可在此预览手机端填写效果</div>
          </div>
          <div v-if="locationRules.length" class="preview-location-note">
            包含隐藏定位字段
            <template v-for="rule in locationRules" :key="rule.field">
              <span class="mono"> {{ rule.title || rule.field }} </span>
            </template>
            ，公开页提交时会尝试采集定位或记录降级状态（不显示在表单中）。
          </div>
          <div v-if="previewError" class="preview-alert" role="alert">{{ previewError }}</div>
          <VanButton
            type="primary"
            round
            block
            class="preview-submit"
            :disabled="!formRules.length && !locationRules.length"
            @click="previewSubmit"
          >
            {{ submitText }}
          </VanButton>
        </section>
      </template>

      <section v-else class="preview-card preview-result-card">
        <div class="preview-result-icon">✓</div>
        <h2>提交成功</h2>
        <p>{{ previewMessage || '以下是您的提交内容。' }}</p>
        <div class="preview-summary-list">
          <div v-for="item in summaryItems" :key="item.field" class="preview-summary-row">
            <span class="preview-summary-label">{{ item.label }}</span>
            <span class="preview-summary-value">{{ item.value }}</span>
          </div>
        </div>
        <div class="preview-result-meta">预览模式，不会提交或修改任何真实数据。</div>
        <VanButton type="primary" round block class="preview-submit" @click="resetPreview">
          重新填写预览
        </VanButton>
      </section>
    </div>
  </div>
</template>

<style scoped>
.mobile-preview-page {
  box-sizing: border-box;
  width: 100%;
  min-height: 100%;
  padding: 16px 12px 26px;
  background: var(--form-bg-gradient);
  color: var(--form-text);
  font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif;
  overflow-x: hidden;
}

.mobile-preview-shell {
  max-width: 430px;
  margin: 0 auto;
}

.preview-brand {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 2px 2px 14px;
  color: var(--form-muted);
  font-size: 12px;
  min-width: 0;
}

.preview-brand-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.preview-brand-mark {
  width: 22px;
  height: 22px;
  border-radius: 7px;
  display: grid;
  place-items: center;
  background: linear-gradient(135deg, var(--form-primary), var(--form-primary-strong));
  color: var(--form-on-primary);
  font-size: 12px;
  font-weight: 800;
}

.preview-badge {
  margin-left: auto;
  flex-shrink: 0;
  padding: 1px 8px;
  border-radius: 999px;
  background: var(--form-primary-soft);
  color: var(--form-primary);
  font-size: 11px;
  white-space: nowrap;
}

.preview-form-header {
  padding: 2px 4px 14px;
}

.preview-form-title {
  margin: 0 0 8px;
  font-size: 21px;
  line-height: 1.35;
  font-weight: 700;
  word-break: break-word;
}

.preview-form-desc {
  margin: 0;
  color: var(--form-muted);
  font-size: 14px;
  line-height: 1.7;
  white-space: pre-wrap;
  word-break: break-word;
}

.preview-card {
  padding: 16px 14px 20px;
  border: 1px solid var(--form-card-border);
  border-radius: 16px;
  background: var(--form-card);
  box-shadow: var(--form-shadow);
}

.preview-form-renderer {
  width: 100%;
}

/* form-create 会把每个字段包在 .fc-form-col 中，间距放在列上才能避免 :last-child 误命中每个字段。 */
.preview-form-renderer :deep(.fc-form-col) {
  margin-bottom: 14px;
}

.preview-form-renderer :deep(.fc-form-col:last-child) {
  margin-bottom: 0;
}

.preview-form-renderer :deep(.fc-form-item) {
  margin-bottom: 0;
  padding: 12px 12px;
  border: 1px solid var(--form-border);
  border-radius: 12px;
  background: var(--form-input-bg);
  color: var(--form-text);
  min-height: 48px;
  transition: border-color 0.15s ease;
}

.preview-form-renderer :deep(.fc-form-item:has(.van-field__error-message)) {
  border-color: color-mix(in srgb, var(--form-danger) 55%, var(--form-border));
}

.preview-form-renderer :deep(.fc-form-item .van-cell) {
  padding: 0;
  border: none;
  border-radius: 0;
  background: transparent;
  font-size: 15px;
  color: var(--form-text);
  min-height: 24px;
}

.preview-form-renderer :deep(.van-cell::after) {
  display: none;
}

.preview-form-renderer :deep(.fc-form-item .van-field__label) {
  max-width: 42%;
  margin-right: 10px;
  padding-right: 0;
  color: var(--form-text);
  font-size: 14px;
  line-height: 1.5;
  word-break: break-word;
}

.preview-form-renderer :deep(.van-field__label--required::before) {
  color: var(--form-danger);
}

.preview-form-renderer :deep(.fc-form-title) {
  font-weight: 500;
}

.preview-form-renderer :deep(.fc-form-item .van-field__value) {
  min-width: 0;
  color: var(--form-text);
}

.preview-form-renderer :deep(.van-field__body) {
  min-height: 24px;
  align-items: center;
}

.preview-form-renderer :deep(.van-field__control) {
  color: var(--form-text);
  font-size: 15px;
  line-height: 1.5;
  min-height: 24px;
  padding: 0;
}

.preview-form-renderer :deep(.van-field__control--min-height) {
  min-height: 68px;
}

.preview-form-renderer :deep(.van-field__control::placeholder) {
  color: var(--form-placeholder);
}

.preview-form-renderer :deep(.van-field__right-icon),
.preview-form-renderer :deep(.van-cell__right-icon) {
  color: var(--form-muted);
  font-size: 14px;
}

.preview-form-renderer :deep(.van-field__error-message) {
  margin-top: 6px;
  padding-top: 0;
  font-size: 12px;
  line-height: 1.45;
  color: var(--form-danger);
}

.preview-form-renderer :deep(.van-radio-group),
.preview-form-renderer :deep(.van-checkbox-group) {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 10px 16px;
  width: 100%;
  padding: 2px 0;
}

.preview-form-renderer :deep(.van-radio-group--vertical),
.preview-form-renderer :deep(.van-checkbox-group--vertical) {
  flex-direction: column;
  flex-wrap: nowrap;
  gap: 10px;
}

.preview-form-renderer :deep(.van-radio),
.preview-form-renderer :deep(.van-checkbox) {
  margin-right: 0;
  min-height: 24px;
  align-items: center;
  color: var(--form-text);
}

.preview-form-renderer :deep(.van-radio__label),
.preview-form-renderer :deep(.van-checkbox__label) {
  color: var(--form-text);
  font-size: 14px;
  line-height: 1.5;
}

.preview-form-renderer :deep(.van-switch) {
  flex-shrink: 0;
}

.preview-form-renderer :deep(._fc-date-picker),
.preview-form-renderer :deep(._fc-time-picker),
.preview-form-renderer :deep(._fc-select) {
  width: 100%;
}

.preview-form-renderer :deep(._fc-date-picker .van-field),
.preview-form-renderer :deep(._fc-time-picker .van-field),
.preview-form-renderer :deep(._fc-select .van-field) {
  padding: 0;
  width: 100%;
}

.preview-empty {
  padding: 18px 8px 12px;
  text-align: center;
  color: var(--form-muted);
  font-size: 14px;
}

.preview-empty-icon {
  width: 42px;
  height: 42px;
  margin: 0 auto 10px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--form-primary-soft);
  color: var(--form-primary);
  font-size: 22px;
  font-weight: 600;
}

.preview-empty-title {
  color: var(--form-text);
  font-size: 14px;
  font-weight: 600;
  line-height: 1.5;
}

.preview-empty-desc {
  margin-top: 4px;
  color: var(--form-muted);
  font-size: 12px;
  line-height: 1.6;
}

.preview-location-note {
  margin-top: 12px;
  padding: 9px 11px;
  border-radius: 8px;
  background: var(--form-tip-bg);
  color: var(--form-tip-text);
  font-size: 12px;
  line-height: 1.6;
}

.preview-alert {
  margin-top: 12px;
  padding: 9px 11px;
  border-radius: 8px;
  background: var(--form-danger-bg);
  color: var(--form-danger-text);
  font-size: 13px;
  line-height: 1.6;
}

.preview-submit {
  min-height: 46px;
  margin-top: 16px;
  font-size: 15px;
  font-weight: 600;
  color: var(--form-on-primary);
}

.preview-result-card {
  text-align: center;
}

.preview-result-icon {
  width: 52px;
  height: 52px;
  margin: 4px auto 10px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--form-success-bg);
  color: var(--form-success-icon);
  font-size: 24px;
  font-weight: 700;
}

.preview-result-card h2 {
  margin: 0 0 6px;
  font-size: 20px;
  color: var(--form-text);
}

.preview-result-card > p {
  margin: 0 0 14px;
  color: var(--form-muted);
  font-size: 14px;
}

.preview-summary-list {
  text-align: left;
  border-top: 1px solid var(--form-divider);
}

.preview-summary-row {
  display: flex;
  gap: 12px;
  padding: 11px 0;
  border-bottom: 1px solid var(--form-divider);
  font-size: 14px;
}

.preview-summary-label {
  flex: 0 0 38%;
  color: var(--form-muted);
}

.preview-summary-value {
  flex: 1;
  text-align: right;
  color: var(--form-text);
  word-break: break-word;
}

.preview-result-meta {
  margin-top: 12px;
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--form-meta-bg);
  color: var(--form-muted);
  font-size: 12px;
  line-height: 1.6;
}

/* 窄视口下手机内宽有限，适度收紧内边距，保持字段间距与可读性。 */
@media (max-width: 760px) {
  .mobile-preview-page {
    padding: 12px 10px 22px;
  }

  .preview-card {
    padding: 14px 10px 18px;
  }

  .preview-form-renderer :deep(.fc-form-col) {
    margin-bottom: 12px;
  }

  .preview-form-renderer :deep(.fc-form-item) {
    padding: 10px 10px;
  }

  .preview-form-renderer :deep(.fc-form-item .van-field__label) {
    margin-right: 8px;
    font-size: 13px;
  }
}
</style>
