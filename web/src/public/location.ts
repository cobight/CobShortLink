import type { FormSchemaRule } from '@/types'

export type PublicLocationSource =
  | 'browser'
  | 'manual'
  | 'denied'
  | 'unavailable'
  | 'timeout'
  | 'unsupported'

export interface PublicLocationValue {
  lat?: number
  lng?: number
  accuracy?: number
  source: PublicLocationSource
  capturedAt?: number
}

export interface LocationRuleConfig {
  precision: number
  allowManual: boolean
}

export type PublicLocationResult = Record<string, PublicLocationValue>

export interface PublicLocationFieldState {
  rule: FormSchemaRule
  field: string
  config: LocationRuleConfig
  initialValue: PublicLocationValue | null
  browserResult: PublicLocationValue | null
  lastAttempt: PublicLocationValue | null
  status: 'idle' | 'loading' | 'done'
  manualOpen: boolean
  manualLat: string
  manualLng: string
  manualError: string
}

export const DEFAULT_LOCATION_PRECISION = 6
export const LOCATION_TIMEOUT_MS = 9000
export const LOCATION_MAXIMUM_AGE_MS = 60000

const LOCATION_SOURCES: PublicLocationSource[] = [
  'browser',
  'manual',
  'denied',
  'unavailable',
  'timeout',
  'unsupported',
]

const MAX_LOCATION_ACCURACY_METERS = 1000000
const COORDINATE_NUMBER_RE = /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)$/

function isPlainObject(value: any): value is Record<string, any> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function normalizePrecision(value: any): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || !Number.isInteger(value)) {
    return DEFAULT_LOCATION_PRECISION
  }
  if (value < 0 || value > 10) return DEFAULT_LOCATION_PRECISION
  return value
}

// locationRuleConfig 解析隐藏定位字段配置，默认保留 6 位小数并允许失败时手动填写。
export function locationRuleConfig(rule: FormSchemaRule | null | undefined): LocationRuleConfig {
  const props = rule && isPlainObject(rule.props) ? rule.props : {}
  return {
    precision: normalizePrecision(props.precision),
    allowManual: props.allowManual !== false,
  }
}

// roundLocationNumber 按指定位数四舍五入，与后端 Go math.Round 的远离零行为保持一致。
export function roundLocationNumber(value: number, precision: number): number {
  const digits = normalizePrecision(precision)
  const factor = 10 ** digits
  const rounded = (Math.sign(value) * Math.round(Math.abs(value) * factor)) / factor
  return Object.is(rounded, -0) ? 0 : rounded
}

function isValidLat(value: any): value is number {
  return typeof value === 'number' && Number.isFinite(value) && value >= -90 && value <= 90
}

function isValidLng(value: any): value is number {
  return typeof value === 'number' && Number.isFinite(value) && value >= -180 && value <= 180
}

function isValidSource(value: any): value is PublicLocationSource {
  return typeof value === 'string' && LOCATION_SOURCES.includes(value as PublicLocationSource)
}

// hasLocationCoordinates 判断定位对象是否包含合法经纬度。
export function hasLocationCoordinates(value: PublicLocationValue | null | undefined): boolean {
  return !!value && isValidLat(value.lat) && isValidLng(value.lng)
}

// normalizeLocationValue 按字段精度要求规范化后端允许的定位对象。
export function normalizeLocationValue(
  rule: FormSchemaRule | null | undefined,
  raw: any,
): PublicLocationValue | null {
  if (!isPlainObject(raw)) return null
  const precision = locationRuleConfig(rule).precision
  const source: PublicLocationSource = isValidSource(raw.source) ? raw.source : 'browser'
  const out: PublicLocationValue = { source }
  if (isValidLat(raw.lat) && isValidLng(raw.lng)) {
    out.lat = roundLocationNumber(raw.lat, precision)
    out.lng = roundLocationNumber(raw.lng, precision)
  }
  if (
    typeof raw.accuracy === 'number' &&
    Number.isFinite(raw.accuracy) &&
    raw.accuracy >= 0 &&
    raw.accuracy <= MAX_LOCATION_ACCURACY_METERS
  ) {
    out.accuracy = Math.round(raw.accuracy * 100) / 100
  }
  if (
    typeof raw.capturedAt === 'number' &&
    Number.isFinite(raw.capturedAt) &&
    raw.capturedAt >= 0
  ) {
    out.capturedAt = Math.trunc(raw.capturedAt)
  }
  return out
}

