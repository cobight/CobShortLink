package form

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// canonicalRuleType 将历史规则类型别名统一为逻辑字段类型。
func canonicalRuleType(raw any) string {
	s, _ := raw.(string)
	switch s {
	case "input-number", "inputNumber":
		return "number"
	case "date-picker":
		return "datePicker"
	case "time-picker":
		return "timePicker"
	default:
		return s
	}
}

func ruleTypeOf(rule map[string]any) string {
	if rule == nil {
		return ""
	}
	return canonicalRuleType(rule["type"])
}

func scalarText(v any) string {
	switch n := v.(type) {
	case nil:
		return ""
	case string:
		return n
	case bool:
		if n {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(n), 'f', -1, 64)
	case int:
		return strconv.Itoa(n)
	case int64:
		return strconv.FormatInt(n, 10)
	case json.Number:
		return n.String()
	}
	if f, ok := toFloat(v); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	b, err := json.Marshal(v)
	if err == nil {
		return string(b)
	}
	return fmt.Sprint(v)
}

func optionItems(rule map[string]any) []map[string]any {
	if rule == nil {
		return nil
	}
	var raw any
	if v, ok := rule["options"]; ok {
		raw = v
	} else if props, ok := rule["props"].(map[string]any); ok {
		if v, ok := props["options"]; ok {
			raw = v
		} else if v, ok := props["columns"]; ok {
			raw = v
		}
	}
	items, ok := toSlice(raw)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func optionLabel(rule map[string]any, value any) (string, bool) {
	key, ok := scalarKey(value)
	if !ok {
		return "", false
	}
	for _, opt := range optionItems(rule) {
		optKey, ok := scalarKey(opt["value"])
		if !ok || optKey != key {
			continue
		}
		label := scalarText(opt["label"])
		if strings.TrimSpace(label) == "" {
			label = scalarText(opt["value"])
		}
		return label, true
	}
	return "", false
}

func locationSourceLabel(source string) string {
	switch source {
	case "browser":
		return "浏览器定位"
	case "manual":
		return "手动填写"
	default:
		return ""
	}
}

// formatLocationValue 与公开页/后台展示一致，格式化定位字段的坐标、精度或降级状态。
func formatLocationValue(value any) string {
	m, ok := value.(map[string]any)
	if !ok || m == nil {
		return "未采集"
	}
	source, _ := m["source"].(string)
	lat, latOK := toFloat(m["lat"])
	lng, lngOK := toFloat(m["lng"])
	latValid := latOK && lat >= -LocationMaxAbsoluteLat && lat <= LocationMaxAbsoluteLat
	lngValid := lngOK && lng >= -LocationMaxAbsoluteLng && lng <= LocationMaxAbsoluteLng
	if latValid && lngValid {
		text := fmt.Sprintf("纬度 %s, 经度 %s", strconv.FormatFloat(lat, 'f', -1, 64), strconv.FormatFloat(lng, 'f', -1, 64))
		if acc, ok := toFloat(m["accuracy"]); ok && acc >= 0 {
			text += fmt.Sprintf("（±%s 米）", strconv.FormatFloat(acc, 'f', -1, 64))
		}
		if label := locationSourceLabel(source); label != "" {
			text += " · " + label
		}
		return text
	}
	switch source {
	case "denied":
		return "用户拒绝定位（降级）"
	case "unavailable":
		return "定位不可用（降级）"
	case "timeout":
		return "定位超时（降级）"
	case "unsupported":
		return "当前环境不支持定位（降级）"
	case "manual":
		return "未提供经纬度（手动填写）"
	case "browser":
		return "浏览器定位缺少坐标（降级）"
	default:
		return "未采集"
	}
}

// FormatSubmissionValue 按提交快照规则格式化字段值，供通知摘要与 XLSX 导出复用。
func FormatSubmissionValue(rule map[string]any, value any) string {
	if value == nil {
		return ""
	}
	typeName := ruleTypeOf(rule)
	switch typeName {
	case "hidden_location":
		return formatLocationValue(value)
	case "select", "radio":
		if label, ok := optionLabel(rule, value); ok {
			return label
		}
		return scalarText(value)
	case "checkbox":
		items, ok := toSlice(value)
		if !ok {
			return scalarText(value)
		}
		if len(items) == 0 {
			return "未选择"
		}
		labels := make([]string, 0, len(items))
		for _, item := range items {
			if label, ok := optionLabel(rule, item); ok {
				labels = append(labels, label)
			} else {
				labels = append(labels, scalarText(item))
			}
		}
		return strings.Join(labels, "、")
	case "switch":
		v, ok := value.(bool)
		if !ok {
			return scalarText(value)
		}
		props, _ := rule["props"].(map[string]any)
		if v {
			if text, _ := props["activeText"].(string); strings.TrimSpace(text) != "" {
				return text
			}
			return "是"
		}
		if text, _ := props["inactiveText"].(string); strings.TrimSpace(text) != "" {
			return text
		}
		return "否"
	default:
		return scalarText(value)
	}
}

// fieldDisplayText 将提交数据中的字段值转成单行文本，便于 Markdown 列表展示。
func fieldDisplayText(text string) string {
	replacer := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")
	return strings.TrimSpace(replacer.Replace(text))
}
