package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

const (
	testWeixinUA  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.49(0x18003137) NetType/WIFI Language/zh_CN"
	testDouyinUA  = "Mozilla/5.0 (Linux; Android 13; 22081212C Build/TKQ1.220829.002; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/116.0.0.0 Mobile Safari/537.36 BytedanceWebview/d8a4f6b1 aweme_290100"
	testChromeUA  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	testToutiaoUA = "Mozilla/5.0 (Linux; Android 12) AppleWebKit/537.36 (KHTML, like Gecko) Mobile Safari/537.36 ToutiaoMicroApp/1.0"
)

func withClientRestriction(schema map[string]any, enabled bool, allowed ...string) map[string]any {
	list := make([]any, 0, len(allowed))
	for _, client := range allowed {
		list = append(list, client)
	}
	schema["settings"].(map[string]any)["clientRestriction"] = map[string]any{
		"enabled": enabled,
		"allowed": list,
	}
	return schema
}

func uaHeaders(ua string) map[string]string {
	return map[string]string{"User-Agent": ua}
}

func stringSliceFromAny(t *testing.T, raw any) []string {
	t.Helper()
	arr, ok := raw.([]any)
	if !ok {
		t.Fatalf("期望数组，得到 %#v", raw)
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			t.Fatalf("数组元素不是字符串: %#v", item)
		}
		out = append(out, s)
	}
	return out
}

func assertNoSubstrings(t *testing.T, raw []byte, forbidden ...string) {
	t.Helper()
	text := string(raw)
	for _, item := range forbidden {
		if item != "" && strings.Contains(text, item) {
			t.Fatalf("响应不应包含 %q: %s", item, text)
		}
	}
}

func assertClientRestrictedResponse(t *testing.T, body map[string]any, raw []byte, wantAllowed []string, forbidden ...string) {
	t.Helper()
	if body["code"] != "client_restricted" {
		t.Fatalf("期望错误码 client_restricted，得到 %v body=%s", body["code"], raw)
	}
	message, _ := body["error"].(string)
	if message == "" || !strings.Contains(message, "打开") {
		t.Fatalf("客户端限制提示异常: %v", body["error"])
	}
	topAllowed := stringSliceFromAny(t, body["allowedClients"])
	if strings.Join(topAllowed, ",") != strings.Join(wantAllowed, ",") {
		t.Fatalf("顶层 allowedClients=%v want=%v", topAllowed, wantAllowed)
	}
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("缺少 data 对象: %v", body)
	}
	dataAllowed := stringSliceFromAny(t, data["allowedClients"])
	if strings.Join(dataAllowed, ",") != strings.Join(wantAllowed, ",") {
		t.Fatalf("data.allowedClients=%v want=%v", dataAllowed, wantAllowed)
	}
	if labels, ok := data["allowedLabels"].([]any); !ok || len(labels) != len(wantAllowed) {
		t.Fatalf("data.allowedLabels 异常: %v", data["allowedLabels"])
	}
	assertNoSubstrings(t, raw, forbidden...)
}

