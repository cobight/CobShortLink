<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  Button as VanButton,
  Field as VanField,
  Icon as VanIcon,
  Loading as VanLoading,
} from 'vant'
import formCreateMobile from '@form-create/vant'
import {
  PublicFormApiError,
  createPublicSubmission,
  getPublicForm,
  getPublicSubmission,
  updatePublicSubmission,
  verifyPublicFormLocation,
  verifyPublicFormPassword,
} from '@/api/publicForms'
import type {
  FormSchema,
  PublicFormLocationInfo,
  PublicFormPayload,
  PublicFormSubmission,
} from '@/types'
import { formatUnixTime } from '@/utils/format'
import { appVersionState } from '@/utils/appVersion'
import { normalizeFormTheme } from '@/utils/formThemes'
import {
  buildSubmissionData,
  buildVantRules,
  hiddenLocationRules,
  summarizeSubmission,
  validateFormData,
} from './formEngine'
import LocationPanel from './LocationPanel.vue'
import ClientRestrictedNotice from './ClientRestrictedNotice.vue'
import {
  clientRestrictedTitle,
  parseClientRestrictedError,
  type ClientRestrictedState,
} from '@/utils/clientRestriction'
import {
  effectiveLocationValue,
  hasLocationCoordinates,
  locationRuleConfig,
  normalizeLocationValue,
  requestBrowserLocation,
  requestGateLocation,
  validateManualCoordinates,
  type PublicLocationFieldState,
  type PublicLocationValue,
} from './location'

const FormRenderer = formCreateMobile

interface LoadErrorState {
  status: number
  code: string
  title: string
  message: string
  icon: string
  retry: boolean
}

function resolvePublicId(): string {
  const path = window.location.pathname
  const prefix = '/form/'
  if (!path.startsWith(prefix)) return ''
  const first = path.slice(prefix.length).split('/')[0] || ''
  try {
    return decodeURIComponent(first)
  } catch {
    return first
  }
}

