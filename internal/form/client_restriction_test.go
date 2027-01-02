package form

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
)

func schemaWithClientRestriction(raw any) model.FormSchema {
	schema := validSchemaForTest()
	schema.Settings["clientRestriction"] = raw
	return schema
}

func TestClientRestrictionValidationAndNormalization(t *testing.T) {
	// 合法配置：重复项去重并回写规范化结果。
	schema := schemaWithClientRestriction(map[string]any{
		"enabled": true,
		"allowed": []any{"weixin", "weixin", "douyin"},
	})
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseSchema(raw)
	if err != nil {
		t.Fatalf("合法客户端限制解析失败: %v", err)
	}
	cfgMap, ok := parsed.Settings["clientRestriction"].(map[string]any)
	if !ok {
		t.Fatalf("规范化后缺少 clientRestriction: %+v", parsed.Settings)
	}
	allowed, ok := cfgMap["allowed"].([]any)
	if !ok || len(allowed) != 2 || allowed[0] != "weixin" || allowed[1] != "douyin" {
		t.Fatalf("allowed 去重结果异常: %#v", cfgMap["allowed"])
	}
	if cfgMap["enabled"] != true {
		t.Fatalf("enabled 回写异常: %#v", cfgMap["enabled"])
	}

	// 关闭时允许空数组或历史遗留 allowed，且不生效。
	for name, rawCfg := range map[string]map[string]any{
		"关闭空数组": {"enabled": false, "allowed": []any{}},
		"关闭缺省":  {"enabled": false},
		"关闭保留项": {"enabled": false, "allowed": []any{"weixin"}},
	} {
		t.Run(name, func(t *testing.T) {
			s := schemaWithClientRestriction(rawCfg)
			if err := ValidateSchema(s); err != nil {
				t.Fatalf("关闭状态应合法: %v", err)
			}
			if cfg, enabled := ParseClientRestriction(s.Settings); enabled || cfg.Enabled {
				t.Fatalf("关闭状态不应生效: %+v", cfg)
			}
		})
	}

	// 非法配置：非对象、未知字段、类型错误、非法值、启用时空 allowed。
	invalidCases := []struct {
		name string
		raw  any
	}{
		{"非对象", "weixin"},
		{"未知字段", map[string]any{"enabled": true, "allowed": []any{"weixin"}, "extra": 1}},
		{"enabled 非布尔", map[string]any{"enabled": "yes", "allowed": []any{"weixin"}}},
		{"allowed 非数组", map[string]any{"enabled": true, "allowed": "weixin"}},
		{"非法客户端", map[string]any{"enabled": true, "allowed": []any{"weixin", "qq"}}},
		{"allowed 非字符串", map[string]any{"enabled": true, "allowed": []any{1}}},
		{"启用空数组", map[string]any{"enabled": true, "allowed": []any{}}},
		{"启用缺少 allowed", map[string]any{"enabled": true}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			s := schemaWithClientRestriction(tc.raw)
			err := ValidateSchema(s)
			if err == nil || model.ErrorCode(err) != "invalid_argument" {
				t.Fatalf("期望 invalid_argument，得到 %v", err)
			}
		})
	}

	// 旧表单/旧模板没有该字段时默认不限制。
	legacy := validSchemaForTest()
	if err := ValidateSchema(legacy); err != nil {
		t.Fatalf("旧规则应保持合法: %v", err)
	}
	if _, ok := legacy.Settings["clientRestriction"]; ok {
		t.Fatal("旧规则不应被自动写入 clientRestriction")
	}
	if _, enabled := ParseClientRestriction(legacy.Settings); enabled {
		t.Fatal("旧规则默认不应启用客户端限制")
	}
}

