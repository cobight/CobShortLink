package httpapi_test

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

const httpTestWebhook = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=http-test-key-123456"

type httpWecomCapture struct {
	mu      sync.Mutex
	fail    bool
	hits    int
	bodies  []string
	queries []string
}

func newHTTPWecomTestClient(t *testing.T) (*httpWecomCapture, *http.Client) {
	t.Helper()
	cap := &httpWecomCapture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		cap.mu.Lock()
		cap.hits++
		cap.bodies = append(cap.bodies, string(body))
		cap.queries = append(cap.queries, r.URL.RawQuery)
		fail := cap.fail
		cap.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if fail {
			_, _ = w.Write([]byte(`{"errcode":93000,"errmsg":"invalid webhook url key=http-test-key-123456"}`))
			return
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := &httpTestRewriteTransport{base: server.Client().Transport, target: target}
	return cap, &http.Client{Transport: transport, Timeout: 3 * time.Second}
}

type httpTestRewriteTransport struct {
	base   http.RoundTripper
	target *url.URL
}

func (rt *httpTestRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	clone := req.Clone(req.Context())
	clone.URL.Scheme = rt.target.Scheme
	clone.URL.Host = rt.target.Host
	clone.Host = rt.target.Host
	clone.Body = io.NopCloser(bytes.NewReader(body))
	clone.ContentLength = int64(len(body))
	return rt.base.RoundTrip(clone)
}

func (c *httpWecomCapture) setFail(fail bool) {
	c.mu.Lock()
	c.fail = fail
	c.mu.Unlock()
}

func (c *httpWecomCapture) snapshot() (int, []string, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits, append([]string(nil), c.bodies...), append([]string(nil), c.queries...)
}

func waitHTTPNotificationStatus(t *testing.T, e *env, formID, sid int64, want string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last any
	for time.Now().Before(deadline) {
		_, detail, _ := e.adminCall(t, http.MethodGet, fmt.Sprintf("/api/v1/forms/%d/submissions/%d", formID, sid), nil, false, http.StatusOK)
		last = detail["notification"]
		if n, ok := detail["notification"].(map[string]any); ok && n["status"] == want {
			return n
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待通知状态 %q 超时，当前 notification=%v", want, last)
	return nil
}

func TestFormNotificationConfigMaskingClearAndPermissions(t *testing.T) {
	capture, notifClient := newHTTPWecomTestClient(t)
	e := newEnvWithNotificationClient(t, "", nil, notifClient)
	form, _ := e.createHTTPForm(t, map[string]any{"name": "通知配置公开表单", "schema": httpFormSchema(), "status": 1})
	formID := int64(form["id"].(float64))
	path := "/api/v1/forms/" + itoa64(formID) + "/notification"

	// 默认配置：关闭、无 webhook/secret、默认脱敏开启。
	_, rawDefault, rawBody := e.adminCall(t, http.MethodGet, path, nil, false, http.StatusOK)
	_ = rawDefault
	assertNoSecretFields(t, rawBody, "http-test-key-123456", "http-test-secret", "notificationSecret")
	defaultView := rawDefault["notification"].(map[string]any)
	if defaultView["enabled"] != false || defaultView["hasWebhook"] != false || defaultView["hasSecret"] != false ||
		defaultView["maskSensitive"] != true || defaultView["hideLocation"] != false || defaultView["notifyOnCreate"] != true {
		t.Fatalf("默认通知配置异常: %v", defaultView)
	}

	// 非法 URL、启用但无 Webhook 均返回 400，错误信息不回显 key。
	_, badRes, rawBad := e.adminCall(t, http.MethodPut, path, map[string]any{
		"enabled": false, "webhookUrl": "https://evil.example/cgi-bin/webhook/send?key=leak-key-123456",
	}, true, http.StatusBadRequest)
	if badRes["code"] != "invalid_argument" || strings.Contains(string(rawBad), "leak-key-123456") || strings.Contains(badRes["error"].(string), "leak-key-123456") {
		t.Fatalf("非法 URL 响应异常或泄露 key: %v", badRes)
	}
	_, enableErr, _ := e.adminCall(t, http.MethodPut, path, map[string]any{"enabled": true}, true, http.StatusBadRequest)
	if enableErr["code"] != "invalid_argument" {
		t.Fatalf("启用但无 Webhook 应拒绝: %v", enableErr)
	}

	// 保存禁用配置（含完整 URL/Secret 与开关），响应只返回掩码且不回显敏感值。
	_, saved, rawSaved := e.adminCall(t, http.MethodPut, path, map[string]any{
		"enabled": false, "webhookUrl": httpTestWebhook, "secret": "http-test-secret",
		"maskSensitive": false, "hideLocation": true,
	}, true, http.StatusOK)
	view := saved["notification"].(map[string]any)
	if view["hasWebhook"] != true || view["hasSecret"] != true || view["webhookMasked"] != "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=****3456" ||
		view["enabled"] != false || view["maskSensitive"] != false || view["hideLocation"] != true {
		t.Fatalf("保存后的通知配置异常: %v", view)
	}
	assertNoSecretFields(t, rawSaved, "http-test-key-123456", "http-test-secret")

	// PUT 空 URL/Secret 保持原值，只更新启用状态。
	_, kept, rawKept := e.adminCall(t, http.MethodPut, path, map[string]any{
		"enabled": true, "webhookUrl": "   ", "secret": "",
	}, true, http.StatusOK)
	keptView := kept["notification"].(map[string]any)
	if keptView["enabled"] != true || keptView["hasWebhook"] != true || keptView["hasSecret"] != true ||
		keptView["maskSensitive"] != false || keptView["hideLocation"] != true {
		t.Fatalf("空值应保持原配置: %v", keptView)
	}
	assertNoSecretFields(t, rawKept, "http-test-key-123456", "http-test-secret")

	// 启用时显式清除 Webhook 被拒绝；关闭后显式清除成功。
	_, clearEnabled, _ := e.adminCall(t, http.MethodPut, path, map[string]any{"enabled": true, "clearWebhook": true}, true, http.StatusBadRequest)
	if clearEnabled["code"] != "invalid_argument" {
		t.Fatalf("启用时清除 Webhook 应拒绝: %v", clearEnabled)
	}
	_, conflictClear, _ := e.adminCall(t, http.MethodPut, path, map[string]any{
		"clearSecret": true, "secret": "new-secret-value",
	}, true, http.StatusBadRequest)
	if conflictClear["code"] != "invalid_argument" {
		t.Fatalf("同时填写并清除 Secret 应拒绝: %v", conflictClear)
	}
	_, cleared, rawCleared := e.adminCall(t, http.MethodPut, path, map[string]any{
		"enabled": false, "clearWebhook": true, "clearSecret": true,
	}, true, http.StatusOK)
	clearedView := cleared["notification"].(map[string]any)
	if clearedView["hasWebhook"] != false || clearedView["hasSecret"] != false || clearedView["webhookMasked"] != "" {
		t.Fatalf("显式清除未生效: %v", clearedView)
	}
	assertNoSecretFields(t, rawCleared, "http-test-key-123456", "http-test-secret")

	// 测试消息接口使用已保存配置，返回成功/失败原因且不泄露敏感配置。
	e.adminCall(t, http.MethodPost, "/api/v1/forms/"+itoa64(formID)+"/notification/test", nil, true, http.StatusBadRequest)
	_, _, _ = e.adminCall(t, http.MethodPut, path, map[string]any{
		"enabled": true, "webhookUrl": httpTestWebhook, "secret": "http-test-secret",
	}, true, http.StatusOK)
	_, testOK, rawTestOK := e.adminCall(t, http.MethodPost, "/api/v1/forms/"+itoa64(formID)+"/notification/test", nil, true, http.StatusOK)
	if testOK["ok"] != true || testOK["message"] == "" {
		t.Fatalf("测试消息应成功: %v", testOK)
	}
	assertNoSecretFields(t, rawTestOK, "http-test-key-123456", "http-test-secret")
	hits, bodies, queries := capture.snapshot()
	if hits != 1 || !strings.Contains(bodies[0], "企业微信通知测试") || !strings.Contains(queries[0], "sign=") {
		t.Fatalf("测试消息请求异常: hits=%d bodies=%v queries=%v", hits, bodies, queries)
	}
	capture.setFail(true)
	_, testFail, rawTestFail := e.adminCall(t, http.MethodPost, "/api/v1/forms/"+itoa64(formID)+"/notification/test", nil, true, http.StatusOK)
	if testFail["ok"] != false || testFail["error"] == "" {
		t.Fatalf("测试消息失败结果异常: %v", testFail)
	}
	assertNoSecretFields(t, rawTestFail, "http-test-key-123456", "http-test-secret")

	// 未知字段、CSRF 与不存在表单校验。
	e.adminCall(t, http.MethodPut, path, map[string]any{"enabled": false, "extra": 1}, true, http.StatusBadRequest)
	e.adminCall(t, http.MethodPut, path, map[string]any{"enabled": false}, false, http.StatusForbidden)
	e.adminCall(t, http.MethodGet, "/api/v1/forms/999999/notification", nil, false, http.StatusNotFound)
	// 通知配置接口均要求 form:write：viewer 拒绝，operator 允许。
	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	e.adminCall(t, http.MethodGet, path, nil, false, http.StatusForbidden)
	e.adminCall(t, http.MethodPut, path, map[string]any{"enabled": false}, true, http.StatusForbidden)
	e.adminCall(t, http.MethodPost, "/api/v1/forms/"+itoa64(formID)+"/notification/test", nil, true, http.StatusForbidden)
	e.logout(t)
	e.login(t, "admin", "devpassword123")
	e.createTestUser(t, "operator2", "operator", "operatorpass123")
	e.logout(t)
	e.login(t, "operator2", "operatorpass123")
	e.adminCall(t, http.MethodGet, path, nil, false, http.StatusOK)
	e.adminCall(t, http.MethodPut, path, map[string]any{"enabled": false}, true, http.StatusOK)
	e.logout(t)
	e.login(t, "admin", "devpassword123")
}

func TestSubmissionNotificationAsyncRetryAndDetail(t *testing.T) {
	capture, notifClient := newHTTPWecomTestClient(t)
	e := newEnvWithNotificationClient(t, "", nil, notifClient)
	form, _ := e.createHTTPForm(t, map[string]any{"name": "异步通知表单", "schema": httpFormSchema(), "status": 1})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	notifPath := "/api/v1/forms/" + itoa64(formID) + "/notification"
	e.adminJSON(t, http.MethodPut, notifPath, map[string]any{
		"enabled": true, "webhookUrl": httpTestWebhook, "secret": "http-test-secret",
	}, http.StatusOK)

	// 公开新增提交：异步发送成功后详情接口附带通知状态，且只发送一次。
	publicClient := e.publicClient()
	_, created, _ := e.publicCall(t, publicClient, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三", "phone": "13800138000"},
	}, true, nil, http.StatusCreated)
	sub := created["submission"].(map[string]any)
	sid := int64(sub["id"].(float64))
	editToken := created["editToken"].(string)
	delivery := waitHTTPNotificationStatus(t, e, formID, sid, "success")
	if delivery["attempts"].(float64) != 1 || delivery["responseCode"].(float64) != 200 {
		t.Fatalf("异步成功状态异常: %v", delivery)
	}
	hits, bodies, _ := capture.snapshot()
	if hits != 1 || !strings.Contains(bodies[0], "138****8000") || strings.Contains(bodies[0], "13800138000") ||
		strings.Contains(bodies[0], "http-test-key-123456") || strings.Contains(bodies[0], "http-test-secret") || strings.Contains(bodies[0], editToken) {
		t.Fatalf("通知请求内容异常: hits=%d body=%s", hits, bodies)
	}
	var deliveryRows int
	if err := e.store.DB().QueryRow(`SELECT COUNT(1) FROM form_notification_deliveries WHERE submission_id = ?`, sid).Scan(&deliveryRows); err != nil || deliveryRows != 1 {
		t.Fatalf("提交应只有一条发送记录: count=%d err=%v", deliveryRows, err)
	}

	// 修改提交不触发通知。
	e.publicCall(t, publicClient, http.MethodPatch, "/api/v1/public/forms/"+publicID+"/submissions/"+itoa64(sid), map[string]any{
		"data": map[string]any{"name": "李四", "phone": "13900139000"},
	}, true, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)
	time.Sleep(100 * time.Millisecond)
	if hits2, _, _ := capture.snapshot(); hits2 != 1 {
		t.Fatalf("修改提交不应再次发送通知: hits=%d", hits2)
	}
	_, detailAfter, _ := e.adminCall(t, http.MethodGet, fmt.Sprintf("/api/v1/forms/%d/submissions/%d", formID, sid), nil, false, http.StatusOK)
	if n := detailAfter["notification"].(map[string]any); n["status"] != "success" || n["attempts"].(float64) != 1 {
		t.Fatalf("修改后通知状态不应改变: %v", n)
	}

	// 失败后自动退避重试 3 次并落库失败原因，手动重试复用同一记录 attempts+1。
	capture.setFail(true)
	_, created2, _ := e.publicCall(t, publicClient, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{"name": "失败用户"},
	}, true, nil, http.StatusCreated)
	sid2 := int64(created2["submission"].(map[string]any)["id"].(float64))
	failed := waitHTTPNotificationStatus(t, e, formID, sid2, "failed")
	if failed["attempts"].(float64) != 3 || failed["responseCode"].(float64) != 200 {
		t.Fatalf("自动重试失败记录异常: %v", failed)
	}
	lastErr, _ := failed["lastError"].(string)
	if !strings.Contains(lastErr, "errcode=93000") {
		t.Fatalf("失败原因应保留 errcode: %q", lastErr)
	}
	for _, forbidden := range []string{"http-test-key-123456", "http-test-secret", "qyapi.weixin.qq.com"} {
		if strings.Contains(lastErr, forbidden) {
			t.Fatalf("lastError 泄露敏感值 %q: %s", forbidden, lastErr)
		}
	}
	if hits3, _, _ := capture.snapshot(); hits3 != 4 {
		t.Fatalf("第二次提交初始发送与重试应累计增加 3 次请求: hits=%d", hits3)
	}
	retryPath := fmt.Sprintf("/api/v1/forms/%d/submissions/%d/notification/retry", formID, sid2)
	// viewer 拒绝重试（form:write）与导出（form:submission:read），operator 允许重试/导出。
	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	e.adminCall(t, http.MethodPost, retryPath, nil, true, http.StatusForbidden)
	e.adminCall(t, http.MethodGet, fmt.Sprintf("/api/v1/forms/%d/submissions/%d", formID, sid2), nil, false, http.StatusForbidden)
	e.logout(t)
	e.login(t, "admin", "devpassword123")
	e.createTestUser(t, "operator3", "operator", "operatorpass123")
	e.logout(t)
	e.login(t, "operator3", "operatorpass123")
	capture.setFail(false)
	_, retried, _ := e.adminCall(t, http.MethodPost, retryPath, nil, true, http.StatusOK)
	retriedNotif := retried["notification"].(map[string]any)
	if retriedNotif["id"].(float64) != failed["id"].(float64) || retriedNotif["status"] != "success" ||
		retriedNotif["attempts"].(float64) != 4 || retriedNotif["lastError"] != "" {
		t.Fatalf("手动重试记录异常: %v (原=%v)", retriedNotif, failed)
	}
	if hits4, _, _ := capture.snapshot(); hits4 != 5 {
		t.Fatalf("手动重试应只新增一次请求: hits=%d", hits4)
	}
	_, again, _ := e.adminCall(t, http.MethodPost, retryPath, nil, true, http.StatusBadRequest)
	if again["code"] != "invalid_argument" {
		t.Fatalf("已成功记录重试应拒绝: %v", again)
	}
	if hits5, _, _ := capture.snapshot(); hits5 != 5 {
		t.Fatalf("已成功记录重试不应发送: hits=%d", hits5)
	}
	if err := e.store.DB().QueryRow(`SELECT COUNT(1) FROM form_notification_deliveries WHERE submission_id = ?`, sid2).Scan(&deliveryRows); err != nil || deliveryRows != 1 {
		t.Fatalf("手动重试不应新增发送记录: count=%d err=%v", deliveryRows, err)
	}
	// 空通知记录提交无记录时重试返回清晰错误；先切回管理员验证不存在提交。
	e.logout(t)
	e.login(t, "admin", "devpassword123")
	_, _, _ = e.adminCall(t, http.MethodPost, fmt.Sprintf("/api/v1/forms/%d/submissions/999999/notification/retry", formID), nil, true, http.StatusNotFound)
	// 无通知记录的历史提交重试返回 404。
	e.adminJSON(t, http.MethodPut, notifPath, map[string]any{"enabled": false}, http.StatusOK)
	_, created3, _ := e.publicCall(t, publicClient, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{"name": "无通知"},
	}, true, nil, http.StatusCreated)
	sid3 := int64(created3["submission"].(map[string]any)["id"].(float64))
	_, noRecord, _ := e.adminCall(t, http.MethodPost, fmt.Sprintf("/api/v1/forms/%d/submissions/%d/notification/retry", formID, sid3), nil, true, http.StatusNotFound)
	if noRecord["code"] != "not_found" {
		t.Fatalf("无通知记录重试错误码异常: %v", noRecord)
	}
	_, detail3, _ := e.adminCall(t, http.MethodGet, fmt.Sprintf("/api/v1/forms/%d/submissions/%d", formID, sid3), nil, false, http.StatusOK)
	if detail3["notification"] != nil {
		t.Fatalf("未触发通知的详情 notification 应为 null: %v", detail3["notification"])
	}
}

