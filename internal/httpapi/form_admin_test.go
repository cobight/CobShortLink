package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/model"
)

func httpBaseRules() []map[string]any {
	return []map[string]any{
		{
			"type": "input", "field": "name", "title": "姓名",
			"validate": []any{map[string]any{"required": true}},
		},
		{"type": "input", "field": "phone", "title": "手机号"},
		{"type": "hidden_location", "field": "location", "title": "定位"},
	}
}

func httpFormSchema(rules ...map[string]any) map[string]any {
	if len(rules) == 0 {
		rules = httpBaseRules()
	}
	arr := make([]any, 0, len(rules))
	for _, r := range rules {
		arr = append(arr, r)
	}
	return map[string]any{
		"version": 1,
		"rules":   arr,
		"settings": map[string]any{
			"submitText":   "提交",
			"fieldPresets": map[string]any{"phone": "phone"},
		},
	}
}

func (e *env) adminCall(t *testing.T, method, path string, body any, csrf bool, want int) (*http.Response, map[string]any, []byte) {
	t.Helper()
	if isEncryptedSettingsRoute(method, path) {
		return e.encryptedSettingsCall(t, e.client, method, path, body, csrf, nil, want)
	}
	resp := e.do(t, e.req(method, path, body, csrf))
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, resp.StatusCode, want, data)
	}
	var out map[string]any
	if len(bytes.TrimSpace(data)) > 0 {
		_ = json.Unmarshal(data, &out)
	}
	return resp, out, data
}

func (e *env) adminJSON(t *testing.T, method, path string, body any, want int) (map[string]any, []byte) {
	t.Helper()
	_, out, raw := e.adminCall(t, method, path, body, true, want)
	return out, raw
}

func (e *env) createHTTPTemplate(t *testing.T, name string, schema map[string]any) map[string]any {
	t.Helper()
	res, _ := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{
		"name": name, "description": "模板描述", "schema": schema,
	}, http.StatusCreated)
	return res["template"].(map[string]any)
}

func (e *env) createHTTPForm(t *testing.T, body map[string]any) (map[string]any, []byte) {
	t.Helper()
	res, raw := e.adminJSON(t, http.MethodPost, "/api/v1/forms", body, http.StatusCreated)
	return res["form"].(map[string]any), raw
}

func (e *env) createTestUser(t *testing.T, username, roleCode, password string) {
	t.Helper()
	role, err := e.store.GetRoleByCode(context.Background(), roleCode)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.CreateUser(context.Background(), &model.User{
		Username: username, PasswordHash: hash, DisplayName: username, RoleID: role.ID, Status: 1,
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) publicClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func (e *env) publicRequest(t *testing.T, method, path string, body any, csrf bool, headers map[string]string) *http.Request {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, e.baseURL+e.cfg.AdminPath+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "fetch")
		req.Header.Set("Origin", e.baseURL)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req
}

func (e *env) publicCall(t *testing.T, client *http.Client, method, path string, body any, csrf bool, headers map[string]string, want int) (*http.Response, map[string]any, []byte) {
	t.Helper()
	if isEncryptedSettingsRoute(method, path) {
		return e.encryptedSettingsCall(t, client, method, path, body, csrf, headers, want)
	}
	req := e.publicRequest(t, method, path, body, csrf, headers)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, resp.StatusCode, want, data)
	}
	var out map[string]any
	if len(bytes.TrimSpace(data)) > 0 {
		_ = json.Unmarshal(data, &out)
	}
	return resp, out, data
}

func assertNoSecretFields(t *testing.T, raw []byte, forbidden ...string) {
	t.Helper()
	text := string(raw)
	for _, item := range forbidden {
		if item != "" && strings.Contains(text, item) {
			t.Fatalf("响应泄露敏感字段/值 %q: %s", item, text)
		}
	}
}