func TestFormClientRestrictionAndUAMatching(t *testing.T) {
	f := &model.Form{Schema: schemaWithClientRestriction(map[string]any{
		"enabled": true,
		"allowed": []any{"weixin", "douyin"},
	})}
	cfg, ok := FormClientRestriction(f)
	if !ok || !cfg.Enabled || len(cfg.Allowed) != 2 {
		t.Fatalf("表单客户端限制解析异常: %+v ok=%v", cfg, ok)
	}

	const (
		weixinUA  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.49(0x18003137) NetType/WIFI Language/zh_CN"
		douyinUA  = "Mozilla/5.0 (Linux; Android 13; 22081212C Build/TKQ1.220829.002; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/116.0.0.0 Mobile Safari/537.36 BytedanceWebview/d8a4f6b1 aweme_290100 JsSdk/1.0"
		toutiaoUA = "Mozilla/5.0 (Linux; Android 12) AppleWebKit/537.36 (KHTML, like Gecko) Mobile Safari/537.36 ToutiaoMicroApp/1.0"
		chromeUA  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
		combined  = weixinUA + " aweme_12345"
	)

	matchCases := []struct {
		name   string
		client string
		ua     string
		want   bool
	}{
		{"微信标准 UA", ClientWeixin, weixinUA, true},
		{"微信小写 UA", ClientWeixin, strings.ToLower(weixinUA), true},
		{"微信不匹配抖音", ClientWeixin, douyinUA, false},
		{"抖音 aweme UA", ClientDouyin, douyinUA, true},
		{"抖音 aweme 大小写", ClientDouyin, strings.ToLower(douyinUA), true},
		{"抖音 ToutiaoMicroApp", ClientDouyin, toutiaoUA, true},
		{"抖音 BytedanceWebview 小写", ClientDouyin, strings.ToLower(douyinUA), true},
		{"抖音裸 douyin 标识", ClientDouyin, "Mozilla/5.0 Douyin/29.0.0", true},
		{"抖音不匹配微信", ClientDouyin, weixinUA, false},
		{"普通 Chrome", ClientWeixin, chromeUA, false},
		{"普通 Chrome 抖音", ClientDouyin, chromeUA, false},
		{"空 UA", ClientWeixin, "", false},
		{"空白 UA", ClientDouyin, "   ", false},
	}
	for _, tc := range matchCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormClientMatchesUA(tc.client, tc.ua); got != tc.want {
				t.Fatalf("FormClientMatchesUA(%q) = %v want %v", tc.ua, got, tc.want)
			}
		})
	}

	allowCases := []struct {
		name  string
		ua    string
		cfg   ClientRestrictionConfig
		allow bool
	}{
		{"同时允许微信抖音-微信通过", weixinUA, cfg, true},
		{"同时允许微信抖音-抖音通过", douyinUA, cfg, true},
		{"同时允许微信抖音-Chrome 拒绝", chromeUA, cfg, false},
		{"同时允许微信抖音-空 UA 拒绝", "", cfg, false},
		{"同时允许微信抖音-组合 UA 通过", combined, cfg, true},
		{"仅微信-微信通过", weixinUA, ClientRestrictionConfig{Enabled: true, Allowed: []string{ClientWeixin}}, true},
		{"仅微信-抖音拒绝", douyinUA, ClientRestrictionConfig{Enabled: true, Allowed: []string{ClientWeixin}}, false},
		{"仅抖音-微信拒绝", weixinUA, ClientRestrictionConfig{Enabled: true, Allowed: []string{ClientDouyin}}, false},
		{"关闭时所有 UA 通过", chromeUA, ClientRestrictionConfig{Enabled: false, Allowed: []string{ClientWeixin}}, true},
		{"关闭时空 UA 通过", "", ClientRestrictionConfig{Enabled: false}, true},
	}
	for _, tc := range allowCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClientRestrictionAllowsUA(tc.cfg, tc.ua); got != tc.allow {
				t.Fatalf("ClientRestrictionAllowsUA() = %v want %v", got, tc.allow)
			}
		})
	}
}

func TestClientRestrictedErrorPayload(t *testing.T) {
	f := &model.Form{Schema: schemaWithClientRestriction(map[string]any{
		"enabled": true,
		"allowed": []any{"weixin"},
	})}
	f.Schema.Settings["theme"] = "dark"
	cfg, ok := FormClientRestriction(f)
	if !ok {
		t.Fatal("应解析出客户端限制")
	}
	err := ClientRestrictedError(f, cfg)
	if model.ErrorCode(err) != ClientRestrictedCode {
		t.Fatalf("错误码异常: %v", model.ErrorCode(err))
	}
	appErr, ok := err.(*model.AppError)
	if !ok {
		t.Fatalf("错误类型异常: %T", err)
	}
	if !strings.Contains(appErr.Message, "微信") {
		t.Fatalf("错误提示缺少客户端名称: %s", appErr.Message)
	}
	allowed, ok := appErr.Data["allowedClients"].([]string)
	if !ok || len(allowed) != 1 || allowed[0] != ClientWeixin {
		t.Fatalf("allowedClients 异常: %#v", appErr.Data)
	}
	if appErr.Data["theme"] != "dark" {
		t.Fatalf("主题透传异常: %#v", appErr.Data)
	}
	raw, _ := json.Marshal(appErr.Data)
	if strings.Contains(string(raw), "rules") || strings.Contains(string(raw), "姓名") {
		t.Fatalf("错误数据不应泄露字段规则: %s", raw)
	}
}
