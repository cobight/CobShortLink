export interface ClientRestrictionState {
  enabled: boolean
  allowed: string[]
}

export interface ClientRestrictionOption {
  value: 'weixin' | 'douyin'
  label: string
}

export interface ClientRestrictedState {
  allowedClients: string[]
  allowedLabels: string[]
  message: string
  theme: string
}

export const CLIENT_RESTRICTION_OPTIONS: ClientRestrictionOption[] = [
  { value: 'weixin', label: '微信（weixin）' },
  { value: 'douyin', label: '抖音（douyin）' },
]

function isPlainObject(value: unknown): value is Record<string, any> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isClientRestrictionOption(value: unknown): value is ClientRestrictionOption['value'] {
  return value === 'weixin' || value === 'douyin'
}

// clientDisplayName 返回客户端标识对应的中文展示名。
export function clientDisplayName(client: string): string {
  if (client === 'weixin') return '微信'
  if (client === 'douyin') return '抖音'
  return client
}

// emptyClientRestrictionState 返回默认的未启用客户端限制编辑状态。
export function emptyClientRestrictionState(): ClientRestrictionState {
  return { enabled: false, allowed: [] }
}

// normalizeClientRestrictionState 将表单 settings.clientRestriction 转换为管理端编辑状态，
// 忽略非法或重复的客户端标识，缺省/旧表单按不限制处理。
export function normalizeClientRestrictionState(raw: unknown): ClientRestrictionState {
  if (!isPlainObject(raw)) {
    return emptyClientRestrictionState()
  }
  const allowed: string[] = []
  if (Array.isArray(raw.allowed)) {
    for (const item of raw.allowed) {
      if (isClientRestrictionOption(item) && !allowed.includes(item)) {
        allowed.push(item)
      }
    }
  }
  return { enabled: raw.enabled === true, allowed }
}

// buildClientRestrictionSetting 生成写回 settings.clientRestriction 的规范结构；
// 关闭开关或启用但未勾选任何客户端时按不限制保存。
export function buildClientRestrictionSetting(state: ClientRestrictionState): {
  enabled: boolean
  allowed: string[]
} {
  const allowed: string[] = []
  if (state.enabled) {
    for (const item of state.allowed) {
      if (isClientRestrictionOption(item) && !allowed.includes(item)) {
        allowed.push(item)
      }
    }
  }
  return { enabled: Boolean(state.enabled && allowed.length > 0), allowed }
}

// clientRestrictedTitle 按允许客户端标签生成受限提示标题。
export function clientRestrictedTitle(labels: string[]): string {
  if (!labels.length) return '请在允许的客户端中打开'
  return `请在${labels.join('或')}中打开`
}

// parseClientRestrictedError 解析服务端 403 client_restricted 响应数据；
// 非客户端限制错误返回 null。
export function parseClientRestrictedError(
  status: number,
  code: string,
  fallbackMessage: string,
  payload: unknown,
): ClientRestrictedState | null {
  if (status !== 403 || code !== 'client_restricted') return null
  const outer = isPlainObject(payload) ? payload : {}
  const details = isPlainObject(outer.data) ? outer.data : outer
  const rawAllowed = Array.isArray(details.allowedClients)
    ? details.allowedClients
    : Array.isArray(outer.allowedClients)
      ? outer.allowedClients
      : []
  const allowedClients = rawAllowed.filter(
    (item): item is string => typeof item === 'string' && item.trim() !== '',
  )
  const rawLabels = Array.isArray(details.allowedLabels) ? details.allowedLabels : []
  const providedLabels = rawLabels.filter(
    (item): item is string => typeof item === 'string' && item.trim() !== '',
  )
  const allowedLabels = providedLabels.length
    ? providedLabels
    : allowedClients.map(clientDisplayName)
  const message =
    (typeof outer.error === 'string' && outer.error.trim()) ||
    fallbackMessage ||
    '当前浏览器不在允许的客户端范围内，请更换允许的客户端打开该表单'
  const theme = typeof details.theme === 'string' ? details.theme : ''
  return { allowedClients, allowedLabels, message, theme }
}
