import type { FormSchemaRule } from '@/types'

export type PublicLocationSource = 'browser' | 'manual' | 'denied' | 'unavailable'

export interface PublicLocationValue {
  lat?: number
  lng?: number
  accuracy?: number
  source: PublicLocationSource
  capturedAt?: number
}

export type PublicLocationResult = Record<string, PublicLocationValue>

// collectPublicLocations 是隐藏定位字段的采集扩展点。
// P3 只保留页面结构、提交数据与结果汇总通道，不主动弹定位授权；
// P5 将在此实现浏览器定位、拒绝/不可用降级和 capturedAt 采集。
export async function collectPublicLocations(
  _rules: FormSchemaRule[],
): Promise<PublicLocationResult> {
  return {}
}

// formatLocationValue 格式化定位字段用于提交结果摘要展示。
export function formatLocationValue(value: any): string {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    return '未采集（定位能力将在后续版本提供）'
  }
  const source = typeof value.source === 'string' ? value.source : ''
  const lat = typeof value.lat === 'number' && Number.isFinite(value.lat) ? value.lat : undefined
  const lng = typeof value.lng === 'number' && Number.isFinite(value.lng) ? value.lng : undefined
  if (lat !== undefined && lng !== undefined) {
    let text = `纬度 ${lat}，经度 ${lng}`
    if (typeof value.accuracy === 'number' && Number.isFinite(value.accuracy)) {
      text += `（精度约 ${value.accuracy} 米）`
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
    case 'manual':
      return '未提供经纬度（手动填写）'
    case 'browser':
      return '浏览器定位缺少坐标'
    default:
      return '未采集（定位能力将在后续版本提供）'
  }
}
