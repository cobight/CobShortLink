import type {
  PublicFormPayload,
  PublicFormSubmission,
  PublicSubmissionCreated,
} from '@/types'

// PublicFormApiError 是公开表单接口的独立错误类型，不触发管理端登录跳转。
export class PublicFormApiError extends Error {
  status: number
  code: string

  constructor(status: number, message: string, code = '') {
    super(message)
    this.status = status
    this.code = code
  }
}

function publicBasePath(): string {
  const raw = typeof window === 'undefined' ? '' : window.__COB_SHORT_LINK_BASE_PATH__ || ''
  if (!raw || raw === '/') return ''
  return raw.replace(/\/+$/, '')
}

function publicFormURL(publicId: string, suffix = ''): string {
  return `${publicBasePath()}/api/v1/public/forms/${encodeURIComponent(publicId)}${suffix}`
}

interface PublicRequestOptions {
  method?: string
  body?: unknown
  token?: string
}

async function publicRequest<T>(url: string, options: PublicRequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = {
    Accept: 'application/json',
    'X-Requested-With': 'fetch',
  }
  if (options.body !== undefined) headers['Content-Type'] = 'application/json'
  if (options.token) headers['X-Edit-Token'] = options.token
  let res: Response
  try {
    res = await fetch(url, {
      method: options.method || 'GET',
      credentials: 'same-origin',
      cache: 'no-store',
      headers,
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
    })
  } catch {
    throw new PublicFormApiError(0, '网络异常，请检查网络后重试')
  }
  if (!res.ok) {
    let message = `请求失败（${res.status}）`
    let code = ''
    try {
      const data = await res.json()
      if (typeof data?.error === 'string' && data.error) message = data.error
      if (typeof data?.code === 'string') code = data.code
    } catch {
      // 响应不是 JSON 错误结构时保留通用提示。
    }
    throw new PublicFormApiError(res.status, message, code)
  }
  if (res.status === 204) return undefined as T
  const contentType = res.headers.get('content-type') || ''
  if (contentType.includes('application/json')) {
    return (await res.json()) as T
  }
  return (await res.text()) as unknown as T
}

export function getPublicForm(publicId: string) {
  return publicRequest<PublicFormPayload>(publicFormURL(publicId))
}

export function verifyPublicFormPassword(publicId: string, password: string) {
  return publicRequest<{ ok: boolean }>(publicFormURL(publicId, '/verify-password'), {
    method: 'POST',
    body: { password },
  })
}

export function createPublicSubmission(publicId: string, data: Record<string, any>) {
  return publicRequest<PublicSubmissionCreated>(publicFormURL(publicId, '/submissions'), {
    method: 'POST',
    body: { data },
  })
}

export function getPublicSubmission(publicId: string, submissionId: number, editToken: string) {
  return publicRequest<{ submission: PublicFormSubmission }>(
    publicFormURL(publicId, `/submissions/${submissionId}`),
    { token: editToken },
  )
}

export function updatePublicSubmission(
  publicId: string,
  submissionId: number,
  editToken: string,
  data: Record<string, any>,
) {
  return publicRequest<{ submission: PublicFormSubmission }>(
    publicFormURL(publicId, `/submissions/${submissionId}`),
    { method: 'PATCH', token: editToken, body: { data } },
  )
}
