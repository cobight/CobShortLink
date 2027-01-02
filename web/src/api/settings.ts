import { api } from '@/api'
import type { AmapClientSettings, AppSettingsView } from '@/types'

// 全局集成配置更新请求：敏感字段留空表示保持原值，显式清除需传 clear* 标记。
export interface RuntimeSettingsUpdatePayload {
  amapJsApiKey?: string
  amapSecurityJsCode?: string
  clearAmapJsApiKey?: boolean
  clearAmapSecurityJsCode?: boolean
  s3Endpoint?: string
  s3Region?: string
  s3Bucket?: string
  s3AccessKeyId?: string
  s3SecretAccessKey?: string
  s3PathPrefix?: string
  s3PublicBaseUrl?: string
  clearS3AccessKeyId?: boolean
  clearS3SecretAccessKey?: boolean
}

export const settingsApi = {
  getRuntime() {
    return api.get<AppSettingsView>('/api/v1/settings/runtime')
  },
  updateRuntime(payload: RuntimeSettingsUpdatePayload) {
    return api.put<AppSettingsView>('/api/v1/settings/runtime', payload)
  },
  // getAmap 仅返回给拥有表单写/模板写/系统设置写权限的用户，明文不落日志。
  getAmap() {
    return api.get<AmapClientSettings>('/api/v1/settings/amap')
  },
}
