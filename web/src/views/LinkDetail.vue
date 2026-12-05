<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { api, ApiError } from '@/api'
import type { Link, LinkStats, Visit } from '@/types'
import StatCards from '@/components/StatCards.vue'
import ModeTag from '@/components/ModeTag.vue'
import LinkFormDialog from '@/components/LinkFormDialog.vue'
import { useAuthStore } from '@/stores/auth'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const link = ref<Link | null>(null)
const stats = ref<LinkStats | null>(null)
const visits = ref<Visit[]>([])
const loading = ref(false)
const editOpen = ref(false)

const id = computed(() => Number(route.params.id))
const statsItems = computed(() => [
  { label: '总访问', value: stats.value?.total ?? 0 },
  { label: '成功跳转', value: stats.value?.hit ?? 0 },
  { label: '国家拦截', value: stats.value?.blocked ?? 0 },
  { label: '已停用', value: stats.value?.disabled ?? 0 },
  { label: '已过期', value: stats.value?.expired ?? 0 },
])

async function load() {
  loading.value = true
  try {
    const [l, s, v] = await Promise.all([
      api.get(`/api/v1/links/${id.value}`),
      api.get(`/api/v1/links/${id.value}/stats`),
      api.get('/api/v1/visits', { linkId: id.value, page: 1, pageSize: 20 }),
    ])
    link.value = l.link
    stats.value = s.stats
    visits.value = v.items
  } catch (e) {
    ElMessage.error(e instanceof ApiError ? e.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function copy() {
  try {
    await navigator.clipboard.writeText(link.value?.shortUrl || '')
    ElMessage.success('已复制')
  } catch {
    ElMessage.warning('浏览器不允许自动复制')
  }
}

function fmt(ts?: number) {
  return ts ? new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false }) : '—'
}

function resultText(r: string) {
  return { hit: '成功', blocked: '国家拦截', disabled: '已停用', expired: '已过期', error: '错误' }[r] || r
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="page">
    <div class="page-header">
      <div>
        <el-button text @click="router.push('/links')"><el-icon><ArrowLeft /></el-icon>返回链接列表</el-button>
        <h1 class="page-title" style="margin-top: 6px">
          <span class="mono">{{ link?.code }}</span>
          <el-tag v-if="link" size="small" :type="link.status === 1 ? 'success' : 'info'" style="margin-left: 8px">
            {{ link.status === 1 ? '启用' : '停用' }}
          </el-tag>
        </h1>
        <p class="page-subtitle mono">{{ link?.shortUrl }}</p>
      </div>
      <div style="display: flex; gap: 8px">
        <el-button @click="copy">复制短链</el-button>
        <el-button v-if="auth.can('link:write')" type="primary" @click="editOpen = true">编辑</el-button>
      </div>
    </div>

    <StatCards :items="statsItems" />

    <div class="settings-grid" style="margin-top: 18px">
      <div class="card">
        <div style="font-weight: 600; margin-bottom: 10px">链接信息</div>
        <div class="kv"><span class="k">域名</span><span class="v">{{ link?.domain?.host }}</span></div>
        <div class="kv"><span class="k">类型</span><span class="v"><ModeTag :mode="link?.mode || 'redirect'" /></span></div>
        <div class="kv"><span class="k">目标</span><span class="v mono">{{ link?.mode === 'image' ? '本地图片' : link?.targetUrl }}</span></div>
        <div class="kv"><span class="k">标题</span><span class="v">{{ link?.title || '—' }}</span></div>
        <div class="kv"><span class="k">国家白名单</span><span class="v">{{ link?.countryAllow?.length ? link?.countryAllow?.join(', ') : '不限' }}</span></div>
        <div class="kv"><span class="k">过期时间</span><span class="v">{{ fmt(link?.expiresAt) }}</span></div>
        <div class="kv"><span class="k">创建时间</span><span class="v">{{ fmt(link?.createdAt) }}</span></div>
        <div class="kv"><span class="k">最近访问</span><span class="v">{{ fmt(link?.lastHitAt) }}</span></div>
      </div>
      <div class="card">
        <div style="font-weight: 600; margin-bottom: 10px">国家/地区分布</div>
        <div v-if="!stats?.topCountries?.length" class="empty-hint" style="padding: 24px 0">暂无国家数据</div>
        <div v-for="c in stats?.topCountries" :key="c.countryCode" class="kv">
          <span class="k">{{ c.country || c.countryCode }} <span class="mono">{{ c.countryCode }}</span></span>
          <span class="v">{{ c.count }}</span>
        </div>
      </div>
    </div>

    <div class="card" style="margin-top: 18px">
      <div style="font-weight: 600; margin-bottom: 12px">最近访问</div>
      <el-table :data="visits" empty-text="还没有访问记录">
        <el-table-column label="时间" width="170">
          <template #default="{ row }">{{ fmt(row.visitedAt) }}</template>
        </el-table-column>
        <el-table-column label="IP" min-width="130" prop="ip" />
        <el-table-column label="来源" width="150">
          <template #default="{ row }"><span class="mono" style="font-size: 12px">{{ row.ipSource }}</span></template>
        </el-table-column>
        <el-table-column label="国家" width="120">
          <template #default="{ row }">{{ row.country || '未知' }} <span class="muted">{{ row.countryCode }}</span></template>
        </el-table-column>
        <el-table-column label="结果" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.result === 'hit' ? 'success' : 'warning'" effect="light">{{ resultText(row.result) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="返回码" width="80" prop="statusCode" />
        <el-table-column label="Referer" min-width="180" show-overflow-tooltip prop="referer" />
      </el-table>
    </div>

    <LinkFormDialog v-model="editOpen" :link="link" @saved="load" />
  </div>
</template>