func TestAdminFormTemplateCRUD(t *testing.T) {
	e := newEnv(t)
	schema := httpFormSchema()
	tpl := e.createHTTPTemplate(t, "报名模板", schema)
	id := int64(tpl["id"].(float64))
	if id <= 0 || tpl["name"] != "报名模板" || tpl["status"].(float64) != 1 {
		t.Fatalf("创建模板响应异常: %v", tpl)
	}
	s, ok := tpl["schema"].(map[string]any)
	if !ok || len(s["rules"].([]any)) != 3 || s["version"].(float64) != 1 {
		t.Fatalf("模板详情未返回 rules/schema: %v", tpl)
	}

	// 第二个模板用于列表筛选和分页。
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{
		"name": "停用模板", "schema": schema, "status": 0,
	}, http.StatusCreated)
	list, _ := e.adminJSON(t, http.MethodGet, "/api/v1/form-templates?keyword=报名&status=1&page=1&pageSize=10", nil, http.StatusOK)
	if list["total"].(float64) != 1 || len(list["items"].([]any)) != 1 {
		t.Fatalf("模板筛选列表异常: %v", list)
	}
	listAll, _ := e.adminJSON(t, http.MethodGet, "/api/v1/form-templates?page=1&pageSize=1", nil, http.StatusOK)
	if listAll["total"].(float64) != 2 || len(listAll["items"].([]any)) != 1 {
		t.Fatalf("模板分页异常: %v", listAll)
	}

	// 局部 PATCH 只改名称，保留规则与描述。
	upd, _ := e.adminJSON(t, http.MethodPatch, "/api/v1/form-templates/"+itoa64(id), map[string]any{"name": "报名模板2", "baseVersion": 1}, http.StatusOK)
	up := upd["template"].(map[string]any)
	if up["name"] != "报名模板2" || up["description"] != "模板描述" || len(up["schema"].(map[string]any)["rules"].([]any)) != 3 {
		t.Fatalf("模板局部更新异常: %v", up)
	}
	get, _ := e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(id), nil, http.StatusOK)
	if get["template"].(map[string]any)["name"] != "报名模板2" {
		t.Fatalf("模板详情读取异常: %v", get)
	}

	// 规则白名单与请求体校验。
	badSchema := map[string]any{"version": 1, "rules": []any{map[string]any{"type": "html", "field": "x"}}, "settings": map[string]any{}}
	errRes, _ := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "坏规则", "schema": badSchema}, http.StatusBadRequest)
	if errRes["code"] != "invalid_argument" {
		t.Fatalf("非法规则错误码异常: %v", errRes)
	}
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "缺规则"}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "未知字段", "schema": schema, "extra": 1}, http.StatusBadRequest)
	if resp, _, _ := e.adminCall(t, http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "无CSRF", "schema": schema}, false, http.StatusForbidden); resp == nil {
		t.Fatal("缺少 CSRF 请求应返回 403")
	}

	// 被表单引用时禁止删除模板。
	form, _ := e.createHTTPForm(t, map[string]any{"templateId": id, "name": "引用模板的表单", "status": 1})
	res, _ := e.adminJSON(t, http.MethodDelete, "/api/v1/form-templates/"+itoa64(id)+"?baseVersion=2", nil, http.StatusConflict)
	if res["code"] != "in_use" {
		t.Fatalf("被引用模板删除错误码异常: %v", res)
	}
	formID := int64(form["id"].(float64))
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	e.adminJSON(t, http.MethodDelete, "/api/v1/form-templates/"+itoa64(id)+"?baseVersion=2", nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(id), nil, http.StatusNotFound)
	e.adminJSON(t, http.MethodDelete, "/api/v1/form-templates/"+itoa64(id)+"?baseVersion=2", nil, http.StatusNotFound)
}

