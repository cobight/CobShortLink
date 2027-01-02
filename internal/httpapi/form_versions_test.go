package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestAdminFormTemplateVersionHistoryAndRestore(t *testing.T) {
	e := newEnv(t)
	schema := httpFormSchema()
	createRes, _ := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{
		"name": "版本模板", "description": "模板描述", "schema": schema, "changeNote": "初始版本说明",
	}, http.StatusCreated)
	tpl := createRes["template"].(map[string]any)
	tplID := int64(tpl["id"].(float64))
	if tpl["version"].(float64) != 1 {
		t.Fatalf("创建模板后 version 应为 1: %v", tpl)
	}

	// v1 历史列表与详情。
	list, _ := e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions", nil, http.StatusOK)
	if list["total"].(float64) != 1 || list["currentVersion"].(float64) != 1 {
		t.Fatalf("初始版本列表异常: %v", list)
	}
	items := list["items"].([]any)
	v1Item := items[0].(map[string]any)
	if v1Item["version"].(float64) != 1 || v1Item["changeNote"] != "初始版本说明" ||
		v1Item["current"] != true || v1Item["fieldCount"].(float64) != 3 ||
		v1Item["createdByName"] == "" || v1Item["createdAt"].(float64) <= 0 {
		t.Fatalf("v1 摘要异常: %v", v1Item)
	}
	detailRes, _ := e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions/1", nil, http.StatusOK)
	v1 := detailRes["version"].(map[string]any)
	if v1["name"] != "版本模板" || v1["description"] != "模板描述" || v1["status"].(float64) != 1 ||
		v1["changeNote"] != "初始版本说明" || len(v1["schema"].(map[string]any)["rules"].([]any)) != 3 {
		t.Fatalf("v1 详情异常: %v", v1)
	}

	// PATCH 内容无变化：不递增版本、不生成新版本，也不覆盖版本说明。
	unchangedRes, _ := e.adminJSON(t, http.MethodPatch, "/api/v1/form-templates/"+itoa64(tplID), map[string]any{
		"name": "版本模板", "description": "模板描述", "schema": schema, "status": 1, "changeNote": "不应生成", "baseVersion": 1,
	}, http.StatusOK)
	if unchangedRes["changed"] != false || unchangedRes["template"].(map[string]any)["version"].(float64) != 1 {
		t.Fatalf("无变化 PATCH 响应异常: %v", unchangedRes)
	}
	list, _ = e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions", nil, http.StatusOK)
	if list["total"].(float64) != 1 {
		t.Fatalf("无变化 PATCH 不应生成版本: %v", list)
	}

	// 内容变化：生成 v2，记录版本说明与保存人。
	newRules := append(httpBaseRules(), map[string]any{"type": "input", "field": "email", "title": "邮箱"})
	changedRes, _ := e.adminJSON(t, http.MethodPatch, "/api/v1/form-templates/"+itoa64(tplID), map[string]any{
		"schema": httpFormSchema(newRules...), "changeNote": "新增邮箱字段", "baseVersion": 1,
	}, http.StatusOK)
	if changedRes["changed"] != true || changedRes["template"].(map[string]any)["version"].(float64) != 2 {
		t.Fatalf("内容变化 PATCH 响应异常: %v", changedRes)
	}
	list, _ = e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions", nil, http.StatusOK)
	items = list["items"].([]any)
	if list["total"].(float64) != 2 || len(items) != 2 {
		t.Fatalf("v2 版本列表异常: %v", list)
	}
	latest := items[0].(map[string]any)
	if latest["version"].(float64) != 2 || latest["current"] != true || latest["changeNote"] != "新增邮箱字段" ||
		latest["fieldCount"].(float64) != 4 {
		t.Fatalf("v2 摘要异常: %v", latest)
	}
	if items[1].(map[string]any)["current"] != false {
		t.Fatalf("v1 不应标记为当前版本: %v", items[1])
	}

	// 基于 v2 创建表单，恢复 v1 后该表单仍保留创建时字段快照。
	form, _ := e.createHTTPForm(t, map[string]any{"templateId": tplID, "name": "版本表单", "status": 1})
	formID := int64(form["id"].(float64))
	if len(form["schema"].(map[string]any)["rules"].([]any)) != 4 {
		t.Fatalf("表单创建快照异常: %v", form)
	}

	restoreRes, _ := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates/"+itoa64(tplID)+"/versions/1/restore", map[string]any{"baseVersion": 2}, http.StatusOK)
	restored := restoreRes["template"].(map[string]any)
	if restored["version"].(float64) != 3 || restored["description"] != "模板描述" ||
		len(restored["schema"].(map[string]any)["rules"].([]any)) != 3 {
		t.Fatalf("恢复 v1 响应异常: %v", restored)
	}
	list, _ = e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions", nil, http.StatusOK)
	items = list["items"].([]any)
	if list["total"].(float64) != 3 || len(items) != 3 {
		t.Fatalf("恢复后历史版本数量异常: %v", list)
	}
	if items[0].(map[string]any)["version"].(float64) != 3 ||
		items[0].(map[string]any)["changeNote"] != "恢复自 v1" ||
		items[0].(map[string]any)["current"] != true {
		t.Fatalf("恢复生成的 v3 摘要异常: %v", items[0])
	}
	// 旧版本历史全部保留且内容未变。
	v2Detail, _ := e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions/2", nil, http.StatusOK)
	if len(v2Detail["version"].(map[string]any)["schema"].(map[string]any)["rules"].([]any)) != 4 {
		t.Fatalf("恢复后 v2 快照被改写: %v", v2Detail)
	}
	gotForm, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	if len(gotForm["form"].(map[string]any)["schema"].(map[string]any)["rules"].([]any)) != 4 {
		t.Fatalf("恢复模板影响了已创建表单快照: %v", gotForm)
	}

	// 重复恢复相同内容仍生成新版本，支持自定义恢复说明。
	restoreAgain, _ := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates/"+itoa64(tplID)+"/versions/1/restore", map[string]any{"note": "手动回滚", "baseVersion": 3}, http.StatusOK)
	if restoreAgain["template"].(map[string]any)["version"].(float64) != 4 {
		t.Fatalf("重复恢复应生成 v4: %v", restoreAgain)
	}
	v4Res, _ := e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions/4", nil, http.StatusOK)
	if v4Res["version"].(map[string]any)["changeNote"] != "手动回滚" {
		t.Fatalf("恢复自定义说明未保存: %v", v4Res)
	}

	// 错误路径：未知版本/模板 404、非法版本号 400、未知字段 400。
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions/99", nil, http.StatusNotFound)
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates/"+itoa64(tplID)+"/versions/99/restore", map[string]any{"baseVersion": 4}, http.StatusNotFound)
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/999999/versions", nil, http.StatusNotFound)
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions/abc", nil, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates/"+itoa64(tplID)+"/versions/1/restore", map[string]any{"extra": 1, "baseVersion": 4}, http.StatusBadRequest)
	// 超长版本说明参数校验。
	longNote := strings.Repeat("长", 201)
	e.adminJSON(t, http.MethodPatch, "/api/v1/form-templates/"+itoa64(tplID), map[string]any{
		"description": "新描述", "changeNote": longNote, "baseVersion": 4,
	}, http.StatusBadRequest)

	// 删除模板后历史版本级联清理，接口 404。
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	e.adminJSON(t, http.MethodDelete, "/api/v1/form-templates/"+itoa64(tplID)+"?baseVersion=4", nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates/"+itoa64(tplID)+"/versions", nil, http.StatusNotFound)
	var remaining int
	if err := e.store.DB().QueryRowContext(context.Background(),
		`SELECT COUNT(1) FROM form_template_versions WHERE template_id = ?`, tplID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("删除模板后历史版本未清理: remaining=%d err=%v", remaining, err)
	}
}

