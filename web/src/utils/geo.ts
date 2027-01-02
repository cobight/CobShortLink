// 坐标转换与距离计算工具：浏览器定位为 WGS84，高德地图与后端 geofence 使用 GCJ-02。

const GCJ_A = 6378245.0
const GCJ_EE = 0.00669342162296594323
const EARTH_RADIUS_METERS = 6371000.0
const PI = Math.PI

export interface LatLng {
  lat: number
  lng: number
}

function outOfChina(lat: number, lng: number): boolean {
  return lng < 72.004 || lng > 137.8347 || lat < 0.8293 || lat > 55.8271
}

function transformLat(x: number, y: number): number {
  let ret = -100.0 + 2.0 * x + 3.0 * y + 0.2 * y * y + 0.1 * x * y + 0.2 * Math.sqrt(Math.abs(x))
  ret += ((20.0 * Math.sin(6.0 * x * PI) + 20.0 * Math.sin(2.0 * x * PI)) * 2.0) / 3.0
  ret += ((20.0 * Math.sin(y * PI) + 40.0 * Math.sin((y / 3.0) * PI)) * 2.0) / 3.0
  ret += ((160.0 * Math.sin((y / 12.0) * PI) + 320 * Math.sin((y * PI) / 30.0)) * 2.0) / 3.0
  return ret
}

function transformLng(x: number, y: number): number {
  let ret = 300.0 + x + 2.0 * y + 0.1 * x * x + 0.1 * x * y + 0.1 * Math.sqrt(Math.abs(x))
  ret += ((20.0 * Math.sin(6.0 * x * PI) + 20.0 * Math.sin(2.0 * x * PI)) * 2.0) / 3.0
  ret += ((20.0 * Math.sin(x * PI) + 40.0 * Math.sin((x / 3.0) * PI)) * 2.0) / 3.0
  ret += ((150.0 * Math.sin((x / 12.0) * PI) + 300.0 * Math.sin((x / 30.0) * PI)) * 2.0) / 3.0
  return ret
}

// wgs84ToGcj02 将 WGS84 转换为 GCJ-02（标准算法，与后端 geo.WGS84ToGCJ02 一致）。
export function wgs84ToGcj02(lat: number, lng: number): LatLng {
  if (outOfChina(lat, lng)) return { lat, lng }
  let dLat = transformLat(lng - 105.0, lat - 35.0)
  let dLng = transformLng(lng - 105.0, lat - 35.0)
  const radLat = (lat / 180.0) * PI
  let magic = Math.sin(radLat)
  magic = 1 - GCJ_EE * magic * magic
  const sqrtMagic = Math.sqrt(magic)
  dLat = (dLat * 180.0) / (((GCJ_A * (1 - GCJ_EE)) / (magic * sqrtMagic)) * PI)
  dLng = (dLng * 180.0) / ((GCJ_A / sqrtMagic) * Math.cos(radLat) * PI)
  return { lat: lat + dLat, lng: lng + dLng }
}

// gcj02ToWgs84 将 GCJ-02 反算为 WGS84（迭代逼近）。
export function gcj02ToWgs84(lat: number, lng: number): LatLng {
  if (outOfChina(lat, lng)) return { lat, lng }
  let wLat = lat
  let wLng = lng
  for (let i = 0; i < 8; i++) {
    const g = wgs84ToGcj02(wLat, wLng)
    const dLat = g.lat - lat
    const dLng = g.lng - lng
    wLat -= dLat
    wLng -= dLng
    if (Math.abs(dLat) < 1e-9 && Math.abs(dLng) < 1e-9) break
  }
  return { lat: wLat, lng: wLng }
}

// haversineMeters 计算两个经纬度点之间的球面距离（米）。
export function haversineMeters(a: LatLng, b: LatLng): number {
  const radLat1 = (a.lat * PI) / 180.0
  const radLat2 = (b.lat * PI) / 180.0
  const dLat = ((b.lat - a.lat) * PI) / 180.0
  const dLng = ((b.lng - a.lng) * PI) / 180.0
  const sinLat = Math.sin(dLat / 2)
  const sinLng = Math.sin(dLng / 2)
  let h = sinLat * sinLat + Math.cos(radLat1) * Math.cos(radLat2) * sinLng * sinLng
  if (h > 1) h = 1
  if (h < 0) h = 0
  return 2 * EARTH_RADIUS_METERS * Math.asin(Math.sqrt(h))
}

// roundCoord 保留 6 位小数（约 0.1 米精度）。
export function roundCoord(value: number): number {
  return Math.round(value * 1e6) / 1e6
}
