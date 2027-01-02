package form

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

// 表单规则 JSON 的当前版本与安全限制。
const (
	CurrentSchemaVersion       = 1
	MaxSchemaBytes             = 64 * 1024
	MaxSchemaFields            = 100
	MaxOptionsPerField         = 200
	MaxValidateRulesPerField   = 50
	MaxPatternLength           = 512
	MaxSubmissionBytes         = 128 * 1024
	MaxTextFieldLength         = 5000
	MaxStringValueLength       = 500
	DefaultLocationPrecision   = 6
	LocationMaxAbsoluteLat     = 90
	LocationMaxAbsoluteLng     = 180
	LocationMaxAccuracyMeters  = 1000000
	LocationMaxAgeSecondsLimit = int64(1) << 40
)

var (
	fieldKeyRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

	allowedRuleTypes = map[string]bool{
		"input":           true,
		"textarea":        true,
		"input-number":    true,
		"number":          true,
		"select":          true,
		"radio":           true,
		"checkbox":        true,
		"switch":          true,
		"date-picker":     true,
		"datePicker":      true,
		"time-picker":     true,
		"timePicker":      true,
		"hidden_location": true,
	}

	allowedRuleKeys = map[string]bool{
		"type": true, "field": true, "name": true, "title": true, "info": true,
		"props": true, "validate": true, "options": true, "hidden": true,
		"display": true, "className": true, "style": true, "native": true,
		"children": true,
	}

	allowedStyleKeys = map[string]bool{
		"width": true, "minWidth": true, "maxWidth": true, "height": true,
		"margin": true, "marginTop": true, "marginBottom": true, "marginLeft": true,
		"marginRight": true, "padding": true, "display": true, "textAlign": true,
	}

	allowedPropKeys = map[string]string{
		"placeholder": "string", "type": "string", "autocomplete": "string",
		"inputmode": "string", "name": "string", "format": "string",
		"valueFormat": "string", "activeText": "string", "inactiveText": "string",
		"leftIcon": "string", "rightIcon": "string", "clearIcon": "string",
		"size": "string", "align": "string", "buttonSize": "string",
		"icon": "string", "checkedColor": "string", "uncheckedColor": "string",
		"labelField": "string", "valueField": "string", "direction": "string",
		"shape":    "string",
		"disabled": "bool", "readonly": "bool", "clearable": "bool",
		"showWordLimit": "bool", "filterable": "bool", "multiple": "bool",
		"allowCreate": "bool", "collapseTags": "bool", "controls": "bool",
		"border": "bool", "isLink": "bool", "clickable": "bool",
		"showPlus": "bool", "showMinus": "bool",
		"maxlength": "number", "minlength": "number", "rows": "number",
		"max": "number", "min": "number", "step": "number",
		"precision": "number", "decimalLength": "number",
		"activeValue": "scalar", "inactiveValue": "scalar",
		"options": "options", "columns": "options",
		"autosize": "autosize",
		// allowManual 用于隐藏定位字段：浏览器定位失败时是否允许手动填写经纬度。
		"allowManual": "bool",
	}

	allowedValidateKeys = map[string]bool{
		"required": true, "type": true, "min": true, "max": true,
		"len": true, "pattern": true, "message": true, "trigger": true,
		"whitespace": true, "enum": true,
	}

	allowedValidateTypes = map[string]bool{
		"string": true, "number": true, "integer": true, "float": true,
		"boolean": true, "array": true, "object": true, "email": true,
		"url": true, "date": true, "enum": true,
	}

	allowedSettingsKeys = map[string]bool{
		"submitText": true, "successMessage": true, "allowEdit": true,
		"fieldPresets": true, "theme": true, "geofence": true,
		"clientRestriction": true,
	}

	formThemeRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

	allowedPresets = map[string]bool{
		"phone": true, "id_card": true, "email": true,
	}

	allowedLocationSources = map[string]bool{
		"browser": true, "manual": true, "denied": true, "unavailable": true,
		"timeout": true, "unsupported": true,
	}
)

// DefaultSchema 返回空规则结构的合法默认 schema。
func DefaultSchema() model.FormSchema {
	return model.FormSchema{
		Version:  CurrentSchemaVersion,
		Rules:    []map[string]any{},
		Settings: map[string]any{},
	}
}