func TestAdminFormTemplateVersionsPermissionMatrix(t *testing.T) {
	e := newEnv(t)
	createRes, _ := e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{
		"name": "权限版本模板", "description": "描述", "schema": httpFormSchema(),
	}, http.StatusCreated)
	tplID := int64(createRes["template"].(map[string]any)["id"].(float64))
	versionsPath := "/api/v1/form-templates/" + itoa64(tplID) + "/versions"
	detailPath := versionsPath + "/1"
	restorePath := detailPath + "/restore"

	// 未登录访问版本列表/详情/恢复全部 401。
	anon := &http.Client{}
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, versionsPath, nil},
		{http.MethodGet, detailPath, nil},
		{http.MethodPost, restorePath, map[string]any{}},
	} {
		resp, err := anon.Do(e.req(tc.method, tc.path, tc.body, true))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("匿名 %s %s 状态=%d want=401", tc.method, tc.path, resp.StatusCode)
		}
	}

	// 运营与只读：可查看版本列表/详情，不可恢复（403）。
	e.createTestUser(t, "operator1", "operator", "operatorpass123")
	e.logout(t)
	e.login(t, "operator1", "operatorpass123")
	e.adminJSON(t, http.MethodGet, versionsPath, nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, detailPath, nil, http.StatusOK)
	e.adminJSON(t, http.MethodPost, restorePath, map[string]any{}, http.StatusForbidden)

	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	e.adminJSON(t, http.MethodGet, versionsPath, nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, detailPath, nil, http.StatusOK)
	e.adminJSON(t, http.MethodPost, restorePath, map[string]any{}, http.StatusForbidden)

	// 管理员可恢复，恢复后版本号递增。
	e.createTestUser(t, "admin2", "admin", "adminpass123")
	e.logout(t)
	e.login(t, "admin2", "adminpass123")
	restored, _ := e.adminJSON(t, http.MethodPost, restorePath, map[string]any{"baseVersion": 1}, http.StatusOK)
	if restored["template"].(map[string]any)["version"].(float64) != 2 {
		t.Fatalf("admin 恢复失败: %v", restored)
	}

	// 超级管理员可恢复。
	e.logout(t)
	e.login(t, "admin", "devpassword123")
	restoredSuper, _ := e.adminJSON(t, http.MethodPost, restorePath, map[string]any{"note": "超管恢复", "baseVersion": 2}, http.StatusOK)
	if restoredSuper["template"].(map[string]any)["version"].(float64) != 3 {
		t.Fatalf("super_admin 恢复失败: %v", restoredSuper)
	}
}
