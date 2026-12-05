export interface Role {
  id: number
  code: string
  name: string
  description: string
  permissions: string[]
  isSystem: boolean
  createdAt?: number
  updatedAt?: number
}

export interface User {
  id: number
  username: string
  displayName: string
  roleId: number
  role?: Role
  status: number
  mustChangePassword: boolean
  lastLoginAt?: number
  createdAt: number
  updatedAt: number
}

export interface Domain {
  id: number
  host: string
  baseUrl: string
  name: string
  status: number
  isDefault: boolean
  linkCount: number
  createdAt: number
  updatedAt: number
}

export interface Media {
  id: number
  publicId: string
  mime: string
  width: number
  height: number
  sizeBytes: number
  sha256: string
  refCount: number
  previewUrl: string
  thumbUrl: string
  createdAt: number
}

export interface Link {
  id: number
  domainId: number
  domain?: Domain
  code: string
  mode: 'redirect' | 'image'
  targetUrl: string
  mediaId?: number
  media?: Media
  title: string
  status: number
  expiresAt?: number
  countryAllow: string[]
  hitCount: number
  lastHitAt?: number
  shortUrl: string
  createdAt: number
  updatedAt: number
}

export interface LinkSnapshot {
  id: number
  domainId: number
  domainHost: string
  code: string
  shortUrl: string
  mode: 'redirect' | 'image'
  targetUrl: string
  mediaId?: number
  title: string
  status: number
  expiresAt?: number
  countryAllow: string[]
}

export interface LinkOperation {
  id: number
  batchId?: string
  action: 'create' | 'update' | 'delete' | 'restore'
  actorId?: number
  actorName: string
  linkId?: number
  domainId: number
  domainHost: string
  code?: string
  mode?: 'redirect' | 'image'
  title?: string
  targetUrl?: string
  status: number
  itemCount: number
  items?: LinkSnapshot[]
  before?: LinkSnapshot
  after?: LinkSnapshot
  sourceId?: number
  restoredAt?: number
  restoreOpId?: number
  canRestore: boolean
  createdAt: number
}

export interface CreateLinksResult {
  link: Link
  links: Link[]
  batchId?: string
  created: number
}

export interface Visit {
  id: number
  linkId: number
  domainId: number
  domainHost: string
  linkCode: string
  visitedAt: number
  result: string
  statusCode: number
  ip: string
  ipSource: string
  country: string
  countryCode: string
  ua: string
  referer: string
}

export interface CountryCount {
  country: string
  countryCode: string
  count: number
}

export interface LinkStats {
  total: number
  hit: number
  blocked: number
  disabled: number
  expired: number
  error: number
  topCountries: CountryCount[]
}

export interface PermissionDef {
  code: string
  name: string
  group: string
}

export interface Paged<T> {
  items: T[]
  total: number
  page: number
  pageSize: number
}
