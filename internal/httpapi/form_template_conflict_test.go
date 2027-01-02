package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"sync"
	"testing"
)

// loginAdminClient 创建独立 Cookie 会话并登录指定账号，用于模拟多个管理端会话。
func loginAdminClient(t *testing.T, e *env, username, password string) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req, err := http.NewRequest(http.MethodPost, e.baseURL+e.cfg.AdminPath+"/auth/login", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "fetch")
	req.Header.Set("Origin", e.baseURL)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("独立会话登录 %s 失败: %d %s", username, resp.StatusCode, data)
	}
	return client
}

// adminJSONWithClient 使用指定独立会话发送管理端 JSON 请求。
func adminJSONWithClient(t *testing.T, e *env, client *http.Client, method, path string, body any, want int) (map[string]any, []byte) {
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
	req.Header.Set("X-Requested-With", "fetch")
	req.Header.Set("Origin", e.baseURL)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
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
	return out, data
}

// assertTemplateConflictBody 校验 409 模板版本冲突错误结构完整且不泄露敏感字段。
func assertTemplateConflictBody(t *testing.T, body map[string]any, templateID int64, wantVersion int, wantBy, wantNote string) {
	t.Helper()
	if body["code"] != "template_version_conflict" {
		t.Fatalf("409 错误码异常: %v", body)
	}
	if msg, _ := body["error"].(string); msg == "" {
		t.Fatalf("409 错误消息为空: %v", body)
	}
	current, ok := body["current"].(map[string]any)
	if !ok {
		t.Fatalf("409 缺少 current 对象: %v", body)
	}
	if int64(current["templateId"].(float64)) != templateID ||
		int(current["currentVersion"].(float64)) != wantVersion ||
		current["updatedAt"].(float64) <= 0 ||
		current["updatedByName"] != wantBy ||
		current["changeNote"] != wantNote {
		t.Fatalf("current 信息异常: %v", current)
	}
	if _, ok := current["updatedBy"].(float64); !ok {
		t.Fatalf("current 缺少 updatedBy: %v", current)
	}
	if len(current) != 6 {
		t.Fatalf("current 包含预期外字段: %v", current)
	}
	for _, forbidden := range []string{"passwordHash", "password_hash", "editToken", "session"} {
		if _, ok := current[forbidden]; ok {
			t.Fatalf("current 泄露敏感字段 %s: %v", forbidden, current)
		}
	}
}

