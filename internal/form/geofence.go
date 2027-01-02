package form

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"

	"github.com/cobight/CobShortLink/internal/model"
)

// 位置范围限制（geofence）配置的取值范围与默认值。
const (
	MinGeofenceRadiusMeters       = 10.0
	MaxGeofenceRadiusMeters       = 100000.0
	MinGeofenceAccuracyMeters     = 10.0
	MaxGeofenceAccuracyMeters     = 2000.0
	DefaultGeofenceAccuracyMeters = 100.0
	MaxGeofenceCenterNameRunes    = 200
	MaxGeofenceAddressRunes       = 500
)

// GeofenceConfig 是表单 settings.geofence 的解析结果；中心坐标为 GCJ-02。
type GeofenceConfig struct {
	Enabled           bool
	CenterLat         float64
	CenterLng         float64
	CenterName        string
	CenterAddress     string
	RadiusMeters      float64
	MaxAccuracyMeters float64
}

var geofenceAllowedKeys = map[string]bool{
	"enabled": true, "centerLat": true, "centerLng": true,
	"centerName": true, "centerAddress": true,
	"radiusMeters": true, "maxAccuracyMeters": true,
}

// validateGeofenceSetting 校验 settings.geofence 的白名单字段与取值；非法返回 400 invalid_argument。
func validateGeofenceSetting(raw any) error {
	_, err := parseGeofenceValue(raw)
	return err
}

func parseGeofenceValue(raw any) (GeofenceConfig, error) {
	var cfg GeofenceConfig
	m, ok := raw.(map[string]any)
	if !ok {
		return cfg, invalidf("settings.geofence 必须为对象")
	}
	for key := range m {
		if !geofenceAllowedKeys[key] {
			return cfg, invalidf("settings.geofence 包含不允许的属性: %s", key)
		}
	}
	if v, exists := m["enabled"]; exists {
		b, ok := v.(bool)
		if !ok {
			return cfg, invalidf("settings.geofence.enabled 必须为布尔值")
		}
		cfg.Enabled = b
	}
	latRaw, hasLat := m["centerLat"]
	lngRaw, hasLng := m["centerLng"]
	if hasLat != hasLng {
		return cfg, invalidf("settings.geofence 的中心点必须同时提供 centerLat 与 centerLng")
	}
	if hasLat && hasLng {
		lat, ok := toFloat(latRaw)
		if !ok || math.IsNaN(lat) || math.IsInf(lat, 0) || lat < -90 || lat > 90 {
			return cfg, invalidf("settings.geofence.centerLat 必须为 -90 到 90 之间的数字")
		}
		lng, ok := toFloat(lngRaw)
		if !ok || math.IsNaN(lng) || math.IsInf(lng, 0) || lng < -180 || lng > 180 {
			return cfg, invalidf("settings.geofence.centerLng 必须为 -180 到 180 之间的数字")
		}
		cfg.CenterLat, cfg.CenterLng = lat, lng
	} else if cfg.Enabled {
		return cfg, invalidf("启用位置范围限制时必须设置中心点 centerLat/centerLng")
	}
	if v, exists := m["centerName"]; exists {
		s, ok := v.(string)
		if !ok || len([]rune(s)) > MaxGeofenceCenterNameRunes {
			return cfg, invalidf("settings.geofence.centerName 必须为不超过 %d 字符的字符串", MaxGeofenceCenterNameRunes)
		}
		cfg.CenterName = s
	}
	if v, exists := m["centerAddress"]; exists {
		s, ok := v.(string)
		if !ok || len([]rune(s)) > MaxGeofenceAddressRunes {
			return cfg, invalidf("settings.geofence.centerAddress 必须为不超过 %d 字符的字符串", MaxGeofenceAddressRunes)
		}
		cfg.CenterAddress = s
	}
	radiusRaw, hasRadius := m["radiusMeters"]
	if hasRadius {
		r, ok := toFloat(radiusRaw)
		if !ok || math.IsNaN(r) || math.IsInf(r, 0) || r < MinGeofenceRadiusMeters || r > MaxGeofenceRadiusMeters {
			return cfg, invalidf("settings.geofence.radiusMeters 必须为 %v 到 %v 之间的数字", MinGeofenceRadiusMeters, MaxGeofenceRadiusMeters)
		}
		cfg.RadiusMeters = r
	} else if cfg.Enabled {
		return cfg, invalidf("启用位置范围限制时必须设置 radiusMeters")
	}
	accuracyRaw, hasAccuracy := m["maxAccuracyMeters"]
	if hasAccuracy {
		a, ok := toFloat(accuracyRaw)
		if !ok || math.IsNaN(a) || math.IsInf(a, 0) || a < MinGeofenceAccuracyMeters || a > MaxGeofenceAccuracyMeters {
			return cfg, invalidf("settings.geofence.maxAccuracyMeters 必须为 %v 到 %v 之间的数字", MinGeofenceAccuracyMeters, MaxGeofenceAccuracyMeters)
		}
		cfg.MaxAccuracyMeters = a
	} else if cfg.Enabled {
		cfg.MaxAccuracyMeters = DefaultGeofenceAccuracyMeters
	}
	return cfg, nil
}

// ParseGeofence 从表单 settings 解析位置范围限制配置；未配置、已关闭或配置非法时返回 false。
func ParseGeofence(settings map[string]any) (GeofenceConfig, bool) {
	if settings == nil {
		return GeofenceConfig{}, false
	}
	raw, exists := settings["geofence"]
	if !exists || raw == nil {
		return GeofenceConfig{}, false
	}
	cfg, err := parseGeofenceValue(raw)
	if err != nil || !cfg.Enabled {
		return GeofenceConfig{}, false
	}
	return cfg, true
}

// FormGeofence 返回表单当前生效的位置范围限制配置。
func FormGeofence(f *model.Form) (GeofenceConfig, bool) {
	if f == nil {
		return GeofenceConfig{}, false
	}
	return ParseGeofence(f.Schema.Settings)
}

// GeofenceFingerprint 计算绑定当前表单 geofence 配置与重存版本号的指纹，
// 配置变化或任何表单重存（geofence_revision 递增）都会生成不同指纹使旧凭证失效。
func GeofenceFingerprint(f *model.Form) string {
	cfg, ok := FormGeofence(f)
	if !ok {
		return "disabled"
	}
	payload := struct {
		Enabled     bool    `json:"enabled"`
		CenterLat   float64 `json:"centerLat"`
		CenterLng   float64 `json:"centerLng"`
		CenterName  string  `json:"centerName"`
		Address     string  `json:"centerAddress"`
		Radius      float64 `json:"radiusMeters"`
		MaxAccuracy float64 `json:"maxAccuracyMeters"`
		Revision    int     `json:"revision"`
	}{
		Enabled: true, CenterLat: cfg.CenterLat, CenterLng: cfg.CenterLng,
		CenterName: cfg.CenterName, Address: cfg.CenterAddress,
		Radius: cfg.RadiusMeters, MaxAccuracy: cfg.MaxAccuracyMeters,
		Revision: f.GeofenceRevision,
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
