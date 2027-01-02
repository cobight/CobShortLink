<script setup lang="ts">
import { nextTick, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { useRouter } from 'vue-router'
import { loadAmap } from '@/utils/amap'
import { isSecureGeolocationContext } from '@/public/location'
import { wgs84ToGcj02 } from '@/utils/geo'
import type { GeofenceCenterDraft } from '@/types'

const props = withDefaults(
  defineProps<{
    modelValue: boolean
    center?: GeofenceCenterDraft | null
    radiusMeters?: number
  }>(),
  { center: null, radiusMeters: 500 },
)

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'confirm', value: GeofenceCenterDraft): void
}>()

const router = useRouter()
const mapEl = ref<HTMLDivElement | null>(null)
const loading = ref(false)
const loadError = ref('')
const loadReason = ref('')
const mapReady = ref(false)
const keyword = ref('')
const searching = ref(false)
const locating = ref(false)
const locateMessage = ref('')
const searchMessage = ref('')
interface PoiResult {
  name: string
  address: string
  lat: number
  lng: number
  district?: string
}

const searchResults = ref<PoiResult[]>([])
const draft = reactive<GeofenceCenterDraft>({
  centerLat: null,
  centerLng: null,
  centerName: '',
  centerAddress: '',
})

let AMapRef: any = null
let map: any = null
let marker: any = null
let circle: any = null
let autoComplete: any = null
let placeSearch: any = null
let geocoder: any = null
let reverseTimer: number | undefined

function validLat(v: number | null) {
  return typeof v === 'number' && Number.isFinite(v) && v >= -90 && v <= 90
}
function validLng(v: number | null) {
  return typeof v === 'number' && Number.isFinite(v) && v >= -180 && v <= 180
}
function hasCenter() {
  return validLat(draft.centerLat) && validLng(draft.centerLng)
}
function currentRadius() {
  const r = Number(props.radiusMeters)
  return Number.isFinite(r) && r > 0 ? r : 500
}
function lngLatArray(lat: number, lng: number): [number, number] {
  return [lng, lat]
}

function eventLngLat(e: any): { lat: number; lng: number } | null {
  const pos = e?.lnglat || e?.latlng
  if (!pos) return null
  const lng = typeof pos.getLng === 'function' ? pos.getLng() : Number(pos.lng ?? pos[0])
  const lat = typeof pos.getLat === 'function' ? pos.getLat() : Number(pos.lat ?? pos[1])
  if (!Number.isFinite(lat) || !Number.isFinite(lng)) return null
  return { lat, lng }
}

function readMarkerPosition(m: any): { lat: number; lng: number } | null {
  const pos = m?.getPosition?.() || m?.position
  if (!pos) return null
  const lng = typeof pos.getLng === 'function' ? pos.getLng() : Number(pos.lng ?? pos[0])
  const lat = typeof pos.getLat === 'function' ? pos.getLat() : Number(pos.lat ?? pos[1])
  if (!Number.isFinite(lat) || !Number.isFinite(lng)) return null
  return { lat, lng }
}

function onMarkerDragEnd() {
  const pos = readMarkerPosition(marker)
  if (!pos) return
  setDraftCenter(pos.lat, pos.lng, undefined, undefined, { recenter: false, reverse: true })
}

function ensureOverlay(lat: number, lng: number) {
  if (!AMapRef || !map) return
  const position = lngLatArray(lat, lng)
  if (!marker) {
    marker = new AMapRef.Marker({ position, draggable: true, cursor: 'move', map })
    if (typeof marker.on === 'function') marker.on('dragend', onMarkerDragEnd)
  }
  if (!circle) {
    circle = createCircle(position)
  }
}

function syncOverlay(lat: number, lng: number, recenter = true) {
  if (!AMapRef || !map) return
  ensureOverlay(lat, lng)
  if (!marker || !circle) return
  const position = lngLatArray(lat, lng)
  if (typeof marker.setPosition === 'function') marker.setPosition(position)
  else marker.position = position
  if (typeof circle.setCenter === 'function') circle.setCenter(position)
  else circle.center = position
  if (recenter && map && typeof map.setCenter === 'function') {
    map.setCenter(position)
  }
}

