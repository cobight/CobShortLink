package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/config"
)

func TestPublicFormLifecycleAndSubmissionEdit(t *testing.T) {
	e := newEnv(t)
	form, _ := e.createHTTPForm(t, map[string]any{
		"name": "公开表单", "description": "公开说明", "schema": httpFormSchema(), "status": 1,
	})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	client := e.publicClient()

	// 无密码公开访问直接返回规则与设置。
	resp, body, raw := e.publicCall(t, client, http.MethodGet, "/api/v1/public/forms/"+publicID, nil, false, nil, http.StatusOK)
	if body["publicId"] != publicID || body["name"] != "公开表单" || body["title"] != "公开表单" ||
		body["description"] != "公开说明" || body["passwordRequired"] != false {
		t.Fatalf("公开表单元数据异常: %v", body)
	}
	if body["version"].(float64) != 1 || body["allowEdit"] != true || len(body["rules"].([]any)) != 3 {
		t.Fatalf("公开表单规则字段异常: %v", body)
	}
	if body["schema"].(map[string]any)["version"].(float64) != 1 || body["schema"].(map[string]any)["rules"] == nil {
		t.Fatalf("公开表单 schema 异常: %v", body)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("公开表单响应 Cache-Control=%q，期望 no-store", cc)
	}
	assertNoSecretFields(t, raw, "passwordHash", "password_hash", "$2a$", "$2b$")

	// 未知公开标识返回 404。
	e.publicCall(t, client, http.MethodGet, "/api/v1/public/forms/notexist1234", nil, false, nil, http.StatusNotFound)

	// 公开写接口沿用 CSRF：缺少标记或跨源 Origin 返回 403。
	_, csrfErr, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{"data": map[string]any{"name": "张三"}}, false, nil, http.StatusForbidden)
	if csrfErr["code"] != "forbidden" {
		t.Fatalf("缺少 CSRF 错误码异常: %v", csrfErr)
	}
	_, originErr, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{"data": map[string]any{"name": "张三"}}, true, map[string]string{"Origin": "http://evil.example"}, http.StatusForbidden)
	if originErr["code"] != "forbidden" {
		t.Fatalf("跨源 Origin 错误码异常: %v", originErr)
	}

	// 提交校验错误：未知 key、缺必填、手机号预设、定位非法、请求体过大。
	invalidCases := []struct {
		name string
		data map[string]any
	}{
		{"未知 key", map[string]any{"name": "张三", "extra": "x"}},
		{"缺少必填", map[string]any{"phone": "13800138000"}},
		{"手机号非法", map[string]any{"name": "张三", "phone": "12345"}},
		{"定位非法", map[string]any{"name": "张三", "location": map[string]any{"lat": 91, "lng": 121}}},
	}
	for _, tc := range invalidCases {
		_, errRes, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{"data": tc.data}, true, nil, http.StatusBadRequest)
		if errRes["code"] != "invalid_argument" {
			t.Fatalf("%s 错误码异常: %v", tc.name, errRes)
		}
	}
	_, bigErr, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{"data": map[string]any{"name": strings.Repeat("a", 300*1024)}}, true, nil, http.StatusBadRequest)
	if bigErr["code"] != "invalid_argument" {
		t.Fatalf("超大请求体错误码异常: %v", bigErr)
	}

	// 合法提交：返回提交结果与一次性 editToken，不泄露 hash。
	_, created, rawCreated := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{
			"name": "张三", "phone": "13800138000",
			"location": map[string]any{"lat": 31.2304166, "lng": 121.4737014, "accuracy": 12.345, "source": "browser"},
		},
	}, true, nil, http.StatusCreated)
	sub := created["submission"].(map[string]any)
	sid := int64(sub["id"].(float64))
	editToken, _ := created["editToken"].(string)
	if len(editToken) != 64 || sub["revision"].(float64) != 1 || sub["formVersion"].(float64) != 1 {
		t.Fatalf("提交响应异常: %v", created)
	}
	loc := sub["data"].(map[string]any)["location"].(map[string]any)
	if loc["lat"].(float64) != 31.230417 || loc["lng"].(float64) != 121.473701 {
		t.Fatalf("公开提交定位精度规范化异常: %v", loc)
	}
	assertNoSecretFields(t, rawCreated, "editTokenHash", "edit_token_hash", "passwordHash", "password_hash", "$2a$", "$2b$")

	// 查询/修改需要 edit token；错误 token 返回 404。
	path := "/api/v1/public/forms/" + publicID + "/submissions/" + itoa64(sid)
	e.publicCall(t, client, http.MethodGet, path, nil, false, nil, http.StatusNotFound)
	e.publicCall(t, client, http.MethodGet, path, nil, false, map[string]string{"X-Edit-Token": "wrong"}, http.StatusNotFound)
	_, got, rawGot := e.publicCall(t, client, http.MethodGet, path, nil, false, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)
	gotSub := got["submission"].(map[string]any)
	if gotSub["data"].(map[string]any)["name"] != "张三" || gotSub["revision"].(float64) != 1 || gotSub["schema"] == nil || gotSub["updatedAt"] == nil {
		t.Fatalf("查询提交响应异常: %v", gotSub)
	}
	assertNoSecretFields(t, rawGot, "editTokenHash", "edit_token_hash", "passwordHash", "password_hash")

	e.publicCall(t, client, http.MethodPatch, path, map[string]any{"data": map[string]any{"name": "李四"}}, true, nil, http.StatusNotFound)
	e.publicCall(t, client, http.MethodPatch, path, map[string]any{"data": map[string]any{"name": "李四"}}, true, map[string]string{"X-Edit-Token": "wrong"}, http.StatusNotFound)
	_, updated, rawUpdated := e.publicCall(t, client, http.MethodPatch, path, map[string]any{"data": map[string]any{
		"name": "李四", "phone": "13900139000",
		"location": map[string]any{"lat": 30.1234567, "lng": 120.7654321, "source": "manual"},
	}}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)
	upSub := updated["submission"].(map[string]any)
	if upSub["revision"].(float64) != 2 || upSub["data"].(map[string]any)["name"] != "李四" {
		t.Fatalf("修改提交响应异常: %v", upSub)
	}
	upLoc := upSub["data"].(map[string]any)["location"].(map[string]any)
	if upLoc["source"] != "manual" || upLoc["lat"].(float64) != 30.123457 || upLoc["lng"].(float64) != 120.765432 {
		t.Fatalf("修改定位响应异常: %v", upLoc)
	}
	// 定位降级对象（不可用/超时/不支持/拒绝）不应编造坐标，可正常提交。
	for _, source := range []string{"denied", "unavailable", "timeout", "unsupported"} {
		_, degradedRes, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
			"data": map[string]any{
				"name": "降级提交", "phone": "13800138000",
				"location": map[string]any{"source": source},
			},
		}, true, nil, http.StatusCreated)
		degLoc := degradedRes["submission"].(map[string]any)["data"].(map[string]any)["location"].(map[string]any)
		if degLoc["source"] != source {
			t.Fatalf("降级定位来源异常: %v", degLoc)
		}
		if _, exists := degLoc["lat"]; exists {
			t.Fatalf("降级定位不应包含坐标: %v", degLoc)
		}
	}
	assertNoSecretFields(t, rawUpdated, "editTokenHash", "edit_token_hash", "passwordHash", "password_hash")
	// 无效更新不递增 revision。
	e.publicCall(t, client, http.MethodPatch, path, map[string]any{"data": map[string]any{"name": ""}}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusBadRequest)

	// 跨表单使用 edit token 必须 404。
	form2, _ := e.createHTTPForm(t, map[string]any{"name": "第二个表单", "schema": httpFormSchema(), "status": 1})
	pid2 := form2["publicId"].(string)
	e.publicCall(t, client, http.MethodGet, "/api/v1/public/forms/"+pid2+"/submissions/"+itoa64(sid), nil, false, map[string]string{"X-Edit-Token": editToken}, http.StatusNotFound)
	e.publicCall(t, client, http.MethodPatch, "/api/v1/public/forms/"+pid2+"/submissions/"+itoa64(sid), map[string]any{"data": map[string]any{"name": "跨表单"}}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusNotFound)

	// allowEdit=false 禁止修改但可读取。
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{"allowEdit": false}, http.StatusOK)
	e.publicCall(t, client, http.MethodGet, path, nil, false, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)
	_, editErr, _ := e.publicCall(t, client, http.MethodPatch, path, map[string]any{"data": map[string]any{"name": "王五"}}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusForbidden)
	if editErr["code"] != "forbidden" {
		t.Fatalf("allowEdit=false 错误码异常: %v", editErr)
	}
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{"allowEdit": true}, http.StatusOK)

	// 停用表单后公开访问/提交/查询/修改均返回 410，管理端仍可访问。
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{"status": 0}, http.StatusOK)
	for _, tc := range []struct {
		method string
		path   string
		body   any
		csrf   bool
		header map[string]string
	}{
		{http.MethodGet, "/api/v1/public/forms/" + publicID, nil, false, nil},
		{http.MethodPost, "/api/v1/public/forms/" + publicID + "/submissions", map[string]any{"data": map[string]any{"name": "停用"}}, true, nil},
		{http.MethodGet, path, nil, false, map[string]string{"X-Edit-Token": editToken}},
		{http.MethodPatch, path, map[string]any{"data": map[string]any{"name": "停用"}}, true, map[string]string{"X-Edit-Token": editToken}},
	} {
		_, res, _ := e.publicCall(t, client, tc.method, tc.path, tc.body, tc.csrf, tc.header, http.StatusGone)
		if res["code"] != "form_unavailable" {
			t.Fatalf("停用表单错误码异常 %s %s: %v", tc.method, tc.path, res)
		}
	}
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID)+"/submissions", nil, http.StatusOK)
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{"status": 1}, http.StatusOK)
	e.publicCall(t, client, http.MethodGet, "/api/v1/public/forms/"+publicID, nil, false, nil, http.StatusOK)
	e.publicCall(t, client, http.MethodGet, path, nil, false, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)

	// 删除表单后公开访问返回 404，管理端访问也 404。
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	e.publicCall(t, client, http.MethodGet, "/api/v1/public/forms/"+publicID, nil, false, nil, http.StatusNotFound)
	e.publicCall(t, client, http.MethodGet, path, nil, false, nil, http.StatusNotFound)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID), nil, http.StatusNotFound)
}

