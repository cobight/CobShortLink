package form

import (
	"math"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
)

func submissionSchemaForTest() model.FormSchema {
	return model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{
				"type": "input", "field": "name", "title": "姓名",
				"validate": []any{
					map[string]any{"required": true, "message": "请输入姓名"},
					map[string]any{"min": 2, "max": 10},
				},
			},
			{"type": "input", "field": "phone", "title": "手机号", "validate": []any{map[string]any{"required": true}}},
			{"type": "input", "field": "email", "title": "邮箱"},
			{"type": "input", "field": "idCard", "title": "身份证号"},
			{"type": "input", "field": "code", "title": "编号", "validate": []any{map[string]any{"pattern": `^[A-Z]{2}[0-9]{2}$`, "message": "编号格式错误"}}},
			{"type": "input-number", "field": "age", "title": "年龄", "validate": []any{map[string]any{"min": 0, "max": 150}}},
			{
				"type": "radio", "field": "gender", "title": "性别",
				"options": []any{
					map[string]any{"label": "男", "value": "M"},
					map[string]any{"label": "女", "value": "F"},
				},
			},
			{
				"type": "checkbox", "field": "hobbies", "title": "爱好",
				"options": []any{
					map[string]any{"label": "阅读", "value": "read"},
					map[string]any{"label": "运动", "value": "sport"},
				},
			},
			{"type": "switch", "field": "agree", "title": "同意"},
			{"type": "hidden_location", "field": "location", "title": "定位"},
			{"type": "input", "field": "remark", "title": "备注", "validate": []any{map[string]any{"max": 20}}},
		},
		Settings: map[string]any{
			"fieldPresets": map[string]any{
				"phone": "phone", "email": "email", "idCard": "id_card",
			},
		},
	}
}

func validSubmissionForTest() map[string]any {
	return map[string]any{
		"name":     "张三",
		"phone":    "13800138000",
		"email":    "test@example.com",
		"idCard":   "11010519491231002X",
		"code":     "AB12",
		"age":      30,
		"gender":   "M",
		"hobbies":  []any{"read", "sport"},
		"agree":    true,
		"location": map[string]any{"lat": 31.230416123, "lng": 121.473701456, "accuracy": 12.345, "source": "browser", "capturedAt": 1700000000},
		"remark":   "hello",
	}
}

func TestValidateSubmissionValidAndNormalized(t *testing.T) {
	schema := submissionSchemaForTest()
	if err := ValidateSchema(schema); err != nil {
		t.Fatalf("测试规则应合法: %v", err)
	}
	out, err := ValidateSubmission(schema, validSubmissionForTest())
	if err != nil {
		t.Fatalf("合法提交校验失败: %v", err)
	}
	if out["name"] != "张三" || out["phone"] != "13800138000" || out["email"] != "test@example.com" {
		t.Fatalf("字段值异常: %+v", out)
	}
	if out["age"] != float64(30) {
		t.Fatalf("数字字段应规范化为 float64，实际 %#v", out["age"])
	}
	if out["agree"] != true || out["gender"] != "M" {
		t.Fatalf("布尔/单选字段异常: %+v", out)
	}
	loc := out["location"].(map[string]any)
	if loc["lat"] != 31.230416 || loc["lng"] != 121.473701 {
		t.Fatalf("经纬度精度规范化异常: %+v", loc)
	}
	if acc := loc["accuracy"].(float64); math.Abs(acc-12.35) > 1e-9 {
		t.Fatalf("accuracy 规范化异常: %v", acc)
	}
	if loc["capturedAt"] != int64(1700000000) || loc["source"] != "browser" {
		t.Fatalf("定位元数据异常: %+v", loc)
	}

	// 可选字段缺失或为 null 时不出现在结果中；可选空字符串可保留。
	partial := map[string]any{
		"name": "李四", "phone": "13900139000",
		"email": nil, "remark": "",
	}
	out2, err := ValidateSubmission(schema, partial)
	if err != nil {
		t.Fatalf("可选字段缺失应通过: %v", err)
	}
	if _, exists := out2["email"]; exists {
		t.Fatalf("null 可选字段不应出现在结果中: %+v", out2)
	}
	if _, exists := out2["age"]; exists {
		t.Fatalf("缺失可选字段不应出现在结果中: %+v", out2)
	}
	if out2["remark"] != "" {
		t.Fatalf("可选空字符串应保留: %+v", out2)
	}
}