function setDraftCenter(lat: number, lng: number, name?: string, address?: string, options?: { recenter?: boolean; reverse?: boolean }) {
  draft.centerLat = Math.round(lat * 1e6) / 1e6
  draft.centerLng = Math.round(lng * 1e6) / 1e6
  if (typeof name === 'string') draft.centerName = name
  if (typeof address === 'string') draft.centerAddress = address
  syncOverlay(draft.centerLat, draft.centerLng, options?.recenter !== false)
  if (options?.reverse !== false && geocoder) {
    scheduleReverseGeocode(draft.centerLat, draft.centerLng)
  }
}

function scheduleReverseGeocode(lat: number, lng: number) {
  if (reverseTimer) window.clearTimeout(reverseTimer)
  reverseTimer = window.setTimeout(() => {
    if (!geocoder || typeof geocoder.getAddress !== 'function') return
    try {
      geocoder.getAddress(lngLatArray(lat, lng), (status: string, result: any) => {
        if (status !== 'complete' || !result) return
        const regeocode = result.regeocode || result
        const formatted = regeocode?.formattedAddress
        if (typeof formatted === 'string' && formatted.trim()) {
          draft.centerAddress = formatted.trim()
        }
      })
    } catch {
      // 逆地理编码失败不影响坐标选点。
    }
  }, 250)
}

function poiFromTip(tip: any): PoiResult | null {
  if (!tip) return null
  const location = tip.location || tip
  const lng = typeof location.getLng === 'function' ? location.getLng() : Number(location.lng ?? location[0])
  const lat = typeof location.getLat === 'function' ? location.getLat() : Number(location.lat ?? location[1])
  if (!Number.isFinite(lat) || !Number.isFinite(lng)) return null
  const name = String(tip.name || tip.title || '地图选点').trim()
  const address = String(tip.address || tip.district || '').trim()
  const out: PoiResult = { name, address, lat, lng }
  if (typeof tip.district === 'string' && tip.district) out.district = tip.district
  return out
}

function choosePoi(poi: PoiResult) {
  setDraftCenter(poi.lat, poi.lng, poi.name || '地图选点', poi.address || '', { recenter: true, reverse: !poi.address })
  if (map && typeof map.setZoom === 'function') map.setZoom(16)
  searchMessage.value = ''
}

async function runSearch() {
  const text = keyword.value.trim()
  if (!text) {
    searchMessage.value = '请输入地名或 POI 关键词'
    return
  }
  if (!AMapRef) {
    searchMessage.value = '地图尚未加载完成'
    return
  }
  if (searching.value) return
  searching.value = true
  searchMessage.value = ''
  searchResults.value = []
  let handled = false
  const finish = (tips: any[]) => {
    handled = true
    const list = (Array.isArray(tips) ? tips : [])
      .map(poiFromTip)
      .filter((item): item is PoiResult => !!item)
    searchResults.value = list.slice(0, 10)
    if (!searchResults.value.length) searchMessage.value = '未找到匹配的地点，请尝试其他关键词或直接在地图上点选'
  }
  try {
    if (autoComplete && typeof autoComplete.search === 'function') {
      autoComplete.search(text, (status: string, result: any) => {
        const tips = result?.tips || []
        if (status === 'complete' && Array.isArray(tips) && tips.some((t: any) => poiFromTip(t))) {
          finish(tips)
          searching.value = false
          return
        }
        tryPlaceSearch(text, finish, () => {
          searching.value = false
        })
      })
    } else {
      tryPlaceSearch(text, finish, () => {
        searching.value = false
      })
    }
  } catch {
    searching.value = false
    searchMessage.value = '地点搜索失败，请检查高德地图配置或网络'
  }
  // 若搜索回调既未成功也未触发 PlaceSearch 兜底，避免按钮长时间锁定。
  window.setTimeout(() => {
    if (!handled && searching.value) searching.value = false
  }, 8000)
}