func TestPublicFormPasswordProtection(t *testing.T) {
	e := newEnv(t)
	form, _ := e.createHTTPForm(t, map[string]any{
		"name": "密码公开表单", "description": "需要密码", "schema": httpFormSchema(), "status": 1, "password": "secret123",
	})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	publicPath := "/api/v1/public/forms/" + publicID
	client := e.publicClient()

	// 未验证密码时只返回标题/说明/是否需密码，绝不返回规则。
	_, locked, rawLocked := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if locked["passwordRequired"] != true || locked["name"] != "密码公开表单" || locked["description"] != "需要密码" {
		t.Fatalf("未验证公开表单元数据异常: %v", locked)
	}
	for _, key := range []string{"schema", "rules", "settings", "version", "allowEdit", "formVersion"} {
		if _, exists := locked[key]; exists {
			t.Fatalf("未验证密码响应泄露字段 %s: %v", key, locked)
		}
	}
	if strings.Contains(string(rawLocked), "姓名") {
		t.Fatalf("未验证密码响应泄露规则内容: %s", rawLocked)
	}

	// 无密码 Cookie 不能提交、不能校验密码（缺少 CSRF 也拒绝）。
	_, needPwd, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{"data": map[string]any{"name": "张三"}}, true, nil, http.StatusForbidden)
	if needPwd["code"] != "form_password_required" {
		t.Fatalf("未验证密码提交错误码异常: %v", needPwd)
	}
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "secret123"}, false, nil, http.StatusForbidden)

	// 错误密码 401，正确密码成功并下发属性正确的 HttpOnly Cookie。
	_, wrong, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "wrongpass"}, true, nil, http.StatusUnauthorized)
	if wrong["code"] != "invalid_credentials" {
		t.Fatalf("错误密码错误码异常: %v", wrong)
	}
	verifyResp, okRes, rawVerify := e.publicCall(t, client, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "secret123"}, true, nil, http.StatusOK)
	if okRes["ok"] != true || strings.Contains(string(rawVerify), "secret123") {
		t.Fatalf("密码校验成功响应异常: %v / %s", okRes, rawVerify)
	}
	cookies := verifyResp.Cookies()
	var accessCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "cob_form_access" {
			accessCookie = c
		}
	}
	if accessCookie == nil || !accessCookie.HttpOnly || accessCookie.SameSite != http.SameSiteLaxMode ||
		accessCookie.Path != publicPath || accessCookie.Secure || accessCookie.MaxAge <= 0 || accessCookie.Value == "" {
		t.Fatalf("表单访问 Cookie 属性异常: %+v", accessCookie)
	}

	// 验证后拿到规则并可提交/修改。
	_, unlocked, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if unlocked["passwordRequired"] != true || unlocked["rules"] == nil || unlocked["allowEdit"] != true {
		t.Fatalf("验证后公开表单响应异常: %v", unlocked)
	}
	_, created, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{"data": map[string]any{"name": "张三"}}, true, nil, http.StatusCreated)
	sub := created["submission"].(map[string]any)
	sid := int64(sub["id"].(float64))
	editToken := created["editToken"].(string)
	subPath := publicPath + "/submissions/" + itoa64(sid)
	e.publicCall(t, client, http.MethodPatch, subPath, map[string]any{"data": map[string]any{"name": "李四"}}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)

	// 修改密码后旧 Cookie 失效：GET 只返回 passwordRequired，提交/修改 403。
	e.adminJSON(t, http.MethodPut, "/api/v1/forms/"+itoa64(formID)+"/password", map[string]any{"password": "newsecret456"}, http.StatusOK)
	_, lockedAgain, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if lockedAgain["passwordRequired"] != true || lockedAgain["schema"] != nil || lockedAgain["rules"] != nil {
		t.Fatalf("改密后旧 Cookie 仍可读取规则: %v", lockedAgain)
	}
	_, oldSubmit, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/submissions", map[string]any{"data": map[string]any{"name": "张三"}}, true, nil, http.StatusForbidden)
	if oldSubmit["code"] != "form_password_required" {
		t.Fatalf("改密后旧 Cookie 提交错误码异常: %v", oldSubmit)
	}
	_, oldPatch, _ := e.publicCall(t, client, http.MethodPatch, subPath, map[string]any{"data": map[string]any{"name": "李四"}}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusForbidden)
	if oldPatch["code"] != "form_password_required" {
		t.Fatalf("改密后旧 Cookie 修改错误码异常: %v", oldPatch)
	}
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "secret123"}, true, nil, http.StatusUnauthorized)
	client2 := e.publicClient()
	e.publicCall(t, client2, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "newsecret456"}, true, nil, http.StatusOK)
	e.publicCall(t, client2, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	// 修改密码后旧编辑 token 仍可用（编辑凭证与密码版本独立）。
	_, patched2, _ := e.publicCall(t, client2, http.MethodPatch, subPath, map[string]any{"data": map[string]any{"name": "王五"}}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)
	if patched2["submission"].(map[string]any)["revision"].(float64) != 3 {
		t.Fatalf("新密码 Cookie 下修改提交 revision 异常: %v", patched2)
	}

	// 按协议设置 Secure：HTTPS 反代头下登录表单的 Cookie 带 Secure。
	host := strings.TrimPrefix(e.baseURL, "http://")
	secureClient := e.publicClient()
	secureResp, _, _ := e.publicCall(t, secureClient, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "newsecret456"}, true,
		map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": host, "Origin": "https://" + host}, http.StatusOK)
	secureCookieFound := false
	for _, c := range secureResp.Cookies() {
		if c.Name == "cob_form_access" {
			secureCookieFound = true
			if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				t.Fatalf("HTTPS 下表单 Cookie Secure/HttpOnly/SameSite 属性异常: %+v", c)
			}
		}
	}
	if !secureCookieFound {
		t.Fatal("HTTPS 下未下发表单访问 Cookie")
	}

	// 清除密码后无需 Cookie 即可读取规则并提交。
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID)+"/password", nil, http.StatusOK)
	client3 := e.publicClient()
	_, open, _ := e.publicCall(t, client3, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if open["passwordRequired"] != false || open["rules"] == nil {
		t.Fatalf("清密后公开表单响应异常: %v", open)
	}
	e.publicCall(t, client3, http.MethodGet, subPath, nil, false, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)
	e.publicCall(t, client3, http.MethodPost, publicPath+"/submissions", map[string]any{"data": map[string]any{"name": "清密后"}}, true, nil, http.StatusCreated)
}