// validateManualCoordinates 校验手动填写的经纬度文本；两项均为空表示不手动填写。
export function validateManualCoordinates(
  rule: FormSchemaRule | null | undefined,
  latText: string,
  lngText: string,
): { value?: PublicLocationValue; error?: string } {
  const latRaw = String(latText ?? '').trim()
  const lngRaw = String(lngText ?? '').trim()
  if (!latRaw && !lngRaw) return {}
  if (!latRaw || !lngRaw) {
    return { error: '请同时填写纬度和经度，或清空手动输入' }
  }
  if (!COORDINATE_NUMBER_RE.test(latRaw) || !COORDINATE_NUMBER_RE.test(lngRaw)) {
    return { error: '纬度和经度必须为数字' }
  }
  const lat = Number(latRaw)
  const lng = Number(lngRaw)
  if (!Number.isFinite(lat) || lat < -90 || lat > 90) {
    return { error: '纬度需为 -90 到 90 之间的数字' }
  }
  if (!Number.isFinite(lng) || lng < -180 || lng > 180) {
    return { error: '经度需为 -180 到 180 之间的数字' }
  }
  const precision = locationRuleConfig(rule).precision
  return {
    value: {
      lat: roundLocationNumber(lat, precision),
      lng: roundLocationNumber(lng, precision),
      source: 'manual',
    },
  }
}

// isSecureGeolocationContext 判断当前页面是否处于浏览器定位可用的安全上下文。
export function isSecureGeolocationContext(): boolean {
  if (typeof window === 'undefined') return false
  if (typeof window.isSecureContext === 'boolean') return window.isSecureContext
  const protocol = window.location?.protocol || ''
  const hostname = window.location?.hostname || ''
  return (
    protocol === 'https:' ||
    hostname === 'localhost' ||
    hostname === '127.0.0.1' ||
    hostname === '::1' ||
    hostname === '[::1]'
  )
}

// isGeolocationSupported 判断浏览器及当前上下文是否支持定位 API。
export function isGeolocationSupported(): boolean {
  if (typeof navigator === 'undefined' || !navigator.geolocation) return false
  return isSecureGeolocationContext()
}

// requestBrowserLocation 请求一次浏览器 WGS84 定位；任何失败均以降级对象返回，绝不抛错或编造坐标。
export function requestBrowserLocation(): Promise<PublicLocationValue> {
  if (!isGeolocationSupported()) {
    return Promise.resolve({ source: 'unsupported' })
  }
  return new Promise((resolve) => {
    let settled = false
    const finish = (value: PublicLocationValue) => {
      if (settled) return
      settled = true
      resolve(value)
    }
    // 部分内嵌浏览器可能既不触发成功/失败回调也不抛错，兜底超时保证不阻塞提交。
    const guardTimer = window.setTimeout(() => finish({ source: 'timeout' }), LOCATION_TIMEOUT_MS + 1000)
    const done = (value: PublicLocationValue) => {
      window.clearTimeout(guardTimer)
      finish(value)
    }
    try {
      navigator.geolocation.getCurrentPosition(
        (position) => {
          const coords = position?.coords
          const lat = coords?.latitude
          const lng = coords?.longitude
          if (!isValidLat(lat) || !isValidLng(lng)) {
            done({ source: 'unavailable' })
            return
          }
          const value: PublicLocationValue = {
            lat,
            lng,
            source: 'browser',
            capturedAt: Math.floor(Date.now() / 1000),
          }
          const accuracy = coords?.accuracy
          if (
            typeof accuracy === 'number' &&
            Number.isFinite(accuracy) &&
            accuracy >= 0 &&
            accuracy <= MAX_LOCATION_ACCURACY_METERS
          ) {
            value.accuracy = Math.round(accuracy * 100) / 100
          }
          done(value)
        },
        (error) => {
          const code = typeof error?.code === 'number' ? error.code : 0
          if (code === 1) {
            done({ source: 'denied' })
          } else if (code === 3) {
            done({ source: 'timeout' })
          } else {
            done({ source: 'unavailable' })
          }
        },
        {
          enableHighAccuracy: false,
          timeout: LOCATION_TIMEOUT_MS,
          maximumAge: LOCATION_MAXIMUM_AGE_MS,
        },
      )
    } catch {
      done({ source: 'unavailable' })
    }
  })
}