function tryPlaceSearch(
  text: string,
  finish: (tips: any[]) => void,
  onFail: () => void,
) {
  if (!placeSearch || typeof placeSearch.search !== 'function') {
    searchMessage.value = '高德地点搜索插件不可用，请直接在地图上点选'
    onFail()
    return
  }
  try {
    placeSearch.search(text, (status: string, result: any) => {
      if (status === 'complete' || status === 'no_data') {
        const pois = result?.poiList?.pois || []
        finish(pois)
      } else if (!searchMessage.value) {
        searchMessage.value = '未找到匹配的地点，请尝试其他关键词或直接在地图上点选'
      }
      onFail()
    })
  } catch {
    searchMessage.value = '地点搜索失败，请检查高德地图配置或网络'
    onFail()
  }
}

function applyCurrentLocation() {
  if (locating.value) return
  locateMessage.value = ''
  if (!isSecureGeolocationContext()) {
    locateMessage.value = '当前页面不是 HTTPS 安全连接，无法使用浏览器定位；请改为手动输入经纬度。'
    return
  }
  if (typeof navigator === 'undefined' || !navigator.geolocation) {
    locateMessage.value = '当前浏览器不支持定位；请改为手动输入经纬度。'
    return
  }
  locating.value = true
  navigator.geolocation.getCurrentPosition(
    (position) => {
      const coords = position?.coords
      const wLat = Number(coords?.latitude)
      const wLng = Number(coords?.longitude)
      locating.value = false
      if (!Number.isFinite(wLat) || !Number.isFinite(wLng)) {
        locateMessage.value = '无法读取当前位置坐标，请重试或手动输入经纬度。'
        return
      }
      // 浏览器定位为 WGS84，高德地图使用 GCJ-02。
      const gcj = wgs84ToGcj02(wLat, wLng)
      setDraftCenter(gcj.lat, gcj.lng, '我的当前位置', '', { recenter: true, reverse: true })
      ElMessage.success('已使用当前位置作为中心点（已转换为 GCJ-02）')
    },
    (error) => {
      locating.value = false
      const code = typeof error?.code === 'number' ? error.code : 0
      if (code === 1) locateMessage.value = '您已拒绝定位授权，请在浏览器或系统设置中允许定位后重试。'
      else if (code === 3) locateMessage.value = '定位超时，请稍后重试或手动输入经纬度。'
      else locateMessage.value = '暂时无法获取当前位置，请稍后重试或手动输入经纬度。'
    },
    { enableHighAccuracy: true, timeout: 9000, maximumAge: 0 },
  )
}

function applyManualCoords() {
  if (!hasCenter()) {
    ElMessage.warning('请输入合法的纬度和经度')
    return
  }
  setDraftCenter(Number(draft.centerLat), Number(draft.centerLng), undefined, undefined, {
    recenter: true,
    reverse: true,
  })
  ElMessage.success('已将手动坐标应用到地图')
}

function createCircle(center: [number, number]) {
  return new AMapRef.Circle({
    center,
    radius: currentRadius(),
    map,
    strokeColor: '#2563eb',
    strokeOpacity: 0.9,
    strokeWeight: 2,
    fillColor: '#3b82f6',
    fillOpacity: 0.15,
  })
}

function initMap() {
  if (!AMapRef || !mapEl.value) return
  try {
    const hasDraft = hasCenter()
    const center: [number, number] = hasDraft
      ? lngLatArray(Number(draft.centerLat), Number(draft.centerLng))
      : lngLatArray(31.230416, 121.473701)
    map = new AMapRef.Map(mapEl.value, { zoom: hasDraft ? 16 : 12, center })
    marker = null
    circle = null
    if (hasDraft) {
      ensureOverlay(Number(draft.centerLat), Number(draft.centerLng))
    }
    if (map && typeof map.on === 'function') {
      map.on('click', (e: any) => {
        const pos = eventLngLat(e)
        if (!pos) return
        ensureOverlay(pos.lat, pos.lng)
        setDraftCenter(pos.lat, pos.lng, undefined, undefined, { recenter: false, reverse: true })
        if (!draft.centerName) draft.centerName = '地图选点'
      })
    }
    if (typeof AMapRef.AutoComplete === 'function') {
      autoComplete = new AMapRef.AutoComplete({ city: '全国' })
    }
    if (typeof AMapRef.PlaceSearch === 'function') {
      placeSearch = new AMapRef.PlaceSearch({ pageSize: 10, city: '全国' })
    }
    if (typeof AMapRef.Geocoder === 'function') {
      geocoder = new AMapRef.Geocoder()
    }
    mapReady.value = true
  } catch {
    mapReady.value = false
    loadReason.value = 'load_failed'
    loadError.value = '地图初始化失败，请重试或改为手动输入经纬度。'
  }
}

