package httpapi_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/geo"
	"github.com/cobight/CobShortLink/internal/model"
)

func newLoggedInPublicClient(t *testing.T, e *env, username, password string) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Do(e.publicRequest(t, http.MethodPost, "/auth/login", map[string]string{
		"username": username, "password": password,
	}, true, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("login %s failed: %d %s", username, resp.StatusCode, b)
	}
	return client
}

func findCookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestGlobalRuntimeSettingsPermissionsMaskingAndValidation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	// 内置角色权限：admin 拥有 settings:write，operator/viewer 没有。
	adminRole, _ := e.store.GetRoleByCode(ctx, "admin")
	operatorRole, _ := e.store.GetRoleByCode(ctx, "operator")
	viewerRole, _ := e.store.GetRoleByCode(ctx, "viewer")
	has := func(list []string, want string) bool {
		for _, item := range list {
			if item == want {
				return true
			}
		}
		return false
	}
	if !has(adminRole.Permissions, "settings:write") {
		t.Fatalf("admin 应有 settings:write: %v", adminRole.Permissions)
	}
	if has(operatorRole.Permissions, "settings:write") || has(viewerRole.Permissions, "settings:write") {
		t.Fatal("operator/viewer 不应拥有 settings:write")
	}

	// 未登录全部 401。
	anon := e.publicClient()
	e.publicCall(t, anon, http.MethodGet, "/api/v1/settings/runtime", nil, false, nil, http.StatusUnauthorized)
	e.publicCall(t, anon, http.MethodPut, "/api/v1/settings/runtime", map[string]any{}, true, nil, http.StatusUnauthorized)
	e.publicCall(t, anon, http.MethodGet, "/api/v1/settings/amap", nil, false, nil, http.StatusUnauthorized)

	// viewer：无 settings:read/form:write，全部 403。
	e.createTestUser(t, "viewer_perm", "viewer", "viewerpass123")
	viewerClient := newLoggedInPublicClient(t, e, "viewer_perm", "viewerpass123")
	e.publicCall(t, viewerClient, http.MethodGet, "/api/v1/settings/runtime", nil, false, nil, http.StatusForbidden)
	e.publicCall(t, viewerClient, http.MethodPut, "/api/v1/settings/runtime", map[string]any{}, true, nil, http.StatusForbidden)
	e.publicCall(t, viewerClient, http.MethodGet, "/api/v1/settings/amap", nil, false, nil, http.StatusForbidden)

	// operator：有 form:write 可读取高德明文，但不可读写系统设置。
	e.createTestUser(t, "operator_perm", "operator", "operatorpass123")
	operatorClient := newLoggedInPublicClient(t, e, "operator_perm", "operatorpass123")
	e.publicCall(t, operatorClient, http.MethodGet, "/api/v1/settings/runtime", nil, false, nil, http.StatusForbidden)
	e.publicCall(t, operatorClient, http.MethodPut, "/api/v1/settings/runtime", map[string]any{}, true, nil, http.StatusForbidden)
	_, operatorAmap, _ := e.publicCall(t, operatorClient, http.MethodGet, "/api/v1/settings/amap", nil, false, nil, http.StatusOK)
	if operatorAmap["configured"] != false || operatorAmap["jsApiKey"] != "" || operatorAmap["securityJsCode"] != "" {
		t.Fatalf("未配置时高德接口应返回空标记: %v", operatorAmap)
	}

	// 自定义只读角色仅有 settings:read：可看掩码视图，不可写、不可读高德明文。
	if err := e.store.SeedRole(ctx, &model.Role{
		Code: "settings_reader", Name: "设置只读", Permissions: []string{"settings:read"},
	}); err != nil {
		t.Fatal(err)
	}
	e.createTestUser(t, "settings_reader_user", "settings_reader", "readerpass123")
	readerClient := newLoggedInPublicClient(t, e, "settings_reader_user", "readerpass123")
	e.publicCall(t, readerClient, http.MethodGet, "/api/v1/settings/runtime", nil, false, nil, http.StatusOK)
	e.publicCall(t, readerClient, http.MethodPut, "/api/v1/settings/runtime", map[string]any{}, true, nil, http.StatusForbidden)
	e.publicCall(t, readerClient, http.MethodGet, "/api/v1/settings/amap", nil, false, nil, http.StatusForbidden)

	// 空库上的校验失败场景：非法 URL、S3 字段不齐、非法 region、非法 bucket 均 400。
	for name, body := range map[string]map[string]any{
		"endpoint 非 http":  {"s3Endpoint": "ftp://example.com"},
		"S3 仅填 bucket":     {"s3Bucket": "only-bucket"},
		"S3 缺 secret":      {"s3Endpoint": "https://example.com", "s3Region": "us-east-1", "s3Bucket": "bucket-name", "s3AccessKeyId": "ak-1234567890"},
		"非法 publicBaseUrl": {"s3PublicBaseUrl": "https://cdn.example.com/path"},
		"非法 amap key 含空格":  {"amapJsApiKey": "bad key"},
		"非法 region":        {"s3Region": "bad region"},
	} {
		_, errBody, _ := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", body, true, http.StatusBadRequest)
		if errBody["code"] != "invalid_argument" {
			t.Fatalf("%s 错误码异常: %v", name, errBody)
		}
	}
	plainInit, err := e.store.GetAppSettings(ctx)
	if err != nil || plainInit.AmapJSAPIKey != "" || plainInit.S3Bucket != "" {
		t.Fatalf("校验失败不应写入配置: %+v err=%v", plainInit, err)
	}

	// 管理员：保存完整配置，返回掩码且不泄露任何明文。
	amapKey := "test-amap-key-1234567890abcdef"
	amapCode := "test-security-code-abcdef123456"
	accessKey := "AKIAIOSFODNN7EXAMPLE"
	secretKey := "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	_, saved, rawSaved := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"amapJsApiKey": amapKey, "amapSecurityJsCode": amapCode,
		"s3Endpoint": "https://s3.ap-southeast-1.amazonaws.com", "s3Region": "ap-southeast-1",
		"s3Bucket": "cob-short-link-uploads", "s3AccessKeyId": accessKey, "s3SecretAccessKey": secretKey,
		"s3PathPrefix": "uploads/forms", "s3PublicBaseUrl": "https://cdn.example.com",
	}, true, http.StatusOK)
	assertNoSecretFields(t, rawSaved, amapKey, amapCode, accessKey, secretKey)
	amapView := saved["amap"].(map[string]any)
	s3View := saved["s3"].(map[string]any)
	if amapView["configured"] != true || amapView["hasJsApiKey"] != true || amapView["jsApiKeyMasked"] == "" ||
		amapView["jsApiKeyMasked"] == amapKey || amapView["hasSecurityJsCode"] != true {
		t.Fatalf("高德掩码视图异常: %v", amapView)
	}
	if s3View["configured"] != true || s3View["hasAccessKeyId"] != true || s3View["hasSecretAccessKey"] != true ||
		s3View["accessKeyIdMasked"] == accessKey || s3View["secretAccessKeyMasked"] == secretKey ||
		s3View["endpoint"] != "https://s3.ap-southeast-1.amazonaws.com" || s3View["pathPrefix"] != "uploads/forms" ||
		s3View["publicBaseUrl"] != "https://cdn.example.com" {
		t.Fatalf("S3 掩码视图异常: %v", s3View)
	}
	if saved["updatedByName"] != "超级管理员" || saved["updatedBy"] == nil {
		t.Fatalf("更新人信息异常: %v", saved)
	}
	// GET 返回同样安全视图；只读角色也看不到明文。
	_, got, rawGot := e.adminCall(t, http.MethodGet, "/api/v1/settings/runtime", nil, false, http.StatusOK)
	assertNoSecretFields(t, rawGot, amapKey, amapCode, accessKey, secretKey)
	if got["s3"].(map[string]any)["bucket"] != "cob-short-link-uploads" {
		t.Fatalf("GET 全局配置异常: %v", got)
	}
	_, _, rawReaderGot := e.publicCall(t, readerClient, http.MethodGet, "/api/v1/settings/runtime", nil, false, nil, http.StatusOK)
	assertNoSecretFields(t, rawReaderGot, amapKey, amapCode, accessKey, secretKey)
	// 有 form:write 的 operator 与 admin 可读高德明文，明文不落日志（接口返回配置成功）。
	_, amapPlain, rawAmap := e.publicCall(t, operatorClient, http.MethodGet, "/api/v1/settings/amap", nil, false, nil, http.StatusOK)
	if amapPlain["configured"] != true || amapPlain["jsApiKey"] != amapKey || amapPlain["securityJsCode"] != amapCode {
		t.Fatalf("高德明文接口异常: %v", amapPlain)
	}
	if strings.Contains(string(rawAmap), amapKey) || strings.Contains(string(rawAmap), amapCode) {
		t.Fatalf("高德明文接口 wire 响应不应包含明文 Key/安全密钥: %s", rawAmap)
	}

	// 空 secret 不覆盖已保存明文；未传的非敏感字段保持原值。
	_, saved2, _ := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"amapJsApiKey": "", "amapSecurityJsCode": "", "s3AccessKeyId": "", "s3SecretAccessKey": "",
	}, true, http.StatusOK)
	if saved2["amap"].(map[string]any)["hasJsApiKey"] != true || saved2["s3"].(map[string]any)["hasSecretAccessKey"] != true ||
		saved2["s3"].(map[string]any)["endpoint"] != "https://s3.ap-southeast-1.amazonaws.com" {
		t.Fatalf("空值不应覆盖或清空配置: %v", saved2)
	}
	plain, err := e.store.GetAppSettings(ctx)
	if err != nil || plain.AmapJSAPIKey != amapKey || plain.S3SecretAccessKey != secretKey {
		t.Fatalf("数据库明文被空值覆盖: %+v err=%v", plain, err)
	}

	// 已保存完整配置后，非法更新（非法 endpoint、清空 bucket 导致不完整）仍返回 400 且不改动原配置。
	_, errBody, _ := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"s3Endpoint": "ftp://example.com",
	}, true, http.StatusBadRequest)
	if errBody["code"] != "invalid_argument" {
		t.Fatalf("非法 endpoint 更新错误码异常: %v", errBody)
	}
	_, errBody2, _ := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"s3Bucket": "",
	}, true, http.StatusBadRequest)
	if errBody2["code"] != "invalid_argument" {
		t.Fatalf("清空 bucket 导致不完整错误码异常: %v", errBody2)
	}
	plain, _ = e.store.GetAppSettings(ctx)
	if plain.AmapJSAPIKey != amapKey || plain.S3SecretAccessKey != secretKey || plain.S3Endpoint != "https://s3.ap-southeast-1.amazonaws.com" {
		t.Fatal("校验失败后已保存配置被修改")
	}

	// 显式清除高德 Key：仅清 Key，安全密钥保留；高德接口返回未配置空标记。
	_, cleared, rawCleared := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"clearAmapJsApiKey": true,
	}, true, http.StatusOK)
	if cleared["amap"].(map[string]any)["hasJsApiKey"] != false || cleared["amap"].(map[string]any)["hasSecurityJsCode"] != true {
		t.Fatalf("清除高德 Key 异常: %v", cleared["amap"])
	}
	assertNoSecretFields(t, rawCleared, amapKey, amapCode, accessKey, secretKey)
	_, amapAfter, _ := e.publicCall(t, operatorClient, http.MethodGet, "/api/v1/settings/amap", nil, false, nil, http.StatusOK)
	if amapAfter["configured"] != false || amapAfter["jsApiKey"] != "" || amapAfter["securityJsCode"] != "" {
		t.Fatalf("高德半配置应返回空标记: %v", amapAfter)
	}

	// 显式清除 S3 核心字段但 secret 仍在 -> 400 不完整；整组清空需同时清除非敏感字段与两个密钥。
	_, incomplete, _ := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"clearS3SecretAccessKey": true,
	}, true, http.StatusBadRequest)
	if incomplete["code"] != "invalid_argument" {
		t.Fatalf("S3 不完整应拒绝: %v", incomplete)
	}
	_, clearedS3, _ := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"s3Endpoint": "", "s3Region": "", "s3Bucket": "", "s3PathPrefix": "", "s3PublicBaseUrl": "",
		"clearS3AccessKeyId": true, "clearS3SecretAccessKey": true, "clearAmapSecurityJsCode": true,
	}, true, http.StatusOK)
	if clearedS3["s3"].(map[string]any)["configured"] != false || clearedS3["amap"].(map[string]any)["hasSecurityJsCode"] != false {
		t.Fatalf("清空配置异常: %v", clearedS3)
	}
	plain, _ = e.store.GetAppSettings(ctx)
	if plain.AmapJSAPIKey != "" || plain.AmapSecurityJSCode != "" || plain.S3Endpoint != "" ||
		plain.S3AccessKeyID != "" || plain.S3SecretAccessKey != "" {
		t.Fatalf("数据库清空不彻底: %+v", plain)
	}
}

