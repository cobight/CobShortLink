<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api, ApiError, appURL } from '@/api'
import type { CreateLinksResult, Link, Media } from '@/types'
import DomainSelect from './DomainSelect.vue'
import CountrySelect from './CountrySelect.vue'
import MediaPicker from './MediaPicker.vue'

const props = withDefaults(defineProps<{ modelValue: boolean; link?: Link | null }>(), { link: null })
const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void; (e: 'saved', l: Link): void }>()

const saving = ref(false)
const error = ref('')
const pickerOpen = ref(false)
const selectedMedia = ref<Media | null>(null)
const mediaName = ref('')

const state: any = reactive({
  domainId: null as number | null,
  mode: 'redirect' as 'redirect' | 'image',
  code: '',
  title: '',
  targetUrl: '',
  mediaId: null as number | null,
  countryAllow: [] as string[],
  expiresAt: '' as string,
  status: 1,
  codeLength: 7,
  count: 1,
})

const resultVisible = ref(false)
const resultLinks = ref<Link[]>([])

function toLocalInput(unix?: number): string {
  if (!unix) return ''
  const d = new Date(unix * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}:00`
}

function previewUrl(m: Media | null) {
  if (!m) return ''
  return appURL(m.previewUrl || `/_media/${m.publicId}`)
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    error.value = ''
    resultVisible.value = false
    resultLinks.value = []
    selectedMedia.value = props.link?.media || null
    mediaName.value = ''
    Object.assign(state, {
      domainId: props.link?.domainId ?? null,
      mode: props.link?.mode ?? 'redirect',
      code: props.link?.code ?? '',
      title: props.link?.title ?? '',
      targetUrl: props.link?.targetUrl ?? '',
      mediaId: props.link?.mediaId ?? null,
      countryAllow: props.link?.countryAllow ? [...props.link.countryAllow] : [],
      expiresAt: toLocalInput(props.link?.expiresAt),
      status: props.link?.status ?? 1,
      codeLength: 7,
      count: 1,
    })
  },
)

// 批量创建时不允许自定义短码，切换数量后清空已填写的短码。
watch(
  () => state.count,
  (n) => {
    if (!props.link && n > 1) state.code = ''
  },
)

function onSelectMedia(m: Media) {
  selectedMedia.value = m
  state.mediaId = m.id
}

async function submit() {
  if (saving.value) return
  error.value = ''
  if (!state.domainId) {
    error.value = '请选择短链域名'
    return
  }
  if (state.mode === 'redirect') {
    const url = state.targetUrl.trim()
    if (!/^https?:\/\/[^\s]+$/i.test(url)) {
      error.value = '目标地址必须是 http(s):// 开头的完整地址'
      return
    }
  } else if (!state.mediaId) {
    error.value = '请选择一张本地图片'
    return
  }
  const customCode = state.code.trim()
  if (customCode && !/^[0-9A-Za-z_-]{3,32}$/.test(customCode)) {
    error.value = '短码需为 3-32 位字母、数字、下划线或连字符'
    return
  }
  const count = props.link ? 1 : Number(state.count) || 1
  const codeLength = Number(state.codeLength) || 7
  if (!props.link) {
    if (count < 1 || count > 100) {
      error.value = '创建数量必须在 1 到 100 之间'
      return
    }
    if (count > 1 && customCode) {
      error.value = '批量创建不能指定自定义短码'
      return
    }
    if (!customCode && (codeLength < 4 || codeLength > 32)) {
      error.value = '短码长度必须在 4 到 32 之间'
      return
    }
  }
  const payload: any = {
    domainId: state.domainId,
    code: customCode,
    mode: state.mode,
    title: state.title.trim(),
    targetUrl: state.mode === 'redirect' ? state.targetUrl.trim() : '',
    mediaId: state.mode === 'image' ? state.mediaId : null,
    countryAllow: state.countryAllow,
    expiresAt: state.expiresAt ? Math.floor(new Date(state.expiresAt).getTime() / 1000) : null,
    status: state.status,
  }
  if (!props.link) {
    payload.codeLength = codeLength
    payload.count = customCode ? 1 : count
  }
  saving.value = true
  try {
    if (props.link) {
      const res = await api.patch(`/api/v1/links/${props.link.id}`, payload)
      ElMessage.success('链接已更新')
      emit('saved', res.link)
    } else {
      const res = await api.post<CreateLinksResult>('/api/v1/links', payload)
      const links = res.links?.length ? res.links : res.link ? [res.link] : []
      if (links.length > 1) {
        resultLinks.value = links
        resultVisible.value = true
        ElMessage.success(`已创建 ${links.length} 条链接`)
      } else {
        ElMessage.success('链接已创建')
      }
      if (links.length) emit('saved', links[0])
    }
    emit('update:modelValue', false)
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '保存失败'
  } finally {
    saving.value = false
  }
}

async function copyResult() {
  try {
    await navigator.clipboard.writeText(resultLinks.value.map((l) => l.shortUrl).join('\n'))
    ElMessage.success('已复制全部短链')
  } catch {
    ElMessage.warning('浏览器不允许自动复制，请手动选择复制')
  }
}

async function copyOne(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('已复制短链')
  } catch {
    ElMessage.warning('浏览器不允许自动复制，请手动选择复制')
  }
}

const mediaPreview = computed(() => previewUrl(selectedMedia.value))
</script>

<template>
  <el-dialog :model-value="modelValue" :title="link ? '编辑链接' : '新建链接'" width="680px" top="5vh" @update:model-value="emit('update:modelValue', $event)">
    <el-form label-position="top">
      <el-row :gutter="16">
        <el-col :span="14">
          <el-form-item label="短链域名" required>
            <DomainSelect v-model="state.domainId" only-enabled />
          </el-form-item>
        </el-col>
        <el-col :span="10">
          <el-form-item label="短码">
            <el-input
              v-model="state.code"
              :placeholder="!link && state.count > 1 ? '批量创建时自动生成' : '留空自动生成'"
              :disabled="!link && state.count > 1"
              maxlength="32"
            />
          </el-form-item>
        </el-col>
      </el-row>

      <el-row v-if="!link" :gutter="16">
        <el-col :span="12">
          <el-form-item label="短码长度">
            <el-input-number v-model="state.codeLength" :min="4" :max="32" :disabled="!!state.code.trim()" style="width: 100%" />
            <div class="muted" style="font-size: 12px; margin-top: 4px">仅自动生成时生效，默认 7 位</div>
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item label="创建数量">
            <el-input-number v-model="state.count" :min="1" :max="100" :disabled="!!state.code.trim()" style="width: 100%" />
            <div class="muted" style="font-size: 12px; margin-top: 4px">批量创建最多 100 条，不能指定自定义短码</div>
          </el-form-item>
        </el-col>
      </el-row>

      <el-form-item label="链接类型">
        <el-radio-group v-model="state.mode">
          <el-radio-button value="redirect">跳转链接</el-radio-button>
          <el-radio-button value="image">本地图片</el-radio-button>
        </el-radio-group>
      </el-form-item>

      <el-form-item v-if="state.mode === 'redirect'" label="目标地址" required>
        <el-input v-model="state.targetUrl" placeholder="https://example.com/path" maxlength="2048" />
      </el-form-item>

      <el-form-item v-else label="图片" required>
        <div style="width: 100%">
          <div v-if="selectedMedia" class="media-preview">
            <img :src="mediaPreview" alt="selected" />
            <div>
              <div class="mono">{{ selectedMedia.width }}×{{ selectedMedia.height }}</div>
              <div class="muted" style="font-size: 12px">{{ selectedMedia.mime }}</div>
              <el-button size="small" text type="primary" style="padding-left: 0" @click="pickerOpen = true">更换图片</el-button>
            </div>
          </div>
          <el-button v-else @click="pickerOpen = true"><el-icon><Picture /></el-icon>&nbsp;从媒体库选择 / 上传</el-button>
        </div>
      </el-form-item>

      <el-form-item label="标题（可选）">
        <el-input v-model="state.title" maxlength="200" placeholder="仅后台展示，便于检索" />
      </el-form-item>

      <el-form-item label="国家/地区白名单">
        <CountrySelect v-model="state.countryAllow" />
      </el-form-item>

      <el-row :gutter="16">
        <el-col :span="12">
          <el-form-item label="过期时间（可选）">
            <el-date-picker
              v-model="state.expiresAt"
              type="datetime"
              placeholder="永久有效"
              value-format="YYYY-MM-DDTHH:mm:ss"
              style="width: 100%"
            />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item label="状态">
            <el-switch v-model="state.status" :active-value="1" :inactive-value="0" active-text="启用" inactive-text="停用" />
          </el-form-item>
        </el-col>
      </el-row>

      <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    </el-form>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="submit">保存</el-button>
    </template>
    <MediaPicker v-model="pickerOpen" :selected-id="state.mediaId" @select="onSelectMedia" />

    <el-dialog v-model="resultVisible" title="批量创建完成" width="720px" append-to-body>
      <el-table :data="resultLinks" stripe max-height="420">
        <el-table-column label="短码" width="140">
          <template #default="{ row }"><span class="mono">{{ row.code }}</span></template>
        </el-table-column>
        <el-table-column label="短链" min-width="260">
          <template #default="{ row }"><span class="mono">{{ row.shortUrl }}</span></template>
        </el-table-column>
        <el-table-column label="操作" width="80">
          <template #default="{ row }">
            <el-button size="small" text type="primary" @click="copyOne(row.shortUrl)">复制</el-button>
          </template>
        </el-table-column>
      </el-table>
      <template #footer>
        <el-button @click="copyResult">复制全部短链</el-button>
        <el-button type="primary" @click="resultVisible = false">完成</el-button>
      </template>
    </el-dialog>
  </el-dialog>
</template>

<style scoped>
.media-preview {
  display: flex;
  gap: 14px;
  align-items: center;
  border: 1px solid var(--hb-border);
  border-radius: 10px;
  padding: 10px;
}
.media-preview img {
  width: 110px;
  height: 82px;
  object-fit: cover;
  border-radius: 8px;
  background: #f2f3f5;
}
</style>
