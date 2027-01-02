package form

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
)

func validSchemaForTest() model.FormSchema {
	return model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{
				"type": "input", "field": "name", "title": "姓名", "name": "name",
				"props": map[string]any{"placeholder": "请输入姓名", "maxlength": 50},
				"validate": []any{
					map[string]any{"required": true, "message": "请输入姓名", "trigger": "blur"},
					map[string]any{"min": 2, "max": 50},
					map[string]any{"pattern": `^[\p{Han}A-Za-z ]+$`, "message": "姓名格式不正确"},
				},
			},
			{
				"type": "select", "field": "gender", "title": "性别",
				"options": []any{
					map[string]any{"label": "男", "value": "M"},
					map[string]any{"label": "女", "value": "F"},
				},
			},
			{
				"type": "input-number", "field": "age", "title": "年龄",
				"props": map[string]any{"min": 0, "max": 150},
			},
			{
				"type": "hidden_location", "field": "location", "title": "定位",
			},
		},
		Settings: map[string]any{
			"submitText":     "提交",
			"successMessage": "提交成功",
			"allowEdit":      true,
			"fieldPresets":   map[string]any{"name": "email"},
		},
	}
}

func TestDefaultSchemaAndParseValid(t *testing.T) {
	def := DefaultSchema()
	if def.Version != CurrentSchemaVersion || len(def.Rules) != 0 || len(def.Settings) != 0 {
		t.Fatalf("默认规则异常: %+v", def)
	}
	if err := ValidateSchema(def); err != nil {
		t.Fatalf("默认规则应合法: %v", err)
	}
	schema := validSchemaForTest()
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseSchema(raw)
	if err != nil {
		t.Fatalf("合法规则解析失败: %v", err)
	}
	if parsed.Version != 1 || len(parsed.Rules) != 4 {
		t.Fatalf("解析结果异常: %+v", parsed)
	}
	if parsed.Rules[0]["field"] != "name" || parsed.Settings["submitText"] != "提交" {
		t.Fatalf("解析内容异常: %+v", parsed)
	}
}