func TestAdminFormTemplateOptimisticLockValidationAndConflict(t *testing.T) {
	e := newEnv(t)
	schema := httpFormSchema()
	createRes, _ := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{
		"name": "乐观锁模板", "description": "初始描述", "schema": schema, "changeNote": "初始版本",
	}, http.StatusCreated)
	tpl := createRes["template"].(map[string]any)
	tplID := int64(tpl["id"].(float64))
	base := "/api/v1/form-templates/" + itoa64(tplID)
	// 创建接口无需 baseVersion，返回 v1。
	if tpl["version"].(float64) != 1 {
		t.Fatalf("创建模板版本异常: %v", tpl)
	}

	// 缺失或非法 baseVersion 一律 400。
	for _, body := range []map[string]any{
		{"name": "缺版本"},
		{"name": "零版本", "baseVersion": 0},
		{"name": "负版本", "baseVersion": -1},
	} {
		res, _ := e.adminJSON(t, http.MethodPatch, base, body, http.StatusBadRequest)
		if res["code"] != "invalid_argument" || res["error"] == "" {
			t.Fatalf("PATCH 非法 baseVersion 错误结构异常: %v", res)
		}
	}
	e.adminJSON(t, http.MethodPatch, base, map[string]any{"name": "文本版本", "baseVersion": "1"}, http.StatusBadRequest)
	for _, path := range []string{base, base + "?baseVersion=0", base + "?baseVersion=-2", base + "?baseVersion=abc"} {
		res, _ := e.adminJSON(t, http.MethodDelete, path, nil, http.StatusBadRequest)
		if res["code"] != "invalid_argument" || res["error"] == "" {
			t.Fatalf("DELETE 非法 baseVersion 错误结构异常: %v", res)
		}
	}
	restoreBase := base + "/versions/1/restore"
	e.adminJSON(t, http.MethodPost, restoreBase, nil, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPost, restoreBase, map[string]any{}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPost, restoreBase, map[string]any{"baseVersion": 0}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPost, restoreBase, map[string]any{"baseVersion": -1}, http.StatusBadRequest)

	// 缺失版本号等非法请求不能污染模板与版本历史。
	if got, _ := e.adminJSON(t, http.MethodGet, base, nil, http.StatusOK); got["template"].(map[string]any)["version"].(float64) != 1 {
		t.Fatalf("非法请求改变了模板版本: %v", got)
	}
	if list, _ := e.adminJSON(t, http.MethodGet, base+"/versions", nil, http.StatusOK); list["total"].(float64) != 1 {
		t.Fatalf("非法请求生成了版本历史: %v", list)
	}

	// 错误 baseVersion 返回 409 与最新版本信息，模板与历史不变。
	conflict, rawConflict := e.adminJSON(t, http.MethodPatch, base, map[string]any{
		"name": "错误版本修改", "baseVersion": 2,
	}, http.StatusConflict)
	assertTemplateConflictBody(t, conflict, tplID, 1, "超级管理员", "初始版本")
	assertNoSecretFields(t, rawConflict, "passwordHash", "password_hash", "$2a$", "$2b$")
	got, _ := e.adminJSON(t, http.MethodGet, base, nil, http.StatusOK)
	if got["template"].(map[string]any)["name"] != "乐观锁模板" || got["template"].(map[string]any)["version"].(float64) != 1 {
		t.Fatalf("冲突后模板内容被修改: %v", got)
	}
	if list, _ := e.adminJSON(t, http.MethodGet, base+"/versions", nil, http.StatusOK); list["total"].(float64) != 1 {
		t.Fatalf("冲突后版本历史被污染: %v", list)
	}

	// 正确 baseVersion 且内容无变化：changed=false，不生成新版本。
	unchanged, _ := e.adminJSON(t, http.MethodPatch, base, map[string]any{
		"name": "乐观锁模板", "description": "初始描述", "schema": schema, "changeNote": "不应生成", "baseVersion": 1,
	}, http.StatusOK)
	if unchanged["changed"] != false || unchanged["template"].(map[string]any)["version"].(float64) != 1 {
		t.Fatalf("无变化 PATCH 响应异常: %v", unchanged)
	}
	if list, _ := e.adminJSON(t, http.MethodGet, base+"/versions", nil, http.StatusOK); list["total"].(float64) != 1 {
		t.Fatalf("无变化 PATCH 不应生成版本: %v", list)
	}

	// 正确 baseVersion 更新成功并生成 v2。
	newRules := append(httpBaseRules(), map[string]any{"type": "input", "field": "email", "title": "邮箱"})
	updated, _ := e.adminJSON(t, http.MethodPatch, base, map[string]any{
		"schema": httpFormSchema(newRules...), "changeNote": "新增邮箱字段", "baseVersion": 1,
	}, http.StatusOK)
	if updated["changed"] != true || updated["template"].(map[string]any)["version"].(float64) != 2 {
		t.Fatalf("正确版本 PATCH 响应异常: %v", updated)
	}

	// 过期 baseVersion（被他人更新后仍持 v1）更新/删除/恢复都返回 409 且不改数据。
	staleConflict, _ := e.adminJSON(t, http.MethodPatch, base, map[string]any{
		"name": "过期保存", "changeNote": "不应写入", "baseVersion": 1,
	}, http.StatusConflict)
	assertTemplateConflictBody(t, staleConflict, tplID, 2, "超级管理员", "新增邮箱字段")
	staleDelete, _ := e.adminJSON(t, http.MethodDelete, base+"?baseVersion=1", nil, http.StatusConflict)
	assertTemplateConflictBody(t, staleDelete, tplID, 2, "超级管理员", "新增邮箱字段")
	staleRestore, _ := e.adminJSON(t, http.MethodPost, base+"/versions/1/restore", map[string]any{"baseVersion": 1}, http.StatusConflict)
	assertTemplateConflictBody(t, staleRestore, tplID, 2, "超级管理员", "新增邮箱字段")
	got, _ = e.adminJSON(t, http.MethodGet, base, nil, http.StatusOK)
	gotTpl := got["template"].(map[string]any)
	if gotTpl["name"] != "乐观锁模板" || gotTpl["version"].(float64) != 2 ||
		len(gotTpl["schema"].(map[string]any)["rules"].([]any)) != 4 {
		t.Fatalf("过期版本冲突后模板被污染: %v", gotTpl)
	}
	list, _ := e.adminJSON(t, http.MethodGet, base+"/versions", nil, http.StatusOK)
	if list["total"].(float64) != 2 || list["currentVersion"].(float64) != 2 {
		t.Fatalf("过期版本冲突后版本历史被污染: %v", list)
	}
	var versionCount, maxVersion int
	if err := e.store.DB().QueryRowContext(context.Background(),
		`SELECT COUNT(1), COALESCE(MAX(version), 0) FROM form_template_versions WHERE template_id = ?`, tplID).
		Scan(&versionCount, &maxVersion); err != nil || versionCount != 2 || maxVersion != 2 {
		t.Fatalf("版本历史异常: count=%d max=%d err=%v", versionCount, maxVersion, err)
	}

	// 正确 baseVersion 恢复历史版本：生成 v3，旧历史保留；再次以旧版本恢复冲突且不生成 v4。
	restored, _ := e.adminJSON(t, http.MethodPost, base+"/versions/1/restore", map[string]any{"baseVersion": 2}, http.StatusOK)
	if restored["template"].(map[string]any)["version"].(float64) != 3 ||
		len(restored["template"].(map[string]any)["schema"].(map[string]any)["rules"].([]any)) != 3 {
		t.Fatalf("恢复历史版本响应异常: %v", restored)
	}
	staleRestoreAgain, _ := e.adminJSON(t, http.MethodPost, base+"/versions/1/restore", map[string]any{"baseVersion": 2}, http.StatusConflict)
	assertTemplateConflictBody(t, staleRestoreAgain, tplID, 3, "超级管理员", "恢复自 v1")
	list, _ = e.adminJSON(t, http.MethodGet, base+"/versions", nil, http.StatusOK)
	if list["total"].(float64) != 3 || list["currentVersion"].(float64) != 3 {
		t.Fatalf("恢复冲突不应生成新版本: %v", list)
	}

	// 错误 baseVersion 删除冲突后模板与历史仍在；正确 baseVersion 删除成功并清理历史。
	deleteConflict, _ := e.adminJSON(t, http.MethodDelete, base+"?baseVersion=2", nil, http.StatusConflict)
	assertTemplateConflictBody(t, deleteConflict, tplID, 3, "超级管理员", "恢复自 v1")
	stillThere, _ := e.adminJSON(t, http.MethodGet, base, nil, http.StatusOK)
	if stillThere["template"].(map[string]any)["version"].(float64) != 3 {
		t.Fatalf("删除冲突后模板异常: %v", stillThere)
	}
	e.adminJSON(t, http.MethodDelete, base+"?baseVersion=3", nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, base, nil, http.StatusNotFound)
	if err := e.store.DB().QueryRowContext(context.Background(),
		`SELECT COUNT(1) FROM form_template_versions WHERE template_id = ?`, tplID).Scan(&versionCount); err != nil || versionCount != 0 {
		t.Fatalf("删除模板后版本历史未清理: count=%d err=%v", versionCount, err)
	}
}

