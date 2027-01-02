<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { ApiError } from '@/api'
import { formApi } from '@/api/forms'
import type {
  FormItem,
  FormNotificationConfigView,
  FormNotificationTestResult,
} from '@/types'
import { errorText, formatUnixTime } from '@/utils/format'

const props = withDefaults(defineProps<{ modelValue: boolean; form?: FormItem | null }>(), {
  form: null,
})
const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved', config: FormNotificationConfigView): void
}>()

const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const loadError = ref('')
const error = ref('')
const testResult = ref<FormNotificationTestResult | null>(null)
const config = ref<FormNotificationConfigView | null>(null)

const state = reactive({
  enabled: false,
  webhookInput: '',
  secretInput: '',
  clearWebhook: false,
  clearSecret: false,
  maskSensitive: true,
  hideLocation: false,
})

const hasSavedWebhook = computed(() => config.value?.hasWebhook === true)
const hasSavedSecret = computed(() => config.value?.hasSecret === true)

function applyConfig(view: FormNotificationConfigView) {
  config.value = view
  state.enabled = view.enabled
  state.maskSensitive = view.maskSensitive
  state.hideLocation = view.hideLocation
  state.webhookInput = ''
  state.secretInput = ''
  state.clearWebhook = false
  state.clearSecret = false
  error.value = ''
  testResult.value = null
}

async function loadConfig() {
  const current = props.form
  if (!current) return
  loading.value = true
  loadError.value = ''
  error.value = ''
  testResult.value = null
  try {
    const res = await formApi.getFormNotification(current.id)
    applyConfig(res.notification)
  } catch (e) {
    loadError.value = errorText(e, '加载企业微信通知配置失败')
  } finally {
    loading.value = false
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) loadConfig()
  },
  { immediate: true },
)

watch(
  () => props.form?.id,
  () => {
    if (props.modelValue) loadConfig()
  },
)

async function submit() {
  const current = props.form
  if (!current || saving.value || loading.value) return
  error.value = ''
  const webhook = state.webhookInput.trim()
  const secret = state.secretInput.trim()
  if (state.clearWebhook && webhook) {
    error.value = '不能同时填写新的 Webhook URL 并勾选清除'
    return
  }
  if (state.clearSecret && secret) {
    error.value = '不能同时填写新的加签 Secret 并勾选清除'
    return
  }
  const willHaveWebhook = !state.clearWebhook && (!!webhook || hasSavedWebhook.value)
  if (state.enabled && !willHaveWebhook) {
    error.value = '启用企业微信通知前请先填写并保存 Webhook URL'
    return
  }
  const payload = {
    enabled: state.enabled,
    maskSensitive: state.maskSensitive,
    hideLocation: state.hideLocation,
    clearWebhook: state.clearWebhook,
    clearSecret: state.clearSecret,
    ...(webhook ? { webhookUrl: webhook } : {}),
    ...(secret ? { secret } : {}),
  }
  saving.value = true
  try {
    const res = await formApi.updateFormNotification(current.id, payload)
    applyConfig(res.notification)
    emit('saved', res.notification)
    ElMessage.success('企业微信通知配置已保存')
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : errorText(e, '保存企业微信通知配置失败')
  } finally {
    saving.value = false
  }
}

