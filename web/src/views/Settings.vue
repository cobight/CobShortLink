<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { ApiError } from '@/api'
import { settingsApi, type RuntimeSettingsUpdatePayload } from '@/api/settings'
import { useAuthStore } from '@/stores/auth'
import { useServerStore } from '@/stores/server'
import type { AppSettingsView } from '@/types'
import ServerStatusCard from '@/components/ServerStatusCard.vue'

const server = useServerStore()
const auth = useAuthStore()
const cfg = computed(() => server.config)
const canWriteSettings = computed(() => auth.can('settings:write'))

const runtime = ref<AppSettingsView | null>(null)
const runtimeLoading = ref(false)
const runtimeSaving = ref(false)
const runtimeError = ref('')

const runtimeForm = reactive({
  amapJsApiKey: '',
  amapSecurityJsCode: '',
  clearAmapJsApiKey: false,
  clearAmapSecurityJsCode: false,
  s3Endpoint: '',
  s3Region: '',
  s3Bucket: '',
  s3AccessKeyId: '',
  s3SecretAccessKey: '',
  s3PathPrefix: '',
  s3PublicBaseUrl: '',
  clearS3AccessKeyId: false,
  clearS3SecretAccessKey: false,
})

function applyRuntimeView(view: AppSettingsView) {
  runtime.value = view
  runtimeForm.amapJsApiKey = ''
  runtimeForm.amapSecurityJsCode = ''
  runtimeForm.clearAmapJsApiKey = false
  runtimeForm.clearAmapSecurityJsCode = false
  runtimeForm.s3AccessKeyId = ''
  runtimeForm.s3SecretAccessKey = ''
  runtimeForm.clearS3AccessKeyId = false
  runtimeForm.clearS3SecretAccessKey = false
  runtimeForm.s3Endpoint = view.s3?.endpoint || ''
  runtimeForm.s3Region = view.s3?.region || ''
  runtimeForm.s3Bucket = view.s3?.bucket || ''
  runtimeForm.s3PathPrefix = view.s3?.pathPrefix || ''
  runtimeForm.s3PublicBaseUrl = view.s3?.publicBaseUrl || ''
}

async function loadRuntime() {
  runtimeLoading.value = true
  runtimeError.value = ''
  try {
    applyRuntimeView(await settingsApi.getRuntime())
  } catch (e) {
    runtimeError.value = e instanceof ApiError ? e.message : '加载全局集成配置失败'
  } finally {
    runtimeLoading.value = false
  }
}

function resetRuntimeForm() {
  if (runtime.value) applyRuntimeView(runtime.value)
  runtimeError.value = ''
}

async function saveRuntime() {
  if (runtimeSaving.value || !canWriteSettings.value) return
  runtimeError.value = ''
  const payload: RuntimeSettingsUpdatePayload = {
    s3Endpoint: runtimeForm.s3Endpoint.trim(),
    s3Region: runtimeForm.s3Region.trim(),
    s3Bucket: runtimeForm.s3Bucket.trim(),
    s3PathPrefix: runtimeForm.s3PathPrefix.trim(),
    s3PublicBaseUrl: runtimeForm.s3PublicBaseUrl.trim(),
    clearAmapJsApiKey: runtimeForm.clearAmapJsApiKey,
    clearAmapSecurityJsCode: runtimeForm.clearAmapSecurityJsCode,
    clearS3AccessKeyId: runtimeForm.clearS3AccessKeyId,
    clearS3SecretAccessKey: runtimeForm.clearS3SecretAccessKey,
  }
  // 敏感字段留空表示保持已保存明文，只有用户输入非空值时才提交覆盖。
  const amapKey = runtimeForm.amapJsApiKey.trim()
  if (amapKey && !runtimeForm.clearAmapJsApiKey) payload.amapJsApiKey = amapKey
  const amapCode = runtimeForm.amapSecurityJsCode.trim()
  if (amapCode && !runtimeForm.clearAmapSecurityJsCode) payload.amapSecurityJsCode = amapCode
  const accessKey = runtimeForm.s3AccessKeyId.trim()
  if (accessKey && !runtimeForm.clearS3AccessKeyId) payload.s3AccessKeyId = accessKey
  const secretKey = runtimeForm.s3SecretAccessKey.trim()
  if (secretKey && !runtimeForm.clearS3SecretAccessKey) payload.s3SecretAccessKey = secretKey
  runtimeSaving.value = true
  try {
    const updated = await settingsApi.updateRuntime(payload)
    applyRuntimeView(updated)
    ElMessage.success('全局集成配置已保存')
  } catch (e) {
    runtimeError.value = e instanceof ApiError ? e.message : '保存全局集成配置失败'
    ElMessage.error(runtimeError.value)
  } finally {
    runtimeSaving.value = false
  }
}