func TestPublicFormRateLimits(t *testing.T) {
	e := newEnvWithConfig(t, "", func(cfg *config.Config) {
		cfg.FormVerifyMaxAttempts = 2
		cfg.FormVerifyWindowMinutes = 1
		cfg.FormSubmitMaxAttempts = 1
		cfg.FormSubmitWindowMinutes = 1
		cfg.FormAccessTTLMinutes = 1
	})
	pwdForm, _ := e.createHTTPForm(t, map[string]any{"name": "限流密码表单", "schema": httpFormSchema(), "status": 1, "password": "secret123"})
	pwdID := pwdForm["publicId"].(string)
	openForm1, _ := e.createHTTPForm(t, map[string]any{"name": "限流公开表单1", "schema": httpFormSchema(), "status": 1})
	openForm2, _ := e.createHTTPForm(t, map[string]any{"name": "限流公开表单2", "schema": httpFormSchema(), "status": 1})

	client := e.publicClient()
	verifyPath := "/api/v1/public/forms/" + pwdID + "/verify-password"
	e.publicCall(t, client, http.MethodPost, verifyPath, map[string]any{"password": "wrong1"}, true, nil, http.StatusUnauthorized)
	e.publicCall(t, client, http.MethodPost, verifyPath, map[string]any{"password": "wrong2"}, true, nil, http.StatusUnauthorized)
	_, limited, _ := e.publicCall(t, client, http.MethodPost, verifyPath, map[string]any{"password": "secret123"}, true, nil, http.StatusTooManyRequests)
	if limited["code"] != "rate_limited" {
		t.Fatalf("密码校验限流错误码异常: %v", limited)
	}

	submit1 := "/api/v1/public/forms/" + openForm1["publicId"].(string) + "/submissions"
	e.publicCall(t, client, http.MethodPost, submit1, map[string]any{"data": map[string]any{"name": "第一次"}}, true, nil, http.StatusCreated)
	_, submitLimited, _ := e.publicCall(t, client, http.MethodPost, submit1, map[string]any{"data": map[string]any{"name": "第二次"}}, true, nil, http.StatusTooManyRequests)
	if submitLimited["code"] != "rate_limited" {
		t.Fatalf("公开提交限流错误码异常: %v", submitLimited)
	}
	// 限流按 IP+表单隔离，另一表单不受影响。
	submit2 := "/api/v1/public/forms/" + openForm2["publicId"].(string) + "/submissions"
	e.publicCall(t, client, http.MethodPost, submit2, map[string]any{"data": map[string]any{"name": "其他表单"}}, true, nil, http.StatusCreated)
}