func TestAdminFormCRUDSnapshotAndPasswordRedaction(t *testing.T) {
	e := newEnv(t)
	tpl := e.createHTTPTemplate(t, "快照模板", httpFormSchema())
	tplID := int64(tpl["id"].(float64))

	form, rawForm := e.createHTTPForm(t, map[string]any{
		"templateId": tplID, "name": "快照表单", "description": "说明",
		"status": 1, "password": "secret123", "allowEdit": true,
	})
	formID := int64(form["id"].(float64))
	schema := form["schema"].(map[string]any)
	if len(schema["rules"].([]any)) != 3 || form["version"].(float64) != 1 || form["passwordVersion"].(float64) != 1 {
		t.Fatalf("创建表单响应异常: %v", form)
	}
	if form["hasPassword"] != true || form["passwordHash"] != nil || form["password_hash"] != nil {
		t.Fatalf("表单密码字段暴露异常: %v", form)
	}
	assertNoSecretFields(t, rawForm, "secret123", "passwordHash", "password_hash", "$2a$", "$2b$")
	if _, ok := form["publicId"].(string); !ok || form["publicId"] == "" {
		t.Fatalf("缺少 publicId: %v", form)
	}

	// 模板后续增加字段，不影响已创建表单快照。
	newRules := append(httpBaseRules(), map[string]any{"type": "input", "field": "email", "title": "邮箱"})
	e.adminJSON(t, http.MethodPatch, "/api/v1/form-templates/"+itoa64(tplID), map[string]any{
		"schema": httpFormSchema(newRules...), "baseVersion": 1,
	}, http.StatusOK)
	got, rawGot := e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	gotForm := got["form"].(map[string]any)
	if len(gotForm["schema"].(map[string]any)["rules"].([]any)) != 3 {
		t.Fatalf("模板修改污染了表单快照: %v", gotForm)
	}
	assertNoSecretFields(t, rawGot, "secret123", "passwordHash", "password_hash", "$2a$", "$2b$")

	// PATCH 字段变更 version+1；相同规则再次 PATCH 不递增。
	upd, _ := e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{
		"schema": httpFormSchema(newRules...), "allowEdit": false,
	}, http.StatusOK)
	upForm := upd["form"].(map[string]any)
	if upForm["version"].(float64) != 2 || len(upForm["schema"].(map[string]any)["rules"].([]any)) != 4 || upForm["allowEdit"] != false {
		t.Fatalf("表单规则更新异常: %v", upForm)
	}
	upd2, _ := e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{
		"schema": httpFormSchema(newRules...),
	}, http.StatusOK)
	if upd2["form"].(map[string]any)["version"].(float64) != 2 {
		t.Fatalf("相同规则不应递增 version: %v", upd2)
	}
	// 无效更新与参数错误。
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{"status": 2}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{"extra": 1}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{
		"templateId": tplID, "schema": httpFormSchema(),
	}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{"templateId": 999999}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{"name": "空规则"}, http.StatusBadRequest)

	// 自定义规则表单 + 列表筛选/分页。
	custom, _ := e.createHTTPForm(t, map[string]any{"name": "自定义表单", "schema": httpFormSchema(), "status": 0})
	customID := int64(custom["id"].(float64))
	list, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms?keyword=自定义&status=0&page=1&pageSize=10", nil, http.StatusOK)
	if list["total"].(float64) != 1 || len(list["items"].([]any)) != 1 {
		t.Fatalf("表单列表筛选异常: %v", list)
	}
	byTpl, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms?templateId="+itoa64(tplID)+"&page=1&pageSize=10", nil, http.StatusOK)
	if byTpl["total"].(float64) != 1 {
		t.Fatalf("按模板筛选异常: %v", byTpl)
	}
	all, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms?page=1&pageSize=1", nil, http.StatusOK)
	if all["total"].(float64) != 2 || len(all["items"].([]any)) != 1 {
		t.Fatalf("表单分页异常: %v", all)
	}
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(customID), nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(customID), nil, http.StatusNotFound)
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(customID), nil, http.StatusNotFound)
}