func TestAdminFormTemplateConflictReportsLatestEditor(t *testing.T) {
	e := newEnv(t)
	createRes, _ := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{
		"name": "多人协作模板", "description": "描述", "schema": httpFormSchema(), "changeNote": "初始版本",
	}, http.StatusCreated)
	tplID := int64(createRes["template"].(map[string]any)["id"].(float64))
	base := "/api/v1/form-templates/" + itoa64(tplID)

	// 第二个管理员账号使用独立会话保存为 v2。
	e.createTestUser(t, "editor2", "admin", "editor2pass123")
	editor2 := loginAdminClient(t, e, "editor2", "editor2pass123")
	newRules := append(httpBaseRules(), map[string]any{"type": "input", "field": "email", "title": "邮箱"})
	updated, _ := adminJSONWithClient(t, e, editor2, http.MethodPatch, base, map[string]any{
		"schema": httpFormSchema(newRules...), "changeNote": "编辑者2补充邮箱", "baseVersion": 1,
	}, http.StatusOK)
	if updated["template"].(map[string]any)["version"].(float64) != 2 {
		t.Fatalf("editor2 保存失败: %v", updated)
	}

	// 原管理员仍持 v1 保存，收到冲突并显示 editor2、时间、v2 与版本说明。
	conflict, _ := e.adminJSON(t, http.MethodPatch, base, map[string]any{
		"name": "旧会话保存", "baseVersion": 1,
	}, http.StatusConflict)
	assertTemplateConflictBody(t, conflict, tplID, 2, "editor2", "编辑者2补充邮箱")
	// 恢复冲突也返回同一最新版本信息。
	restoreConflict, _ := e.adminJSON(t, http.MethodPost, base+"/versions/1/restore", map[string]any{"baseVersion": 1}, http.StatusConflict)
	assertTemplateConflictBody(t, restoreConflict, tplID, 2, "editor2", "编辑者2补充邮箱")
	// 原模板保持 editor2 的最新版，未生成额外版本。
	got, _ := e.adminJSON(t, http.MethodGet, base, nil, http.StatusOK)
	gotTpl := got["template"].(map[string]any)
	if gotTpl["name"] != "多人协作模板" || gotTpl["version"].(float64) != 2 ||
		len(gotTpl["schema"].(map[string]any)["rules"].([]any)) != 4 {
		t.Fatalf("冲突后原模板异常: %v", gotTpl)
	}
}