func TestValidateSubmissionUnknownKeyAndRequired(t *testing.T) {
	schema := submissionSchemaForTest()
	data := validSubmissionForTest()
	data["extra"] = "x"
	if _, err := ValidateSubmission(schema, data); err == nil || !strings.Contains(err.Error(), "未定义字段") {
		t.Fatalf("未知 key 必须明确拒绝: %v", err)
	}
	for _, bad := range []map[string]any{
		{"phone": "13800138000"},
		{"name": "  ", "phone": "13800138000"},
		{"name": nil, "phone": "13800138000"},
	} {
		if _, err := ValidateSubmission(schema, bad); err == nil || model.ErrorCode(err) != "invalid_argument" {
			t.Fatalf("缺失/空白必填应失败: data=%v err=%v", bad, err)
		}
	}
	var nilData map[string]any
	if _, err := ValidateSubmission(schema, nilData); err == nil {
		t.Fatal("空数据缺少必填字段应失败")
	}
}

func TestValidateSubmissionTypesAndRules(t *testing.T) {
	schema := submissionSchemaForTest()
	mutate := func(mod func(map[string]any)) map[string]any {
		d := validSubmissionForTest()
		mod(d)
		return d
	}
	cases := []struct {
		name string
		data map[string]any
	}{
		{"name wrong type", mutate(func(d map[string]any) { d["name"] = 123 })},
		{"name too short", mutate(func(d map[string]any) { d["name"] = "张" })},
		{"name too long", mutate(func(d map[string]any) { d["name"] = "一二三四五六七八九十十一" })},
		{"age wrong type", mutate(func(d map[string]any) { d["age"] = "30" })},
		{"age too small", mutate(func(d map[string]any) { d["age"] = -1 })},
		{"age too large", mutate(func(d map[string]any) { d["age"] = 151 })},
		{"gender invalid option", mutate(func(d map[string]any) { d["gender"] = "X" })},
		{"checkbox not array", mutate(func(d map[string]any) { d["hobbies"] = "read" })},
		{"checkbox invalid option", mutate(func(d map[string]any) { d["hobbies"] = []any{"read", "bad"} })},
		{"checkbox duplicate option", mutate(func(d map[string]any) { d["hobbies"] = []any{"read", "read"} })},
		{"switch wrong type", mutate(func(d map[string]any) { d["agree"] = "true" })},
		{"pattern mismatch", mutate(func(d map[string]any) { d["code"] = "ab12" })},
		{"remark too long", mutate(func(d map[string]any) { d["remark"] = strings.Repeat("a", 21) })},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ValidateSubmission(schema, c.data); err == nil || model.ErrorCode(err) != "invalid_argument" {
				t.Fatalf("期望 invalid_argument，得到 %v", err)
			}
		})
	}
	// 自定义正则错误文案。
	if _, err := ValidateSubmission(schema, mutate(func(d map[string]any) { d["code"] = "bad" })); err == nil || err.Error() != "编号格式错误" {
		t.Fatalf("自定义错误文案未生效: %v", err)
	}
}