func TestFormSubmissionsExportXLSXAndPermissions(t *testing.T) {
	capture, notifClient := newHTTPWecomTestClient(t)
	e := newEnvWithNotificationClient(t, "", nil, notifClient)
	rules := []map[string]any{
		{"type": "input", "field": "name", "title": "姓名", "validate": []any{map[string]any{"required": true}}},
		{"type": "select", "field": "choice", "title": "选择", "options": []any{
			map[string]any{"label": "选项一", "value": "a"},
			map[string]any{"label": "选项二", "value": "b"},
		}},
		{"type": "hidden_location", "field": "location", "title": "定位"},
	}
	exportSchema := httpFormSchema(rules...)
	delete(exportSchema["settings"].(map[string]any), "fieldPresets")
	form, _ := e.createHTTPForm(t, map[string]any{"name": "导出/表单:2026", "schema": exportSchema, "status": 1})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	exportPath := fmt.Sprintf("/api/v1/forms/%d/submissions/export.xlsx", formID)

	// 空记录导出仅表头，响应头与文件名正确。
	resp, emptyBody := fetchRaw(t, e, exportPath)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("空导出状态=%d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("xlsx Content-Type=%q", ct)
	}
	cd := resp.Header.Get("Content-Disposition")
	if !strings.Contains(cd, "attachment") || !strings.Contains(cd, "filename*=UTF-8''") || !strings.Contains(cd, url.PathEscape("提交记录")) ||
		!strings.Contains(cd, url.PathEscape(".xlsx")) || !strings.Contains(cd, "form-"+itoa64(formID)+"-submissions.xlsx") {
		t.Fatalf("xlsx Content-Disposition=%q", cd)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("xlsx Cache-Control=%q", resp.Header.Get("Cache-Control"))
	}
	emptyRows := readHTTPXLSXRows(t, emptyBody)
	if len(emptyRows) != 1 || len(emptyRows[0]) != 6 || emptyRows[0][0] != "提交时间" || emptyRows[0][3] != "姓名" || emptyRows[0][5] != "定位" {
		t.Fatalf("空导出表头异常: %v", emptyRows)
	}

	// 公开提交两条（第二条修改一次并包含公式注入文本），导出映射与防注入校验。
	client := e.publicClient()
	_, created1, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三", "choice": "b", "location": map[string]any{"lat": 31.230416, "lng": 121.473701, "accuracy": 10, "source": "browser"}},
	}, true, nil, http.StatusCreated)
	_, created2, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{"name": "=1+1", "choice": "a", "location": map[string]any{"source": "denied"}},
	}, true, nil, http.StatusCreated)
	sub2 := created2["submission"].(map[string]any)
	sid2 := int64(sub2["id"].(float64))
	e.publicCall(t, client, http.MethodPatch, "/api/v1/public/forms/"+publicID+"/submissions/"+itoa64(sid2), map[string]any{
		"data": map[string]any{"name": "李四", "choice": "a", "location": map[string]any{"source": "denied"}},
	}, true, map[string]string{"X-Edit-Token": created2["editToken"].(string)}, http.StatusOK)
	_ = created1
	resp, body := fetchRaw(t, e, exportPath)
	if resp.StatusCode != http.StatusOK || len(body) == 0 {
		t.Fatalf("导出响应异常: status=%d len=%d", resp.StatusCode, len(body))
	}
	rows := readHTTPXLSXRows(t, body)
	if len(rows) != 3 {
		t.Fatalf("导出行数=%d want=3", len(rows))
	}
	if strings.Join(rows[0], "|") != "提交时间|最后更新时间|修改次数|姓名|选择|定位" {
		t.Fatalf("导出表头=%v", rows[0])
	}
	if rows[1][3] != "张三" || rows[1][4] != "选项二" || !strings.Contains(rows[1][5], "纬度 31.230416, 经度 121.473701（±10 米）") || rows[1][2] != "1" {
		t.Fatalf("首条导出映射异常: %v", rows[1])
	}
	if rows[2][3] != "李四" || rows[2][4] != "选项一" || rows[2][5] != "用户拒绝定位（降级）" || rows[2][2] != "2" {
		t.Fatalf("修改后导出行异常: %v", rows[2])
	}

	// 公式注入：姓名以 = 开头时导出加单引号前缀。
	_, created3, _ := e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{"name": "=HYPERLINK(\"http://evil\")", "choice": "a"},
	}, true, nil, http.StatusCreated)
	_ = created3
	resp, body = fetchRaw(t, e, exportPath)
	if resp.StatusCode != http.StatusOK {
		t.Fatal("公式注入导出失败")
	}
	rows = readHTTPXLSXRows(t, body)
	if len(rows) != 4 || rows[3][3] != `'=HYPERLINK("http://evil")` {
		t.Fatalf("公式注入未转义: %v", rows)
	}
	if hits, _, _ := capture.snapshot(); hits != 0 {
		t.Fatalf("未配置通知的导出表单不应触发企微请求: hits=%d", hits)
	}

	// 权限：viewer 拒绝（form:submission:read），operator 允许；无权限返回 403。
	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	e.adminCall(t, http.MethodGet, exportPath, nil, false, http.StatusForbidden)
	e.logout(t)
	e.login(t, "admin", "devpassword123")
	e.createTestUser(t, "operator4", "operator", "operatorpass123")
	e.logout(t)
	e.login(t, "operator4", "operatorpass123")
	respOp, bodyOp := fetchRaw(t, e, exportPath)
	if respOp.StatusCode != http.StatusOK || len(readHTTPXLSXRows(t, bodyOp)) != 4 {
		t.Fatalf("运营导出 XLSX 失败: status=%d", respOp.StatusCode)
	}
	e.logout(t)
	e.login(t, "admin", "devpassword123")
	e.adminCall(t, http.MethodGet, "/api/v1/forms/999999/submissions/export.xlsx", nil, false, http.StatusNotFound)
}

func readHTTPXLSXRows(t *testing.T, data []byte) [][]string {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("解析导出 XLSX 失败: %v", err)
	}
	defer f.Close()
	rows, err := f.GetRows("提交记录")
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
