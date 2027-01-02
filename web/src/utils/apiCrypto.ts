// 管理端敏感 settings 接口的应用层透明加密层。
// 协议：临时 P-256 ECDH + HKDF-SHA256 按方向派生请求/响应 AES-256-GCM 密钥。
// 仅对 /api/v1/settings/runtime（GET/PUT）与 /api/v1/settings/amap（GET）生效。

const API_CRYPTO_VERSION = 1
const HKDF_SALT = 'cob-short-link:api:v1:salt'
const HKDF_INFO_REQUEST = 'cob-short-link:api:v1:req'
const HKDF_INFO_RESPONSE = 'cob-short-link:api:v1:resp'
const KEY_ID_HEADER = 'X-Crypto-Key-Id'
const CLIENT_PUB_HEADER = 'X-Crypto-Client-Pub'
const ENCRYPTED_HEADER = 'X-Content-Encrypted'
const ENCRYPTED_HEADER_VALUE = 'v1'
const PARAMS_PATH = '/api/v1/crypto/params'

// 只有以下路由与方法启用应用层加密，其它接口保持原有明文 JSON 行为。
const ENCRYPTED_ROUTES: Record<string, string[]> = {
  '/api/v1/settings/runtime': ['GET', 'PUT'],
  '/api/v1/settings/amap': ['GET'],
}

// CryptoLayerError 表示加密层自身错误（WebCrypto 不可用、参数获取失败、解密失败等）。
export class CryptoLayerError extends Error {
  status: number
  code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'CryptoLayerError'
    this.status = status
    this.code = code
  }
}

export interface CryptoParams {
  version: number
  keyId: string
  algorithm: string
  publicKey: string
}

export interface EncryptedApiResponse {
  status: number
  ok: boolean
  headers: Headers
  body: any
  text: string
}

export interface EncryptedFetchOptions {
  path: string
  url: string
  method: string
  body?: string | null
  headers?: Record<string, string>
  signal?: AbortSignal
}

// isEncryptedApiRoute 判断请求是否属于必须应用层加密的 settings 路由。
export function isEncryptedApiRoute(method: string, path: string): boolean {
  const cleanPath = path.split('?')[0]
  const methods = ENCRYPTED_ROUTES[cleanPath]
  return !!methods && methods.includes(method.toUpperCase())
}

// appCryptoURL 为公开加密参数请求补上管理端路径前缀（与 api/index.ts 的 appURL 规则一致）。
function appCryptoURL(path: string): string {
  const raw = typeof window === 'undefined' ? '' : window.__COB_SHORT_LINK_BASE_PATH__ || ''
  const base = !raw || raw === '/' ? '' : raw.replace(/\/+$/, '')
  return `${base}${path.startsWith('/') ? path : `/${path}`}`
}

// getSubtle 返回可用的 WebCrypto SubtleCrypto，不可用时给出明确 HTTPS/现代浏览器提示。
function getSubtle(): SubtleCrypto {
  const cryptoObj = typeof globalThis !== 'undefined' ? globalThis.crypto : undefined
  if (!cryptoObj || !cryptoObj.subtle) {
    throw new CryptoLayerError(
      0,
      'crypto_unavailable',
      '当前环境不支持 WebCrypto，无法加密敏感设置请求；请使用现代浏览器并通过 HTTPS 访问（localhost 开发环境除外）',
    )
  }
  return cryptoObj.subtle
}

// getCrypto 返回提供安全随机数的全局 crypto 对象。
function getCrypto(): Crypto {
  const cryptoObj = typeof globalThis !== 'undefined' ? globalThis.crypto : undefined
  if (!cryptoObj) {
    throw new CryptoLayerError(
      0,
      'crypto_unavailable',
      '当前环境不支持 WebCrypto，请使用现代浏览器并通过 HTTPS 访问（localhost 开发环境除外）',
    )
  }
  return cryptoObj
}

// randomBytes 生成指定长度的安全随机字节。
function randomBytes(length: number): Uint8Array<ArrayBuffer> {
  const bytes = new Uint8Array(length)
  getCrypto().getRandomValues(bytes)
  return bytes
}

// b64urlEncode 将字节编码为无填充 base64url。
function b64urlEncode(bytes: Uint8Array): string {
  let binary = ''
  const chunkSize = 0x8000
  for (let i = 0; i < bytes.length; i += chunkSize) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunkSize))
  }
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '')
}

// b64urlDecode 将无填充 base64url 解码为字节。
function b64urlDecode(input: string): Uint8Array<ArrayBuffer> {
  const normalized = input.replace(/-/g, '+').replace(/_/g, '/')
  const padded = normalized + '='.repeat((4 - (normalized.length % 4)) % 4)
  let binary: string
  try {
    binary = atob(padded)
  } catch {
    throw new CryptoLayerError(0, 'crypto_invalid_response', '服务端返回的密文编码无效')
  }
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return bytes
}