export type GateLocationReason = 'insecure' | 'unsupported' | 'denied' | 'timeout' | 'unavailable'

export interface GateLocationResult {
  ok: boolean
  reason?: GateLocationReason
  latitude?: number
  longitude?: number
  accuracy?: number
  capturedAt?: number
}

// requestGateLocation 为位置范围门禁请求一次高精度浏览器定位：
// 明确区分非安全上下文、不支持、拒绝授权、超时与不可用，用于展示可重试提示。
export function requestGateLocation(): Promise<GateLocationResult> {
  if (!isSecureGeolocationContext()) {
    return Promise.resolve({ ok: false, reason: 'insecure' })
  }
  if (typeof navigator === 'undefined' || !navigator.geolocation) {
    return Promise.resolve({ ok: false, reason: 'unsupported' })
  }
  return new Promise((resolve) => {
    let settled = false
    const finish = (result: GateLocationResult) => {
      if (settled) return
      settled = true
      resolve(result)
    }
    const guardTimer = window.setTimeout(() => finish({ ok: false, reason: 'timeout' }), LOCATION_TIMEOUT_MS + 1500)
    const done = (result: GateLocationResult) => {
      window.clearTimeout(guardTimer)
      finish(result)
    }
    try {
      navigator.geolocation.getCurrentPosition(
        (position) => {
          const coords = position?.coords
          const lat = Number(coords?.latitude)
          const lng = Number(coords?.longitude)
          const accuracy = Number(coords?.accuracy)
          if (!Number.isFinite(lat) || !Number.isFinite(lng) || lat < -90 || lat > 90 || lng < -180 || lng > 180) {
            done({ ok: false, reason: 'unavailable' })
            return
          }
          if (!Number.isFinite(accuracy) || accuracy <= 0) {
            done({ ok: false, reason: 'unavailable' })
            return
          }
          done({
            ok: true,
            latitude: lat,
            longitude: lng,
            accuracy: Math.round(accuracy * 100) / 100,
            capturedAt: Math.floor(Date.now() / 1000),
          })
        },
        (error) => {
          const code = typeof error?.code === 'number' ? error.code : 0
          if (code === 1) done({ ok: false, reason: 'denied' })
          else if (code === 3) done({ ok: false, reason: 'timeout' })
          else done({ ok: false, reason: 'unavailable' })
        },
        { enableHighAccuracy: true, timeout: LOCATION_TIMEOUT_MS, maximumAge: 0 },
      )
    } catch {
      done({ ok: false, reason: 'unavailable' })
    }
  })
}

// collectPublicLocations 为提交扩展点：对一组隐藏定位规则请求一次浏览器定位并按各自精度规范化。
export async function collectPublicLocations(
  rules: FormSchemaRule[],
): Promise<PublicLocationResult> {
  const locationRules = (Array.isArray(rules) ? rules : []).filter(
    (rule) =>
      rule &&
      rule.type === 'hidden_location' &&
      typeof rule.field === 'string' &&
      rule.field !== '',
  )
  if (!locationRules.length) return {}
  const raw = await requestBrowserLocation()
  const out: PublicLocationResult = {}
  for (const rule of locationRules) {
    out[rule.field] = normalizeLocationValue(rule, raw) || { source: raw.source }
  }
  return out
}