function isPlainObject(value: any): value is Record<string, any> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function createFormOption() {
  return {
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
}

const publicId = resolvePublicId()
const loading = ref(true)
const loadError = ref<LoadErrorState | null>(null)
const clientRestricted = ref<ClientRestrictedState | null>(null)
const form = ref<PublicFormPayload | null>(null)
const passwordGate = ref(false)
const password = ref('')
const verifying = ref(false)
const passwordError = ref('')

// 位置范围门禁状态：密码通过后、表单字段展示前必须完成。
const locationGate = ref(false)
const locationInfo = ref<PublicFormLocationInfo | null>(null)
const locationNotice = ref('')
const locationError = ref('')
const locationErrorCode = ref('')
const locationVerifying = ref(false)
// 提交时若位置凭证过期，暂存当前已填草稿以便重新验证后恢复，避免丢失输入。
let pendingDraft: Record<string, any> | null = null
let pendingDraftEdit = false

const viewMode = ref<'form' | 'result' | 'edit'>('form')
const submission = ref<PublicFormSubmission | null>(null)
const editToken = ref('')
const editBlockedReason = ref('')
const fillNotice = ref('')
const resultError = ref('')
const resultNotice = ref('')
const storageWarning = ref('')
const submitError = ref('')
const submitting = ref(false)
const formApi = ref<any>(null)
const formRules = ref<Record<string, any>[]>([])
const formOption = ref<Record<string, any>>(createFormOption())
const formKey = ref(0)
const currentSchema = ref<FormSchema | null>(null)
const currentSettings = ref<Record<string, any>>({})
const locationFields = ref<PublicLocationFieldState[]>([])
const locationCollectStarted = ref(false)
let locationPromise: Promise<void> | null = null

const schema = computed<FormSchema | null>(() => {
  const data = form.value
  if (!data || !Array.isArray(data.rules)) return null
  if (data.schema && Array.isArray(data.schema.rules)) return data.schema
  return {
    version: data.schemaVersion || data.schema?.version || 1,
    rules: data.rules,
    settings: data.settings || {},
  }
})

const settings = computed<Record<string, any>>(() => {
  const data = form.value
  if (!data) return {}
  if (data.settings && isPlainObject(data.settings)) return data.settings
  if (data.schema?.settings && isPlainObject(data.schema.settings)) return data.schema.settings
  return {}
})

const formTitle = computed(() => form.value?.title || form.value?.name || '填写表单')
const formTheme = computed(() =>
  normalizeFormTheme(
    form.value?.theme || settings.value?.theme || clientRestricted.value?.theme || undefined,
  ),
)

watch(
  formTheme,
  (theme) => {
    if (typeof document !== 'undefined') {
      document.documentElement.setAttribute('data-form-theme', theme)
    }
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  if (typeof document !== 'undefined') {
    document.documentElement.removeAttribute('data-form-theme')
  }
})
const submitText = computed(() => {
  const text = settings.value.submitText
  return typeof text === 'string' && text.trim() !== '' ? text.trim() : '提交'
})
const summaryItems = computed(() => {
  if (!submission.value) return []
  const sch = submission.value.schema && Array.isArray(submission.value.schema.rules)
    ? submission.value.schema
    : currentSchema.value || schema.value
  return summarizeSubmission(sch, submission.value.data || {})
})
const canEdit = computed(() => {
  return (
    !!form.value &&
    form.value.allowEdit === true &&
    !!submission.value &&
    !!editToken.value &&
    !editBlockedReason.value
  )
})
const editHint = computed(() => {
  if (!submission.value || !form.value) return ''
  if (form.value.allowEdit !== true) return '该表单提交后不可修改。'
  if (editBlockedReason.value) return editBlockedReason.value
  if (!editToken.value) return '本机未保存编辑凭证，无法修改本次提交；如需修改请重新提交。'
  return ''
})

const storagePrefix = 'cob-short-link:public-form:'

function latestKey(pid: string) {
  return `${storagePrefix}${pid}:latest-submission`
}

function tokenKey(pid: string, submissionId: number) {
  return `${storagePrefix}${pid}:submission:${submissionId}:edit-token`
}

function readStorage(key: string): string | null {
  try {
    return window.localStorage.getItem(key)
  } catch {
    return null
  }
}

function writeStorage(key: string, value: string): boolean {
  try {
    window.localStorage.setItem(key, value)
    return true
  } catch {
    return false
  }
}

function removeStorage(key: string) {
  try {
    window.localStorage.removeItem(key)
  } catch {
    // 隐私模式等场景下 localStorage 不可用时忽略清理失败。
  }
}

function readStoredLatest(pid: string): number | null {
  const raw = readStorage(latestKey(pid))
  if (!raw) return null
  const id = Number(raw)
  return Number.isInteger(id) && id > 0 ? id : null
}

function readStoredToken(pid: string, submissionId: number): string {
  return readStorage(tokenKey(pid, submissionId)) || ''
}

function saveStoredSubmission(pid: string, submissionId: number, token: string): boolean {
  const tokenSaved = writeStorage(tokenKey(pid, submissionId), token)
  const latestSaved = writeStorage(latestKey(pid), String(submissionId))
  return tokenSaved && latestSaved
}

function clearStoredSubmission(pid: string, submissionId?: number) {
  if (submissionId !== undefined) {
    removeStorage(tokenKey(pid, submissionId))
  }
  const latest = readStoredLatest(pid)
  if (submissionId === undefined || latest === submissionId) {
    removeStorage(latestKey(pid))
  }
}

// applyClientRestrictedError 识别服务端 403 client_restricted，并切换到专用受限提示页；
// 受限时清空表单数据与密码/位置门禁，避免继续展示任何字段或入口。
function applyClientRestrictedError(e: unknown): boolean {
  if (!(e instanceof PublicFormApiError)) return false
  const state = parseClientRestrictedError(e.status, e.code, e.message, e.data)
  if (!state) return false
  clientRestricted.value = state
  form.value = null
  loadError.value = null
  passwordGate.value = false
  locationGate.value = false
  locationInfo.value = null
  fillNotice.value = ''
  submitError.value = ''
  document.title = `${clientRestrictedTitle(state.allowedLabels)} · CobShortLink`
  return true
}

function describeLoadError(e: unknown): LoadErrorState {
  if (e instanceof PublicFormApiError) {
    if (e.status === 404) {
      return {
        status: 404,
        code: e.code || 'not_found',
        title: '表单不存在',
        message: '链接可能已失效，或表单已被删除。',
        icon: 'warning-o',
        retry: false,
      }
    }
    if (e.status === 410 || e.code === 'form_unavailable') {
      return {
        status: 410,
        code: e.code || 'form_unavailable',
        title: '表单已停用',
        message: '该表单已停用或已删除，暂时无法填写。',
        icon: 'warning-o',
        retry: true,
      }
    }
    if (e.status === 429) {
      return {
        status: 429,
        code: e.code || 'rate_limited',
        title: '访问过于频繁',
        message: '请稍后再试。',
        icon: 'warning-o',
        retry: true,
      }
    }
    if (e.status === 0) {
      return {
        status: 0,
        code: '',
        title: '网络异常',
        message: '无法连接服务器，请检查网络后重试。',
        icon: 'warning-o',
        retry: true,
      }
    }
    return {
      status: e.status,
      code: e.code,
      title: '加载失败',
      message: e.message || '请稍后重试。',
      icon: 'warning-o',
      retry: true,
    }
  }
  return {
    status: 0,
    code: '',
    title: '网络异常',
    message: '无法连接服务器，请检查网络后重试。',
    icon: 'warning-o',
    retry: true,
  }
}

function passwordErrorMessage(e: unknown): string {
  if (e instanceof PublicFormApiError) {
    if (e.status === 401 || e.code === 'invalid_credentials') return '密码错误，请重试'
    if (e.status === 429 || e.code === 'rate_limited') return '密码尝试次数过多，请稍后再试'
    if (e.status === 0) return '网络异常，请检查网络后重试'
    return e.message || '验证失败，请稍后重试'
  }
  return '验证失败，请稍后重试'
}

function resolveLocationInfo(data: PublicFormPayload | null): PublicFormLocationInfo | null {
  if (!data) return null
  if (data.location && typeof data.location === 'object') {
    return data.location
  }
  const geofence = isPlainObject(data.settings?.geofence)
    ? data.settings!.geofence
    : isPlainObject(data.schema?.settings?.geofence)
      ? data.schema!.settings.geofence
      : null
  if (!isPlainObject(geofence) || geofence.enabled !== true) return null
  return {
    centerName: typeof geofence.centerName === 'string' ? geofence.centerName : '',
    centerAddress: typeof geofence.centerAddress === 'string' ? geofence.centerAddress : '',
    radiusMeters: Number(geofence.radiusMeters) || 0,
    maxAccuracyMeters: Number(geofence.maxAccuracyMeters) || 100,
  }
}

function gateGeoErrorMessage(reason?: string): string {
  switch (reason) {
    case 'insecure':
      return '当前页面不是 HTTPS 安全连接，浏览器定位不可用。请使用 HTTPS 链接访问（localhost 本机开发除外），并确认页面已开启定位权限。'
    case 'unsupported':
      return '当前浏览器不支持定位。请更换浏览器，或在微信/系统中开启定位权限后重试。'
    case 'denied':
      return '定位权限被拒绝。请在浏览器地址栏、微信或系统设置中允许定位后重试。'
    case 'timeout':
      return '定位超时，请检查设备定位服务是否开启、到开阔处或稍后重试。'
    default:
      return '暂时无法获取当前位置，请稍后重试。'
  }
}

function locationVerifyErrorMessage(e: PublicFormApiError): string {
  if (e.status === 0) return '网络异常，请检查网络后重试。'
  if (e.status === 429 || e.code === 'rate_limited') return '验证尝试过于频繁，请稍后再试。'
  if (e.code === 'location_accuracy_too_low') {
    return e.message || '定位精度不足，请到开阔处或开启高精度定位后重试。'
  }
  if (e.code === 'location_out_of_range') {
    return e.message || '当前位置不在允许范围内，请靠近后重试。'
  }
  return e.message || '位置验证失败，请稍后重试。'
}

async function verifyLocation() {
  if (locationVerifying.value) return
  locationError.value = ''
  locationErrorCode.value = ''
  locationVerifying.value = true
  try {
    const loc = await requestGateLocation()
    if (!loc.ok) {
      locationErrorCode.value = `geo_${loc.reason || 'unavailable'}`
      locationError.value = gateGeoErrorMessage(loc.reason)
      return
    }
    await verifyPublicFormLocation(publicId, {
      latitude: loc.latitude!,
      longitude: loc.longitude!,
      accuracy: loc.accuracy!,
      capturedAt: loc.capturedAt,
    })
    locationNotice.value = ''
    await refreshForm(false)
    window.scrollTo(0, 0)
  } catch (e) {
    if (e instanceof PublicFormApiError) {
      if (applyClientRestrictedError(e)) return
      if (e.status === 403 && e.code === 'form_password_required') {
        locationGate.value = false
        passwordGate.value = true
        passwordError.value = '访问密码验证已过期，请重新输入密码'
        return
      }
      locationErrorCode.value = e.code || 'verify_failed'
      locationError.value = locationVerifyErrorMessage(e)
    } else {
      locationErrorCode.value = 'network'
      locationError.value = '网络异常，请检查网络后重试。'
    }
  } finally {
    locationVerifying.value = false
  }
}

function submissionErrorMessage(e: unknown): string {
  if (e instanceof PublicFormApiError) {
    if (e.status === 0) return '网络异常，请检查网络后重试。'
    if (e.status === 429 || e.code === 'rate_limited') return '提交过于频繁，请稍后再试。'
    if (e.status === 403 && e.code === 'form_password_required') {
      return '访问密码验证已失效，请刷新页面重新输入密码后再提交。'
    }
    if (e.status === 403 && e.code === 'location_verification_required') {
      return '位置验证已失效，请重新完成位置验证后再提交。'
    }
    if (e.status === 403) return '当前操作无权执行或表单已关闭提交。'
    if (e.status === 410 || e.code === 'form_unavailable') return '表单已停用或已删除，无法提交。'
    if (e.status === 404) return '表单不存在或已删除，无法提交。'
    if (e.status === 400) return e.message || '提交内容校验失败，请检查后重试。'
    return e.message || '提交失败，请稍后重试。'
  }
  return '提交失败，请检查网络后重试。'
}

function initLocationFields(
  sch: FormSchema,
  initialData: Record<string, any>,
  editing: boolean,
) {
  locationCollectStarted.value = false
  locationPromise = null
  const rules = hiddenLocationRules(sch)
  locationFields.value = rules
    .map((rule): PublicLocationFieldState | null => {
      const field = typeof rule.field === 'string' ? rule.field : ''
      if (!field) return null
      const config = locationRuleConfig(rule)
      const rawExisting =
        editing && initialData && isPlainObject(initialData[field]) ? initialData[field] : null
      const initialValue = rawExisting ? normalizeLocationValue(rule, rawExisting) : null
      const existingHasCoords = hasLocationCoordinates(initialValue)
      const existingManual = existingHasCoords && initialValue?.source === 'manual'
      const existingDegraded = !!initialValue && !existingHasCoords
      return {
        rule,
        field,
        config,
        initialValue,
        browserResult: null,
        lastAttempt: null,
        status: initialValue ? 'done' : 'idle',
        manualOpen: config.allowManual && (existingManual || existingDegraded),
        manualLat:
          existingManual && typeof initialValue?.lat === 'number' ? String(initialValue.lat) : '',
        manualLng:
          existingManual && typeof initialValue?.lng === 'number' ? String(initialValue.lng) : '',
        manualError: '',
      }
    })
    .filter((state): state is PublicLocationFieldState => state !== null)
}

function manualErrorFor(state: PublicLocationFieldState): string {
  return validateManualCoordinates(state.rule, state.manualLat, state.manualLng).error || ''
}

function validateManualLocations(): string {
  let firstError = ''
  for (const state of locationFields.value) {
    const error = manualErrorFor(state)
    state.manualError = error
    if (error) state.manualOpen = true
    if (error && !firstError) firstError = error
  }
  return firstError
}

function locationValuesForSubmit(): Record<string, PublicLocationValue> {
  const out: Record<string, PublicLocationValue> = {}
  for (const state of locationFields.value) {
    const manual = validateManualCoordinates(state.rule, state.manualLat, state.manualLng)
    if (manual.value) {
      out[state.field] = { ...manual.value }
      continue
    }
    const effective = effectiveLocationValue(state)
    if (effective) out[state.field] = { ...effective }
  }
  return out
}

function applyLocationAttempt(state: PublicLocationFieldState, raw: PublicLocationValue) {
  const normalized = normalizeLocationValue(state.rule, raw) || { source: raw.source }
  state.status = 'done'
  state.lastAttempt = normalized
  if (normalized.source === 'browser' && hasLocationCoordinates(normalized)) {
    state.browserResult = normalized
    return
  }
  const hasExistingCoords =
    hasLocationCoordinates(state.browserResult) || hasLocationCoordinates(state.initialValue)
  if (!hasExistingCoords) {
    state.browserResult = normalized
  }
  if (state.config.allowManual) {
    state.manualOpen = true
  }
}

function startBrowserLocationCollection(force = false): Promise<void> {
  const states = locationFields.value.slice()
  if (!states.length) return Promise.resolve()
  if (locationPromise && !force) return locationPromise
  if (!force && locationCollectStarted.value) return Promise.resolve()
  locationCollectStarted.value = true
  for (const state of states) {
    if (force) {
      state.manualLat = ''
      state.manualLng = ''
      state.manualError = ''
    }
    state.status = 'loading'
    state.lastAttempt = null
  }
  const promise = (async () => {
    let raw: PublicLocationValue
    try {
      raw = await requestBrowserLocation()
    } catch {
      raw = { source: 'unavailable' }
    }
    for (const state of states) {
      if (!locationFields.value.includes(state)) continue
      applyLocationAttempt(state, raw)
    }
  })()
  locationPromise = promise
  void promise.finally(() => {
    if (locationPromise === promise) locationPromise = null
  })
  return promise
}

async function ensureLocationsCollected() {
  if (locationPromise) {
    await locationPromise
    return
  }
  if (
    viewMode.value === 'form' &&
    locationFields.value.length > 0 &&
    !locationCollectStarted.value
  ) {
    await startBrowserLocationCollection()
  }
}

function onFormInteraction() {
  if (viewMode.value !== 'form') return
  if (!locationFields.value.length) return
  if (locationCollectStarted.value) return
  void startBrowserLocationCollection()
}

function retryLocation() {
  if (locationFields.value.some((state) => state.status === 'loading')) return
  void startBrowserLocationCollection(true)
}

function onManualInput(state: PublicLocationFieldState, key: 'lat' | 'lng', value: string) {
  if (key === 'lat') state.manualLat = value
  else state.manualLng = value
  state.manualError = manualErrorFor(state)
  submitError.value = ''
}

function toggleManual(state: PublicLocationFieldState) {
  if (!state.config.allowManual) return
  state.manualOpen = !state.manualOpen
}

function clearManual(state: PublicLocationFieldState) {
  state.manualLat = ''
  state.manualLng = ''
  state.manualError = ''
  submitError.value = ''
}

function onLocationInputFocus(event: Event) {
  const target = event?.target as HTMLElement | null
  if (!target) return
  window.setTimeout(() => {
    target.scrollIntoView?.({ block: 'center', behavior: 'smooth' })
  }, 120)
}

function prepareForm(
  sch: FormSchema,
  initialData: Record<string, any>,
  formSettings: Record<string, any>,
) {
  const adapted = buildVantRules(sch, formSettings, initialData || {})
  currentSchema.value = sch
  currentSettings.value = formSettings
  formRules.value = adapted.rules
  formOption.value = createFormOption()
  formApi.value = null
  formKey.value += 1
  submitError.value = ''
  initLocationFields(sch, initialData || {}, viewMode.value === 'edit')
}

function resetResultState() {
  submission.value = null
  editToken.value = ''
  editBlockedReason.value = ''
  resultError.value = ''
  resultNotice.value = ''
  storageWarning.value = ''
}

async function restoreStoredSubmission(data: PublicFormPayload): Promise<boolean> {
  const latest = readStoredLatest(publicId)
  if (!latest) return false
  const token = readStoredToken(publicId, latest)
  if (!token) {
    removeStorage(latestKey(publicId))
    fillNotice.value = '本机上次提交缺少编辑凭证，无法恢复查看或修改，请重新填写提交。'
    return false
  }
  try {
    const res = await getPublicSubmission(publicId, latest, token)
    if (!res.submission) {
      clearStoredSubmission(publicId, latest)
      return false
    }
    submission.value = res.submission
    editToken.value = token
    editBlockedReason.value = ''
    resultError.value = ''
    resultNotice.value = ''
    storageWarning.value = ''
    viewMode.value = 'result'
    return true
  } catch (e) {
    if (e instanceof PublicFormApiError) {
      if (applyClientRestrictedError(e)) return true
      if (e.status === 403 && e.code === 'form_password_required' && data.passwordRequired) {
        passwordGate.value = true
        passwordError.value = '访问密码验证已过期，请重新输入密码'
        return true
      }
      if (e.status === 404) {
        clearStoredSubmission(publicId, latest)
        fillNotice.value = '上次提交记录不存在或编辑凭证已失效，请重新填写提交。'
        return false
      }
      if (e.status === 410) {
        loadError.value = {
          status: 410,
          code: e.code || 'form_unavailable',
          title: '表单已停用',
          message: '该表单已停用或已删除，暂时无法查看提交记录。',
          icon: 'warning-o',
          retry: true,
        }
        return true
      }
    }
    fillNotice.value = '暂时无法恢复上次提交记录，请检查网络或重新填写。'
    return false
  }
}

async function refreshForm(restore = true) {
  if (!publicId) {
    loading.value = false
    loadError.value = {
      status: 404,
      code: 'not_found',
      title: '表单链接不完整',
      message: '缺少表单公开标识，请确认链接是否完整。',
      icon: 'warning-o',
      retry: false,
    }
    return
  }
  loading.value = true
  loadError.value = null
  clientRestricted.value = null
  passwordError.value = ''
  fillNotice.value = ''
  try {
    const data = await getPublicForm(publicId)
    form.value = data
    document.title = `${data.name || data.title || '填写表单'} · CobShortLink`
    // 门禁顺序：密码（如启用）-> 位置范围验证（如启用）-> 字段规则。
    if (data.passwordRequired && !Array.isArray(data.rules) && !data.locationRequired) {
      passwordGate.value = true
      locationGate.value = false
      return
    }
    passwordGate.value = false
    if (data.locationRequired) {
      locationGate.value = true
      locationInfo.value = resolveLocationInfo(data)
      viewMode.value = 'form'
      locationError.value = ''
      locationErrorCode.value = ''
      return
    }
    locationGate.value = false
    if (resolveLocationInfo(data)) locationInfo.value = resolveLocationInfo(data)
    if (restore && !pendingDraft) {
      const restored = await restoreStoredSubmission(data)
      if (restored) return
    }
    const sch = schema.value
    if (!sch) {
      loadError.value = {
        status: 500,
        code: 'invalid_form',
        title: '表单暂时无法打开',
        message: '表单内容配置不完整，请联系发布者。',
        icon: 'warning-o',
        retry: true,
      }
      return
    }
    if (pendingDraft) {
      // 重新完成位置验证后恢复此前已填写的草稿与编辑/新建模式。
      const draft = pendingDraft
      pendingDraft = null
      viewMode.value = pendingDraftEdit ? 'edit' : 'form'
      pendingDraftEdit = false
      prepareForm(sch, draft, settings.value)
      return
    }
    viewMode.value = 'form'
    resetResultState()
    prepareForm(sch, {}, settings.value)
  } catch (e) {
    passwordGate.value = false
    locationGate.value = false
    if (applyClientRestrictedError(e)) return
    const described = describeLoadError(e)
    loadError.value = described
    if (described.status === 404) document.title = '表单不存在 · CobShortLink'
    if (described.status === 410) document.title = '表单已停用 · CobShortLink'
  } finally {
    loading.value = false
  }
}

async function submitPassword() {
  if (verifying.value) return
  const pwd = password.value
  if (!pwd) {
    passwordError.value = '请输入访问密码'
    return
  }
  verifying.value = true
  passwordError.value = ''
  try {
    await verifyPublicFormPassword(publicId, pwd)
    password.value = ''
    await refreshForm(true)
  } catch (e) {
    if (applyClientRestrictedError(e)) return
    passwordError.value = passwordErrorMessage(e)
  } finally {
    verifying.value = false
  }
}

async function submitCreate() {
  if (submitting.value) return
  const sch = currentSchema.value || schema.value
  if (!sch) return
  submitError.value = ''
  const raw = (formApi.value?.formData?.() || {}) as Record<string, any>
  const validation = validateFormData(sch, currentSettings.value || settings.value, raw)
  if (validation.firstError) {
    submitError.value = validation.firstError.message
    try {
      await formApi.value?.validate?.()
    } catch {
      // 自定义校验器与前置校验结果一致，字段下方的提示已展示。
    }
    return
  }
  const preManualError = validateManualLocations()
  if (preManualError) {
    submitError.value = preManualError
    return
  }
  submitting.value = true
  try {
    await ensureLocationsCollected()
    const manualError = validateManualLocations()
    if (manualError) {
      submitError.value = manualError
      return
    }
    const locations = locationValuesForSubmit()
    const payload = buildSubmissionData(sch, raw, locations)
    const res = await createPublicSubmission(publicId, payload)
    submission.value = res.submission
    editToken.value = res.editToken || ''
    editBlockedReason.value = ''
    resultError.value = ''
    const successMessage = typeof settings.value.successMessage === 'string'
      ? settings.value.successMessage.trim()
      : ''
    resultNotice.value = successMessage
    fillNotice.value = ''
    const persisted = res.editToken
      ? saveStoredSubmission(publicId, res.submission.id, res.editToken)
      : false
    storageWarning.value = persisted
      ? ''
      : '当前浏览器无法保存编辑凭证，刷新后将无法修改本次提交。'
    viewMode.value = 'result'
    window.scrollTo(0, 0)
  } catch (e) {
    if (applyClientRestrictedError(e)) return
    if (e instanceof PublicFormApiError && e.status === 403 && e.code === 'location_verification_required') {
      // 位置凭证过期或表单配置已变更：保留已填草稿并回到位置验证页，重新验证后自动恢复。
      pendingDraft = raw
      pendingDraftEdit = false
      locationInfo.value = resolveLocationInfo(form.value) || locationInfo.value
      locationNotice.value = '位置验证凭证已过期或已失效，请重新获取当前位置并验证；验证通过后将保留您已填写的内容。'
      locationError.value = ''
      locationErrorCode.value = ''
      submitError.value = ''
      locationGate.value = true
      window.scrollTo(0, 0)
      return
    }
    submitError.value = submissionErrorMessage(e)
  } finally {
    submitting.value = false
  }
}

function startEdit() {
  const sub = submission.value
  if (!sub || !canEdit.value) return
  const sch = sub.schema && Array.isArray(sub.schema.rules) ? sub.schema : schema.value
  if (!sch) return
  const editSettings =
    sub.schema && isPlainObject(sub.schema.settings) ? sub.schema.settings : settings.value
  resultError.value = ''
  editBlockedReason.value = ''
  viewMode.value = 'edit'
  prepareForm(sch, sub.data || {}, editSettings)
  window.scrollTo(0, 0)
}

function cancelEdit() {
  if (submitting.value) return
  submitError.value = ''
  viewMode.value = 'result'
  formRules.value = []
  formApi.value = null
  locationFields.value = []
  locationCollectStarted.value = false
  locationPromise = null
  window.scrollTo(0, 0)
}

function handleEditFailure(e: unknown, sub: PublicFormSubmission) {
  if (applyClientRestrictedError(e)) return
  if (!(e instanceof PublicFormApiError)) {
    submitError.value = '保存失败，请检查网络后重试。'
    return
  }
  if (e.status === 0) {
    submitError.value = '网络异常，请检查网络后重试。'
    return
  }
  if (e.status === 429 || e.code === 'rate_limited') {
    submitError.value = '操作过于频繁，请稍后再试。'
    return
  }
  let blocked = ''
  if (e.status === 403 && e.code === 'form_password_required') {
    blocked = '访问密码验证已失效，无法继续修改；当前结果仅可查看，请刷新页面重新验证密码后再修改。'
  } else if (e.status === 403) {
    blocked = '该表单不允许修改提交记录，当前结果仅可查看。'
  } else if (e.status === 410 || e.code === 'form_unavailable') {
    blocked = '表单已停用或已删除，无法继续修改；当前结果仅可查看。'
  } else if (e.status === 401) {
    blocked = '编辑凭证验证失败，无法修改；当前结果仅可查看。'
  } else if (e.status === 404) {
    blocked = '提交记录不存在或编辑凭证已失效，无法修改；当前结果仅可查看。'
    editToken.value = ''
    clearStoredSubmission(publicId, sub.id)
  }
  if (blocked) {
    editBlockedReason.value = blocked
    resultError.value = blocked
    submitError.value = ''
    viewMode.value = 'result'
    window.scrollTo(0, 0)
    return
  }
  submitError.value = e.message || '保存失败，请检查填写内容后重试。'
}

async function submitEdit() {
  if (submitting.value) return
  const sub = submission.value
  if (!sub) return
  if (!editToken.value) {
    viewMode.value = 'result'
    resultError.value = '本机未保存编辑凭证，无法修改本次提交；如需修改请重新提交。'
    return
  }
  const sch = currentSchema.value || schema.value
  if (!sch) return
  submitError.value = ''
  const raw = (formApi.value?.formData?.() || {}) as Record<string, any>
  const validation = validateFormData(sch, currentSettings.value || settings.value, raw)
  if (validation.firstError) {
    submitError.value = validation.firstError.message
    try {
      await formApi.value?.validate?.()
    } catch {
      // 字段下方提示已由表单校验器展示。
    }
    return
  }
  const preManualError = validateManualLocations()
  if (preManualError) {
    submitError.value = preManualError
    return
  }
  submitting.value = true
  try {
    await ensureLocationsCollected()
    const manualError = validateManualLocations()
    if (manualError) {
      submitError.value = manualError
      return
    }
    const locations = locationValuesForSubmit()
    const payload = buildSubmissionData(sch, raw, locations, sub.data)
    const res = await updatePublicSubmission(publicId, sub.id, editToken.value, payload)
    submission.value = res.submission
    editBlockedReason.value = ''
    resultError.value = ''
    const successMessage = typeof settings.value.successMessage === 'string'
      ? settings.value.successMessage.trim()
      : ''
    resultNotice.value = successMessage || '修改已保存。'
    const persisted = saveStoredSubmission(publicId, res.submission.id, editToken.value)
    storageWarning.value = persisted
      ? ''
      : '当前浏览器无法保存编辑凭证，刷新后将无法继续修改本次提交。'
    viewMode.value = 'result'
    window.scrollTo(0, 0)
  } catch (e) {
    if (applyClientRestrictedError(e)) return
    if (e instanceof PublicFormApiError && e.status === 403 && e.code === 'location_verification_required') {
      pendingDraft = raw
      pendingDraftEdit = true
      locationInfo.value = resolveLocationInfo(form.value) || locationInfo.value
      locationNotice.value = '位置验证凭证已过期或已失效，请重新获取当前位置并验证；验证通过后将保留您已修改的内容。'
      locationError.value = ''
      locationErrorCode.value = ''
      submitError.value = ''
      locationGate.value = true
      window.scrollTo(0, 0)
      return
    }
    handleEditFailure(e, sub)
  } finally {
    submitting.value = false
  }
}

onMounted(() => {
  refreshForm(true)
})
</script>

<template>
  <div class="public-page" :data-form-theme="formTheme">
    <div class="public-shell">
      <div class="public-brand" :title="'构建标识：' + (appVersionState.buildId || 'dev')">
        <span class="public-brand-mark">C</span>
        <span>CobShortLink 表单</span>
        <span class="public-version">{{ appVersionState.version }}</span>
      </div>

      <div v-if="loading" class="state-card" aria-live="polite">
        <VanLoading size="28" vertical>正在加载表单…</VanLoading>
      </div>

      <div v-else-if="loadError" class="state-card" role="alert">
        <VanIcon :name="loadError.icon" size="46" class="state-icon" />
        <h1>{{ loadError.title }}</h1>
        <p>{{ loadError.message }}</p>
        <VanButton
          v-if="loadError.retry"
          type="primary"
          round
          block
          class="public-btn"
          @click="refreshForm(true)"
        >
          重新加载
        </VanButton>
      </div>

      <ClientRestrictedNotice v-else-if="clientRestricted" :state="clientRestricted" />

      <section v-else-if="passwordGate" class="state-card password-card">
        <h1 class="form-title">{{ formTitle }}</h1>
        <p v-if="form?.description" class="form-desc">{{ form.description }}</p>
        <div class="password-box">
          <p class="password-tip">该表单需要访问密码，请输入后继续填写。</p>
          <form @submit.prevent="submitPassword">
            <VanField
              v-model="password"
              class="password-input"
              type="password"
              label="访问密码"
              placeholder="请输入访问密码"
              autocomplete="current-password"
              :border="true"
            />
            <div v-if="passwordError" class="form-alert" role="alert">{{ passwordError }}</div>
            <VanButton
              type="primary"
              round
              block
              native-type="submit"
              :loading="verifying"
              loading-text="验证中…"
              class="public-btn"
            >
              验证并继续
            </VanButton>
          </form>
        </div>
      </section>

      <section v-else-if="locationGate" class="state-card location-gate-card" data-testid="location-gate">
        <div class="location-gate-icon">
          <VanIcon name="location-o" size="36" />
        </div>
        <h1 class="form-title">{{ formTitle }}</h1>
        <p class="location-gate-tip">该表单需要在指定位置范围内填写，请先完成位置验证。</p>
        <div class="location-gate-target">
          <div class="location-gate-name" data-testid="location-gate-place">
            {{ locationInfo?.centerName || locationInfo?.centerAddress || '指定区域' }}
          </div>
          <div v-if="locationInfo?.centerAddress && locationInfo?.centerName" class="location-gate-addr">
            {{ locationInfo.centerAddress }}
          </div>
          <div class="location-gate-meta" data-testid="location-gate-meta">
            请在中心点附近约 {{ locationInfo?.radiusMeters || '—' }} 米范围内；定位精度需优于
            ±{{ locationInfo?.maxAccuracyMeters || '—' }} 米。
          </div>
        </div>
        <div v-if="locationNotice" class="form-alert warning location-gate-notice" role="status" data-testid="location-gate-notice">
          {{ locationNotice }}
        </div>
        <div v-if="locationError" class="form-alert location-gate-error" role="alert" data-testid="location-gate-error">
          {{ locationError }}
        </div>
        <VanButton
          type="primary"
          round
          block
          :loading="locationVerifying"
          loading-text="定位验证中…"
          class="public-btn"
          data-testid="location-verify-btn"
          @click="verifyLocation"
        >
          获取当前位置并验证
        </VanButton>
        <div class="location-gate-hint" data-testid="location-gate-hint">
          仅使用浏览器标准 Geolocation 定位，需要 HTTPS（本机 localhost 开发除外）；
          在微信中打开时请在系统与微信设置中允许定位。拒绝授权、超时或定位失败时不会展示表单字段；
          已验证的填写者重新打开页面时如凭证过期也需重新验证。
        </div>
      </section>

      <template v-else-if="form">
        <div v-if="viewMode !== 'edit'" class="form-header">
          <h1 class="form-title">{{ formTitle }}</h1>
          <p v-if="form.description" class="form-desc">{{ form.description }}</p>
        </div>

        <div v-if="fillNotice && viewMode === 'form'" class="form-alert warning" role="status">
          {{ fillNotice }}
        </div>

        <section
          v-if="viewMode === 'form'"
          class="form-card"
          @focusin="onFormInteraction"
          @pointerdown="onFormInteraction"
        >
          <div v-if="formRules.length" class="form-renderer cob-form-fields">
            <component
              :is="FormRenderer"
              :key="formKey"
              v-model:api="formApi"
              :rule="formRules"
              :option="formOption"
            />
          </div>
          <div v-else class="empty-form">该表单暂未配置可填写字段。</div>
          <LocationPanel
            :fields="locationFields"
            @retry="retryLocation"
            @update-manual="({ state, key, value }) => onManualInput(state, key, value)"
            @toggle-manual="toggleManual"
            @clear-manual="clearManual"
            @focus-input="onLocationInputFocus"
          />
          <div v-if="submitError" class="form-alert" role="alert">{{ submitError }}</div>
          <VanButton
            type="primary"
            round
            block
            :loading="submitting"
            loading-text="提交中…"
            :disabled="submitting || (!formRules.length && !locationFields.length)"
            class="public-btn"
            @click="submitCreate"
          >
            {{ submitText }}
          </VanButton>
        </section>

        <section v-else-if="viewMode === 'edit'" class="form-card">
          <h1 class="form-title edit-title">修改填写</h1>
          <div class="edit-tip">修改后原提交记录会更新，修订次数将增加。</div>
          <div class="form-renderer cob-form-fields">
            <component
              :is="FormRenderer"
              :key="formKey"
              v-model:api="formApi"
              :rule="formRules"
              :option="formOption"
            />
          </div>
          <LocationPanel
            :fields="locationFields"
            @retry="retryLocation"
            @update-manual="({ state, key, value }) => onManualInput(state, key, value)"
            @toggle-manual="toggleManual"
            @clear-manual="clearManual"
            @focus-input="onLocationInputFocus"
          />
          <div v-if="submitError" class="form-alert" role="alert">{{ submitError }}</div>
          <VanButton
            type="primary"
            round
            block
            :loading="submitting"
            loading-text="保存中…"
            :disabled="submitting"
            class="public-btn"
            @click="submitEdit"
          >
            保存修改
          </VanButton>
          <VanButton
            round
            block
            plain
            :disabled="submitting"
            class="public-btn secondary-btn"
            @click="cancelEdit"
          >
            取消修改
          </VanButton>
        </section>

        <section v-else-if="viewMode === 'result' && submission" class="result-card">
          <div v-if="resultError" class="form-alert result-error" role="alert">{{ resultError }}</div>
          <div class="result-hero">
            <div class="result-icon">
              <VanIcon name="success" size="34" />
            </div>
            <h2>提交成功</h2>
            <p>{{ resultNotice || '以下是您的提交内容。' }}</p>
          </div>
          <div class="summary-list">
            <div v-for="item in summaryItems" :key="item.field" class="summary-row">
              <div class="summary-label">{{ item.label }}</div>
              <div class="summary-value">{{ item.display }}</div>
            </div>
          </div>
          <div class="result-meta">
            <div>提交时间：{{ formatUnixTime(submission.createdAt) }}</div>
            <div>更新时间：{{ formatUnixTime(submission.updatedAt) }}</div>
            <div>修订版本：第 {{ submission.revision }} 次修订</div>
          </div>
          <div v-if="editHint" class="edit-hint">{{ editHint }}</div>
          <div v-if="storageWarning" class="edit-hint">{{ storageWarning }}</div>
          <VanButton
            v-if="canEdit"
            type="primary"
            round
            block
            class="public-btn"
            @click="startEdit"
          >
            修改填写
          </VanButton>
        </section>
      </template>
    </div>
  </div>
</template>
