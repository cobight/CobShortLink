import { CryptoLayerError, encryptedFetch, isEncryptedApiRoute } from '@/utils/apiCrypto'

export class ApiError extends Error {
  status: number
  code: string
  // data 保存服务端返回的完整错误 JSON（如模板冲突时的 current 对象）。
  data?: Record<string, any>

  constructor(status: number, message: string, code = '', data?: Record<string, any>) {
    super(message)
    this.status = status
    this.code = code
    this.data = data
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

// encryptedHttp 通过应用层加密层调用敏感 settings 接口并复用统一错误处理。
async function encryptedHttp<T = any>(path: string, options: Options = {}): Promise<T> {
  const { query, headers, body, method = 'GET', ...rest } = options
  const finalHeaders: Record<string, string> = {
    'X-Requested-With': 'fetch',
    'Content-Type': 'application/json',
    ...((headers as Record<string, string>) || {}),
  }
  let plaintext: string | null = null
  if (body !== undefined && body !== null) {
    plaintext = typeof body === 'string' ? body : JSON.stringify(body)
  }
  try {
    const result = await encryptedFetch({
      path,
      url: withQuery(appURL(path), query),
      method: String(method).toUpperCase(),
      body: plaintext,
      headers: finalHeaders,
      signal: rest.signal,
    })
    if (!result.ok) {
      let message = `请求失败（${result.status}）`
      let code = ''
      let data: Record<string, any> | undefined
      if (result.body && typeof result.body === 'object') {
        const bodyObj = result.body as Record<string, any>
        if (typeof bodyObj.error === 'string' && bodyObj.error) message = bodyObj.error
        if (typeof bodyObj.code === 'string') code = bodyObj.code
        data = bodyObj
      }
      if (result.status === 401 && !path.startsWith('/auth/login')) {
        window.dispatchEvent(new CustomEvent('cob-short-link:unauthorized'))
      }
      if (result.status === 403 && code === 'password_change_required') {
        window.dispatchEvent(new CustomEvent('cob-short-link:force-password'))
      }
      throw new ApiError(result.status, message, code, data)
    }
    if (result.status === 204) return undefined as T
    return result.body as T
  } catch (e) {
    if (e instanceof ApiError) throw e
    if (e instanceof CryptoLayerError) throw new ApiError(e.status, e.message, e.code)
    throw e
  }
}

export async function http<T = any>(path: string, options: Options = {}): Promise<T> {
  const { query, headers, ...rest } = options
  if (isEncryptedApiRoute(String(rest.method || 'GET'), path)) {
    return encryptedHttp<T>(path, options)
  }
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
    let data: Record<string, any> | undefined
    try {
      const body = await res.json()
      message = body.error || message
      code = body.code || ''
      if (body && typeof body === 'object') data = body as Record<string, any>
    } catch {
      // 响应不是 JSON 错误结构
    }
    if (res.status === 401 && !path.startsWith('/auth/login')) {
      window.dispatchEvent(new CustomEvent('cob-short-link:unauthorized'))
    }
    if (res.status === 403 && code === 'password_change_required') {
      window.dispatchEvent(new CustomEvent('cob-short-link:force-password'))
    }
    throw new ApiError(res.status, message, code, data)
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
  delete<T = any>(path: string, query?: Record<string, unknown>) {
    return http<T>(path, { method: 'DELETE', query })
  },
  upload<T = any>(path: string, file: File, field = 'file') {
    const fd = new FormData()
    fd.append(field, file)
    return http<T>(path, { method: 'POST', body: fd })
  },
}

// parseDownloadFilename 优先解析 RFC 5987 的 filename*（UTF-8 编码）并回退 ASCII filename。
function parseDownloadFilename(disposition: string): string {
  const star = /filename\*\s*=\s*UTF-8''([^;]+)/i.exec(disposition)
  if (star && star[1]) {
    const raw = star[1].trim().replace(/^"|"$/g, '')
    try {
      return decodeURIComponent(raw)
    } catch {
      // 编码异常时继续尝试普通 filename
    }
  }
  const normal = /filename="([^"]+)"/i.exec(disposition)
  if (normal && normal[1]) return normal[1]
  return 'download'
}

export async function download(path: string, query?: Record<string, unknown>) {
  const res = await fetch(withQuery(appURL(path), query), {
    credentials: 'same-origin',
    headers: { 'X-Requested-With': 'fetch' },
  })
  if (!res.ok) {
    let message = `下载失败（${res.status}）`
    let code = ''
    try {
      const body = await res.json()
      message = body.error || message
      code = body.code || ''
    } catch {
      // 响应不是 JSON 错误结构
    }
    if (res.status === 401) {
      window.dispatchEvent(new CustomEvent('cob-short-link:unauthorized'))
    }
    throw new ApiError(res.status, message, code)
  }
  const blob = await res.blob()
  const disposition = res.headers.get('content-disposition') || ''
  const name = parseDownloadFilename(disposition)
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function qsFromRoute(r: { query: Record<string, any> }): Record<string, unknown> {
  return { ...r.query }
}
