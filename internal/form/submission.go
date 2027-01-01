package form

import (
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cobight/CobShortLink/internal/model"
)

var (
	phonePresetRe = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
	emailPresetRe = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)
)

// ValidateSubmission 按表单规则校验提交数据并返回规范化后的数据。
// 约定：数据 key 必须对应规则中的 field，未知 key 直接拒绝；
// 可选字段缺失或为 null 时不会出现在返回结果中。
func ValidateSubmission(schema model.FormSchema, data map[string]any) (map[string]any, error) {
	if err := ValidateSchema(schema); err != nil {
		return nil, err
	}
	fieldRules := make(map[string]map[string]any, len(schema.Rules))
	for _, rule := range schema.Rules {
		field, _ := rule["field"].(string)
		fieldRules[field] = rule
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, ok := fieldRules[k]; !ok {
			return nil, invalidf("提交数据包含未定义字段: %s", k)
		}
	}

	out := make(map[string]any)
	for _, rule := range schema.Rules {
		field, _ := rule["field"].(string)
		raw, present := data[field]
		if !present || raw == nil {
			if ruleHasRequired(rule) {
				return nil, invalidf("字段 %s 为必填项", fieldLabel(rule))
			}
			continue
		}
		normalized, err := validateFieldValue(rule, raw)
		if err != nil {
			return nil, err
		}
		if err := applyValidateRules(rule, normalized); err != nil {
			return nil, err
		}
		if err := applyPresets(rule, schema.Settings, field, normalized); err != nil {
			return nil, err
		}
		out[field] = normalized
	}
	return out, nil
}

func ruleHasRequired(rule map[string]any) bool {
	arr, ok := toSlice(rule["validate"])
	if !ok {
		return false
	}
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if required, ok := m["required"].(bool); ok && required {
			return true
		}
	}
	return false
}

func fieldLabel(rule map[string]any) string {
	if title, ok := rule["title"].(string); ok && strings.TrimSpace(title) != "" {
		return title
	}
	if field, ok := rule["field"].(string); ok && field != "" {
		return field
	}
	return "字段"
}

func validateFieldValue(rule map[string]any, raw any) (any, error) {
	field, _ := rule["field"].(string)
	label := fieldLabel(rule)
	ruleType, _ := rule["type"].(string)
	switch ruleType {
	case "input", "textarea":
		s, ok := raw.(string)
		if !ok {
			return nil, invalidf("字段 %s 必须为字符串", label)
		}
		if len(s) > MaxTextFieldLength {
			return nil, invalidf("字段 %s 长度不能超过 %d", label, MaxTextFieldLength)
		}
		if props, ok := rule["props"].(map[string]any); ok {
			if maxLen, ok := toInt(props["maxlength"]); ok && utf8.RuneCountInString(s) > maxLen {
				return nil, invalidf("字段 %s 长度不能超过 %d", label, maxLen)
			}
			if minLen, ok := toInt(props["minlength"]); ok && s != "" && utf8.RuneCountInString(s) < minLen {
				return nil, invalidf("字段 %s 长度不能少于 %d", label, minLen)
			}
		}
		return s, nil
	case "input-number", "number":
		f, ok := toFloat(raw)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, invalidf("字段 %s 必须为数字", label)
		}
		return f, nil
	case "select", "radio":
		opts, err := ruleOptions(rule)
		if err != nil {
			return nil, err
		}
		value, ok := normalizeScalar(raw)
		if !ok {
			return nil, invalidf("字段 %s 的值类型不合法", label)
		}
		key, _ := scalarKey(value)
		for _, item := range opts {
			opt, _ := item.(map[string]any)
			if optKey, ok := scalarKey(opt["value"]); ok && optKey == key {
				return value, nil
			}
		}
		return nil, invalidf("字段 %s 的值不在可选项中", label)
	case "checkbox":
		opts, err := ruleOptions(rule)
		if err != nil {
			return nil, err
		}
		arr, ok := toSlice(raw)
		if !ok {
			return nil, invalidf("字段 %s 必须为数组", label)
		}
		allowed := map[string]bool{}
		for _, item := range opts {
			opt, _ := item.(map[string]any)
			if key, ok := scalarKey(opt["value"]); ok {
				allowed[key] = true
			}
		}
		out := make([]any, 0, len(arr))
		seen := map[string]bool{}
		for _, item := range arr {
			value, ok := normalizeScalar(item)
			if !ok {
				return nil, invalidf("字段 %s 的选项值类型不合法", label)
			}
			key, _ := scalarKey(value)
			if !allowed[key] {
				return nil, invalidf("字段 %s 包含无效选项", label)
			}
			if seen[key] {
				return nil, invalidf("字段 %s 包含重复选项", label)
			}
			seen[key] = true
			out = append(out, value)
		}
		return out, nil
	case "switch":
		v, ok := raw.(bool)
		if !ok {
			return nil, invalidf("字段 %s 必须为布尔值", label)
		}
		return v, nil
	case "date-picker", "datePicker", "time-picker", "timePicker":
		switch v := raw.(type) {
		case string:
			if len(v) > 200 {
				return nil, invalidf("字段 %s 的日期时间值过长", label)
			}
			return v, nil
		default:
			if f, ok := toFloat(raw); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
				return f, nil
			}
			return nil, invalidf("字段 %s 的日期时间值不合法", label)
		}
	case "hidden_location":
		return normalizeLocation(label, raw, locationPrecision(rule))
	default:
		return nil, invalidf("字段 %s 的类型不受支持", field)
	}
}