// requestAAD 构造 PUT 请求 AES-GCM 附加认证数据，必须与服务端逐字节一致。
function requestAAD(method: string, path: string, keyId: string, requestId: string, ts: number): string {
  return [method, path, keyId, requestId, String(ts)].join('\n')
}

// responseAAD 构造响应 AES-GCM 附加认证数据，GET 的 requestId 为空字符串。
function responseAAD(method: string, path: string, keyId: string, status: number, requestId: string): string {
  return [method, path, keyId, String(status), requestId].join('\n')
}

let cachedParams: CryptoParams | null = null
let inflightParams: Promise<CryptoParams> | null = null

// clearCryptoParamsCache 清空缓存的加密参数，用于服务重启/密钥轮换后的重新协商。
export function clearCryptoParamsCache(): void {
  cachedParams = null
  inflightParams = null
}

// getCryptoParams 获取并缓存公开加密参数；force 为 true 时强制重新请求。
export async function getCryptoParams(force = false): Promise<CryptoParams> {
  if (!force && cachedParams) return cachedParams
  if (!force && inflightParams) return inflightParams
  const task = (async (): Promise<CryptoParams> => {
    let res: Response
    try {
      res = await fetch(appCryptoURL(PARAMS_PATH), {
        method: 'GET',
        credentials: 'same-origin',
        headers: { 'X-Requested-With': 'fetch' },
      })
    } catch {
      throw new CryptoLayerError(0, 'network_error', '无法获取加密参数，请检查网络连接后重试')
    }
    if (!res.ok) {
      throw new CryptoLayerError(res.status, 'crypto_params_failed', `获取加密参数失败（${res.status}）`)
    }
    let data: any
    try {
      data = await res.json()
    } catch {
      throw new CryptoLayerError(res.status, 'crypto_params_failed', '加密参数响应不是合法 JSON')
    }
    if (
      !data ||
      data.version !== API_CRYPTO_VERSION ||
      data.algorithm !== 'P-256' ||
      typeof data.keyId !== 'string' ||
      !data.keyId ||
      typeof data.publicKey !== 'string'
    ) {
      throw new CryptoLayerError(res.status, 'crypto_params_failed', '服务端加密参数格式不受支持')
    }
    const pub = b64urlDecode(data.publicKey)
    if (pub.length !== 65 || pub[0] !== 0x04) {
      throw new CryptoLayerError(res.status, 'crypto_params_failed', '服务端公钥格式无效')
    }
    const params: CryptoParams = {
      version: data.version,
      keyId: data.keyId,
      algorithm: data.algorithm,
      publicKey: data.publicKey,
    }
    cachedParams = params
    return params
  })()
  inflightParams = task
  try {
    return await task
  } finally {
    if (inflightParams === task) inflightParams = null
  }
}

interface SessionKeys {
  requestKey: CryptoKey
  responseKey: CryptoKey
  clientPub: string
}

// deriveSessionKeys 每次加密请求生成临时客户端 P-256 密钥并派生请求/响应两把 AES-256-GCM 密钥。
async function deriveSessionKeys(params: CryptoParams): Promise<SessionKeys> {
  const subtle = getSubtle()
  const encoder = new TextEncoder()
  const serverPubRaw = b64urlDecode(params.publicKey)
  const serverPublicKey = await subtle.importKey(
    'raw',
    serverPubRaw,
    { name: 'ECDH', namedCurve: 'P-256' },
    false,
    [],
  )
  const keyPair = (await subtle.generateKey(
    { name: 'ECDH', namedCurve: 'P-256' },
    true,
    ['deriveBits'],
  )) as CryptoKeyPair
  const clientPubRaw = new Uint8Array(await subtle.exportKey('raw', keyPair.publicKey))
  const sharedBits = await subtle.deriveBits(
    { name: 'ECDH', public: serverPublicKey },
    keyPair.privateKey,
    256,
  )
  const hkdfKey = await subtle.importKey('raw', new Uint8Array(sharedBits), 'HKDF', false, ['deriveKey'])
  const salt = encoder.encode(HKDF_SALT)
  const requestKey = await subtle.deriveKey(
    {
      name: 'HKDF',
      hash: 'SHA-256',
      salt,
      info: encoder.encode(HKDF_INFO_REQUEST),
    },
    hkdfKey,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt'],
  )
  const responseKey = await subtle.deriveKey(
    {
      name: 'HKDF',
      hash: 'SHA-256',
      salt,
      info: encoder.encode(HKDF_INFO_RESPONSE),
    },
    hkdfKey,
    { name: 'AES-GCM', length: 256 },
    false,
    ['decrypt'],
  )
  return { requestKey, responseKey, clientPub: b64urlEncode(clientPubRaw) }
}