func TestAdminFormPasswordAndSubmissionEndpoints(t *testing.T) {
	e := newEnv(t)
	form, _ := e.createHTTPForm(t, map[string]any{"name": "密码表单", "schema": httpFormSchema(), "status": 1})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)

	// 设置密码。
	set, rawSet := e.adminJSON(t, http.MethodPut, "/api/v1/forms/"+itoa64(formID)+"/password", map[string]any{"password": "secret123"}, http.StatusOK)
	setForm := set["form"].(map[string]any)
	if setForm["hasPassword"] != true || setForm["passwordVersion"].(float64) != 2 {
		t.Fatalf("设置密码响应异常: %v", setForm)
	}
	assertNoSecretFields(t, rawSet, "secret123", "passwordHash", "password_hash", "$2a$", "$2b$")
	stored, err := e.store.GetForm(context.Background(), formID)
	if err != nil || stored.PasswordHash == "" || stored.PasswordHash == "secret123" {
		t.Fatalf("数据库密码哈希异常: %+v err=%v", stored, err)
	}
	// 清除后再次设置、错误参数与不存在表单。
	cleared, _ := e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID)+"/password", nil, http.StatusOK)
	if cleared["form"].(map[string]any)["hasPassword"] != false || cleared["form"].(map[string]any)["passwordVersion"].(float64) != 3 {
		t.Fatalf("清除密码响应异常: %v", cleared)
	}
	e.adminJSON(t, http.MethodPut, "/api/v1/forms/"+itoa64(formID)+"/password", map[string]any{"password": "secret123"}, http.StatusOK)
	e.adminJSON(t, http.MethodPut, "/api/v1/forms/"+itoa64(formID)+"/password", map[string]any{"password": "123"}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPut, "/api/v1/forms/"+itoa64(formID)+"/password", map[string]any{"password": "secret123", "extra": 1}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPut, "/api/v1/forms/999999/password", map[string]any{"password": "secret123"}, http.StatusNotFound)
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/999999/password", nil, http.StatusNotFound)

	// 通过公开接口生成两条提交记录。
	client := e.publicClient()
	_, created1, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/verify-password", map[string]any{"password": "secret123"}, true, nil, http.StatusOK)
	if created1["ok"] != true {
		t.Fatalf("密码校验响应异常: %v", created1)
	}
	_, sub1, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{"data": map[string]any{"name": "张三", "phone": "13800138000"}}, true, nil, http.StatusCreated)
	sid1 := int64(sub1["submission"].(map[string]any)["id"].(float64))
	_, sub2, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{"data": map[string]any{"name": "李四"}}, true, nil, http.StatusCreated)
	sid2 := int64(sub2["submission"].(map[string]any)["id"].(float64))
	if sid1 == sid2 || sub1["editToken"] == sub2["editToken"] || sub1["editToken"] == "" {
		t.Fatalf("编辑凭证生成异常: %v %v", sub1, sub2)
	}
	assertNoSecretFields(t, mustJSON(t, sub1), "editTokenHash", "edit_token_hash", "passwordHash", "password_hash")

	// 管理端提交列表/详情/删除，不泄露任何 hash。
	list, rawList := e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID)+"/submissions?page=1&pageSize=1", nil, http.StatusOK)
	if list["total"].(float64) != 2 || len(list["items"].([]any)) != 1 || list["pageSize"].(float64) != 1 {
		t.Fatalf("提交列表分页异常: %v", list)
	}
	assertNoSecretFields(t, rawList, "editTokenHash", "edit_token_hash", "passwordHash", "password_hash", sub1["editToken"].(string))
	_, rawDetail := e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID)+"/submissions/"+itoa64(sid1), nil, http.StatusOK)
	assertNoSecretFields(t, rawDetail, "editTokenHash", "edit_token_hash", "passwordHash", "password_hash", sub1["editToken"].(string))
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID)+"/submissions/"+itoa64(sid1), nil, http.StatusOK)
	// 逻辑删除后管理端详情仍可查，列表默认不包含已删除记录，重复删除返回冲突。
	deletedDetail, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID)+"/submissions/"+itoa64(sid1), nil, http.StatusOK)
	if deletedDetail["submission"].(map[string]any)["deletedAt"].(float64) <= 0 {
		t.Fatalf("逻辑删除后应返回 deletedAt: %v", deletedDetail)
	}
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID)+"/submissions/"+itoa64(sid1), nil, http.StatusConflict)
	// 删除表单级联删除剩余提交。
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	if _, err := e.store.GetFormSubmission(context.Background(), formID, sid2); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除表单应级联删除提交记录: %v", err)
	}
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID)+"/submissions", nil, http.StatusNotFound)
}