func TestAdminFormTemplateConcurrentPatchOnlyOneSucceeds(t *testing.T) {
	e := newEnv(t)
	createRes, _ := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{
		"name": "并发模板", "description": "初始", "schema": httpFormSchema(), "changeNote": "初始版本",
	}, http.StatusCreated)
	tplID := int64(createRes["template"].(map[string]any)["id"].(float64))
	base := "/api/v1/form-templates/" + itoa64(tplID)

	// 两个独立管理员会话同时以 baseVersion=1 保存不同内容。
	e.createTestUser(t, "concurrent1", "admin", "concurrentpass123")
	e.createTestUser(t, "concurrent2", "admin", "concurrentpass123")
	clientA := loginAdminClient(t, e, "concurrent1", "concurrentpass123")
	clientB := loginAdminClient(t, e, "concurrent2", "concurrentpass123")

	rulesA := append(httpBaseRules(), map[string]any{"type": "input", "field": "email", "title": "邮箱A"})
	rulesB := append(httpBaseRules(), map[string]any{"type": "input", "field": "phone2", "title": "电话B"})
	requests := []struct {
		client *http.Client
		body   map[string]any
	}{
		{clientA, map[string]any{"name": "并发A", "schema": httpFormSchema(rulesA...), "changeNote": "A 保存", "baseVersion": 1}},
		{clientB, map[string]any{"name": "并发B", "schema": httpFormSchema(rulesB...), "changeNote": "B 保存", "baseVersion": 1}},
	}

	type result struct {
		status int
		body   map[string]any
		err    error
	}
	start := make(chan struct{})
	results := make(chan result, len(requests))
	var wg sync.WaitGroup
	for _, item := range requests {
		wg.Add(1)
		go func(client *http.Client, body map[string]any) {
			defer wg.Done()
			payload, _ := json.Marshal(body)
			req, err := http.NewRequest(http.MethodPatch, e.baseURL+e.cfg.AdminPath+base, bytes.NewReader(payload))
			if err != nil {
				results <- result{err: err}
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Requested-With", "fetch")
			req.Header.Set("Origin", e.baseURL)
			<-start
			resp, err := client.Do(req)
			if err != nil {
				results <- result{err: err}
				return
			}
			defer resp.Body.Close()
			data, _ := io.ReadAll(resp.Body)
			var out map[string]any
			_ = json.Unmarshal(data, &out)
			results <- result{status: resp.StatusCode, body: out}
		}(item.client, item.body)
	}
	close(start)
	wg.Wait()
	close(results)

	successes, conflicts := 0, 0
	for res := range results {
		if res.err != nil {
			t.Fatalf("并发请求失败: %v", res.err)
		}
		switch res.status {
		case http.StatusOK:
			successes++
		case http.StatusConflict:
			conflicts++
			assertTemplateConflictBody(t, res.body, tplID, 2, res.body["current"].(map[string]any)["updatedByName"].(string), res.body["current"].(map[string]any)["changeNote"].(string))
		default:
			t.Fatalf("并发请求返回非预期状态: status=%d body=%v", res.status, res.body)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("并发同 baseVersion 应只有一个成功: success=%d conflict=%d", successes, conflicts)
	}

	// 最终版本号只递增一次，历史仅 v1/v2，无跳号与重复快照。
	got, _ := e.adminJSON(t, http.MethodGet, base, nil, http.StatusOK)
	gotTpl := got["template"].(map[string]any)
	if gotTpl["version"].(float64) != 2 {
		t.Fatalf("并发后模板版本异常: %v", gotTpl)
	}
	list, _ := e.adminJSON(t, http.MethodGet, base+"/versions", nil, http.StatusOK)
	if list["total"].(float64) != 2 || list["currentVersion"].(float64) != 2 {
		t.Fatalf("并发后版本历史异常: %v", list)
	}
	items := list["items"].([]any)
	if items[0].(map[string]any)["version"].(float64) != 2 || items[1].(map[string]any)["version"].(float64) != 1 {
		t.Fatalf("并发后版本列表异常: %v", items)
	}
	var distinctCount int
	if err := e.store.DB().QueryRowContext(context.Background(),
		`SELECT COUNT(DISTINCT version) FROM form_template_versions WHERE template_id = ?`, tplID).Scan(&distinctCount); err != nil || distinctCount != 2 {
		t.Fatalf("并发后版本快照重复或缺失: distinct=%d err=%v", distinctCount, err)
	}
}