func TestPublicFormThemeVisibility(t *testing.T) {
	e := newEnv(t)
	schema := httpFormSchema()
	schema["settings"].(map[string]any)["theme"] = "dark"
	form, _ := e.createHTTPForm(t, map[string]any{
		"name": "主题公开表单", "schema": schema, "status": 1, "password": "secret123",
	})
	publicPath := "/api/v1/public/forms/" + form["publicId"].(string)
	client := e.publicClient()

	// 密码未验证时仅返回非敏感 theme 供密码页使用同一主题，不泄露规则与完整 settings。
	_, locked, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if locked["passwordRequired"] != true || locked["theme"] != "dark" {
		t.Fatalf("未验证密码响应应返回公开主题: %v", locked)
	}
	for _, key := range []string{"schema", "rules", "settings", "version", "allowEdit", "formVersion"} {
		if _, exists := locked[key]; exists {
			t.Fatalf("未验证密码响应泄露字段 %s: %v", key, locked)
		}
	}

	// 验证密码后返回完整 settings 与 theme。
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "secret123"}, true, nil, http.StatusOK)
	_, unlocked, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	settings, ok := unlocked["settings"].(map[string]any)
	if !ok || unlocked["theme"] != "dark" || settings["theme"] != "dark" || unlocked["rules"] == nil {
		t.Fatalf("验证后公开表单主题响应异常: %v", unlocked)
	}
}

func TestPublicFormUnderAdminPath(t *testing.T) {
	e := newEnvWithPath(t, "/manage")
	form, _ := e.createHTTPForm(t, map[string]any{"name": "前缀表单", "schema": httpFormSchema(), "status": 1, "password": "secret123"})
	publicID := form["publicId"].(string)
	publicPath := "/api/v1/public/forms/" + publicID
	client := e.publicClient()
	resp, _, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/verify-password", map[string]any{"password": "secret123"}, true, nil, http.StatusOK)
	found := false
	for _, c := range resp.Cookies() {
		if c.Name == "cob_form_access" {
			found = true
			if c.Path != "/manage/api/v1/public/forms/"+publicID {
				t.Fatalf("管理端前缀下 Cookie Path 异常: %q", c.Path)
			}
		}
	}
	if !found {
		t.Fatal("管理端前缀下未下发表单访问 Cookie")
	}
	_, body, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if body["passwordRequired"] != true || body["rules"] == nil {
		t.Fatalf("管理端前缀下公开表单响应异常: %v", body)
	}
}

func mustJSONIndent(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}
