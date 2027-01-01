<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useServerStore } from '@/stores/server'
import ServerStatusCard from '@/components/ServerStatusCard.vue'

const server = useServerStore()
const cfg = computed(() => server.config)

const groups = computed(() => [
  {
    title: '服务与端口',
    rows: [
      ['管理端口', cfg.value.adminAddr],
      ['短链端口', cfg.value.shortAddr],
      ['管理端一级路径', cfg.value.adminPath || '/（根路径）'],
      ['公开访问基础地址', cfg.value.publicBaseURL || '按请求 Host/Scheme 推断'],
      ['数据目录', cfg.value.dataDir],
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

onMounted(server.fetchStatus)
</script>

<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">系统设置</h1>
        <p class="page-subtitle">配置运行期只读：修改请编辑 config.json 或环境变量后重启服务。</p>
      </div>
      <el-tag type="info" effect="plain"><el-icon><Lock /></el-icon>&nbsp;只读</el-tag>
    </div>

    <el-alert
      title="配置即代码"
      type="info"
      :closable="false"
      show-icon
      description="本页没有保存按钮，后端也不存在写配置接口。端口、信任代理、国家策略、保留期等均由部署时的 config.json 与环境变量决定。"
      style="margin-bottom: 18px"
    />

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