// decryptEnvelope 使用响应密钥校验并解密服务端 JSON 信封。
async function decryptEnvelope(
  session: SessionKeys,
  method: string,
  path: string,
  keyId: string,
  status: number,
  requestId: string,
  envelopeText: string,
): Promise<string> {
  const subtle = getSubtle()
  const encoder = new TextEncoder()
  let envelope: any
  try {
    envelope = JSON.parse(envelopeText)
  } catch {
    throw new CryptoLayerError(status, 'crypto_invalid_response', '服务端加密响应不是合法 JSON')
  }
  if (
    !envelope ||
    envelope.v !== API_CRYPTO_VERSION ||
    typeof envelope.nonce !== 'string' ||
    typeof envelope.data !== 'string'
  ) {
    throw new CryptoLayerError(status, 'crypto_invalid_response', '服务端加密响应信封不完整')
  }
  try {
    const nonce = b64urlDecode(envelope.nonce)
    const data = b64urlDecode(envelope.data)
    if (nonce.length !== 12) {
      throw new Error('nonce length')
    }
    const aad = responseAAD(method, path, keyId, status, requestId)
    const plain = await subtle.decrypt(
      { name: 'AES-GCM', iv: nonce, additionalData: encoder.encode(aad) },
      session.responseKey,
      data,
    )
    return new TextDecoder().decode(plain)
  } catch (err) {
    if (err instanceof CryptoLayerError) throw err
    throw new CryptoLayerError(status, 'crypto_decrypt_failed', '响应解密失败，请刷新页面后重试')
  }
}

// encryptedFetch 执行一次（必要时重新协商后重试一次）加密请求并自动解密响应。
export async function encryptedFetch(options: EncryptedFetchOptions): Promise<EncryptedApiResponse> {
  const method = options.method.toUpperCase()
  const aadPath = options.path.split('?')[0]
  let retried = false
  // 循环最多执行两次：首次请求；遇到 crypto_key_mismatch 清缓存后重试一次。
  for (;;) {
    const params = await getCryptoParams()
    const session = await deriveSessionKeys(params)
    const encoder = new TextEncoder()
    const requestId = method === 'GET' || method === 'HEAD' ? '' : b64urlEncode(randomBytes(16))
    const headers: Record<string, string> = { ...(options.headers || {}) }
    let wireBody: string | undefined
    if (method === 'GET' || method === 'HEAD') {
      headers[KEY_ID_HEADER] = params.keyId
      headers[CLIENT_PUB_HEADER] = session.clientPub
    } else if (options.body !== undefined && options.body !== null) {
      const ts = Math.floor(Date.now() / 1000)
      const nonce = randomBytes(12)
      const aad = requestAAD(method, aadPath, params.keyId, requestId, ts)
      const ciphertext = await getSubtle().encrypt(
        { name: 'AES-GCM', iv: nonce, additionalData: encoder.encode(aad) },
        session.requestKey,
        encoder.encode(options.body),
      )
      const envelope = {
        v: API_CRYPTO_VERSION,
        keyId: params.keyId,
        clientPub: session.clientPub,
        requestId,
        ts,
        nonce: b64urlEncode(nonce),
        data: b64urlEncode(new Uint8Array(ciphertext)),
      }
      wireBody = JSON.stringify(envelope)
    }
    let res: Response
    try {
      res = await fetch(options.url, {
        method,
        credentials: 'same-origin',
        headers,
        body: wireBody,
        signal: options.signal,
      })
    } catch (err) {
      if (err && (err as any).name === 'AbortError') throw err
      throw new CryptoLayerError(0, 'network_error', '网络请求失败，请检查网络连接后重试')
    }
    const isEncrypted = res.headers.get(ENCRYPTED_HEADER) === ENCRYPTED_HEADER_VALUE
    if (!isEncrypted) {
      // 握手、防重放或密钥不匹配错误为明文小 JSON；不含敏感数据。
      const rawText = await res.text()
      let parsed: any = null
      try {
        parsed = rawText ? JSON.parse(rawText) : null
      } catch {
        parsed = null
      }
      const code = parsed && typeof parsed === 'object' && typeof parsed.code === 'string' ? parsed.code : ''
      if (res.status === 409 && code === 'crypto_key_mismatch' && !retried) {
        retried = true
        clearCryptoParamsCache()
        continue
      }
      return { status: res.status, ok: false, headers: res.headers, body: parsed, text: rawText }
    }
    const envelopeText = await res.text()
    const plainText = await decryptEnvelope(session, method, aadPath, params.keyId, res.status, requestId, envelopeText)
    let parsed: any = null
    if (plainText) {
      try {
        parsed = JSON.parse(plainText)
      } catch {
        if (res.ok) {
          throw new CryptoLayerError(res.status, 'crypto_invalid_response', '解密后的响应不是合法 JSON')
        }
      }
    }
    return { status: res.status, ok: res.ok, headers: res.headers, body: parsed, text: plainText }
  }
}