// formatLocationValue 格式化定位字段用于结果汇总、公开页与后台展示。
export function formatLocationValue(value: any): string {
  if (!isPlainObject(value)) return '未采集'
  const source = isValidSource(value.source) ? value.source : ''
  const lat = isValidLat(value.lat) ? value.lat : undefined
  const lng = isValidLng(value.lng) ? value.lng : undefined
  if (lat !== undefined && lng !== undefined) {
    let text = `纬度 ${lat}, 经度 ${lng}`
    if (
      typeof value.accuracy === 'number' &&
      Number.isFinite(value.accuracy) &&
      value.accuracy >= 0
    ) {
      text += `（±${value.accuracy} 米）`
    }
    if (source === 'browser') text += ' · 浏览器定位'
    if (source === 'manual') text += ' · 手动填写'
    return text
  }
  switch (source) {
    case 'denied':
      return '用户拒绝定位（降级）'
    case 'unavailable':
      return '定位不可用（降级）'
    case 'timeout':
      return '定位超时（降级）'
    case 'unsupported':
      return '当前环境不支持定位（降级）'
    case 'manual':
      return '未提供经纬度（手动填写）'
    case 'browser':
      return '浏览器定位缺少坐标（降级）'
    default:
      return '未采集'
  }
}

// locationDegradedHint 返回定位降级时给用户的可操作提示。
export function locationDegradedHint(allowManual: boolean): string {
  if (allowManual) return '定位失败不阻塞提交，可直接提交或手动填写经纬度。'
  return '定位失败不阻塞提交，将记录降级状态。'
}

// effectiveLocationValue 计算字段当前将提交的定位值：手动输入优先，其次浏览器/原有定位，最后降级结果。
export function effectiveLocationValue(
  state: PublicLocationFieldState,
): PublicLocationValue | null {
  const manual = validateManualCoordinates(state.rule, state.manualLat, state.manualLng)
  if (manual.value) return manual.value
  if (manual.error) return null
  if (state.browserResult) return state.browserResult
  return state.initialValue
}

// isLocationFieldDegraded 判断当前定位值是否处于无坐标的降级状态。
export function isLocationFieldDegraded(state: PublicLocationFieldState): boolean {
  if (state.manualError) return true
  const effective = effectiveLocationValue(state)
  return !!effective && !hasLocationCoordinates(effective)
}

// locationActionLabel 返回重新采集按钮文案。
export function locationActionLabel(state: PublicLocationFieldState): string {
  if (state.status === 'loading') return '定位中…'
  return state.browserResult || state.initialValue || state.lastAttempt
    ? '重新获取定位'
    : '获取定位'
}

// locationFieldStatusText 生成定位面板的状态说明。
export function locationFieldStatusText(state: PublicLocationFieldState): string {
  if (state.status === 'loading') return '正在获取浏览器定位，请允许定位权限…'
  const manual = validateManualCoordinates(state.rule, state.manualLat, state.manualLng)
  if (manual.error) return `手动定位校验未通过：${manual.error}`
  if (manual.value) return `将使用手动填写的定位：${formatLocationValue(manual.value)}`
  const effective = effectiveLocationValue(state)
  if (!effective) return '尚未采集定位，填写表单或提交时会尝试获取浏览器定位（可选）。'
  if (state.initialValue && effective === state.initialValue && !state.browserResult) {
    const label = hasLocationCoordinates(effective) ? '当前定位' : '当前定位状态'
    let text = `${label}：${formatLocationValue(effective)}`
    if (!hasLocationCoordinates(effective)) {
      text += `。${locationDegradedHint(state.config.allowManual)}`
    }
    return text
  }
  const prefix = hasLocationCoordinates(effective) ? '定位结果' : '定位状态'
  let text = `${prefix}：${formatLocationValue(effective)}`
  if (!hasLocationCoordinates(effective)) {
    text += `。${locationDegradedHint(state.config.allowManual)}`
  }
  return text
}

// locationAttemptNote 在重新采集失败但保留原有效坐标时给出提示。
export function locationAttemptNote(state: PublicLocationFieldState): string {
  const attempt = state.lastAttempt
  if (!attempt) return ''
  if (attempt.source === 'browser' && hasLocationCoordinates(attempt)) return ''
  const effective = effectiveLocationValue(state)
  if (effective && hasLocationCoordinates(effective)) {
    return `重新采集未成功：${formatLocationValue(attempt)}，已保留原定位。`
  }
  return ''
}
