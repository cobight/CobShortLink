<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api, ApiError } from '@/api'
import { formApi, type FormCreatePayload } from '@/api/forms'
import type { Domain, FormItem, FormTemplate } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { validateFormPassword } from '@/utils/form'

const props = withDefaults(
  defineProps<{ modelValue: boolean; presetTemplateId?: number | null }>(),
  { presetTemplateId: null },
)
const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'created', form: FormItem): void
}>()

const auth = useAuthStore()
const canReadTemplates = computed(() => auth.can('form:template:read'))
const canCreateShortLink = computed(() => auth.can('link:write') && auth.can('domain:read'))

const templates = ref<FormTemplate[]>([])
const domains = ref<Domain[]>([])
const templatesLoading = ref(false)
const domainsLoading = ref(false)
const templatesError = ref('')
const domainsError = ref('')
const submitting = ref(false)
const formError = ref('')

const state = reactive({
  templateId: null as number | null,
  name: '',
  description: '',
  allowEdit: true,
  passwordEnabled: false,
  password: '',
  createShortLink: false,
  domainId: null as number | null,
})

const selectedTemplate = computed(
  () => templates.value.find((tpl) => tpl.id === state.templateId) || null,
)
const selectedTemplateFieldCount = computed(() => {
  const rules = selectedTemplate.value?.schema?.rules
  return Array.isArray(rules) ? rules.length : 0
})
const canUseShortLink = computed(() => canCreateShortLink.value && domains.value.length > 0)
const shortLinkDisabledReason = computed(() => {
  if (!auth.can('link:write')) return '当前账号缺少 link:write 权限，无法为表单生成短链'
  if (!auth.can('domain:read')) return '当前账号缺少 domain:read 权限，无法选择短链域名'
  if (!domainsLoading.value && !domainsError.value && domains.value.length === 0) {
    return '暂无可用短链域名，请先在「域名管理」中创建并启用域名'
  }
  return ''
})

async function loadTemplates() {
  templatesError.value = ''
  templates.value = []
  if (!canReadTemplates.value) {
    templatesError.value = '当前账号缺少 form:template:read 权限，无法加载模板列表'
    return
  }
  templatesLoading.value = true
  try {
    const res = await formApi.listTemplates({ status: '1', page: 1, pageSize: 100 })
    templates.value = res.items || []
  } catch (e) {
    templatesError.value = e instanceof ApiError ? e.message : '加载启用模板失败'
  } finally {
    templatesLoading.value = false
  }
}

async function loadDomains() {
  domainsError.value = ''
  domains.value = []
  if (!canCreateShortLink.value) return
  domainsLoading.value = true
  try {
    const res = await api.get<{ items: Domain[] }>('/api/v1/domains')
    domains.value = (res.items || []).filter((domain) => domain.status === 1)
  } catch (e) {
    domainsError.value = e instanceof ApiError ? e.message : '加载短链域名失败'
  } finally {
    domainsLoading.value = false
  }
}

function pickDefaultDomain(): number | null {
  if (!domains.value.length) return null
  const preferred = domains.value.find((domain) => domain.isDefault) || domains.value[0]
  return preferred ? preferred.id : null
}

function resetState() {
  Object.assign(state, {
    templateId: null,
    name: '',
    description: '',
    allowEdit: true,
    passwordEnabled: false,
    password: '',
    createShortLink: false,
    domainId: null,
  })
  formError.value = ''
}

async function initialize() {
  resetState()
  await Promise.all([loadTemplates(), loadDomains()])
  state.domainId = pickDefaultDomain()
  const preset = props.presetTemplateId
  if (preset && templates.value.some((tpl) => tpl.id === preset)) {
    selectTemplate(preset)
  }
}

function selectTemplate(templateId: number | null) {
  const previous = selectedTemplate.value
  state.templateId = templateId
  const next = templates.value.find((tpl) => tpl.id === templateId) || null
  if (!next) return
  // 仅当名称为空或仍是上一个模板自动带入的名称时才覆盖，避免冲掉用户输入。
  const trimmedName = state.name.trim()
  if (!trimmedName || (previous && trimmedName === previous.name.trim())) {
    state.name = next.name
  }
}

function onTemplateChange(value: number | null) {
  selectTemplate(value ?? null)
}

function onCreateShortLinkChange(enabled: boolean | string | number) {
  if (!enabled) return
  if (!state.domainId) state.domainId = pickDefaultDomain()
}