function formatUpdatedAt(view: AppSettingsView | null) {
  if (!view?.updatedAt) return '尚未保存'
  try {
    return new Date(view.updatedAt * 1000).toLocaleString()
  } catch {
    return String(view.updatedAt)
  }
}

const groups = computed(() => [
  {
    title: '服务与端口',
    rows: [
      ['管理端口', cfg.value.adminAddr],
      ['短链端口', cfg.value.shortAddr],
      ['管理端一级路径', cfg.value.adminPath],
      ['公开访问基础地址', cfg.value.publicBaseURL || '按请求 Host/Scheme 推断'],
      ['数据目录', cfg.value.dataDir],
      ['数据库迁移版本', cfg.value.schemaVersion ?? 0],
      ['敏感数据加密', '已启用（AES-256-GCM 字段加密；主密钥以 config.json 为准，缺失时自动生成/由环境变量提供并写回）'],
      ['未知 Host 回退默认域名', yesNo(cfg.value.allowUnknownHost)],
    ],
  },
  {
    title: '会话与登录',
    rows: [
      ['会话有效期（小时）', cfg.value.sessionTTLHours],
      ['强制 Secure Cookie', cfg.value.cookieSecure ? '开启' : '关闭'],
      ['登录失败上限', `${cfg.value.loginMaxAttempts} 次 / ${cfg.value.loginWindowMinutes} 分钟`],
    ],
  },
  {
    title: '代理与客户端 IP',
    rows: [
      ['信任代理头', yesNo(cfg.value.trustProxy)],
      ['可信网段', (cfg.value.trustedProxies || []).join('、')],
      ['IP 头优先级', (cfg.value.clientIPHeaders || []).join('、')],
    ],
  },
  {
    title: '短链行为',
    rows: [
      ['默认跳转码', cfg.value.redirectStatus],
      ['国家拦截返回码', cfg.value.blockedStatus],
      ['短码长度', cfg.value.codeLength],
      ['默认有效期（天）', cfg.value.defaultExpireDays || '永久'],
      ['内网放行', yesNo(cfg.value.allowLAN)],
      ['未知国家策略', cfg.value.unknownCountryPolicy === 'allow' ? '放行' : '拒绝'],
    ],
  },
  {
    title: '访问日志',
    rows: [['保留天数', cfg.value.visitRetentionDays]],
  },
  {
    title: '媒体与存储',
    rows: [
      ['媒体目录', cfg.value.mediaPath],
      ['单张上限（MB）', cfg.value.maxUploadMB],
      ['每小时上传上限', cfg.value.uploadLimitPerHour || '不限'],
      ['缩略图宽度', cfg.value.thumbWidth],
      ['IPv4 地址库', cfg.value.geoV4Path],
      ['IPv6 地址库', cfg.value.geoV6Path || '未配置'],
    ],
  },
  {
    title: '日志',
    rows: [
      ['级别', cfg.value.logLevel],
      ['格式', cfg.value.logFormat],
      ['配置版本', cfg.value.configVersion],
    ],
  },
])

function yesNo(v: any) {
  return v ? '是' : '否'
}