func geofenceHTTPFormSchema(radius, maxAccuracy float64, centerLat, centerLng float64) map[string]any {
	schema := httpFormSchema()
	settings := schema["settings"].(map[string]any)
	settings["theme"] = "dark"
	settings["geofence"] = map[string]any{
		"enabled":           true,
		"centerLat":         centerLat,
		"centerLng":         centerLng,
		"centerName":        "人民广场",
		"centerAddress":     "上海市黄浦区人民大道",
		"radiusMeters":      radius,
		"maxAccuracyMeters": maxAccuracy,
	}
	return schema
}

func TestFormGeofenceAdminValidationAndPublicGateFlow(t *testing.T) {
	e := newEnv(t)
	wgsLat, wgsLng := 31.230416, 121.473701
	centerLat, centerLng := geo.WGS84ToGCJ02(wgsLat, wgsLng)
	schema := geofenceHTTPFormSchema(500, 100, centerLat, centerLng)

	// 非法 geofence 设置创建表单返回 400。
	badSchema := geofenceHTTPFormSchema(500, 100, centerLat, centerLng)
	badGeo := badSchema["settings"].(map[string]any)["geofence"].(map[string]any)
	badGeo["radiusMeters"] = 5
	_, badRaw := e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{
		"name": "非法位置表单", "schema": badSchema, "status": 1,
	}, http.StatusBadRequest)
	if !strings.Contains(string(badRaw), "invalid_argument") {
		t.Fatalf("非法 geofence 应返回 invalid_argument: %s", badRaw)
	}

	// 合法表单创建并返回 geofence；模板快照透传 geofence 与主题。
	form, _ := e.createHTTPForm(t, map[string]any{"name": "位置门禁表单", "schema": schema, "status": 1})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	publicPath := "/api/v1/public/forms/" + publicID
	meta := form["schema"].(map[string]any)["settings"].(map[string]any)["geofence"].(map[string]any)
	if meta["centerName"] != "人民广场" || meta["radiusMeters"].(float64) != 500 || meta["maxAccuracyMeters"].(float64) != 100 {
		t.Fatalf("表单创建返回 geofence 异常: %v", meta)
	}
	tpl := e.createHTTPTemplate(t, "门禁模板", schema)
	tplForm, _ := e.createHTTPForm(t, map[string]any{"templateId": int64(tpl["id"].(float64)), "status": 1})
	if _, ok := tplForm["schema"].(map[string]any)["settings"].(map[string]any)["geofence"]; !ok {
		t.Fatal("模板创建表单未透传 geofence 设置")
	}

	// 公开访问：无定位凭证时返回 locationRequired 与非敏感提示，不返回规则/settings/中心精确坐标。
	client := e.publicClient()
	_, gate, rawGate := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if gate["locationRequired"] != true || gate["passwordRequired"] != false || gate["theme"] != "dark" {
		t.Fatalf("位置门禁响应异常: %v", gate)
	}
	for _, key := range []string{"schema", "rules", "settings", "version", "allowEdit", "formVersion", "schemaVersion"} {
		if _, exists := gate[key]; exists {
			t.Fatalf("位置门禁响应泄露字段 %s: %v", key, gate)
		}
	}
	locInfo := gate["location"].(map[string]any)
	if locInfo["centerName"] != "人民广场" || locInfo["radiusMeters"].(float64) != 500 || locInfo["maxAccuracyMeters"].(float64) != 100 {
		t.Fatalf("位置门禁提示信息异常: %v", locInfo)
	}
	if _, exists := locInfo["centerLat"]; exists {
		t.Fatalf("位置门禁不应返回中心精确纬度: %v", locInfo)
	}
	if _, exists := locInfo["centerLng"]; exists {
		t.Fatalf("位置门禁不应返回中心精确经度: %v", locInfo)
	}
	if strings.Contains(string(rawGate), "姓名") || strings.Contains(string(rawGate), "centerLat") {
		t.Fatalf("位置门禁响应泄露规则或精确坐标: %s", rawGate)
	}

	// verify-location 参数校验：缺少字段/越界/精度 <=0 返回 400。
	for name, body := range map[string]map[string]any{
		"缺少字段":          {"latitude": wgsLat},
		"纬度越界":          {"latitude": 91, "longitude": wgsLng, "accuracy": 10},
		"经度越界":          {"latitude": wgsLat, "longitude": -181, "accuracy": 10},
		"精度为0":          {"latitude": wgsLat, "longitude": wgsLng, "accuracy": 0},
		"精度为负":          {"latitude": wgsLat, "longitude": wgsLng, "accuracy": -5},
		"capturedAt 负值": {"latitude": wgsLat, "longitude": wgsLng, "accuracy": 10, "capturedAt": -1},
	} {
		_, errBody, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/verify-location", body, true, nil, http.StatusBadRequest)
		if errBody["code"] != "invalid_argument" {
			t.Fatalf("%s 错误码异常: %v", name, errBody)
		}
	}
	// 精度不足 422 location_accuracy_too_low，仅返回精度信息。
	_, lowAcc, rawLowAcc := e.publicCall(t, client, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 150,
	}, true, nil, http.StatusUnprocessableEntity)
	if lowAcc["code"] != "location_accuracy_too_low" || lowAcc["data"].(map[string]any)["maxAccuracyMeters"].(float64) != 100 {
		t.Fatalf("精度不足响应异常: %v", lowAcc)
	}
	if strings.Contains(string(rawLowAcc), "centerLat") || strings.Contains(string(rawLowAcc), "31.22") {
		t.Fatalf("精度不足响应不应泄露中心坐标: %s", rawLowAcc)
	}
	// 超出范围 422 location_out_of_range，返回距离与半径，不泄露中心坐标。
	_, outRange, rawOutRange := e.publicCall(t, client, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": wgsLat + 0.02, "longitude": wgsLng, "accuracy": 10,
	}, true, nil, http.StatusUnprocessableEntity)
	if outRange["code"] != "location_out_of_range" {
		t.Fatalf("超范围响应异常: %v", outRange)
	}
	outData := outRange["data"].(map[string]any)
	if outData["distanceMeters"].(float64) <= 500 || outData["radiusMeters"].(float64) != 500 {
		t.Fatalf("超范围数据异常: %v", outData)
	}
	if strings.Contains(string(rawOutRange), "centerLat") || strings.Contains(string(rawOutRange), "centerLng") {
		t.Fatalf("超范围响应不应泄露中心坐标: %s", rawOutRange)
	}
	// 未通过前提交也被拒绝。
	_, needLoc, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三"},
	}, true, nil, http.StatusForbidden)
	if needLoc["code"] != "location_verification_required" {
		t.Fatalf("缺少定位凭证提交错误码异常: %v", needLoc)
	}

	// 成功验证：签发 HttpOnly/Lax/Path 正确的定位 Cookie，返回距离/半径信息。
	verifyResp, okRes, rawVerify := e.publicCall(t, client, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 20, "capturedAt": 1700000000,
	}, true, nil, http.StatusOK)
	if okRes["ok"] != true || okRes["verified"] != true || okRes["locationRequired"] != false ||
		okRes["radiusMeters"].(float64) != 500 || okRes["maxAccuracyMeters"].(float64) != 100 {
		t.Fatalf("位置验证成功响应异常: %v", okRes)
	}
	if okRes["distanceMeters"].(float64) < 0 || okRes["distanceMeters"].(float64) > 500 || okRes["expiresAt"] == nil {
		t.Fatalf("位置验证距离或过期时间异常: %v", okRes)
	}
	if strings.Contains(string(rawVerify), "centerLat") || strings.Contains(string(rawVerify), "centerLng") {
		t.Fatalf("位置验证成功响应不应泄露中心坐标: %s", rawVerify)
	}
	locCookie := findCookie(verifyResp, "cob_form_location")
	if locCookie == nil || !locCookie.HttpOnly || locCookie.SameSite != http.SameSiteLaxMode ||
		locCookie.Path != publicPath || locCookie.Secure || locCookie.MaxAge <= 0 || locCookie.Value == "" {
		t.Fatalf("位置验证 Cookie 属性异常: %+v", locCookie)
	}

	// HTTPS 反代下 Cookie 带 Secure。
	host := strings.TrimPrefix(e.baseURL, "http://")
	httpsClient := e.publicClient()
	httpsResp, _, _ := e.publicCall(t, httpsClient, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 20,
	}, true, map[string]string{
		"X-Forwarded-Proto": "https", "X-Forwarded-Host": host, "Origin": "https://" + host,
	}, http.StatusOK)
	httpsCookie := findCookie(httpsResp, "cob_form_location")
	if httpsCookie == nil || !httpsCookie.Secure || !httpsCookie.HttpOnly || httpsCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("HTTPS 下位置验证 Cookie 属性异常: %+v", httpsCookie)
	}

	// 验证后 GET 返回完整规则与 settings，locationRequired=false。
	_, full, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if full["locationRequired"] != false || full["rules"] == nil || full["allowEdit"] != true || full["theme"] != "dark" {
		t.Fatalf("位置验证后公开表单响应异常: %v", full)
	}
	if full["settings"].(map[string]any)["geofence"].(map[string]any)["centerName"] != "人民广场" {
		t.Fatalf("位置验证后 settings 异常: %v", full["settings"])
	}

	// 携带凭证提交成功，提交记录保存验证信息供后台审计。
	_, created, rawCreated := e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三", "location": map[string]any{"lat": wgsLat, "lng": wgsLng, "source": "browser"}},
	}, true, nil, http.StatusCreated)
	sub := created["submission"].(map[string]any)
	sid := int64(sub["id"].(float64))
	editToken := created["editToken"].(string)
	assertNoSecretFields(t, rawCreated, "locationVerification")
	detail, rawDetail := e.adminJSON(t, http.MethodGet, fmt.Sprintf("/api/v1/forms/%d/submissions/%d", formID, sid), nil, http.StatusOK)
	verification := detail["submission"].(map[string]any)["locationVerification"].(map[string]any)
	if verification["verified"] != true || verification["accuracyMeters"].(float64) != 20 ||
		verification["distanceMeters"].(float64) < 0 || verification["verifiedAt"].(float64) <= 0 ||
		verification["expiresAt"].(float64) <= verification["verifiedAt"].(float64) {
		t.Fatalf("提交记录定位验证信息异常: %v / %s", verification, rawDetail)
	}
	// 记录中的验证坐标应为 GCJ-02（接近中心点而非原始 WGS84）。
	if vLat := verification["lat"].(float64); vLat < centerLat-0.001 || vLat > centerLat+0.001 {
		t.Fatalf("验证坐标未按 GCJ-02 记录: lat=%v center=%v", vLat, centerLat)
	}

	// 修改同样强制定位凭证；携带有效凭证可修改并更新验证信息。
	subPath := publicPath + "/submissions/" + itoa64(sid)
	noLocClient := e.publicClient()
	_, patchNoLoc, _ := e.publicCall(t, noLocClient, http.MethodPatch, subPath, map[string]any{
		"data": map[string]any{"name": "无凭证修改"},
	}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusForbidden)
	if patchNoLoc["code"] != "location_verification_required" {
		t.Fatalf("无凭证修改错误码异常: %v", patchNoLoc)
	}
	_, patched, _ := e.publicCall(t, client, http.MethodPatch, subPath, map[string]any{
		"data": map[string]any{"name": "李四"},
	}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)
	if patched["submission"].(map[string]any)["revision"].(float64) != 2 {
		t.Fatalf("带凭证修改响应异常: %v", patched)
	}

	// 无凭证客户端提交返回 403 location_verification_required。
	_, submitNoLoc, _ := e.publicCall(t, noLocClient, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "无凭证"},
	}, true, nil, http.StatusForbidden)
	if submitNoLoc["code"] != "location_verification_required" {
		t.Fatalf("无凭证提交错误码异常: %v", submitNoLoc)
	}

	// 重存表单（即使 schema 不变）使旧定位凭证失效；GET 再次要求位置验证，提交返回 403。
	_, _ = e.adminJSON(t, http.MethodPatch, fmt.Sprintf("/api/v1/forms/%d", formID), map[string]any{"description": "重存描述"}, http.StatusOK)
	_, gateAgain, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if gateAgain["locationRequired"] != true || gateAgain["rules"] != nil {
		t.Fatalf("重存表单后旧定位凭证仍有效: %v", gateAgain)
	}
	_, expiredSubmit, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "过期凭证"},
	}, true, nil, http.StatusForbidden)
	if expiredSubmit["code"] != "location_verification_required" {
		t.Fatalf("过期凭证提交错误码异常: %v", expiredSubmit)
	}
	// 配置变更（调整半径并保留主题/字段）使旧凭证失效，重新验证后通过。
	newSchema := geofenceHTTPFormSchema(300, 80, centerLat, centerLng)
	e.adminJSON(t, http.MethodPatch, fmt.Sprintf("/api/v1/forms/%d", formID), map[string]any{"schema": newSchema}, http.StatusOK)
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 20,
	}, true, nil, http.StatusOK)
	_, fullAfter, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if fullAfter["rules"] == nil || fullAfter["locationRequired"] != false {
		t.Fatalf("配置变更并重新验证后仍无法获取表单: %v", fullAfter)
	}
	settingsAfter := fullAfter["settings"].(map[string]any)
	if settingsAfter["theme"] != "dark" || settingsAfter["fieldPresets"] == nil ||
		settingsAfter["geofence"].(map[string]any)["radiusMeters"].(float64) != 300 {
		t.Fatalf("更新 geofence 后已有 settings 丢失: %v", settingsAfter)
	}

	// 停用表单：公开读取/位置验证/提交均 410。
	e.adminJSON(t, http.MethodPatch, fmt.Sprintf("/api/v1/forms/%d", formID), map[string]any{"status": 0}, http.StatusOK)
	e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusGone)
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 10,
	}, true, nil, http.StatusGone)
	e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "停用"},
	}, true, nil, http.StatusGone)
	// 删除表单：公开读取与位置验证 404。
	e.adminJSON(t, http.MethodDelete, fmt.Sprintf("/api/v1/forms/%d", formID), nil, http.StatusOK)
	e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusNotFound)
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 10,
	}, true, nil, http.StatusNotFound)
}