// ParseSchema 解析 fields_json 原始内容并执行白名单校验。
// 顶层仅允许 version、rules、settings；未知顶层字段直接拒绝。
func ParseSchema(raw []byte) (model.FormSchema, error) {
	empty := DefaultSchema()
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return empty, model.NewError("invalid_argument", "表单规则 JSON 不能为空")
	}
	if len(trimmed) > MaxSchemaBytes {
		return empty, model.NewError("invalid_argument", fmt.Sprintf("表单规则 JSON 不能超过 %d 字节", MaxSchemaBytes))
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &top); err != nil {
		return empty, model.NewError("invalid_argument", "表单规则 JSON 格式不合法")
	}
	for key := range top {
		if key != "version" && key != "rules" && key != "settings" {
			return empty, model.NewError("invalid_argument", "表单规则包含不允许的顶层字段: "+key)
		}
	}
	if _, ok := top["version"]; !ok {
		return empty, model.NewError("invalid_argument", "表单规则缺少 version 字段")
	}
	if _, ok := top["rules"]; !ok {
		return empty, model.NewError("invalid_argument", "表单规则缺少 rules 字段")
	}
	if rawRules, ok := top["rules"]; ok && strings.TrimSpace(string(rawRules)) == "null" {
		return empty, model.NewError("invalid_argument", "表单规则 rules 不能为 null")
	}
	var schema model.FormSchema
	if err := json.Unmarshal(trimmed, &schema); err != nil {
		return empty, model.NewError("invalid_argument", "表单规则 JSON 字段格式不合法")
	}
	if schema.Rules == nil {
		schema.Rules = []map[string]any{}
	}
	if schema.Settings == nil {
		schema.Settings = map[string]any{}
	}
	if err := ValidateSchema(schema); err != nil {
		return empty, err
	}
	return schema, nil
}