// locationPrecision 读取隐藏定位字段配置的经纬度小数位，默认 6 位。
func locationPrecision(rule map[string]any) int {
	if props, ok := rule["props"].(map[string]any); ok {
		if f, ok := toFloat(props["precision"]); ok && !math.IsNaN(f) && !math.IsInf(f, 0) &&
			f >= 0 && f <= 10 && math.Trunc(f) == f {
			return int(f)
		}
	}
	return DefaultLocationPrecision
}

// locationAllowsMissingCoordinates 判断定位降级来源是否允许不带坐标。
func locationAllowsMissingCoordinates(source string) bool {
	switch source {
	case "denied", "unavailable", "timeout", "unsupported":
		return true
	default:
		return false
	}
}

func normalizeLocation(label string, raw any, precision int) (map[string]any, error) {
	if precision < 0 || precision > 10 {
		precision = DefaultLocationPrecision
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, invalidf("字段 %s 必须为定位对象", label)
	}
	allowed := map[string]bool{
		"lat": true, "lng": true, "accuracy": true, "source": true, "capturedAt": true,
	}
	for key := range m {
		if !allowed[key] {
			return nil, invalidf("字段 %s 的定位对象包含不允许的属性: %s", label, key)
		}
	}
	source := "browser"
	if rawSource, exists := m["source"]; exists {
		s, ok := rawSource.(string)
		if !ok || !allowedLocationSources[s] {
			return nil, invalidf("字段 %s 的定位来源不合法", label)
		}
		source = s
	}
	out := map[string]any{"source": source}
	latRaw, hasLat := m["lat"]
	lngRaw, hasLng := m["lng"]
	if hasLat || hasLng {
		if !hasLat || !hasLng {
			return nil, invalidf("字段 %s 的定位必须同时包含 lat 与 lng", label)
		}
		lat, ok := toFloat(latRaw)
		if !ok || math.IsNaN(lat) || math.IsInf(lat, 0) || lat < -LocationMaxAbsoluteLat || lat > LocationMaxAbsoluteLat {
			return nil, invalidf("字段 %s 的纬度超出范围（-90 到 90）", label)
		}
		lng, ok := toFloat(lngRaw)
		if !ok || math.IsNaN(lng) || math.IsInf(lng, 0) || lng < -LocationMaxAbsoluteLng || lng > LocationMaxAbsoluteLng {
			return nil, invalidf("字段 %s 的经度超出范围（-180 到 180）", label)
		}
		out["lat"] = roundTo(lat, precision)
		out["lng"] = roundTo(lng, precision)
	} else if !locationAllowsMissingCoordinates(source) {
		return nil, invalidf("字段 %s 的定位缺少 lat 或 lng", label)
	}
	if rawAcc, exists := m["accuracy"]; exists && rawAcc != nil {
		acc, ok := toFloat(rawAcc)
		if !ok || math.IsNaN(acc) || math.IsInf(acc, 0) || acc < 0 || acc > LocationMaxAccuracyMeters {
			return nil, invalidf("字段 %s 的定位精度超出范围", label)
		}
		out["accuracy"] = roundTo(acc, 2)
	}
	if rawTime, exists := m["capturedAt"]; exists && rawTime != nil {
		ts, ok := toFloat(rawTime)
		if !ok || math.IsNaN(ts) || math.IsInf(ts, 0) || ts < 0 || ts > float64(LocationMaxAgeSecondsLimit) || math.Trunc(ts) != ts {
			return nil, invalidf("字段 %s 的定位时间戳不合法", label)
		}
		out["capturedAt"] = int64(ts)
	}
	return out, nil
}

func roundTo(v float64, decimals int) float64 {
	if decimals <= 0 {
		return math.Round(v)
	}
	p := math.Pow10(decimals)
	return math.Round(v*p) / p
}

func normalizeScalar(v any) (any, bool) {
	switch n := v.(type) {
	case string, bool:
		return n, true
	}
	if f, ok := toFloat(v); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f, true
	}
	return nil, false
}