async function submit() {
  if (submitting.value) return
  formError.value = ''
  if (!canReadTemplates.value) {
    formError.value = '当前账号缺少 form:template:read 权限，无法选择模板创建表单'
    return
  }
  if (!state.templateId) {
    formError.value = '请先选择一个启用模板'
    return
  }
  const name = state.name.trim()
  if (!name) {
    formError.value = '请输入表单名称'
    return
  }
  if (Array.from(name).length > 100) {
    formError.value = '表单名称不能超过 100 个字符'
    return
  }
  const description = state.description.trim()
  if (Array.from(description).length > 2000) {
    formError.value = '表单描述不能超过 2000 个字符'
    return
  }
  if (state.passwordEnabled) {
    const passwordError = validateFormPassword(state.password)
    if (passwordError) {
      formError.value = passwordError
      return
    }
  }
  if (state.createShortLink) {
    if (!auth.can('link:write')) {
      formError.value = '生成表单短链需要 link:write 权限'
      return
    }
    if (!state.domainId) {
      formError.value = '请选择用于生成短链的域名'
      return
    }
  }

  const payload: FormCreatePayload = {
    templateId: state.templateId,
    name,
    description,
    allowEdit: state.allowEdit,
    status: 1,
  }
  if (state.passwordEnabled) payload.password = state.password
  if (state.createShortLink) {
    payload.createShortLink = true
    payload.domainId = state.domainId
  }

  submitting.value = true
  try {
    const res = await formApi.createForm(payload)
    state.password = ''
    ElMessage.success('表单已创建')
    emit('created', res.form)
    emit('update:modelValue', false)
  } catch (e) {
    formError.value = e instanceof ApiError ? e.message : '创建表单失败'
  } finally {
    submitting.value = false
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      initialize()
    } else {
      state.password = ''
    }
  },
  { immediate: true },
)
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="新建表单"
    width="640px"
    top="5vh"
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <el-form v-loading="templatesLoading || domainsLoading" label-position="top">
      <el-form-item label="选择模板" required>
        <el-alert
          v-if="templatesError"
          :title="templatesError"
          type="error"
          :closable="false"
          show-icon
        />
        <template v-else>
          <el-select
            :model-value="state.templateId"
            :loading="templatesLoading"
            filterable
            placeholder="选择已启用的表单模板"
            style="width: 100%"
            @update:model-value="onTemplateChange"
          >
            <el-option
              v-for="tpl in templates"
              :key="tpl.id"
              :value="tpl.id"
              :label="tpl.name"
            >
              <span>{{ tpl.name }}</span>
              <span class="muted" style="float: right; font-size: 12px">
                {{ Array.isArray(tpl.schema?.rules) ? tpl.schema.rules.length : 0 }} 个字段
              </span>
            </el-option>
          </el-select>
          <div v-if="!templatesLoading && !templates.length" class="muted field-hint">
            暂无已启用的表单模板，请先在「表单模板」中创建并启用模板。
          </div>
          <div v-else-if="selectedTemplate" class="template-summary">
            <div class="template-summary-head">
              <span>字段数：{{ selectedTemplateFieldCount }}</span>
              <el-tag size="small" effect="plain">{{ selectedTemplate.name }}</el-tag>
            </div>
            <div class="muted template-summary-desc">
              {{ selectedTemplate.description || '该模板暂无描述' }}
            </div>
          </div>
        </template>
      </el-form-item>

      <el-form-item label="表单名称" required>
        <el-input v-model="state.name" maxlength="100" show-word-limit placeholder="请输入表单名称" />
      </el-form-item>

      <el-form-item label="表单描述">
        <el-input
          v-model="state.description"
          type="textarea"
          :rows="3"
          maxlength="2000"
          show-word-limit
          placeholder="可选，展示在公开填表页顶部和后台列表中"
        />
      </el-form-item>

      <el-row :gutter="16">
        <el-col :span="12">
          <el-form-item label="允许修改提交">
            <el-switch v-model="state.allowEdit" active-text="允许" inactive-text="不允许" />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item label="创建后状态">
            <el-tag type="success" effect="light">启用</el-tag>
            <span class="muted field-hint" style="margin-left: 8px">创建后即可公开访问</span>
          </el-form-item>
        </el-col>
      </el-row>

      <el-form-item label="访问密码">
        <div class="option-block">
          <el-switch v-model="state.passwordEnabled" active-text="设置访问密码" inactive-text="无需密码" />
          <template v-if="state.passwordEnabled">
            <el-input
              v-model="state.password"
              type="password"
              show-password
              autocomplete="new-password"
              maxlength="72"
              placeholder="请输入至少 6 位访问密码，最大 72 字节"
              style="margin-top: 10px"
            />
            <div class="muted field-hint">密码只在创建时提交，后台仅展示是否已设置，不会回显明文。</div>
          </template>
        </div>
      </el-form-item>

      <el-form-item label="表单短链">
        <div class="option-block">
          <el-tooltip
            :disabled="!shortLinkDisabledReason"
            :content="shortLinkDisabledReason"
            placement="top"
          >
            <span>
              <el-checkbox
                v-model="state.createShortLink"
                :disabled="!canUseShortLink"
                @change="onCreateShortLinkChange"
              >
                同时生成跳转短链
              </el-checkbox>
            </span>
          </el-tooltip>
          <div v-if="shortLinkDisabledReason" class="muted field-hint">{{ shortLinkDisabledReason }}</div>
          <div v-if="domainsError" class="muted field-hint">{{ domainsError }}</div>
          <template v-if="state.createShortLink && canUseShortLink">
            <el-select
              v-model="state.domainId"
              :loading="domainsLoading"
              placeholder="请选择短链域名"
              style="width: 100%; margin-top: 10px"
            >
              <el-option
                v-for="domain in domains"
                :key="domain.id"
                :value="domain.id"
                :label="`${domain.host}${domain.isDefault ? '（默认）' : ''}`"
              />
            </el-select>
            <div class="muted field-hint">短链类型为跳转，目标地址自动指向该表单的公开填表页。</div>
          </template>
        </div>
      </el-form-item>

      <el-alert v-if="formError" :title="formError" type="error" :closable="false" show-icon />
    </el-form>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button
        type="primary"
        :loading="submitting"
        :disabled="!canReadTemplates || !state.templateId"
        @click="submit"
      >
        创建表单
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.option-block {
  width: 100%;
}
.field-hint {
  font-size: 12px;
  line-height: 1.6;
  margin-top: 4px;
}
.template-summary {
  width: 100%;
  margin-top: 10px;
  padding: 10px 12px;
  border: 1px solid var(--hb-border);
  border-radius: 8px;
  background: #fafbfc;
}
.template-summary-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
  font-weight: 600;
}
.template-summary-desc {
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