func TestFormClientRestrictionAdminCRUDAndTemplateSnapshot(t *testing.T) {
	e := newEnv(t)

	// 非法设置：创建模板/表单均返回 400 invalid_argument。
	for name, badCfg := range map[string]map[string]any{
		"非法客户端": {"enabled": true, "allowed": []any{"qq"}},
		"启用空列表": {"enabled": true, "allowed": []any{}},
		"未知字段":  {"enabled": true, "allowed": []any{"weixin"}, "extra": true},
	} {
		schema := httpFormSchema()
		schema["settings"].(map[string]any)["clientRestriction"] = badCfg
		_, formRaw := e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{
			"name": "非法客户端限制表单", "schema": schema, "status": 1,
		}, http.StatusBadRequest)
		if !strings.Contains(string(formRaw), "invalid_argument") {
			t.Fatalf("%s 创建表单应返回 invalid_argument: %s", name, formRaw)
		}
		_, tplRaw := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{
			"name": "非法客户端限制模板", "schema": schema,
		}, http.StatusBadRequest)
		if !strings.Contains(string(tplRaw), "invalid_argument") {
			t.Fatalf("%s 创建模板应返回 invalid_argument: %s", name, tplRaw)
		}
	}

	// 模板创建：allowed 去重并规范化保存；从模板创建表单快照复制设置。
	tplSchema := withClientRestriction(httpFormSchema(), true, "weixin", "weixin", "douyin")
	tpl := e.createHTTPTemplate(t, "客户端限制模板", tplSchema)
	tplID := int64(tpl["id"].(float64))
	tplCfg := tpl["schema"].(map[string]any)["settings"].(map[string]any)["clientRestriction"].(map[string]any)
	if tplCfg["enabled"] != true {
		t.Fatalf("模板 clientRestriction.enabled 异常: %v", tplCfg)
	}
	allowed := stringSliceFromAny(t, tplCfg["allowed"])
	if strings.Join(allowed, ",") != "weixin,douyin" {
		t.Fatalf("模板 allowed 去重结果异常: %v", allowed)
	}

	tplForm, _ := e.createHTTPForm(t, map[string]any{
		"templateId": tplID, "name": "模板客户端限制表单", "status": 1,
	})
	tplFormCfg := tplForm["schema"].(map[string]any)["settings"].(map[string]any)["clientRestriction"].(map[string]any)
	if tplFormCfg["enabled"] != true || strings.Join(stringSliceFromAny(t, tplFormCfg["allowed"]), ",") != "weixin,douyin" {
		t.Fatalf("模板创建表单未复制 clientRestriction: %v", tplFormCfg)
	}

	// 模板更新透传客户端限制：改为仅抖音后新创建表单快照应复制新配置。
	tplNewSchema := withClientRestriction(httpFormSchema(), true, "douyin")
	e.adminJSON(t, http.MethodPatch, "/api/v1/form-templates/"+itoa64(tplID), map[string]any{
		"baseVersion": 1, "schema": tplNewSchema,
	}, http.StatusOK)
	tplForm2, _ := e.createHTTPForm(t, map[string]any{
		"templateId": tplID, "name": "模板更新后表单", "status": 1,
	})
	tplForm2Cfg := tplForm2["schema"].(map[string]any)["settings"].(map[string]any)["clientRestriction"].(map[string]any)
	if strings.Join(stringSliceFromAny(t, tplForm2Cfg["allowed"]), ",") != "douyin" {
		t.Fatalf("模板更新后创建表单未复制新 clientRestriction: %v", tplForm2Cfg)
	}

	// 表单创建、更新、详情回显与版本逻辑。
	form, _ := e.createHTTPForm(t, map[string]any{
		"name": "客户端限制表单", "status": 1,
		"schema": withClientRestriction(httpFormSchema(), true, "weixin"),
	})
	formID := int64(form["id"].(float64))
	formCfg := form["schema"].(map[string]any)["settings"].(map[string]any)["clientRestriction"].(map[string]any)
	if formCfg["enabled"] != true || strings.Join(stringSliceFromAny(t, formCfg["allowed"]), ",") != "weixin" {
		t.Fatalf("表单创建响应 clientRestriction 异常: %v", formCfg)
	}
	formVersion := form["version"].(float64)

	// 关闭限制后保存为 enabled=false + 空 allowed，并递增表单版本。
	disabledSchema := withClientRestriction(httpFormSchema(), false)
	patched, _ := e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{
		"schema": disabledSchema,
	}, http.StatusOK)
	patchedForm := patched["form"].(map[string]any)
	patchedCfg := patchedForm["schema"].(map[string]any)["settings"].(map[string]any)["clientRestriction"].(map[string]any)
	if patchedCfg["enabled"] != false || len(stringSliceFromAny(t, patchedCfg["allowed"])) != 0 {
		t.Fatalf("关闭后 clientRestriction 异常: %v", patchedCfg)
	}
	if patchedForm["version"].(float64) != formVersion+1 {
		t.Fatalf("关闭限制后版本未递增: %v -> %v", formVersion, patchedForm["version"])
	}

	// 重复提交相同规则不应误判为变化导致版本继续递增。
	again, _ := e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{
		"schema": withClientRestriction(httpFormSchema(), false),
	}, http.StatusOK)
	if again["form"].(map[string]any)["version"].(float64) != formVersion+1 {
		t.Fatalf("相同规则重复保存不应递增版本: %v", again["form"].(map[string]any)["version"])
	}
	detail, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	detailCfg := detail["form"].(map[string]any)["schema"].(map[string]any)["settings"].(map[string]any)["clientRestriction"].(map[string]any)
	if detailCfg["enabled"] != false {
		t.Fatalf("详情回显 clientRestriction 异常: %v", detailCfg)
	}

	// 旧表单无该字段：默认不限制，公开页普通 Chrome UA 可正常访问。
	legacy, _ := e.createHTTPForm(t, map[string]any{"name": "旧版无限制表单", "status": 1, "schema": httpFormSchema()})
	legacySettings := legacy["schema"].(map[string]any)["settings"].(map[string]any)
	if _, exists := legacySettings["clientRestriction"]; exists {
		t.Fatalf("未配置客户端限制时不应凭空写入字段: %v", legacySettings)
	}
	e.publicCall(t, e.publicClient(), http.MethodGet, "/api/v1/public/forms/"+legacy["publicId"].(string), nil, false, uaHeaders(testChromeUA), http.StatusOK)
}