async function sendTest() {
  const current = props.form
  if (!current || testing.value || loading.value) return
  error.value = ''
  testResult.value = null
  if (!hasSavedWebhook.value) {
    error.value = '请先填写并保存 Webhook URL 后再发送测试消息'
    return
  }
  testing.value = true
  try {
    const res = await formApi.testFormNotification(current.id)
    testResult.value = res
    if (res.ok) ElMessage.success('测试消息发送成功')
    else ElMessage.error(res.error || '测试消息发送失败')
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : errorText(e, '发送测试消息失败')
  } finally {
    testing.value = false
  }
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="企业微信通知设置"
    width="640px"
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div v-loading="loading" class="notification-dialog">
      <el-alert
        v-if="loadError"
        :title="loadError"
        type="error"
        :closable="false"
        show-icon
      />
      <template v-else>
        <el-alert
          type="info"
          :closable="false"
          show-icon
          title="新增提交记录创建成功后会异步推送到企业微信机器人；修改提交、停用或删除表单不会触发。Webhook 与 Secret 属于敏感配置，保存后只展示掩码或是否已配置。"
        />

        <el-form label-position="top" class="notification-form" @submit.prevent>
          <el-form-item label="启用企业微信通知">
            <div class="switch-line">
              <el-switch
                v-model="state.enabled"
                active-text="启用"
                inactive-text="关闭"
                data-testid="notification-enabled"
              />
              <span class="muted">仅新增提交触发，修改提交不触发</span>
            </div>
          </el-form-item>

          <el-form-item label="Webhook URL">
            <div v-if="hasSavedWebhook" class="saved-mask" data-testid="notification-webhook-masked">
              <el-tag type="success" effect="plain" size="small">已配置</el-tag>
              <span class="mono">{{ config?.webhookMasked }}</span>
            </div>
            <el-input
              v-model="state.webhookInput"
              :disabled="state.clearWebhook"
              maxlength="512"
              clearable
              data-testid="notification-webhook"
              :placeholder="
                hasSavedWebhook
                  ? '留空保持原值；重新输入将覆盖已保存的 Webhook'
                  : 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...'
              "
            />
            <div class="field-tip">
              仅支持企业微信机器人地址 https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...；已保存地址不回显完整 key。
            </div>
            <el-checkbox
              v-if="hasSavedWebhook"
              v-model="state.clearWebhook"
              data-testid="notification-clear-webhook"
            >
              清除已保存的 Webhook
            </el-checkbox>
          </el-form-item>

          <el-form-item label="加签 Secret（可选）">
            <div v-if="hasSavedSecret" class="saved-mask" data-testid="notification-secret-masked">
              <el-tag type="success" effect="plain" size="small">已配置</el-tag>
              <span class="muted">Secret 不回显，留空保持原值</span>
            </div>
            <el-input
              v-model="state.secretInput"
              type="password"
              show-password
              autocomplete="new-password"
              maxlength="256"
              :disabled="state.clearSecret"
              data-testid="notification-secret"
              :placeholder="
                hasSavedSecret
                  ? '留空保持原值；填写后覆盖'
                  : '机器人开启加签时填写，不填写则不加签'
              "
            />
            <el-checkbox
              v-if="hasSavedSecret"
              v-model="state.clearSecret"
              data-testid="notification-clear-secret"
            >
              清除已保存的 Secret
            </el-checkbox>
          </el-form-item>

          <div class="switch-grid">
            <el-form-item label="敏感字段脱敏">
              <div class="switch-line">
                <el-switch v-model="state.maskSensitive" data-testid="notification-mask" />
                <span class="muted">手机号、身份证在消息中脱敏显示</span>
              </div>
            </el-form-item>
            <el-form-item label="隐藏定位字段">
              <div class="switch-line">
                <el-switch v-model="state.hideLocation" data-testid="notification-hide-location" />
                <span class="muted">消息中不显示经纬度与定位降级状态</span>
              </div>
            </el-form-item>
          </div>
        </el-form>

        <el-alert
          v-if="error"
          :title="error"
          type="error"
          :closable="false"
          show-icon
          data-testid="notification-error"
        />
        <el-alert
          v-if="testResult"
          :title="
            testResult.ok
              ? testResult.message || '测试消息发送成功'
              : testResult.error || '测试消息发送失败'
          "
          :type="testResult.ok ? 'success' : 'error'"
          :closable="false"
          show-icon
          data-testid="notification-test-result"
        />
        <div v-if="config?.updatedAt" class="muted updated-at">
          最近保存：{{ formatUnixTime(config.updatedAt) }}；发送测试消息使用已保存配置，修改后请先保存。
        </div>
      </template>
    </div>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">关闭</el-button>
      <el-button
        :loading="testing"
        :disabled="loading || saving || !hasSavedWebhook"
        data-testid="notification-test"
        @click="sendTest"
      >
        发送测试消息
      </el-button>
      <el-button
        type="primary"
        :loading="saving"
        :disabled="loading || saving || !!loadError"
        data-testid="notification-save"
        @click="submit"
      >
        保存配置
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.notification-dialog {
  min-height: 180px;
}

.notification-form {
  margin-top: 14px;
}

.notification-form :deep(.el-form-item) {
  margin-bottom: 16px;
}

.saved-mask {
  margin-bottom: 8px;
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  min-width: 0;
}

.saved-mask .mono {
  word-break: break-all;
}

.field-tip {
  margin-top: 4px;
  color: var(--hb-muted);
  font-size: 12px;
  line-height: 1.6;
}

.switch-line {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  min-height: 24px;
}

.switch-line .muted {
  font-size: 12px;
  line-height: 1.5;
}

.switch-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 12px;
}

.updated-at {
  margin-top: 12px;
  font-size: 12px;
  line-height: 1.6;
}

@media (max-width: 640px) {
  .switch-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
