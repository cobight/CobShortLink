export class ApiError extends Error {
  status: number
  code: string

  constructor(status: number, message: string, code = '') {
    super(message)
    this.status = status
    this.code = code
  }
}

type Options = RequestInit & { query?: Record<string, unknown> }

// appBasePath 返回服务端注入的管理端一级路径，例如 /admin。
export function appBasePath(): string {
  const raw = typeof window === 'undefined' ? '' : window.__COB_SHORT_LINK_BASE_PATH__ || ''
  if (!raw || raw === '/') return ''
  return raw.replace(/\/+$/, '')
}

// appURL 为 API、媒体预览、二维码等资源补上管理端前缀。
export function appURL(path: string): string {
  const suffix = path.startsWith('/') ? path : `/${path}`
  return `${appBasePath()}${suffix}`
}

function withQuery(path: string, query?: Record<string, unknown>): string {
  if (!query) return path
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(query)) {
    if (v === undefined || v === null || v === '') continue
    params.set(k, String(v))
  }
  const qs = params.toString()
  return qs ? `${path}?${qs}` : path
}

export async function http<T = any>(path: string, options: Options = {}): Promise<T> {
  const { query, headers, ...rest } = options
  const isForm = rest.body instanceof FormData
  const finalHeaders: Record<string, string> = {
    'X-Requested-With': 'fetch',
    ...(isForm ? {} : { 'Content-Type': 'application/json' }),
    ...((headers as Record<string, string>) || {}),
  }
  const res = await fetch(withQuery(appURL(path), query), {
    credentials: 'same-origin',
    ...rest,
    headers: finalHeaders,
  })
  if (!res.ok) {
    let message = `请求失败（${res.status}）`
    let code = ''
    try {
      const body = await res.json()
      message = body.error || message
      code = body.code || ''
    } catch {
      // 响应不是 JSON 错误结构
    }
    if (res.status === 401 && !path.startsWith('/auth/login')) {
      window.dispatchEvent(new CustomEvent('cob-short-link:unauthorized'))
    }
    if (res.status === 403 && code === 'password_change_required') {
      window.dispatchEvent(new CustomEvent('cob-short-link:force-password'))
    }
    throw new ApiError(res.status, message, code)
  }
  if (res.status === 204) return undefined as T
  const ct = res.headers.get('content-type') || ''
  if (ct.includes('application/json')) {
    return (await res.json()) as T
  }
  return (await res.text()) as unknown as T
}

export const api = {
  get<T = any>(path: string, query?: Record<string, unknown>) {
    return http<T>(path, { method: 'GET', query })
  },
  post<T = any>(path: string, body?: unknown) {
    return http<T>(path, { method: 'POST', body: body === undefined ? undefined : JSON.stringify(body) })
  },
  put<T = any>(path: string, body?: unknown) {
    return http<T>(path, { method: 'PUT', body: JSON.stringify(body) })
  },
  patch<T = any>(path: string, body?: unknown) {
    return http<T>(path, { method: 'PATCH', body: JSON.stringify(body) })
  },
  delete<T = any>(path: string) {
    return http<T>(path, { method: 'DELETE' })
  },
  upload<T = any>(path: string, file: File, field = 'file') {
    const fd = new FormData()
    fd.append(field, file)
    return http<T>(path, { method: 'POST', body: fd })
  },
}

export async function download(path: string, query?: Record<string, unknown>) {
  const res = await fetch(withQuery(appURL(path), query), {
    credentials: 'same-origin',
    headers: { 'X-Requested-With': 'fetch' },
  })
  if (!res.ok) throw new ApiError(res.status, '下载失败')
  const blob = await res.blob()
  const disposition = res.headers.get('content-disposition') || ''
  const match = /filename="([^"]+)"/.exec(disposition)
  const name = match ? match[1] : 'download'
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  URL.revokeObjectURL(url)
}

export function qsFromRoute(r: { query: Record<string, any> }): Record<string, unknown> {
  return { ...r.query }
}