func TestFormGeofencePasswordFirstAndRateLimit(t *testing.T) {
	e := newEnv(t)
	wgsLat, wgsLng := 31.230416, 121.473701
	centerLat, centerLng := geo.WGS84ToGCJ02(wgsLat, wgsLng)
	schema := geofenceHTTPFormSchema(500, 100, centerLat, centerLng)
	form, _ := e.createHTTPForm(t, map[string]any{
		"name": "密码加位置表单", "schema": schema, "status": 1, "password": "secret123",
	})
	publicID := form["publicId"].(string)
	publicPath := "/api/v1/public/forms/" + publicID
	client := e.publicClient()

	// 1) 密码门优先：未验证密码只返回 passwordRequired，不返回 locationRequired 或规则。
	_, locked, rawLocked := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if locked["passwordRequired"] != true || locked["theme"] != "dark" {
		t.Fatalf("密码门响应异常: %v", locked)
	}
	if _, exists := locked["locationRequired"]; exists {
		t.Fatalf("未通过密码前不应提示位置验证: %v", locked)
	}
	if locked["rules"] != nil || locked["schema"] != nil || locked["settings"] != nil || strings.Contains(string(rawLocked), "姓名") {
		t.Fatalf("密码门泄露规则: %s", rawLocked)
	}
	// 无密码 Cookie 调位置验证被拒绝。
	_, noPwd, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 10,
	}, true, nil, http.StatusForbidden)
	if noPwd["code"] != "form_password_required" {
		t.Fatalf("缺密码 Cookie 位置验证错误码异常: %v", noPwd)
	}
	// 2) 通过密码后进入位置门禁，仍不返回规则。
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "secret123"}, true, nil, http.StatusOK)
	_, gate, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if gate["locationRequired"] != true || gate["rules"] != nil || gate["settings"] != nil || gate["theme"] != "dark" {
		t.Fatalf("密码后位置门禁响应异常: %v", gate)
	}
	// 无位置凭证提交 403。
	_, submitGate, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三"},
	}, true, nil, http.StatusForbidden)
	if submitGate["code"] != "location_verification_required" {
		t.Fatalf("无位置凭证提交错误码异常: %v", submitGate)
	}
	// 3) 位置验证通过后返回规则并可提交。
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-location", map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 15,
	}, true, nil, http.StatusOK)
	_, full, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if full["locationRequired"] != false || full["passwordRequired"] != true || full["rules"] == nil || full["allowEdit"] != true {
		t.Fatalf("密码与位置验证后响应异常: %v", full)
	}
	e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三"},
	}, true, nil, http.StatusCreated)

	// 按 IP+表单限流：新表单新客户端，连续 12 次超范围尝试后第 13 次返回 429；其他表单不受影响。
	limitForm, _ := e.createHTTPForm(t, map[string]any{"name": "限流位置表单", "schema": schema, "status": 1})
	limitPath := "/api/v1/public/forms/" + limitForm["publicId"].(string) + "/verify-location"
	otherForm, _ := e.createHTTPForm(t, map[string]any{"name": "其他位置表单", "schema": schema, "status": 1})
	otherPath := "/api/v1/public/forms/" + otherForm["publicId"].(string) + "/verify-location"
	rateClient := e.publicClient()
	for i := 0; i < 12; i++ {
		_, out, _ := e.publicCall(t, rateClient, http.MethodPost, limitPath, map[string]any{
			"latitude": wgsLat + 0.02, "longitude": wgsLng, "accuracy": 10,
		}, true, nil, http.StatusUnprocessableEntity)
		if out["code"] != "location_out_of_range" {
			t.Fatalf("第 %d 次尝试错误码异常: %v", i+1, out)
		}
	}
	_, limited, _ := e.publicCall(t, rateClient, http.MethodPost, limitPath, map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 10,
	}, true, nil, http.StatusTooManyRequests)
	if limited["code"] != "rate_limited" {
		t.Fatalf("位置验证限流错误码异常: %v", limited)
	}
	// 另一表单不受同一 IP 的限流影响。
	e.publicCall(t, rateClient, http.MethodPost, otherPath, map[string]any{
		"latitude": wgsLat, "longitude": wgsLng, "accuracy": 10,
	}, true, nil, http.StatusOK)
}

func TestOldFormWithoutGeofenceStillDirectlyAccessible(t *testing.T) {
	e := newEnv(t)
	form, _ := e.createHTTPForm(t, map[string]any{"name": "旧表单", "schema": httpFormSchema(), "status": 1})
	client := e.publicClient()
	publicPath := "/api/v1/public/forms/" + form["publicId"].(string)
	_, body, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if body["locationRequired"] != false || body["rules"] == nil || body["schema"] == nil {
		t.Fatalf("旧表单无 geofence 行为异常: %v", body)
	}
	e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三", "phone": "13800138000"},
	}, true, nil, http.StatusCreated)
}