// ValidateSchema 校验表单规则包装结构（{version, rules, settings}）及所有字段规则。
func ValidateSchema(schema model.FormSchema) error {
	if schema.Version != CurrentSchemaVersion {
		return invalidf("表单规则 version 只能是 %d", CurrentSchemaVersion)
	}
	if len(schema.Rules) > MaxSchemaFields {
		return invalidf("表单字段数量不能超过 %d 个", MaxSchemaFields)
	}
	fieldSet := map[string]bool{}
	usedNames := map[string]bool{}
	for i, rule := range schema.Rules {
		prefix := fmt.Sprintf("第 %d 个字段", i+1)
		if rule == nil {
			return invalidf("%s规则不能为空", prefix)
		}
		for key := range rule {
			if !allowedRuleKeys[key] {
				return invalidf("%s包含不允许的属性: %s", prefix, key)
			}
		}
		ruleType, ok := rule["type"].(string)
		if !ok || !allowedRuleTypes[ruleType] {
			return invalidf("%s的 type 不合法", prefix)
		}
		field, ok := rule["field"].(string)
		if !ok || !fieldKeyRe.MatchString(field) {
			return invalidf("%s的 field 必须为字母开头、仅含字母数字下划线的 1-64 位标识", prefix)
		}
		prefix = fmt.Sprintf("字段 %s", field)
		if fieldSet[field] || usedNames[field] {
			return invalidf("字段 field/name 重复: %s", field)
		}
		if ruleType == "hidden_location" && ruleHasRequired(rule) {
			return invalidf("%s为隐藏定位字段，不支持必填校验", prefix)
		}
		fieldSet[field] = true
		usedNames[field] = true
		if nameRaw, exists := rule["name"]; exists {
			name, ok := nameRaw.(string)
			if !ok || !fieldKeyRe.MatchString(name) {
				return invalidf("%s的 name 必须为字母开头、仅含字母数字下划线的 1-64 位标识", prefix)
			}
			if name != field {
				if usedNames[name] {
					return invalidf("%s的 name 与其他字段重复: %s", prefix, name)
				}
				usedNames[name] = true
			}
		}
		if v, exists := rule["title"]; exists {
			s, ok := v.(string)
			if !ok || len([]rune(s)) > 200 {
				return invalidf("%s的 title 必须为不超过 200 字符的字符串", prefix)
			}
		}
		if v, exists := rule["info"]; exists {
			s, ok := v.(string)
			if !ok || len([]rune(s)) > 500 {
				return invalidf("%s的 info 必须为不超过 500 字符的字符串", prefix)
			}
		}
		if v, exists := rule["className"]; exists {
			s, ok := v.(string)
			if !ok || len(s) > 200 {
				return invalidf("%s的 className 必须为不超过 200 字符的字符串", prefix)
			}
		}
		for _, boolKey := range []string{"hidden", "display", "native"} {
			if v, exists := rule[boolKey]; exists {
				if _, ok := v.(bool); !ok {
					return invalidf("%s的 %s 必须为布尔值", prefix, boolKey)
				}
			}
		}
		if v, exists := rule["style"]; exists {
			if err := validateStyle(v, prefix); err != nil {
				return err
			}
		}
		if v, exists := rule["children"]; exists {
			arr, ok := toSlice(v)
			if !ok || len(arr) > 0 {
				return invalidf("%s的 children 当前仅允许空数组（暂不支持嵌套字段）", prefix)
			}
		}
		if v, exists := rule["props"]; exists {
			if err := validateProps(v, prefix); err != nil {
				return err
			}
		}
		var topOptions []any
		if v, exists := rule["options"]; exists {
			arr, err := validateOptions(v, prefix)
			if err != nil {
				return err
			}
			topOptions = arr
		}
		if ruleType == "select" || ruleType == "radio" || ruleType == "checkbox" {
			if _, err := ruleOptions(rule); err != nil {
				return invalidf("%s必须配置非空 options 选项", prefix)
			}
			if len(topOptions) == 0 {
				if opts, err := ruleOptions(rule); err != nil || len(opts) == 0 {
					return invalidf("%s必须配置非空 options 选项", prefix)
				}
			}
		}
		if v, exists := rule["validate"]; exists {
			if err := validateRules(v, prefix); err != nil {
				return err
			}
		}
	}
	if schema.Settings != nil {
		for key := range schema.Settings {
			if !allowedSettingsKeys[key] {
				return invalidf("表单 settings 包含不允许的属性: %s", key)
			}
		}
		if v, exists := schema.Settings["submitText"]; exists {
			s, ok := v.(string)
			if !ok || len([]rune(s)) > 100 {
				return invalidf("settings.submitText 必须为不超过 100 字符的字符串")
			}
		}
		if v, exists := schema.Settings["successMessage"]; exists {
			s, ok := v.(string)
			if !ok || len([]rune(s)) > 500 {
				return invalidf("settings.successMessage 必须为不超过 500 字符的字符串")
			}
		}
		if v, exists := schema.Settings["allowEdit"]; exists {
			if _, ok := v.(bool); !ok {
				return invalidf("settings.allowEdit 必须为布尔值")
			}
		}
		if v, exists := schema.Settings["theme"]; exists {
			s, ok := v.(string)
			if !ok || !formThemeRe.MatchString(s) {
				return invalidf("settings.theme 必须为小写字母开头的 1-32 位主题标识")
			}
		}
		if v, exists := schema.Settings["fieldPresets"]; exists {
			presets, ok := v.(map[string]any)
			if !ok {
				return invalidf("settings.fieldPresets 必须为对象")
			}
			for field, presetRaw := range presets {
				if !fieldKeyRe.MatchString(field) || !fieldSet[field] {
					return invalidf("settings.fieldPresets 引用了不存在的字段: %s", field)
				}
				preset, ok := presetRaw.(string)
				if !ok || !allowedPresets[preset] {
					return invalidf("字段 %s 的预设不合法: %v", field, presetRaw)
				}
			}
		}
		if v, exists := schema.Settings["geofence"]; exists {
			if err := validateGeofenceSetting(v); err != nil {
				return err
			}
		}
		if v, exists := schema.Settings["clientRestriction"]; exists {
			normalized, err := normalizeClientRestrictionSetting(v)
			if err != nil {
				return err
			}
			// 将去重后的白名单回写到 settings，保证新旧配置在持久化与比较时保持一致。
			schema.Settings["clientRestriction"] = normalized
		}
	}
	return nil
}

func validateStyle(v any, prefix string) error {
	m, ok := v.(map[string]any)
	if !ok || len(m) > 50 {
		return invalidf("%s的 style 必须为不超过 50 项的样式对象", prefix)
	}
	for key, val := range m {
		if !allowedStyleKeys[key] {
			return invalidf("%s的 style 包含不允许的属性: %s", prefix, key)
		}
		switch val.(type) {
		case string, bool, float64, float32, int, int64, int32, json.Number:
		default:
			return invalidf("%s的 style.%s 只能是字符串、数字或布尔值", prefix, key)
		}
	}
	return nil
}