func TestAdminFormPermissionMatrixAndAnonymous(t *testing.T) {
	e := newEnv(t)
	tpl := e.createHTTPTemplate(t, "权限模板", httpFormSchema())
	tplID := int64(tpl["id"].(float64))
	form, _ := e.createHTTPForm(t, map[string]any{"templateId": tplID, "status": 1})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	client := e.publicClient()
	_, created, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{"data": map[string]any{"name": "提交人"}}, true, nil, http.StatusCreated)
	sid := int64(created["submission"].(map[string]any)["id"].(float64))

	// 匿名访问管理接口必须 401（使用不带会话 Cookie 的独立客户端）。
	anonClient := &http.Client{}
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/form-templates", nil},
		{http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "匿名", "schema": httpFormSchema()}},
		{http.MethodGet, "/api/v1/forms", nil},
		{http.MethodPost, "/api/v1/forms", map[string]any{"name": "匿名", "schema": httpFormSchema()}},
		{http.MethodGet, "/api/v1/forms/" + itoa64(formID), nil},
		{http.MethodGet, "/api/v1/forms/" + itoa64(formID) + "/submissions", nil},
		{http.MethodDelete, "/api/v1/forms/" + itoa64(formID) + "/submissions/" + itoa64(sid), nil},
		{http.MethodPut, "/api/v1/forms/" + itoa64(formID) + "/password", map[string]any{"password": "secret123"}},
	} {
		resp, err := anonClient.Do(e.req(tc.method, tc.path, tc.body, true))
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("匿名 %s %s 状态=%d body=%s", tc.method, tc.path, resp.StatusCode, data)
		}
	}

	// 创建运营与只读测试账号（viewer 已由 newEnv 创建）。
	e.createTestUser(t, "operator1", "operator", "operatorpass123")
	e.logout(t)
	e.login(t, "operator1", "operatorpass123")
	// 运营：模板只读，不可设计/删除模板；可管理表单；可看提交，不可删提交。
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates", nil, http.StatusOK)
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "运营建模板", "schema": httpFormSchema()}, http.StatusForbidden)
	e.adminJSON(t, http.MethodPatch, "/api/v1/form-templates/"+itoa64(tplID), map[string]any{"name": "改模板", "baseVersion": 1}, http.StatusForbidden)
	e.adminJSON(t, http.MethodDelete, "/api/v1/form-templates/"+itoa64(tplID)+"?baseVersion=1", nil, http.StatusForbidden)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms", nil, http.StatusOK)
	formRes, _ := e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{"name": "运营表单", "schema": httpFormSchema(), "status": 0}, http.StatusCreated)
	opFormID := int64(formRes["form"].(map[string]any)["id"].(float64))
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(opFormID), map[string]any{"status": 1}, http.StatusOK)
	e.adminJSON(t, http.MethodPut, "/api/v1/forms/"+itoa64(formID)+"/password", map[string]any{"password": "secret123"}, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID)+"/submissions", nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID)+"/submissions/"+itoa64(sid), nil, http.StatusOK)
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID)+"/submissions/"+itoa64(sid), nil, http.StatusForbidden)
	// 清理密码，便于后续 viewer 测试密码字段不干扰。
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID)+"/password", nil, http.StatusOK)

	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates", nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID), nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms", nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "只读建模板", "schema": httpFormSchema()}, http.StatusForbidden)
	e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{"name": "只读建表单", "schema": httpFormSchema()}, http.StatusForbidden)
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{"name": "改名"}, http.StatusForbidden)
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID), nil, http.StatusForbidden)
	e.adminJSON(t, http.MethodPut, "/api/v1/forms/"+itoa64(formID)+"/password", map[string]any{"password": "secret123"}, http.StatusForbidden)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID)+"/submissions", nil, http.StatusForbidden)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID)+"/submissions/"+itoa64(sid), nil, http.StatusForbidden)
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID)+"/submissions/"+itoa64(sid), nil, http.StatusForbidden)
}

func itoa64(n int64) string {
	return jsonNumberString(n)
}

func jsonNumberString(n int64) string {
	// 使用标准库转换，避免在各测试文件中重复实现。
	b, _ := json.Marshal(n)
	return string(b)
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
