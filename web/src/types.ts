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

export interface FormOption {
  label: string
  value: string | number | boolean
  disabled?: boolean
}

export interface FormSchemaRule {
  type: string
  field: string
  title?: string
  info?: string
  props?: Record<string, any>
  validate?: Record<string, any>[]
  options?: FormOption[]
  hidden?: boolean
  display?: boolean
  className?: string
  style?: Record<string, string | number | boolean>
  native?: boolean
  children?: any[]
  [key: string]: any
}

export interface FormSchema {
  version: number
  rules: FormSchemaRule[]
  settings: Record<string, any>
}

export interface FormTemplate {
  id: number
  name: string
  description: string
  schema: FormSchema
  status: number
  version: number
  formCount?: number
  createdBy?: number
  updatedBy?: number
  createdAt: number
  updatedAt: number
}

export interface FormTemplateVersionSummary {
  version: number
  changeNote: string
  createdBy?: number
  createdByName: string
  createdAt: number
  fieldCount: number
  current: boolean
}

export interface FormTemplateVersion {
  id: number
  templateId: number
  version: number
  name: string
  description: string
  schema: FormSchema
  status: number
  changeNote: string
  createdBy?: number
  createdByName: string
  createdAt: number
}

// FormTemplateConflictCurrent 是模板乐观锁 409 响应携带的最新版本信息。
export interface FormTemplateConflictCurrent {
  templateId: number
  currentVersion: number
  updatedBy?: number
  updatedByName: string
  updatedAt: number
  changeNote: string
}

export interface FormItem {
  id: number
  templateId?: number
  templateName?: string
  name: string
  description: string
  publicId: string
  schema: FormSchema
  version: number
  status: number
  hasPassword: boolean
  passwordEnabled: boolean
  passwordVersion: number
  allowEdit: boolean
  domainId?: number
  linkId?: number
  publicUrl?: string
  shortUrl?: string
  domain?: Domain
  submissionCount?: number
  createdBy?: number
  updatedBy?: number
  createdAt: number
  updatedAt: number
}

export interface FormNotificationConfigView {
  formId: number
  enabled: boolean
  hasWebhook: boolean
  webhookMasked: string
  hasSecret: boolean
  notifyOnCreate: boolean
  maskSensitive: boolean
  hideLocation: boolean
  updatedAt: number
}

export interface FormNotificationDelivery {
  id: number
  formId: number
  submissionId: number
  status: 'pending' | 'success' | 'failed' | string
  attempts: number
  lastError: string
  responseCode: number
  createdAt: number
  updatedAt: number
}

export interface FormNotificationTestResult {
  ok: boolean
  message?: string
  error?: string
  responseCode?: number
}

export interface FormLocationVerification {
  verified: boolean
  lat: number
  lng: number
  accuracyMeters: number
  distanceMeters: number
  verifiedAt: number
  expiresAt: number
}

export interface FormSubmission {
  id: number
  formId: number
  formVersion: number
  schema: FormSchema
  data: Record<string, any>
  revision: number
  ip?: string
  ua?: string
  source?: 'public' | 'manual' | string
  createdBy?: number
  createdByName?: string
  deletedAt?: number
  deletedBy?: number
  deletedByName?: string
  locationVerification?: FormLocationVerification | null
  notification?: FormNotificationDelivery | null
  createdAt: number
  updatedAt: number
}

export interface FormSubmissionLogChange {
  field: string
  label?: string
  before?: string
  after?: string
}

export interface FormSubmissionLog {
  id: number
  formId: number
  submissionId: number
  action: 'create' | 'update' | 'delete' | 'restore' | string
  actorType: 'admin' | 'public' | string
  actorId?: number
  actorName: string
  summary?: string
  detail?: Record<string, any>
  createdAt: number
}

export interface AmapSettingsView {
  configured: boolean
  hasJsApiKey: boolean
  jsApiKeyMasked: string
  hasSecurityJsCode: boolean
  securityJsCodeMasked: string
}

export interface S3SettingsView {
  configured: boolean
  endpoint: string
  region: string
  bucket: string
  hasAccessKeyId: boolean
  accessKeyIdMasked: string
  hasSecretAccessKey: boolean
  secretAccessKeyMasked: string
  pathPrefix: string
  publicBaseUrl: string
}

export interface AppSettingsView {
  amap: AmapSettingsView
  s3: S3SettingsView
  updatedBy?: number
  updatedByName: string
  updatedAt: number
}

export interface AmapClientSettings {
  configured: boolean
  jsApiKey: string
  securityJsCode: string
  jsApiVersion?: string
}

export interface GeofenceCenterDraft {
  centerLat: number | null
  centerLng: number | null
  centerName: string
  centerAddress: string
}

export interface GeofenceSettings {
  enabled: boolean
  centerLat: number
  centerLng: number
  centerName?: string
  centerAddress?: string
  radiusMeters: number
  maxAccuracyMeters: number
}

export interface PublicFormLocationInfo {
  centerName?: string
  centerAddress?: string
  radiusMeters: number
  maxAccuracyMeters: number
}

export interface PublicFormMeta {
  publicId: string
  name: string
  title: string
  description: string
  passwordRequired: boolean
  message?: string
}

export interface PublicFormPayload extends PublicFormMeta {
  version?: number
  formVersion?: number
  schemaVersion?: number
  allowEdit?: boolean
  theme?: string
  rules?: FormSchemaRule[]
  settings?: Record<string, any>
  schema?: FormSchema
  locationRequired?: boolean
  location?: PublicFormLocationInfo
}

export interface PublicFormSubmission {
  id: number
  formId: number
  formVersion: number
  schema: FormSchema
  data: Record<string, any>
  revision: number
  createdAt: number
  updatedAt: number
}

export interface PublicSubmissionCreated {
  submission: PublicFormSubmission
  editToken: string
}