func applyValidateRules(rule map[string]any, value any) error {
	label := fieldLabel(rule)
	arr, ok := toSlice(rule["validate"])
	if !ok {
		return nil
	}
	for _, item := range arr {
		vr, ok := item.(map[string]any)
		if !ok {
			continue
		}
		msg := func(def string) error {
			if custom, ok := vr["message"].(string); ok && strings.TrimSpace(custom) != "" {
				return invalidf("%s", custom)
			}
			return invalidf("%s", def)
		}
		if required, ok := vr["required"].(bool); ok && required && isEmptyValue(value) {
			return msg("字段 " + label + " 为必填项")
		}
		if vt, ok := vr["type"].(string); ok && !checkValidateType(vt, value) {
			return msg("字段 " + label + " 类型不符合要求")
		}
		if pattern, ok := vr["pattern"].(string); ok {
			s, isString := value.(string)
			if !isString {
				return msg("字段 " + label + " 格式不正确")
			}
			re, err := regexp.Compile(pattern)
			if err != nil || !re.MatchString(s) {
				return msg("字段 " + label + " 格式不正确")
			}
		}
		if ws, ok := vr["whitespace"].(bool); ok && ws {
			if s, isString := value.(string); isString && strings.TrimSpace(s) == "" {
				return msg("字段 " + label + " 不能为空白")
			}
		}
		if enumVals, exists := vr["enum"]; exists {
			allowed := map[string]bool{}
			if list, ok := toSlice(enumVals); ok {
				for _, e := range list {
					if key, ok := scalarKey(e); ok {
						allowed[key] = true
					}
				}
			}
			if key, ok := scalarKey(value); !ok || !allowed[key] {
				return msg("字段 " + label + " 不在允许的枚举值中")
			}
		}
		if err := applyLengthOrNumberRule(vr, value, label, msg); err != nil {
			return err
		}
	}
	return nil
}

func applyLengthOrNumberRule(vr map[string]any, value any, label string, msg func(string) error) error {
	check := func(kind string, limit float64, n float64) error {
		switch kind {
		case "min":
			if n < limit {
				return msg("字段 " + label + " 小于最小限制")
			}
		case "max":
			if n > limit {
				return msg("字段 " + label + " 超过最大限制")
			}
		case "len":
			if n != limit {
				return msg("字段 " + label + " 长度不符合要求")
			}
		}
		return nil
	}
	for _, kind := range []string{"min", "max", "len"} {
		raw, exists := vr[kind]
		if !exists {
			continue
		}
		limit, ok := toFloat(raw)
		if !ok {
			continue
		}
		switch v := value.(type) {
		case string:
			if err := check(kind, limit, float64(utf8.RuneCountInString(v))); err != nil {
				return err
			}
		case []any:
			if err := check(kind, limit, float64(len(v))); err != nil {
				return err
			}
		default:
			if n, ok := toFloat(value); ok {
				if kind == "len" {
					if n != limit {
						return msg("字段 " + label + " 长度不符合要求")
					}
				} else if err := check(kind, limit, n); err != nil {
					return err
				}
			} else {
				return msg("字段 " + label + " 的校验规则不适用于当前值")
			}
		}
	}
	return nil
}

func checkValidateType(vt string, value any) bool {
	switch vt {
	case "string":
		_, ok := value.(string)
		return ok
	case "number", "float":
		_, ok := toFloat(value)
		return ok
	case "integer":
		f, ok := toFloat(value)
		return ok && math.Trunc(f) == f
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "email":
		s, ok := value.(string)
		return ok && emailPresetRe.MatchString(s)
	case "url":
		s, ok := value.(string)
		if !ok {
			return false
		}
		u, err := url.Parse(s)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
	case "date":
		s, ok := value.(string)
		if !ok {
			return false
		}
		if _, err := time.Parse("2006-01-02", s); err == nil {
			return true
		}
		_, err := time.Parse(time.RFC3339, s)
		return err == nil
	case "enum":
		return true
	default:
		return false
	}
}

func isEmptyValue(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	default:
		return false
	}
}

func applyPresets(rule map[string]any, settings map[string]any, field string, value any) error {
	if s, ok := value.(string); ok && s == "" {
		return nil
	}
	preset := ""
	if settings != nil {
		if raw, ok := settings["fieldPresets"].(map[string]any); ok {
			if p, ok := raw[field].(string); ok {
				preset = p
			}
		}
	}
	if preset == "" {
		if props, ok := rule["props"].(map[string]any); ok {
			if t, ok := props["type"].(string); ok {
				switch t {
				case "email":
					preset = "email"
				case "tel":
					preset = "phone"
				}
			}
		}
	}
	if preset == "" {
		return nil
	}
	s, ok := value.(string)
	if !ok {
		return invalidf("字段 %s 的预设校验要求字符串值", fieldLabel(rule))
	}
	switch preset {
	case "phone":
		if !phonePresetRe.MatchString(s) {
			return invalidf("字段 %s 不是合法的手机号", fieldLabel(rule))
		}
	case "email":
		if !emailPresetRe.MatchString(s) {
			return invalidf("字段 %s 不是合法的邮箱", fieldLabel(rule))
		}
	case "id_card":
		if !validateIDCard(s) {
			return invalidf("字段 %s 不是合法的身份证号", fieldLabel(rule))
		}
	default:
		return invalidf("字段 %s 的预设类型不受支持", fieldLabel(rule))
	}
	return nil
}

// validateIDCard 校验 18 位居民身份证号（含校验位与出生日期）。
func validateIDCard(raw string) bool {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if len(s) != 18 {
		return false
	}
	weights := []int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	sum := 0
	for i := 0; i < 17; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		sum += int(s[i]-'0') * weights[i]
	}
	check := "10X98765432"[sum%11]
	if s[17] != check {
		return false
	}
	_, err := time.Parse("20060102", s[6:14])
	return err == nil
}