func TestParseSchemaRejectsInvalidWrapper(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", "   "},
		{"invalid json", "{"},
		{"null", "null"},
		{"unknown top key", `{"version":1,"rules":[],"settings":{},"extra":1}`},
		{"missing version", `{"rules":[],"settings":{}}`},
		{"missing rules", `{"version":1,"settings":{}}`},
		{"null rules", `{"version":1,"rules":null,"settings":{}}`},
		{"wrong version", `{"version":2,"rules":[],"settings":{}}`},
		{"rules not array", `{"version":1,"rules":{},"settings":{}}`},
		{"settings not object", `{"version":1,"rules":[],"settings":[]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ParseSchema([]byte(c.raw)); err == nil || model.ErrorCode(err) != "invalid_argument" {
				t.Fatalf("期望 invalid_argument，得到 %v", err)
			}
		})
	}
	oversize := `{"version":1,"rules":[],"settings":{"submitText":"` + strings.Repeat("a", MaxSchemaBytes) + `"}}`
	if _, err := ParseSchema([]byte(oversize)); err == nil || !strings.Contains(err.Error(), "不能超过") {
		t.Fatalf("超限规则应被拒绝: %v", err)
	}
}

func TestValidateSchemaRules(t *testing.T) {
	base := func() model.FormSchema { return validSchemaForTest() }
	cases := []struct {
		name   string
		mutate func(s *model.FormSchema)
	}{
		{"duplicate field", func(s *model.FormSchema) {
			s.Rules[1]["field"] = "name"
		}},
		{"invalid field key", func(s *model.FormSchema) {
			s.Rules[0]["field"] = "1-name"
		}},
		{"field key too long", func(s *model.FormSchema) {
			s.Rules[0]["field"] = "a" + strings.Repeat("b", 64)
		}},
		{"invalid name", func(s *model.FormSchema) {
			s.Rules[0]["name"] = "bad-name"
		}},
		{"duplicate name", func(s *model.FormSchema) {
			s.Rules[0]["name"] = "gender"
		}},
		{"unknown rule key", func(s *model.FormSchema) {
			s.Rules[0]["html"] = "<script>"
		}},
		{"unknown type", func(s *model.FormSchema) {
			s.Rules[0]["type"] = "html"
		}},
		{"too many fields", func(s *model.FormSchema) {
			s.Rules = make([]map[string]any, 0, MaxSchemaFields+1)
			for i := 0; i <= MaxSchemaFields; i++ {
				s.Rules = append(s.Rules, map[string]any{"type": "input", "field": "f" + strings.Repeat("a", 1) + string(rune('a'+i%26)) + itoaForTest(i)})
			}
		}},
		{"unknown props", func(s *model.FormSchema) {
			s.Rules[0]["props"] = map[string]any{"onClick": "alert(1)"}
		}},
		{"bad props type", func(s *model.FormSchema) {
			s.Rules[0]["props"] = map[string]any{"maxlength": "50"}
		}},
		{"unknown style", func(s *model.FormSchema) {
			s.Rules[0]["style"] = map[string]any{"backgroundImage": "url(x)"}
		}},
		{"non-empty children", func(s *model.FormSchema) {
			s.Rules[0]["children"] = []any{map[string]any{"type": "input", "field": "nested"}}
		}},
		{"select without options", func(s *model.FormSchema) {
			delete(s.Rules[1], "options")
		}},
		{"duplicate option value", func(s *model.FormSchema) {
			s.Rules[1]["options"] = []any{
				map[string]any{"label": "男", "value": "M"},
				map[string]any{"label": "女", "value": "M"},
			}
		}},
		{"too many options", func(s *model.FormSchema) {
			opts := make([]any, 0, MaxOptionsPerField+1)
			for i := 0; i <= MaxOptionsPerField; i++ {
				opts = append(opts, map[string]any{"label": "选项", "value": "v" + itoaForTest(i)})
			}
			s.Rules[1]["options"] = opts
		}},
		{"validate unknown key", func(s *model.FormSchema) {
			s.Rules[0]["validate"] = []any{map[string]any{"required": true, "validator": "x"}}
		}},
		{"validate bad type", func(s *model.FormSchema) {
			s.Rules[0]["validate"] = []any{map[string]any{"type": "phone"}}
		}},
		{"validate invalid regex", func(s *model.FormSchema) {
			s.Rules[0]["validate"] = []any{map[string]any{"pattern": "("}}
		}},
		{"validate pattern too long", func(s *model.FormSchema) {
			s.Rules[0]["validate"] = []any{map[string]any{"pattern": strings.Repeat("a", MaxPatternLength+1)}}
		}},
		{"validate negative min", func(s *model.FormSchema) {
			s.Rules[0]["validate"] = []any{map[string]any{"min": -1}}
		}},
		{"settings unknown key", func(s *model.FormSchema) {
			s.Settings["unknownSetting"] = "x"
		}},
		{"settings preset missing field", func(s *model.FormSchema) {
			s.Settings["fieldPresets"] = map[string]any{"not_exist": "phone"}
		}},
		{"settings invalid preset", func(s *model.FormSchema) {
			s.Settings["fieldPresets"] = map[string]any{"name": "unknown"}
		}},
		{"settings allowEdit wrong type", func(s *model.FormSchema) {
			s.Settings["allowEdit"] = "yes"
		}},
		{"hidden location required", func(s *model.FormSchema) {
			for _, rule := range s.Rules {
				if rule["type"] == "hidden_location" {
					rule["validate"] = []any{map[string]any{"required": true}}
				}
			}
		}},
		{"hidden location invalid allowManual", func(s *model.FormSchema) {
			for _, rule := range s.Rules {
				if rule["type"] == "hidden_location" {
					rule["props"] = map[string]any{"allowManual": "yes"}
				}
			}
		}},
		{"hidden location invalid precision", func(s *model.FormSchema) {
			for _, rule := range s.Rules {
				if rule["type"] == "hidden_location" {
					rule["props"] = map[string]any{"precision": 11}
				}
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := base()
			c.mutate(&s)
			err := ValidateSchema(s)
			if err == nil || model.ErrorCode(err) != "invalid_argument" {
				t.Fatalf("期望 invalid_argument，得到 %v", err)
			}
		})
	}
}

func TestValidateSchemaSettingsTheme(t *testing.T) {
	for _, theme := range []string{"blue", "sakura", "dark", "white", "mint", "orange"} {
		s := model.FormSchema{Version: 1, Rules: []map[string]any{}, Settings: map[string]any{"theme": theme}}
		if err := ValidateSchema(s); err != nil {
			t.Fatalf("合法主题 %q 应通过: %v", theme, err)
		}
	}
	badThemes := []any{"", "Blue", "dark mode", "1dark", "a" + strings.Repeat("b", 32), 123, true}
	for _, theme := range badThemes {
		s := model.FormSchema{Version: 1, Rules: []map[string]any{}, Settings: map[string]any{"theme": theme}}
		if err := ValidateSchema(s); err == nil || model.ErrorCode(err) != "invalid_argument" {
			t.Fatalf("非法主题 %#v 应拒绝: %v", theme, err)
		}
	}
	// 带 theme 的模板规则可通过 ParseSchema 往返。
	raw := []byte(`{"version":1,"rules":[],"settings":{"theme":"sakura"}}`)
	parsed, err := ParseSchema(raw)
	if err != nil || parsed.Settings["theme"] != "sakura" {
		t.Fatalf("主题设置解析异常: schema=%+v err=%v", parsed, err)
	}
}

func TestValidateSchemaHiddenLocationConfig(t *testing.T) {
	s := model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{
				"type": "hidden_location", "field": "location", "title": "定位信息",
				"info":  "用于记录提交位置，定位失败不阻塞提交",
				"props": map[string]any{"precision": 5, "allowManual": true},
			},
		},
		Settings: map[string]any{},
	}
	if err := ValidateSchema(s); err != nil {
		t.Fatalf("合法隐藏定位字段配置应通过: %v", err)
	}
}

func TestValidateSchemaAllowsPropsColumnsOptions(t *testing.T) {
	s := model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{
				"type": "select", "field": "city", "title": "城市",
				"props": map[string]any{"columns": []any{
					map[string]any{"label": "上海", "value": 1},
					map[string]any{"label": "北京", "value": 2},
				}},
			},
			{
				"type": "textarea", "field": "intro", "title": "简介",
				"props": map[string]any{"rows": 3, "autosize": map[string]any{"minRows": 2, "maxRows": 5}},
			},
		},
		Settings: map[string]any{},
	}
	if err := ValidateSchema(s); err != nil {
		t.Fatalf("props.columns 选项规则应合法: %v", err)
	}
}

func itoaForTest(n int) string {
	const digits = "0123456789"
	if n == 0 {
		return "0"
	}
	out := ""
	for n > 0 {
		out = string(digits[n%10]) + out
		n /= 10
	}
	return out
}