func TestValidateSubmissionPresets(t *testing.T) {
	schema := submissionSchemaForTest()
	cases := []struct {
		name  string
		field string
		value any
	}{
		{"invalid phone", "phone", "12345"},
		{"invalid email", "email", "not-an-email"},
		{"invalid id card checksum", "idCard", "110105194912310021"},
		{"invalid id card length", "idCard", "11010519491231002"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := validSubmissionForTest()
			d[c.field] = c.value
			if _, err := ValidateSubmission(schema, d); err == nil || model.ErrorCode(err) != "invalid_argument" {
				t.Fatalf("预设校验应失败: %v", err)
			}
		})
	}
	// 可选预设字段为空字符串时跳过预设校验（必填由 required 另行控制）。
	d := validSubmissionForTest()
	d["email"] = ""
	if _, err := ValidateSubmission(schema, d); err != nil {
		t.Fatalf("可选空邮箱应通过: %v", err)
	}
	// props.type=email 也会触发邮箱预设。
	schema2 := model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{"type": "input", "field": "mail", "title": "邮箱", "props": map[string]any{"type": "email"}},
		},
		Settings: map[string]any{},
	}
	if _, err := ValidateSubmission(schema2, map[string]any{"mail": "bad"}); err == nil {
		t.Fatal("props.type=email 非法邮箱应失败")
	}
	if _, err := ValidateSubmission(schema2, map[string]any{"mail": "a@b.com"}); err != nil {
		t.Fatalf("props.type=email 合法邮箱应通过: %v", err)
	}
}

func TestValidateSubmissionHiddenLocation(t *testing.T) {
	schema := submissionSchemaForTest()
	base := func(loc any) map[string]any {
		d := validSubmissionForTest()
		d["location"] = loc
		return d
	}
	badLocations := []map[string]any{
		{"lat": 91, "lng": 121},
		{"lat": -91, "lng": 121},
		{"lat": 31, "lng": 181},
		{"lat": 31, "lng": -181},
		{"lat": "31", "lng": 121},
		{"lat": 31},
		{"lat": 31, "lng": 121, "accuracy": -1},
		{"lat": 31, "lng": 121, "accuracy": 1000001},
		{"lat": 31, "lng": 121, "source": "gps"},
		{"lat": 31, "lng": 121, "extra": 1},
		{"lat": 31, "lng": 121, "capturedAt": 1.5},
		{"source": "browser"},
	}
	for i, loc := range badLocations {
		if _, err := ValidateSubmission(schema, base(loc)); err == nil || model.ErrorCode(err) != "invalid_argument" {
			t.Fatalf("非法定位 #%d 应失败: loc=%v err=%v", i, loc, err)
		}
	}
	// 非对象类型拒绝。
	if _, err := ValidateSubmission(schema, base("31,121")); err == nil {
		t.Fatal("字符串定位应拒绝")
	}
	// 降级对象：denied/unavailable/timeout/unsupported 可不带坐标，且不得编造坐标。
	for _, source := range []string{"denied", "unavailable", "timeout", "unsupported"} {
		out, err := ValidateSubmission(schema, base(map[string]any{"source": source}))
		if err != nil {
			t.Fatalf("%s 降级定位应允许: %v", source, err)
		}
		loc := out["location"].(map[string]any)
		if loc["source"] != source {
			t.Fatalf("降级来源异常: %+v", loc)
		}
		if _, exists := loc["lat"]; exists {
			t.Fatalf("降级对象不应包含坐标: %+v", loc)
		}
		if _, exists := loc["lng"]; exists {
			t.Fatalf("降级对象不应包含坐标: %+v", loc)
		}
	}
	// 手动经纬度降级：source=manual 必须同时带合法经纬度。
	out, err := ValidateSubmission(schema, base(map[string]any{"lat": 31.2304166, "lng": 121.4737016, "source": "manual"}))
	if err != nil {
		t.Fatalf("手动定位应允许: %v", err)
	}
	loc := out["location"].(map[string]any)
	if loc["source"] != "manual" || loc["lat"] != 31.230417 || loc["lng"] != 121.473702 {
		t.Fatalf("手动定位规范化异常: %+v", loc)
	}
	if _, err := ValidateSubmission(schema, base(map[string]any{"source": "manual"})); err == nil || model.ErrorCode(err) != "invalid_argument" {
		t.Fatalf("manual 缺少坐标应失败: %v", err)
	}
	// 精度四舍五入到 6 位小数。
	out, err = ValidateSubmission(schema, base(map[string]any{"lat": -31.2304166, "lng": -121.4737016, "accuracy": 0}))
	if err != nil {
		t.Fatalf("边界内定位应通过: %v", err)
	}
	loc = out["location"].(map[string]any)
	if loc["lat"] != -31.230417 || loc["lng"] != -121.473702 {
		t.Fatalf("负数经纬度精度处理异常: %+v", loc)
	}
	// 规则 props.precision 可配置 0-10 位小数，覆盖默认 6 位。
	preciseSchema := submissionSchemaForTest()
	for _, rule := range preciseSchema.Rules {
		if rule["type"] == "hidden_location" {
			rule["props"] = map[string]any{"precision": 4, "allowManual": true}
		}
	}
	out, err = ValidateSubmission(preciseSchema, base(map[string]any{"lat": 31.2304166, "lng": 121.4737016, "source": "manual"}))
	if err != nil {
		t.Fatalf("自定义精度定位应通过: %v", err)
	}
	loc = out["location"].(map[string]any)
	if loc["lat"] != 31.2304 || loc["lng"] != 121.4737 {
		t.Fatalf("自定义精度 4 位小数处理异常: %+v", loc)
	}
}

