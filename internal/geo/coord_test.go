package geo

import (
	"math"
	"testing"
)

func TestWGS84ToGCJ02KnownPoints(t *testing.T) {
	// 上海人民广场附近的公开示例：WGS84 -> GCJ-02 典型偏移约 ( -0.0019, +0.0044 )。
	lat, lng := WGS84ToGCJ02(31.230416, 121.473701)
	if math.Abs(lat-31.2284) > 0.0005 || math.Abs(lng-121.4780) > 0.0008 {
		t.Fatalf("上海点转换结果异常: %.6f, %.6f", lat, lng)
	}
	// 北京天安门附近 WGS84 39.9087,116.3975 -> GCJ02 约 39.9102,116.4038。
	bLat, bLng := WGS84ToGCJ02(39.9087, 116.3975)
	if math.Abs(bLat-39.9102) > 0.0005 || math.Abs(bLng-116.4038) > 0.0008 {
		t.Fatalf("北京点转换结果异常: %.6f, %.6f", bLat, bLng)
	}
	// 境外坐标不做偏移。
	if oLat, oLng := WGS84ToGCJ02(35.6762, 139.6503); oLat != 35.6762 || oLng != 139.6503 {
		t.Fatalf("境外坐标不应偏移: %.6f, %.6f", oLat, oLng)
	}
	// 边界：恰好位于近似边界外/内。
	if oLat, oLng := WGS84ToGCJ02(55.9, 100); oLat != 55.9 || oLng != 100 {
		t.Fatalf("北侧边界外不应偏移: %.6f, %.6f", oLat, oLng)
	}
	if iLat, iLng := WGS84ToGCJ02(31.2, 121.4); iLat == 31.2 && iLng == 121.4 {
		t.Fatal("境内坐标应发生偏移")
	}
}

func TestGCJ02RoundTrip(t *testing.T) {
	const wLat, wLng = 31.230416, 121.473701
	gLat, gLng := WGS84ToGCJ02(wLat, wLng)
	rLat, rLng := GCJ02ToWGS84(gLat, gLng)
	if math.Abs(rLat-wLat) > 1e-6 || math.Abs(rLng-wLng) > 1e-6 {
		t.Fatalf("反算误差过大: %.8f, %.8f", rLat, rLng)
	}
	// 境外坐标反算保持原值。
	if lat, lng := GCJ02ToWGS84(40.7, -74.0); lat != 40.7 || lng != -74.0 {
		t.Fatalf("境外反算异常: %.6f, %.6f", lat, lng)
	}
}

func TestHaversineMeters(t *testing.T) {
	if d := HaversineMeters(31.2304, 121.4737, 31.2304, 121.4737); d != 0 {
		t.Fatalf("同一点距离应为 0: %v", d)
	}
	// 纬度相差 0.009 度约 1000.7 米。
	if d := HaversineMeters(31.2304, 121.4737, 31.2394, 121.4737); math.Abs(d-1000.75) > 2 {
		t.Fatalf("子午线距离异常: %.2f", d)
	}
	// 对称性。
	a := HaversineMeters(31.2, 121.4, 31.3, 121.5)
	b := HaversineMeters(31.3, 121.5, 31.2, 121.4)
	if math.Abs(a-b) > 1e-6 || a < 10000 {
		t.Fatalf("距离对称性或量级异常: %.2f %.2f", a, b)
	}
	// 极点与跨 180 度经线不产生 NaN。
	if d := HaversineMeters(90, 0, -90, 0); math.IsNaN(d) || math.Abs(d-20015086.8) > 5000 {
		t.Fatalf("极点距离异常: %v", d)
	}
	if d := HaversineMeters(0, 179.9, 0, -179.9); math.IsNaN(d) || d <= 0 {
		t.Fatalf("跨经线距离异常: %v", d)
	}
}
