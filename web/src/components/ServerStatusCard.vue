<script setup lang="ts">
import type { ServerStatus } from '@/stores/server'

defineProps<{ status: ServerStatus | null; loading?: boolean }>()
</script>

<template>
  <div v-loading="loading" class="card">
    <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px">
      <div style="font-weight: 600">服务状态</div>
      <el-tag :type="status?.status === 'ok' ? 'success' : 'danger'" effect="light" size="small">
        {{ status?.status === 'ok' ? '运行中' : '异常' }}
      </el-tag>
    </div>
    <template v-if="status">
      <div class="kv"><span class="k">版本</span><span class="v mono">{{ status.version }}</span></div>
      <div class="kv"><span class="k">构建标识</span><span class="v mono">{{ status.buildId || '—' }}</span></div>
      <div class="kv"><span class="k">已运行</span><span class="v">{{ Math.floor(status.uptimeSec / 3600) }} 小时 {{ Math.floor((status.uptimeSec % 3600) / 60) }} 分</span></div>
      <div class="kv"><span class="k">管理端口</span><span class="v mono">{{ status.adminAddr }}</span></div>
      <div class="kv"><span class="k">短链端口</span><span class="v mono">{{ status.shortAddr }}</span></div>
      <div class="kv">
        <span class="k">数据库</span>
        <el-tag size="small" :type="status.dbReady ? 'success' : 'danger'" effect="plain">{{ status.dbReady ? '正常' : '异常' }}</el-tag>
      </div>
      <div class="kv">
        <span class="k">IP 地址库</span>
        <el-tag size="small" :type="status.geoReady ? 'success' : 'warning'" effect="plain">{{ status.geoReady ? '已加载' : '降级' }}</el-tag>
      </div>
      <div v-if="!status.geoReady && status.geoError" class="muted" style="font-size: 12px; margin-top: 8px">
        {{ status.geoError }}。国家白名单将按“未知国家”策略处理。
      </div>
    </template>
    <div v-else class="empty-hint" style="padding: 20px 0">加载中…</div>
  </div>
</template>