func TestFormClientRestrictionPublicEnforcement(t *testing.T) {
	e := newEnv(t)

	schema := withClientRestriction(httpFormSchema(), true, "weixin", "douyin")
	schema["settings"].(map[string]any)["theme"] = "dark"
	form, _ := e.createHTTPForm(t, map[string]any{
		"name": "客户端限制公开表单", "schema": schema, "status": 1,
	})
	publicID := form["publicId"].(string)
	publicPath := "/api/v1/public/forms/" + publicID

	weixinClient := e.publicClient()
	douyinClient := e.publicClient()
	chromeClient := e.publicClient()

	// 普通 Chrome UA：GET 表单返回 403 client_restricted，不泄露规则/设置/字段。
	_, restricted, rawRestricted := e.publicCall(t, chromeClient, http.MethodGet, publicPath, nil, false, uaHeaders(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, restricted, rawRestricted, []string{"weixin", "douyin"},
		"rules", "settings", "schema", "姓名", "手机号", "passwordRequired", "locationRequired", "fieldPresets")
	data := restricted["data"].(map[string]any)
	if data["theme"] != "dark" {
		t.Fatalf("客户端限制响应应透传主题: %v", data)
	}
	labels := stringSliceFromAny(t, data["allowedLabels"])
	if strings.Join(labels, ",") != "微信,抖音" {
		t.Fatalf("allowedLabels 异常: %v", labels)
	}

	// 所有公开写接口在 UA 不匹配时都先被客户端限制拦截，不返回其他业务错误。
	_, rpw, rawRPW := e.publicCall(t, chromeClient, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "x"}, true, uaHeaders(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, rpw, rawRPW, []string{"weixin", "douyin"}, "rules", "settings", "schema", "姓名")
	_, rpl, rawRPL := e.publicCall(t, chromeClient, http.MethodPost, publicPath+"/verify-location", map[string]any{"latitude": 31.23, "longitude": 121.47, "accuracy": 10}, true, uaHeaders(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, rpl, rawRPL, []string{"weixin", "douyin"}, "rules", "settings", "schema", "姓名")
	_, rps, rawRPS := e.publicCall(t, chromeClient, http.MethodPost, publicPath+"/submissions", map[string]any{"data": map[string]any{"name": "张三", "phone": "13800138000"}}, true, uaHeaders(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, rps, rawRPS, []string{"weixin", "douyin"}, "rules", "settings", "schema", "姓名", "张三", "editToken")

	// 微信 UA 正常打开并提交；抖音 UA 也可正常打开并提交。
	_, openWeixin, rawOpenWeixin := e.publicCall(t, weixinClient, http.MethodGet, publicPath, nil, false, uaHeaders(testWeixinUA), http.StatusOK)
	if openWeixin["publicId"] != publicID || len(openWeixin["rules"].([]any)) != 3 {
		t.Fatalf("微信 UA 公开表单响应异常: %v", openWeixin)
	}
	assertNoSubstrings(t, rawOpenWeixin, "client_restricted")
	_, openDouyin, _ := e.publicCall(t, douyinClient, http.MethodGet, publicPath, nil, false, uaHeaders(testDouyinUA), http.StatusOK)
	if len(openDouyin["rules"].([]any)) != 3 {
		t.Fatalf("抖音 UA 公开表单响应异常: %v", openDouyin)
	}
	// ToutiaoMicroApp UA 同样识别为抖音。
	e.publicCall(t, e.publicClient(), http.MethodGet, publicPath, nil, false, uaHeaders(testToutiaoUA), http.StatusOK)
	// 通过客户端限制但表单未启用密码/位置时，对应接口返回各自业务校验错误而非 403 client_restricted。
	_, vpRes, _ := e.publicCall(t, weixinClient, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "x"}, true, uaHeaders(testWeixinUA), http.StatusBadRequest)
	if vpRes["code"] != "invalid_argument" {
		t.Fatalf("通过 UA 后 verify-password 应进入业务校验: %v", vpRes)
	}
	_, vlRes, _ := e.publicCall(t, weixinClient, http.MethodPost, publicPath+"/verify-location", map[string]any{"latitude": 31.23, "longitude": 121.47, "accuracy": 10}, true, uaHeaders(testWeixinUA), http.StatusBadRequest)
	if vlRes["code"] != "invalid_argument" {
		t.Fatalf("通过 UA 后 verify-location 应进入业务校验: %v", vlRes)
	}

	_, created, _ := e.publicCall(t, weixinClient, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三", "phone": "13800138000"},
	}, true, uaHeaders(testWeixinUA), http.StatusCreated)
	sub := created["submission"].(map[string]any)
	sid := int64(sub["id"].(float64))
	editToken, _ := created["editToken"].(string)
	subPath := publicPath + "/submissions/" + itoa64(sid)
	headersWithToken := func(ua string) map[string]string {
		return map[string]string{"User-Agent": ua, "X-Edit-Token": editToken}
	}

	// 提交记录 GET/PATCH：不匹配 UA 同样 403 client_restricted，不泄露提交数据。
	_, rget, rawRget := e.publicCall(t, chromeClient, http.MethodGet, subPath, nil, false, headersWithToken(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, rget, rawRget, []string{"weixin", "douyin"}, "rules", "settings", "schema", "张三", "revision", "姓名")
	_, rpatch, rawRpatch := e.publicCall(t, chromeClient, http.MethodPatch, subPath, map[string]any{"data": map[string]any{"name": "李四"}}, true, headersWithToken(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, rpatch, rawRpatch, []string{"weixin", "douyin"}, "rules", "settings", "schema", "李四", "revision", "姓名")

	// 抖音 UA 可读取提交记录；微信 UA 可修改提交记录。
	_, gotSub, _ := e.publicCall(t, douyinClient, http.MethodGet, subPath, nil, false, headersWithToken(testDouyinUA), http.StatusOK)
	if gotSub["submission"].(map[string]any)["data"].(map[string]any)["name"] != "张三" {
		t.Fatalf("抖音 UA 查询提交记录异常: %v", gotSub)
	}
	_, patchedSub, _ := e.publicCall(t, weixinClient, http.MethodPatch, subPath, map[string]any{"data": map[string]any{"name": "李四", "phone": "13800138000"}}, true, headersWithToken(testWeixinUA), http.StatusOK)
	if patchedSub["submission"].(map[string]any)["data"].(map[string]any)["name"] != "李四" {
		t.Fatalf("微信 UA 修改提交记录异常: %v", patchedSub)
	}
	_, createdDouyin, _ := e.publicCall(t, douyinClient, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "王五", "phone": "13900139000"},
	}, true, uaHeaders(testDouyinUA), http.StatusCreated)
	if createdDouyin["submission"].(map[string]any)["data"].(map[string]any)["name"] != "王五" {
		t.Fatalf("抖音 UA 提交异常: %v", createdDouyin)
	}

	// 仅允许微信：抖音 UA 被拒绝，微信通过。
	weixinOnly, _ := e.createHTTPForm(t, map[string]any{
		"name": "仅微信表单", "status": 1,
		"schema": withClientRestriction(httpFormSchema(), true, "weixin"),
	})
	weixinOnlyPath := "/api/v1/public/forms/" + weixinOnly["publicId"].(string)
	_, onlyBody, onlyRaw := e.publicCall(t, e.publicClient(), http.MethodGet, weixinOnlyPath, nil, false, uaHeaders(testDouyinUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, onlyBody, onlyRaw, []string{"weixin"}, "rules", "settings", "schema", "姓名")
	if !strings.Contains(onlyBody["error"].(string), "微信") {
		t.Fatalf("仅微信提示异常: %v", onlyBody["error"])
	}
	e.publicCall(t, e.publicClient(), http.MethodGet, weixinOnlyPath, nil, false, uaHeaders(testWeixinUA), http.StatusOK)

	// 关闭限制：普通 Chrome UA 也可正常访问，即使仍保留 allowed 配置。
	disabled, _ := e.createHTTPForm(t, map[string]any{
		"name": "关闭限制表单", "status": 1,
		"schema": withClientRestriction(httpFormSchema(), false, "weixin"),
	})
	e.publicCall(t, e.publicClient(), http.MethodGet, "/api/v1/public/forms/"+disabled["publicId"].(string), nil, false, uaHeaders(testChromeUA), http.StatusOK)

	// 不存在/已删除仍返回 404，停用仍返回 410（先于客户端限制校验）。
	e.publicCall(t, e.publicClient(), http.MethodGet, "/api/v1/public/forms/notexistclient", nil, false, uaHeaders(testChromeUA), http.StatusNotFound)
	disabledForm, _ := e.createHTTPForm(t, map[string]any{
		"name": "停用客户端限制表单", "status": 0,
		"schema": withClientRestriction(httpFormSchema(), true, "weixin", "douyin"),
	})
	e.publicCall(t, e.publicClient(), http.MethodGet, "/api/v1/public/forms/"+disabledForm["publicId"].(string), nil, false, uaHeaders(testChromeUA), http.StatusGone)
	formID := int64(form["id"].(float64))
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	e.publicCall(t, e.publicClient(), http.MethodGet, publicPath, nil, false, uaHeaders(testWeixinUA), http.StatusNotFound)
}

func TestFormClientRestrictionPrecedesPasswordAndLocationGates(t *testing.T) {
	e := newEnv(t)
	schema := withClientRestriction(httpFormSchema(), true, "weixin")
	settings := schema["settings"].(map[string]any)
	settings["theme"] = "dark"
	settings["geofence"] = map[string]any{
		"enabled": true, "centerLat": 31.230416, "centerLng": 121.473701,
		"centerName": "人民广场", "radiusMeters": 500, "maxAccuracyMeters": 100,
	}
	form, _ := e.createHTTPForm(t, map[string]any{
		"name": "密码定位客户端限制表单", "schema": schema, "status": 1, "password": "secret123",
	})
	publicPath := "/api/v1/public/forms/" + form["publicId"].(string)
	weixinClient := e.publicClient()
	chromeClient := e.publicClient()
	douyinClient := e.publicClient()

	// Chrome UA：先于密码/位置返回 403 client_restricted，不泄露密码提示或位置信息。
	_, restrictedGet, rawGet := e.publicCall(t, chromeClient, http.MethodGet, publicPath, nil, false, uaHeaders(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, restrictedGet, rawGet, []string{"weixin"},
		"rules", "settings", "schema", "passwordRequired", "locationRequired", "location", "centerName", "人民广场", "姓名")
	_, restrictedPwd, rawPwd := e.publicCall(t, chromeClient, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "secret123"}, true, uaHeaders(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, restrictedPwd, rawPwd, []string{"weixin"}, "passwordRequired", "rules", "schema")
	_, restrictedLoc, rawLoc := e.publicCall(t, chromeClient, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": 31.230416, "longitude": 121.473701, "accuracy": 10,
	}, true, uaHeaders(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, restrictedLoc, rawLoc, []string{"weixin"}, "locationRequired", "centerName", "人民广场", "rules", "schema")
	_, restrictedSubmit, rawSubmit := e.publicCall(t, chromeClient, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三", "phone": "13800138000"},
	}, true, uaHeaders(testChromeUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, restrictedSubmit, rawSubmit, []string{"weixin"}, "form_password_required", "location_verification_required", "张三", "rules", "schema")

	// 抖音 UA 同样被“仅微信”拦截。
	_, dy, dyRaw := e.publicCall(t, douyinClient, http.MethodGet, publicPath, nil, false, uaHeaders(testDouyinUA), http.StatusForbidden)
	assertClientRestrictedResponse(t, dy, dyRaw, []string{"weixin"}, "passwordRequired", "rules", "schema")

	// 微信 UA：正常走密码 -> 位置 -> 字段规则 -> 提交流程。
	_, locked, _ := e.publicCall(t, weixinClient, http.MethodGet, publicPath, nil, false, uaHeaders(testWeixinUA), http.StatusOK)
	if locked["passwordRequired"] != true {
		t.Fatalf("微信 UA 应进入密码门禁: %v", locked)
	}
	if _, exists := locked["rules"]; exists {
		t.Fatalf("密码未验证时不应返回 rules: %v", locked)
	}
	e.publicCall(t, weixinClient, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "wrong"}, true, uaHeaders(testWeixinUA), http.StatusUnauthorized)
	e.publicCall(t, weixinClient, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "secret123"}, true, uaHeaders(testWeixinUA), http.StatusOK)
	_, locationGate, rawLocGate := e.publicCall(t, weixinClient, http.MethodGet, publicPath, nil, false, uaHeaders(testWeixinUA), http.StatusOK)
	if locationGate["locationRequired"] != true || locationGate["passwordRequired"] != true {
		t.Fatalf("微信 UA 通过密码后应进入位置门禁: %v", locationGate)
	}
	assertNoSubstrings(t, rawLocGate, `"rules"`, `"schema"`, "姓名")
	e.publicCall(t, weixinClient, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": 31.230416, "longitude": 121.473701, "accuracy": 10,
	}, true, uaHeaders(testWeixinUA), http.StatusOK)
	_, unlocked, _ := e.publicCall(t, weixinClient, http.MethodGet, publicPath, nil, false, uaHeaders(testWeixinUA), http.StatusOK)
	if len(unlocked["rules"].([]any)) != 3 || unlocked["locationRequired"] != false {
		t.Fatalf("微信 UA 完成门禁后应返回字段规则: %v", unlocked)
	}
	_, created, _ := e.publicCall(t, weixinClient, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三", "phone": "13800138000"},
	}, true, uaHeaders(testWeixinUA), http.StatusCreated)
	if created["submission"].(map[string]any)["data"].(map[string]any)["name"] != "张三" {
		t.Fatalf("微信 UA 完成全流程提交失败: %v", created)
	}
}