onMounted(() => {
  server.fetchStatus()
  void loadRuntime()
})
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">系统设置</h1>
        <p class="page-subtitle">
          运行期配置只读；全局集成配置（高德地图 Key / S3 桶）可在此保存到数据库并在重启后保留。
        </p>
      </div>
      <el-tag type="info" effect="plain"><el-icon><Lock /></el-icon>&nbsp;运行期只读</el-tag>
    </div>

    <el-alert
      title="配置即代码"
      type="info"
      :closable="false"
      show-icon
      description="端口、信任代理、国家策略、保留期等运行期配置没有写接口，由部署时的 config.json 与环境变量决定；下方「全局集成配置」是唯一可编辑的集成配置项。"
      style="margin-bottom: 18px"
    />

    <div class="card runtime-card" data-testid="runtime-settings-card" v-loading="runtimeLoading">
      <div class="runtime-head">
        <div>
          <div class="runtime-title">全局集成配置</div>
          <div class="muted runtime-sub">
            单一全局配置，保存在数据库；敏感值仅显示掩码，留空不会覆盖已保存内容，可勾选显式清除。
          </div>
        </div>
        <div class="runtime-head-meta">
          <el-tag :type="canWriteSettings ? 'success' : 'info'" effect="plain" size="small">
            {{ canWriteSettings ? '可编辑（settings:write）' : '只读（缺少 settings:write）' }}
          </el-tag>
          <span v-if="runtime" class="muted runtime-updated">
            最近保存：{{ runtime.updatedByName || '—' }} · {{ formatUpdatedAt(runtime) }}
          </span>
        </div>
      </div>

      <el-alert
        v-if="!canWriteSettings"
        title="当前账号没有修改全局集成配置的权限（仅超级管理员与管理员可写），以下内容仅以掩码只读展示。"
        type="info"
        :closable="false"
        show-icon
        style="margin-bottom: 14px"
      />
      <el-alert
        v-if="runtimeError"
        :title="runtimeError"
        type="error"
        :closable="false"
        show-icon
        data-testid="runtime-settings-error"
        style="margin-bottom: 14px"
      />

      <template v-if="runtime">
        <div class="runtime-section">
          <div class="runtime-section-title">高德地图 Web 端（JS API 2.0）</div>
          <div class="muted runtime-section-desc">
            用于管理端表单设置的地图选点与公开页位置范围中心点选择。高德 JS API 2.0 需要同时配置「安全密钥 securityJsCode」，
            并请在高德开放平台控制台为该 Web 端 Key 配置域名白名单（Host 与协议需与后台访问地址一致）。
          </div>
          <el-form label-position="top" :disabled="!canWriteSettings" class="runtime-form">
            <div class="runtime-grid">
              <el-form-item label="JS API Key">
                <el-input
                  v-model="runtimeForm.amapJsApiKey"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  :disabled="!canWriteSettings || runtimeForm.clearAmapJsApiKey"
                  :placeholder="runtime.amap.hasJsApiKey ? '已配置，留空保持不变' : '请输入高德 Web 端 JS API Key'"
                  data-testid="amap-js-key-input"
                />
                <div class="runtime-status" data-testid="amap-js-key-status">
                  <el-tag :type="runtime.amap.hasJsApiKey ? 'success' : 'info'" size="small" effect="plain">
                    {{ runtime.amap.hasJsApiKey ? `已配置：${runtime.amap.jsApiKeyMasked}` : '未配置' }}
                  </el-tag>
                  <el-checkbox
                    v-if="runtime.amap.hasJsApiKey"
                    v-model="runtimeForm.clearAmapJsApiKey"
                    :disabled="!canWriteSettings"
                    data-testid="clear-amap-js-key"
                  >
                    清除已保存的 Key
                  </el-checkbox>
                </div>
              </el-form-item>
              <el-form-item label="安全密钥 securityJsCode">
                <el-input
                  v-model="runtimeForm.amapSecurityJsCode"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  :disabled="!canWriteSettings || runtimeForm.clearAmapSecurityJsCode"
                  :placeholder="runtime.amap.hasSecurityJsCode ? '已配置，留空保持不变' : '请输入高德安全密钥 securityJsCode'"
                  data-testid="amap-security-input"
                />
                <div class="runtime-status" data-testid="amap-security-status">
                  <el-tag :type="runtime.amap.hasSecurityJsCode ? 'success' : 'info'" size="small" effect="plain">
                    {{ runtime.amap.hasSecurityJsCode ? `已配置：${runtime.amap.securityJsCodeMasked}` : '未配置' }}
                  </el-tag>
                  <el-checkbox
                    v-if="runtime.amap.hasSecurityJsCode"
                    v-model="runtimeForm.clearAmapSecurityJsCode"
                    :disabled="!canWriteSettings"
                    data-testid="clear-amap-security"
                  >
                    清除已保存的安全密钥
                  </el-checkbox>
                </div>
              </el-form-item>
            </div>
          </el-form>
        </div>

        <el-divider />

        <div class="runtime-section">
          <div class="runtime-section-title">S3 对象存储桶配置（暂存）</div>
          <div class="muted runtime-section-desc">
            S3 配置暂存于数据库，供后续表单文件上传功能使用；本期仅支持保存、校验与掩码回显，不启用文件上传字段。
            若填写任一 S3 字段，则 Endpoint、Region、Bucket、Access Key ID、Secret Access Key 五项必须齐全；整组留空合法。
          </div>
          <el-form label-position="top" :disabled="!canWriteSettings" class="runtime-form">
            <div class="runtime-grid">
              <el-form-item label="Endpoint">
                <el-input
                  v-model="runtimeForm.s3Endpoint"
                  placeholder="例如 https://s3.amazonaws.com 或 MinIO 地址"
                  data-testid="s3-endpoint-input"
                />
              </el-form-item>
              <el-form-item label="Region">
                <el-input
                  v-model="runtimeForm.s3Region"
                  placeholder="例如 ap-southeast-1"
                  data-testid="s3-region-input"
                />
              </el-form-item>
              <el-form-item label="Bucket">
                <el-input
                  v-model="runtimeForm.s3Bucket"
                  placeholder="例如 cob-short-link-uploads"
                  data-testid="s3-bucket-input"
                />
              </el-form-item>
              <el-form-item label="路径前缀 pathPrefix（可选）">
                <el-input
                  v-model="runtimeForm.s3PathPrefix"
                  placeholder="例如 uploads/forms"
                  data-testid="s3-path-prefix-input"
                />
              </el-form-item>
              <el-form-item label="Access Key ID">
                <el-input
                  v-model="runtimeForm.s3AccessKeyId"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  :disabled="!canWriteSettings || runtimeForm.clearS3AccessKeyId"
                  :placeholder="runtime.s3.hasAccessKeyId ? '已配置，留空保持不变' : '请输入 Access Key ID'"
                  data-testid="s3-access-key-input"
                />
                <div class="runtime-status" data-testid="s3-access-key-status">
                  <el-tag :type="runtime.s3.hasAccessKeyId ? 'success' : 'info'" size="small" effect="plain">
                    {{ runtime.s3.hasAccessKeyId ? `已配置：${runtime.s3.accessKeyIdMasked}` : '未配置' }}
                  </el-tag>
                  <el-checkbox
                    v-if="runtime.s3.hasAccessKeyId"
                    v-model="runtimeForm.clearS3AccessKeyId"
                    :disabled="!canWriteSettings"
                    data-testid="clear-s3-access-key"
                  >
                    清除已保存的 Access Key ID
                  </el-checkbox>
                </div>
              </el-form-item>
              <el-form-item label="Secret Access Key">
                <el-input
                  v-model="runtimeForm.s3SecretAccessKey"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  :disabled="!canWriteSettings || runtimeForm.clearS3SecretAccessKey"
                  :placeholder="runtime.s3.hasSecretAccessKey ? '已配置，留空保持不变' : '请输入 Secret Access Key'"
                  data-testid="s3-secret-key-input"
                />
                <div class="runtime-status" data-testid="s3-secret-status">
                  <el-tag :type="runtime.s3.hasSecretAccessKey ? 'success' : 'info'" size="small" effect="plain">
                    {{ runtime.s3.hasSecretAccessKey ? `已配置：${runtime.s3.secretAccessKeyMasked}` : '未配置' }}
                  </el-tag>
                  <el-checkbox
                    v-if="runtime.s3.hasSecretAccessKey"
                    v-model="runtimeForm.clearS3SecretAccessKey"
                    :disabled="!canWriteSettings"
                    data-testid="clear-s3-secret"
                  >
                    清除已保存的 Secret Access Key
                  </el-checkbox>
                </div>
              </el-form-item>
              <el-form-item label="公开访问域名 publicBaseUrl（可选）">
                <el-input
                  v-model="runtimeForm.s3PublicBaseUrl"
                  placeholder="例如 https://cdn.example.com（仅 http/https URL）"
                  data-testid="s3-public-base-url-input"
                />
              </el-form-item>
            </div>
          </el-form>
        </div>

        <div v-if="canWriteSettings" class="runtime-actions">
          <el-button
            type="primary"
            :loading="runtimeSaving"
            data-testid="runtime-save-btn"
            @click="saveRuntime"
          >
            保存全局集成配置
          </el-button>
          <el-button :disabled="runtimeSaving" data-testid="runtime-reset-btn" @click="resetRuntimeForm">
            重置
          </el-button>
          <span class="muted runtime-actions-hint">保存后立即生效；表单地图选点下次打开弹窗时会读取最新高德配置。</span>
        </div>
      </template>
      <div v-else-if="!runtimeLoading && !runtimeError" class="muted">暂无可读取的全局集成配置。</div>
    </div>

    <div class="settings-grid">
      <ServerStatusCard :status="server.status" :loading="server.loading" />
      <div v-for="g in groups" :key="g.title" class="card">
        <div style="font-weight: 600; margin-bottom: 8px">{{ g.title }}</div>
        <div v-for="[k, v] in g.rows" :key="k" class="kv">
          <span class="k">{{ k }}</span>
          <span class="v mono">{{ v }}</span>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.runtime-card {
  margin-bottom: 18px;
}
.runtime-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  margin-bottom: 14px;
}
.runtime-title {
  font-size: 16px;
  font-weight: 600;
  margin-bottom: 4px;
}
.runtime-sub {
  font-size: 12px;
  line-height: 1.6;
}
.runtime-head-meta {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 4px;
}
.runtime-updated {
  font-size: 12px;
}
.runtime-section-title {
  font-size: 14px;
  font-weight: 600;
  margin-bottom: 4px;
}
.runtime-section-desc {
  font-size: 12px;
  line-height: 1.65;
  margin-bottom: 12px;
}
.runtime-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 18px;
}
.runtime-status {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  margin-top: 6px;
  width: 100%;
}
.runtime-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 4px;
}
.runtime-actions-hint {
  font-size: 12px;
}
@media (max-width: 860px) {
  .runtime-grid {
    grid-template-columns: 1fr;
  }
  .runtime-head-meta {
    align-items: flex-start;
  }
}
</style>
