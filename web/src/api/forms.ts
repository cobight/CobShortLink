import { api } from '@/api'
import type {
  FormItem,
  FormNotificationConfigView,
  FormNotificationDelivery,
  FormNotificationTestResult,
  FormSchema,
  FormSubmission,
  FormSubmissionLog,
  FormTemplate,
  FormTemplateVersion,
  FormTemplateVersionSummary,
  Paged,
} from '@/types'

export interface FormTemplateQuery {
  keyword?: string
  status?: string
  page?: number
  pageSize?: number
}

export interface FormTemplatePayload {
  name?: string
  description?: string
  schema?: FormSchema
  status?: number
  changeNote?: string
  // baseVersion 是模板乐观锁版本号，更新/恢复/删除时必填；创建时无需提供。
  baseVersion?: number
}

export interface FormTemplateUpdatePayload extends FormTemplatePayload {
  baseVersion: number
}

export interface FormTemplateUpdateResult {
  template: FormTemplate
  changed?: boolean
}

export interface FormTemplateVersionDetailResult {
  version: FormTemplateVersion
}

export interface FormTemplateVersionListResult {
  items: FormTemplateVersionSummary[]
  total: number
  currentVersion: number
}

export interface FormQuery {
  keyword?: string
  status?: string
  templateId?: number
  page?: number
  pageSize?: number
}

export interface FormCreatePayload {
  templateId?: number
  name?: string
  description?: string
  schema?: FormSchema
  password?: string
  allowEdit?: boolean
  status?: number
  domainId?: number
  linkId?: number
  createShortLink?: boolean
}

export interface FormUpdatePayload {
  name?: string
  description?: string
  schema?: FormSchema
  status?: number
  allowEdit?: boolean
  domainId?: number
  linkId?: number
}

export type SubmissionStatusFilter = 'active' | 'deleted' | 'all'

export interface FormSubmissionQuery {
  keyword?: string
  status?: SubmissionStatusFilter
  from?: number
  to?: number
  page?: number
  pageSize?: number
}

export interface ManualSubmissionPayload {
  data: Record<string, any>
  notify?: boolean
}

export interface SubmissionLogListResult {
  items: FormSubmissionLog[]
  total: number
  order?: string
}

export interface FormNotificationUpdatePayload {
  enabled: boolean
  webhookUrl?: string
  secret?: string
  clearWebhook?: boolean
  clearSecret?: boolean
  maskSensitive?: boolean
  hideLocation?: boolean
}

// 管理端表单接口封装，路径与 internal/httpapi/router.go 中的声明保持一致。
export const formApi = {
  listTemplates(query: FormTemplateQuery = {}) {
    return api.get<Paged<FormTemplate>>('/api/v1/form-templates', query as Record<string, unknown>)
  },
  createTemplate(payload: FormTemplatePayload) {
    return api.post<{ template: FormTemplate }>('/api/v1/form-templates', payload)
  },
  getTemplate(id: number) {
    return api.get<{ template: FormTemplate }>(`/api/v1/form-templates/${id}`)
  },
  updateTemplate(id: number, payload: FormTemplateUpdatePayload) {
    return api.patch<FormTemplateUpdateResult>(`/api/v1/form-templates/${id}`, payload)
  },
  deleteTemplate(id: number, baseVersion: number) {
    return api.delete<{ ok: boolean }>(`/api/v1/form-templates/${id}`, { baseVersion })
  },
  listTemplateVersions(id: number) {
    return api.get<FormTemplateVersionListResult>(`/api/v1/form-templates/${id}/versions`)
  },
  getTemplateVersion(id: number, version: number) {
    return api.get<FormTemplateVersionDetailResult>(
      `/api/v1/form-templates/${id}/versions/${version}`,
    )
  },
  restoreTemplateVersion(id: number, version: number, baseVersion: number, note = '') {
    return api.post<{ template: FormTemplate }>(
      `/api/v1/form-templates/${id}/versions/${version}/restore`,
      { baseVersion, ...(note ? { note } : {}) },
    )
  },
  listForms(query: FormQuery = {}) {
    return api.get<Paged<FormItem>>('/api/v1/forms', query as Record<string, unknown>)
  },
  createForm(payload: FormCreatePayload) {
    return api.post<{ form: FormItem }>('/api/v1/forms', payload)
  },
  getForm(id: number) {
    return api.get<{ form: FormItem }>(`/api/v1/forms/${id}`)
  },
  updateForm(id: number, payload: FormUpdatePayload) {
    return api.patch<{ form: FormItem }>(`/api/v1/forms/${id}`, payload)
  },
  deleteForm(id: number) {
    return api.delete<{ ok: boolean }>(`/api/v1/forms/${id}`)
  },
  setFormPassword(id: number, password: string) {
    return api.put<{ form: FormItem }>(`/api/v1/forms/${id}/password`, { password })
  },
  clearFormPassword(id: number) {
    return api.delete<{ form: FormItem }>(`/api/v1/forms/${id}/password`)
  },
  // qrcodeUrl 返回表单二维码图片地址，size 会被后端限制在 128-1024。
  qrcodeUrl(id: number, size = 512) {
    return `/api/v1/forms/${id}/qrcode?size=${size}`
  },
  listSubmissions(formId: number, query: FormSubmissionQuery = {}) {
    return api.get<Paged<FormSubmission>>(
      `/api/v1/forms/${formId}/submissions`,
      query as Record<string, unknown>,
    )
  },
  createManualSubmission(formId: number, payload: ManualSubmissionPayload) {
    return api.post<{ submission: FormSubmission }>(
      `/api/v1/forms/${formId}/submissions`,
      payload,
    )
  },
  getSubmission(formId: number, submissionId: number) {
    return api.get<{ submission: FormSubmission; notification?: FormNotificationDelivery | null }>(
      `/api/v1/forms/${formId}/submissions/${submissionId}`,
    )
  },
  deleteSubmission(formId: number, submissionId: number) {
    return api.delete<{ ok: boolean }>(`/api/v1/forms/${formId}/submissions/${submissionId}`)
  },
  restoreSubmission(formId: number, submissionId: number) {
    return api.post<{ submission: FormSubmission }>(
      `/api/v1/forms/${formId}/submissions/${submissionId}/restore`,
    )
  },
  listSubmissionLogs(formId: number, submissionId: number) {
    return api.get<SubmissionLogListResult>(
      `/api/v1/forms/${formId}/submissions/${submissionId}/logs`,
    )
  },
  getFormNotification(formId: number) {
    return api.get<{ notification: FormNotificationConfigView }>(
      `/api/v1/forms/${formId}/notification`,
    )
  },
  updateFormNotification(formId: number, payload: FormNotificationUpdatePayload) {
    return api.put<{ notification: FormNotificationConfigView }>(
      `/api/v1/forms/${formId}/notification`,
      payload,
    )
  },
  testFormNotification(formId: number) {
    return api.post<FormNotificationTestResult>(`/api/v1/forms/${formId}/notification/test`)
  },
  retrySubmissionNotification(formId: number, submissionId: number) {
    return api.post<{ notification: FormNotificationDelivery }>(
      `/api/v1/forms/${formId}/submissions/${submissionId}/notification/retry`,
    )
  },
  // exportSubmissionsPath 返回带 Cookie 下载的 XLSX 导出地址，实际请求由 download helper 发起。
  exportSubmissionsPath(formId: number, status: SubmissionStatusFilter = 'active') {
    const params = new URLSearchParams()
    if (status) params.set('status', status)
    const query = params.toString()
    return `/api/v1/forms/${formId}/submissions/export.xlsx${query ? `?${query}` : ''}`
  },
}