function destroyMap() {
  if (reverseTimer) {
    window.clearTimeout(reverseTimer)
    reverseTimer = undefined
  }
  try {
    if (map && typeof map.destroy === 'function') map.destroy()
  } catch {
    // 忽略销毁阶段异常。
  }
  map = null
  marker = null
  circle = null
  autoComplete = null
  placeSearch = null
  geocoder = null
  AMapRef = null
  mapReady.value = false
}

async function loadMap() {
  loading.value = true
  loadError.value = ''
  loadReason.value = ''
  searchMessage.value = ''
  locateMessage.value = ''
  searchResults.value = []
  try {
    const result = await loadAmap()
    if (!result.ok) {
      loadReason.value = result.reason || 'load_failed'
      if (result.reason === 'not_configured') {
        loadError.value =
          '尚未配置高德地图 JS API Key 与安全密钥，请前往「系统设置 → 全局集成配置」填写；也可以直接使用下方手动输入经纬度。'
      } else {
        loadError.value = result.message || '高德地图加载失败，请直接使用手动输入经纬度。'
      }
      return
    }
    AMapRef = result.AMap
    await nextTick()
    initMap()
  } finally {
    loading.value = false
  }
}

function resetDraft() {
  const c = props.center
  draft.centerLat = c && typeof c.centerLat === 'number' ? c.centerLat : null
  draft.centerLng = c && typeof c.centerLng === 'number' ? c.centerLng : null
  draft.centerName = c?.centerName || ''
  draft.centerAddress = c?.centerAddress || ''
}

function onOpenChange(open: boolean) {
  if (!open) {
    destroyMap()
    return
  }
  resetDraft()
  keyword.value = draft.centerName || ''
  void loadMap()
}

function closeDialog() {
  emit('update:modelValue', false)
}

function confirm() {
  if (!hasCenter()) {
    ElMessage.warning('请先选择中心点或输入合法经纬度')
    return
  }
  const lat = Number(draft.centerLat)
  const lng = Number(draft.centerLng)
  if (lat < -90 || lat > 90 || lng < -180 || lng > 180) {
    ElMessage.warning('中心点经纬度超出合法范围')
    return
  }
  emit('confirm', {
    centerLat: Math.round(lat * 1e6) / 1e6,
    centerLng: Math.round(lng * 1e6) / 1e6,
    centerName: draft.centerName.trim().slice(0, 200),
    centerAddress: draft.centerAddress.trim().slice(0, 500),
  })
  emit('update:modelValue', false)
}

function goSettings() {
  emit('update:modelValue', false)
  router.push('/settings')
}

watch(
  () => props.modelValue,
  (open) => onOpenChange(open),
)