func validateProps(v any, prefix string) error {
	m, ok := v.(map[string]any)
	if !ok {
		return invalidf("%s的 props 必须为对象", prefix)
	}
	for key, val := range m {
		kind, ok := allowedPropKeys[key]
		if !ok {
			return invalidf("%s的 props 包含不允许的属性: %s", prefix, key)
		}
		switch kind {
		case "string":
			s, ok := val.(string)
			if !ok {
				return invalidf("%s的 props.%s 必须为字符串", prefix, key)
			}
			if len(s) > 500 {
				return invalidf("%s的 props.%s 长度不能超过 500", prefix, key)
			}
		case "bool":
			if _, ok := val.(bool); !ok {
				return invalidf("%s的 props.%s 必须为布尔值", prefix, key)
			}
		case "number":
			f, ok := toFloat(val)
			if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
				return invalidf("%s的 props.%s 必须为有效数字", prefix, key)
			}
			switch key {
			case "precision", "decimalLength":
				if f < 0 || f > 10 || math.Trunc(f) != f {
					return invalidf("%s的 props.%s 必须为 0-10 的整数", prefix, key)
				}
			case "maxlength", "minlength", "rows":
				if f < 0 || math.Trunc(f) != f {
					return invalidf("%s的 props.%s 必须为非负整数", prefix, key)
				}
			case "step":
				if f < 0 {
					return invalidf("%s的 props.%s 不能为负数", prefix, key)
				}
			}
		case "scalar":
			if _, ok := scalarKey(val); !ok {
				return invalidf("%s的 props.%s 只能为字符串、数字或布尔值", prefix, key)
			}
		case "options":
			if _, err := validateOptions(val, prefix+" 的 props."+key); err != nil {
				return err
			}
		case "autosize":
			if _, ok := val.(bool); ok {
				continue
			}
			am, ok := val.(map[string]any)
			if !ok || len(am) > 10 {
				return invalidf("%s的 props.%s 只能为布尔值或对象", prefix, key)
			}
			for ak, av := range am {
				if ak != "minRows" && ak != "maxRows" {
					return invalidf("%s的 props.%s 包含不允许的属性: %s", prefix, key, ak)
				}
				f, ok := toFloat(av)
				if !ok || f < 0 || math.Trunc(f) != f {
					return invalidf("%s的 props.%s.%s 必须为非负整数", prefix, key, ak)
				}
			}
		}
	}
	return nil
}

func validateOptions(v any, prefix string) ([]any, error) {
	arr, ok := toSlice(v)
	if !ok {
		return nil, invalidf("%s的 options 必须为数组", prefix)
	}
	if len(arr) > MaxOptionsPerField {
		return nil, invalidf("%s的 options 数量不能超过 %d", prefix, MaxOptionsPerField)
	}
	seen := map[string]bool{}
	for i, item := range arr {
		opt, ok := item.(map[string]any)
		if !ok {
			return nil, invalidf("%s的 options[%d] 必须为对象", prefix, i)
		}
		for key := range opt {
			if key != "label" && key != "value" && key != "disabled" {
				return nil, invalidf("%s的 options[%d] 包含不允许的属性: %s", prefix, i, key)
			}
		}
		label, ok := opt["label"].(string)
		if !ok || len([]rune(label)) > 200 {
			return nil, invalidf("%s的 options[%d].label 必须为不超过 200 字符的字符串", prefix, i)
		}
		value, exists := opt["value"]
		if !exists {
			return nil, invalidf("%s的 options[%d] 缺少 value", prefix, i)
		}
		key, ok := scalarKey(value)
		if !ok {
			return nil, invalidf("%s的 options[%d].value 只能为字符串、数字或布尔值", prefix, i)
		}
		if seen[key] {
			return nil, invalidf("%s的 options 存在重复 value: %v", prefix, value)
		}
		seen[key] = true
		if disabled, exists := opt["disabled"]; exists {
			if _, ok := disabled.(bool); !ok {
				return nil, invalidf("%s的 options[%d].disabled 必须为布尔值", prefix, i)
			}
		}
	}
	return arr, nil
}