func TestValidateSubmissionOptionalLocationAndExtraValidationType(t *testing.T) {
	schema := submissionSchemaForTest()
	d := validSubmissionForTest()
	delete(d, "location")
	if _, err := ValidateSubmission(schema, d); err != nil {
		t.Fatalf("可选定位缺失应通过: %v", err)
	}
	// url 与 enum 规则校验。
	s2 := model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{
				"type": "input", "field": "site", "title": "网站",
				"validate": []any{map[string]any{"type": "url"}},
			},
			{
				"type": "input", "field": "level", "title": "级别",
				"validate": []any{map[string]any{"enum": []any{"low", "high"}}},
			},
		},
		Settings: map[string]any{},
	}
	if _, err := ValidateSubmission(s2, map[string]any{"site": "ftp://example.com", "level": "mid"}); err == nil {
		t.Fatal("非法 URL/enum 应失败")
	}
	if out, err := ValidateSubmission(s2, map[string]any{"site": "https://example.com/a", "level": "high"}); err != nil || out["site"] == nil {
		t.Fatalf("合法 URL/enum 应通过: out=%v err=%v", out, err)
	}
}

func TestTokenAndPasswordHelpers(t *testing.T) {
	id, err := GeneratePublicID()
	if err != nil || len(id) != 16 || !publicIDRe.MatchString(id) {
		t.Fatalf("publicId 生成异常: %q err=%v", id, err)
	}
	if err := ValidatePublicID("abc12345"); err != nil {
		t.Fatalf("合法 publicId 应通过: %v", err)
	}
	if err := ValidatePublicID("bad-id"); err == nil {
		t.Fatal("非法 publicId 应拒绝")
	}
	token, err := GenerateEditToken()
	if err != nil || len(token) != 64 {
		t.Fatalf("edit token 生成异常: len=%d err=%v", len(token), err)
	}
	hash := HashEditToken(token)
	if hash == token || len(hash) != 64 {
		t.Fatalf("edit token 哈希异常: %q", hash)
	}
	if !VerifyEditToken(token, hash) {
		t.Fatal("正确编辑凭证应通过")
	}
	if VerifyEditToken(token+"x", hash) || VerifyEditToken("", hash) || VerifyEditToken(token, "") {
		t.Fatal("错误/空凭证应失败")
	}
	if err := ValidateFormPassword("12345"); err == nil {
		t.Fatal("过短表单密码应拒绝")
	}
	if err := ValidateFormPassword(strings.Repeat("a", 73)); err == nil {
		t.Fatal("超过 72 字节的表单密码应拒绝")
	}
	passHash, err := HashFormPassword("secret123")
	if err != nil || passHash == "secret123" {
		t.Fatalf("表单密码哈希异常: %q err=%v", passHash, err)
	}
	if !CheckFormPassword(passHash, "secret123") || CheckFormPassword(passHash, "wrong") || CheckFormPassword("", "secret123") {
		t.Fatal("表单密码 bcrypt 校验异常")
	}
	if !validateIDCard("11010519491231002X") || validateIDCard("110105194912310021") {
		t.Fatal("身份证校验预设异常")
	}
}