watch(
  () => props.radiusMeters,
  (r) => {
    if (circle && typeof circle.setRadius === 'function') {
      const value = Number(r)
      if (Number.isFinite(value) && value > 0) circle.setRadius(value)
    }
  },
)
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="地图选点（高德 GCJ-02）"
    width="820px"
    top="5vh"
    :close-on-click-modal="false"
    data-testid="geofence-map-dialog"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div v-loading="loading" class="map-picker">
      <el-alert
        v-if="loadError"
        :title="loadError"
        type="warning"
        :closable="false"
        show-icon
        data-testid="amap-load-error"
        style="margin-bottom: 12px"
      >
        <template v-if="loadReason === 'not_configured' || loadReason === 'forbidden'" #default>
          <el-button
            v-if="loadReason === 'not_configured'"
            size="small"
            type="primary"
            plain
            data-testid="amap-go-settings"
            @click="goSettings"
          >
            前往系统设置
          </el-button>
        </template>
      </el-alert>

      <div v-if="!loadError" class="map-search-row">
        <el-input
          v-model="keyword"
          placeholder="输入地名或 POI 关键词，例如：人民广场"
          clearable
          data-testid="amap-search-input"
          @keyup.enter="runSearch"
        />
        <el-button
          type="primary"
          :loading="searching"
          data-testid="amap-search-btn"
          @click="runSearch"
        >
          搜索地点
        </el-button>
        <el-button
          :loading="locating"
          data-testid="amap-use-current"
          @click="applyCurrentLocation"
        >
          使用我的当前位置
        </el-button>
      </div>
      <div v-if="searchMessage" class="map-hint warning" data-testid="amap-search-message">{{ searchMessage }}</div>
      <div v-if="locateMessage" class="map-hint warning" data-testid="amap-locate-message">{{ locateMessage }}</div>

      <div v-if="searchResults.length" class="map-results" data-testid="amap-search-results">
        <button
          v-for="(item, index) in searchResults"
          :key="`${item.name}-${index}`"
          type="button"
          class="map-result-item"
          :data-testid="`amap-result-${index}`"
          @click="choosePoi(item)"
        >
          <span class="map-result-name">{{ item.name }}</span>
          <span class="map-result-addr">{{ item.address || item.district || `${item.lng}, ${item.lat}` }}</span>
        </button>
      </div>

      <div v-show="!loadError" ref="mapEl" class="map-container" data-testid="amap-map-container"></div>
      <div v-if="loadError" class="map-fallback-hint">
        高德地图不可用时仍可手动输入中心点坐标；坐标使用 GCJ-02（高德坐标系）。
      </div>
      <div v-if="!loadError && mapReady" class="map-tip">
        搜索地点或点击地图选点、拖动标记微调；蓝色圆圈为当前半径（约 {{ currentRadius() }} 米）范围预览。
      </div>

      <div class="map-manual-grid">
        <el-form-item label="中心点名称">
          <el-input v-model="draft.centerName" maxlength="200" placeholder="地名 / POI 名称" data-testid="amap-center-name" />
        </el-form-item>
        <el-form-item label="中心点地址">
          <el-input v-model="draft.centerAddress" maxlength="500" placeholder="详细地址（可选）" data-testid="amap-center-address" />
        </el-form-item>
        <el-form-item label="中心纬度（GCJ-02）">
          <el-input-number
            v-model="draft.centerLat"
            :min="-90"
            :max="90"
            :precision="6"
            :step="0.0001"
            controls-position="right"
            data-testid="amap-center-lat"
          />
        </el-form-item>
        <el-form-item label="中心经度（GCJ-02）">
          <el-input-number
            v-model="draft.centerLng"
            :min="-180"
            :max="180"
            :precision="6"
            :step="0.0001"
            controls-position="right"
            data-testid="amap-center-lng"
          />
        </el-form-item>
        <el-form-item label="半径（米）预览">
          <el-input :model-value="String(currentRadius())" disabled />
        </el-form-item>
        <el-form-item label="手动坐标">
          <el-button :disabled="!hasCenter()" data-testid="amap-apply-manual" @click="applyManualCoords">
            应用到地图
          </el-button>
        </el-form-item>
      </div>
    </div>
    <template #footer>
      <el-button @click="closeDialog">取消</el-button>
      <el-button type="primary" data-testid="amap-confirm-btn" @click="confirm">确认选点</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.map-picker {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.map-search-row {
  display: flex;
  gap: 8px;
  align-items: center;
}
.map-hint {
  font-size: 12px;
  line-height: 1.6;
}
.map-hint.warning {
  color: #b45309;
}
.map-results {
  max-height: 150px;
  overflow-y: auto;
  border: 1px solid var(--el-border-color);
  border-radius: 8px;
  background: #fff;
}
.map-result-item {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px 10px;
  border: none;
  border-bottom: 1px solid var(--el-border-color-lighter);
  background: transparent;
  text-align: left;
  cursor: pointer;
}
.map-result-item:last-child {
  border-bottom: none;
}
.map-result-item:hover {
  background: var(--el-fill-color-light);
}
.map-result-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.map-result-addr {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.map-container {
  width: 100%;
  height: 320px;
  border-radius: 10px;
  overflow: hidden;
  border: 1px solid var(--el-border-color);
  background: #f1f5f9;
}
.map-fallback-hint,
.map-tip {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  line-height: 1.6;
}
.map-manual-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px 14px;
  margin-top: 4px;
}
</style>