func validateRules(v any, prefix string) error {
	arr, ok := toSlice(v)
	if !ok {
		return invalidf("%s的 validate 必须为数组", prefix)
	}
	if len(arr) > MaxValidateRulesPerField {
		return invalidf("%s的 validate 规则数量不能超过 %d", prefix, MaxValidateRulesPerField)
	}
	for i, item := range arr {
		rule, ok := item.(map[string]any)
		if !ok {
			return invalidf("%s的 validate[%d] 必须为对象", prefix, i)
		}
		for key := range rule {
			if !allowedValidateKeys[key] {
				return invalidf("%s的 validate[%d] 包含不允许的属性: %s", prefix, i, key)
			}
		}
		for _, boolKey := range []string{"required", "whitespace"} {
			if val, exists := rule[boolKey]; exists {
				if _, ok := val.(bool); !ok {
					return invalidf("%s的 validate[%d].%s 必须为布尔值", prefix, i, boolKey)
				}
			}
		}
		if val, exists := rule["type"]; exists {
			s, ok := val.(string)
			if !ok || !allowedValidateTypes[s] {
				return invalidf("%s的 validate[%d].type 不合法", prefix, i)
			}
		}
		for _, numKey := range []string{"min", "max", "len"} {
			if val, exists := rule[numKey]; exists {
				f, ok := toFloat(val)
				if !ok || f < 0 || math.IsNaN(f) || math.IsInf(f, 0) {
					return invalidf("%s的 validate[%d].%s 必须为非负数字", prefix, i, numKey)
				}
			}
		}
		if val, exists := rule["pattern"]; exists {
			s, ok := val.(string)
			if !ok || len(s) > MaxPatternLength {
				return invalidf("%s的 validate[%d].pattern 必须为不超过 %d 字符的字符串", prefix, i, MaxPatternLength)
			}
			if _, err := regexp.Compile(s); err != nil {
				return invalidf("%s的 validate[%d].pattern 不是合法正则: %v", prefix, i, err)
			}
		}
		if val, exists := rule["message"]; exists {
			s, ok := val.(string)
			if !ok || len([]rune(s)) > 500 {
				return invalidf("%s的 validate[%d].message 必须为不超过 500 字符的字符串", prefix, i)
			}
		}
		if val, exists := rule["trigger"]; exists {
			switch tv := val.(type) {
			case string:
				if len(tv) > 32 {
					return invalidf("%s的 validate[%d].trigger 过长", prefix, i)
				}
			default:
				arr, ok := toSlice(val)
				if !ok || len(arr) > 10 {
					return invalidf("%s的 validate[%d].trigger 必须为字符串或字符串数组", prefix, i)
				}
				for _, item := range arr {
					if s, ok := item.(string); !ok || len(s) > 32 {
						return invalidf("%s的 validate[%d].trigger 必须为字符串或字符串数组", prefix, i)
					}
				}
			}
		}
		if val, exists := rule["enum"]; exists {
			arr, ok := toSlice(val)
			if !ok || len(arr) > MaxOptionsPerField {
				return invalidf("%s的 validate[%d].enum 必须为不超过 %d 项的数组", prefix, i, MaxOptionsPerField)
			}
			for _, item := range arr {
				if _, ok := scalarKey(item); !ok {
					return invalidf("%s的 validate[%d].enum 只能包含字符串、数字或布尔值", prefix, i)
				}
			}
		}
	}
	return nil
}

// ruleOptions 返回字段规则中声明的选项列表，兼容顶层 options 与 props.options/columns。
func ruleOptions(rule map[string]any) ([]any, error) {
	if v, ok := rule["options"]; ok {
		return validateOptions(v, "字段 "+fmt.Sprint(rule["field"]))
	}
	if props, ok := rule["props"].(map[string]any); ok {
		if v, ok := props["options"]; ok {
			return validateOptions(v, "字段 "+fmt.Sprint(rule["field"]))
		}
		if v, ok := props["columns"]; ok {
			return validateOptions(v, "字段 "+fmt.Sprint(rule["field"]))
		}
	}
	return nil, nil
}

func invalidf(format string, args ...any) error {
	return model.NewError("invalid_argument", fmt.Sprintf(format, args...))
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func toInt(v any) (int, bool) {
	f, ok := toFloat(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, false
	}
	if f < -1e15 || f > 1e15 {
		return 0, false
	}
	return int(f), true
}

func toSlice(v any) ([]any, bool) {
	if v == nil {
		return nil, false
	}
	if arr, ok := v.([]any); ok {
		return arr, true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	out := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		out[i] = rv.Index(i).Interface()
	}
	return out, true
}

func scalarKey(v any) (string, bool) {
	switch n := v.(type) {
	case string:
		return "s:" + n, true
	case bool:
		if n {
			return "b:true", true
		}
		return "b:false", true
	}
	if f, ok := toFloat(v); ok {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return "", false
		}
		return "n:" + strconv.FormatFloat(f, 'g', -1, 64), true
	}
	return "", false
}
