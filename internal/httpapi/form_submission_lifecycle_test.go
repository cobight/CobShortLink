package httpapi_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestManualSubmissionPermissionsAndNotifyHTTP(t *testing.T) {
	capture, notifClient := newHTTPWecomTestClient(t)
	e := newEnvWithNotificationClient(t, "", nil, notifClient)
	e.createTestUser(t, "op1", "operator", "operatorpass123")
	e.createTestUser(t, "op2", "operator", "operatorpass123")
	e.createTestUser(t, "admin2", "admin", "adminpass123")
	// 初始 admin 为超管；切换为 op1 创建表单，后续构造各类非创建者场景。
	e.logout(t)
	e.login(t, "op1", "operatorpass123")
	me, _ := e.adminJSON(t, http.MethodGet, "/auth/me", nil, http.StatusOK)
	op1ID := int64(me["user"].(map[string]any)["id"].(float64))

	form, rawForm := e.createHTTPForm(t, map[string]any{"name": "手动录入权限表单", "schema": httpFormSchema(), "status": 1})
	assertNoSecretFields(t, rawForm, "passwordHash", "password_hash")
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	if form["createdBy"] == nil || int64(form["createdBy"].(float64)) != op1ID {
		t.Fatalf("表单创建人异常: %v", form)
	}
	base := "/api/v1/forms/" + itoa64(formID)
	payload := map[string]any{"data": map[string]any{"name": "手动记录", "phone": "13800138000"}, "notify": false}

	// 未登录 401。
	anon := &http.Client{}
	resp, err := anon.Do(e.req(http.MethodPost, base+"/submissions", payload, true))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("匿名手动录入状态=%d 期望 401", resp.StatusCode)
	}

	// 非创建者（同角色运营、管理员、超管）均 403。
	for _, account := range []struct{ user, pass string }{
		{"op2", "operatorpass123"},
		{"admin2", "adminpass123"},
		{"admin", "devpassword123"},
	} {
		e.logout(t)
		e.login(t, account.user, account.pass)
		_, errRes, _ := e.adminCall(t, http.MethodPost, base+"/submissions", payload, true, http.StatusForbidden)
		if errRes["code"] != "forbidden" {
			t.Fatalf("%s 非创建者手动录入错误码异常: %v", account.user, errRes)
		}
	}

	// 创建者（运营）可手动录入；校验失败返回 400。
	e.logout(t)
	e.login(t, "op1", "operatorpass123")
	badCases := []map[string]any{
		{"data": map[string]any{"phone": "13800138000"}},
		{"data": map[string]any{"name": "张三", "phone": "12345"}},
		{"data": map[string]any{"name": "张三", "extra": "x"}},
		{"data": map[string]any{"name": "张三", "location": map[string]any{"lat": 91, "lng": 120}}},
	}
	for _, body := range badCases {
		e.adminJSON(t, http.MethodPost, base+"/submissions", body, http.StatusBadRequest)
	}
	// 未知字段 notify 之外拒绝。
	e.adminJSON(t, http.MethodPost, base+"/submissions", map[string]any{
		"data": map[string]any{"name": "张三"}, "notify": false, "unknown": true,
	}, http.StatusBadRequest)

	_, created, rawCreated := e.adminCall(t, http.MethodPost, base+"/submissions", map[string]any{
		"data": map[string]any{"name": "手动记录", "phone": "13800138000"}, "notify": false,
	}, true, http.StatusCreated)
	sub := created["submission"].(map[string]any)
	mid := int64(sub["id"].(float64))
	if sub["source"] != "manual" || int64(sub["createdBy"].(float64)) != op1ID ||
		sub["createdByName"] != "op1" || sub["deletedAt"].(float64) != 0 ||
		sub["formVersion"].(float64) != 1 || sub["revision"].(float64) != 1 {
		t.Fatalf("手动录入响应字段异常: %v", sub)
	}
	if mobile, _ := sub["data"].(map[string]any)["phone"].(string); mobile != "13800138000" {
		t.Fatalf("手动录入数据异常: %v", sub)
	}
	assertNoSecretFields(t, rawCreated, "editTokenHash", "edit_token_hash", "passwordHash", "password_hash", "$2a$", "$2b$")
	// notify=false 不触发通知且不创建发送记录。
	if _, detail, _ := e.adminCall(t, http.MethodGet, base+"/submissions/"+itoa64(mid), nil, false, http.StatusOK); detail["notification"] != nil {
		t.Fatalf("notify=false 不应创建通知发送记录: %v", detail)
	}

	// 开启企微通知后：notify=false 仍不发送；notify=true 异步发送并可在详情看到成功状态。
	notifPath := base + "/notification"
	e.adminJSON(t, http.MethodPut, notifPath, map[string]any{
		"enabled": true, "webhookUrl": httpTestWebhook, "secret": "http-test-secret",
	}, http.StatusOK)
	_, createdNoNotify, _ := e.adminCall(t, http.MethodPost, base+"/submissions", map[string]any{
		"data": map[string]any{"name": "不通知"}, "notify": false,
	}, true, http.StatusCreated)
	noNotifyID := int64(createdNoNotify["submission"].(map[string]any)["id"].(float64))
	_, createdNotify, _ := e.adminCall(t, http.MethodPost, base+"/submissions", map[string]any{
		"data": map[string]any{"name": "勾选通知"}, "notify": true,
	}, true, http.StatusCreated)
	notifyID := int64(createdNotify["submission"].(map[string]any)["id"].(float64))
	status := waitHTTPNotificationStatus(t, e, formID, notifyID, "success")
	if status["submissionId"].(float64) != float64(notifyID) {
		t.Fatalf("通知状态关联提交异常: %v", status)
	}
	time.Sleep(100 * time.Millisecond)
	hits, bodies, _ := capture.snapshot()
	if hits != 1 || len(bodies) != 1 || !strings.Contains(bodies[0], "勾选通知") {
		t.Fatalf("企微通知命中异常: hits=%d bodies=%v", hits, bodies)
	}
	if _, detail, _ := e.adminCall(t, http.MethodGet, base+"/submissions/"+itoa64(noNotifyID), nil, false, http.StatusOK); detail["notification"] != nil {
		t.Fatalf("notify=false 不应创建发送记录: %v", detail)
	}

	// 日志接口权限：viewer / 匿名拒绝；创建者可查，日志含手动录入 create。
	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	e.adminJSON(t, http.MethodGet, base+"/submissions/"+itoa64(mid)+"/logs", nil, http.StatusForbidden)
	e.logout(t)
	e.login(t, "op1", "operatorpass123")
	_, logsRes, _ := e.adminCall(t, http.MethodGet, base+"/submissions/"+itoa64(mid)+"/logs", nil, false, http.StatusOK)
	items := logsRes["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("手动录入日志数量异常: %v", logsRes)
	}
	logItem := items[0].(map[string]any)
	if logItem["action"] != "create" || logItem["actorType"] != "admin" || logItem["actorName"] != "op1" ||
		logItem["summary"] != "手动录入" {
		t.Fatalf("手动录入日志内容异常: %v", logItem)
	}

	// 公开接口与手动记录隔离：手动记录无 editToken，公开 GET/PATCH 返回 404。
	publicClient := e.publicClient()
	e.publicCall(t, publicClient, http.MethodGet, "/api/v1/public/forms/"+publicID+"/submissions/"+itoa64(mid), nil, false, nil, http.StatusNotFound)
	e.publicCall(t, publicClient, http.MethodPatch, "/api/v1/public/forms/"+publicID+"/submissions/"+itoa64(mid), map[string]any{"data": map[string]any{"name": "篡改"}}, true, nil, http.StatusNotFound)
}

func TestSubmissionDeleteRestoreLogsListExportHTTP(t *testing.T) {
	e := newEnv(t)
	e.createTestUser(t, "op1", "operator", "operatorpass123")
	e.createTestUser(t, "op2", "operator", "operatorpass123")
	e.createTestUser(t, "admin2", "admin", "adminpass123")
	e.logout(t)
	e.login(t, "op1", "operatorpass123")
	form, _ := e.createHTTPForm(t, map[string]any{"name": "生命周期列表表单", "schema": httpFormSchema(), "status": 1})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	base := "/api/v1/forms/" + itoa64(formID)

	// 公开提交两条（用于状态筛选、分页、搜索与导出）并保留第一条 editToken。
	publicClient := e.publicClient()
	_, pub1, _ := e.publicCall(t, publicClient, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{"name": "公开甲", "phone": "13800138000"},
	}, true, nil, http.StatusCreated)
	pub1ID := int64(pub1["submission"].(map[string]any)["id"].(float64))
	pub1Token := pub1["editToken"].(string)
	_, pub2, _ := e.publicCall(t, publicClient, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{"name": "公开乙"},
	}, true, nil, http.StatusCreated)
	pub2ID := int64(pub2["submission"].(map[string]any)["id"].(float64))
	_ = pub2ID
	_, manual, _ := e.adminCall(t, http.MethodPost, base+"/submissions", map[string]any{
		"data": map[string]any{"name": "手动丙"},
	}, true, http.StatusCreated)
	manualID := int64(manual["submission"].(map[string]any)["id"].(float64))

	// 非创建者（管理员/超管）删除按 form:submission:delete 允许；运营无删除权限 403。
	e.logout(t)
	e.login(t, "admin2", "adminpass123")
	e.adminJSON(t, http.MethodDelete, base+"/submissions/"+itoa64(pub1ID), nil, http.StatusOK)
	// 重复删除 409。
	_, dupRes, _ := e.adminCall(t, http.MethodDelete, base+"/submissions/"+itoa64(pub1ID), nil, true, http.StatusConflict)
	if dupRes["code"] != "conflict" {
		t.Fatalf("重复删除错误码异常: %v", dupRes)
	}
	// 管理端详情仍可查已删除记录。
	_, deletedDetail, _ := e.adminCall(t, http.MethodGet, base+"/submissions/"+itoa64(pub1ID), nil, false, http.StatusOK)
	dsub := deletedDetail["submission"].(map[string]any)
	if dsub["deletedAt"].(float64) <= 0 || dsub["deletedByName"] != "admin2" || dsub["deletedBy"] == nil {
		t.Fatalf("已删除详情字段异常: %v", dsub)
	}
	// 删除后公开 GET/PATCH 返回 404（即使持原 editToken）。
	path := "/api/v1/public/forms/" + publicID + "/submissions/" + itoa64(pub1ID)
	e.publicCall(t, publicClient, http.MethodGet, path, nil, false, map[string]string{"X-Edit-Token": pub1Token}, http.StatusNotFound)
	e.publicCall(t, publicClient, http.MethodPatch, path, map[string]any{"data": map[string]any{"name": "公开甲改"}}, true, map[string]string{"X-Edit-Token": pub1Token}, http.StatusNotFound)
	// 已删除记录也可查日志。
	e.adminJSON(t, http.MethodGet, base+"/submissions/"+itoa64(pub1ID)+"/logs", nil, http.StatusOK)

	// 恢复权限：非创建者（管理员/超管/同角色运营）403；未登录 401；创建者成功。
	e.adminJSON(t, http.MethodPost, base+"/submissions/"+itoa64(pub1ID)+"/restore", nil, http.StatusForbidden)
	e.logout(t)
	e.login(t, "admin", "devpassword123")
	e.adminJSON(t, http.MethodPost, base+"/submissions/"+itoa64(pub1ID)+"/restore", nil, http.StatusForbidden)
	e.logout(t)
	e.login(t, "op2", "operatorpass123")
	e.adminJSON(t, http.MethodPost, base+"/submissions/"+itoa64(pub1ID)+"/restore", nil, http.StatusForbidden)
	anon := &http.Client{}
	resp, err := anon.Do(e.req(http.MethodPost, base+"/submissions/"+itoa64(pub1ID)+"/restore", nil, true))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("匿名恢复状态=%d 期望 401", resp.StatusCode)
	}
	e.logout(t)
	e.login(t, "op1", "operatorpass123")
	// 运营无 form:submission:delete，删除返回 403。
	e.adminJSON(t, http.MethodDelete, base+"/submissions/"+itoa64(pub2ID), nil, http.StatusForbidden)
	_, restoredRes, _ := e.adminCall(t, http.MethodPost, base+"/submissions/"+itoa64(pub1ID)+"/restore", nil, true, http.StatusOK)
	rsub := restoredRes["submission"].(map[string]any)
	if rsub["deletedAt"].(float64) != 0 || rsub["deletedBy"] != nil || rsub["deletedByName"] != nil {
		t.Fatalf("恢复响应删除字段未清空: %v", rsub)
	}
	// 未删除记录恢复返回 409 明确提示。
	_, notDeletedRes, _ := e.adminCall(t, http.MethodPost, base+"/submissions/"+itoa64(pub1ID)+"/restore", nil, true, http.StatusConflict)
	if notDeletedRes["code"] != "conflict" || !strings.Contains(notDeletedRes["error"].(string), "未删除") {
		t.Fatalf("未删除恢复提示异常: %v", notDeletedRes)
	}
	// 恢复后公开接口按原 editToken 恢复可用。
	e.publicCall(t, publicClient, http.MethodGet, path, nil, false, map[string]string{"X-Edit-Token": pub1Token}, http.StatusOK)
	e.publicCall(t, publicClient, http.MethodPatch, path, map[string]any{"data": map[string]any{"name": "公开甲改", "phone": "13900139000"}}, true, map[string]string{"X-Edit-Token": pub1Token}, http.StatusOK)

	// 列表状态筛选：pub2 删除后默认 active 不含它，deleted 只含它，all 含全部；关键字搜索在对应状态内生效。
	e.logout(t)
	e.login(t, "admin2", "adminpass123")
	e.adminJSON(t, http.MethodDelete, base+"/submissions/"+itoa64(pub2ID), nil, http.StatusOK)
	listDefault, _ := e.adminJSON(t, http.MethodGet, base+"/submissions?page=1&pageSize=10", nil, http.StatusOK)
	if listDefault["total"].(float64) != 2 {
		t.Fatalf("默认列表应仅含正常记录: %v", listDefault)
	}
	listDeleted, _ := e.adminJSON(t, http.MethodGet, base+"/submissions?status=deleted&page=1&pageSize=10", nil, http.StatusOK)
	if listDeleted["total"].(float64) != 1 {
		t.Fatalf("deleted 列表数量异常: %v", listDeleted)
	}
	delItem := listDeleted["items"].([]any)[0].(map[string]any)
	if int64(delItem["id"].(float64)) != pub2ID || delItem["deletedAt"].(float64) <= 0 || delItem["deletedByName"] != "admin2" ||
		delItem["source"] != "public" {
		t.Fatalf("deleted 列表字段异常: %v", delItem)
	}
	listAll, _ := e.adminJSON(t, http.MethodGet, base+"/submissions?status=all&page=1&pageSize=10", nil, http.StatusOK)
	if listAll["total"].(float64) != 3 {
		t.Fatalf("all 列表数量异常: %v", listAll)
	}
	listAllPage, _ := e.adminJSON(t, http.MethodGet, base+"/submissions?status=all&page=2&pageSize=2", nil, http.StatusOK)
	if listAllPage["total"].(float64) != 3 || len(listAllPage["items"].([]any)) != 1 {
		t.Fatalf("all 状态分页异常: %v", listAllPage)
	}
	// 已删除记录关键字搜索（解密后当前状态）仍可命中。
	listSearch, _ := e.adminJSON(t, http.MethodGet, base+"/submissions?status=deleted&keyword="+"%E5%85%AC%E5%BC%80%E4%B9%99", nil, http.StatusOK)
	if listSearch["total"].(float64) != 1 || int64(listSearch["items"].([]any)[0].(map[string]any)["id"].(float64)) != pub2ID {
		t.Fatalf("已删除记录关键字搜索异常: %v", listSearch)
	}
	// 手动来源记录字段与筛选。
	listManual, _ := e.adminJSON(t, http.MethodGet, base+"/submissions?status=active&keyword="+"%E6%89%8B%E5%8A%A8%E4%B8%99", nil, http.StatusOK)
	if listManual["total"].(float64) != 1 {
		t.Fatalf("手动记录搜索结果异常: %v", listManual)
	}
	manualItem := listManual["items"].([]any)[0].(map[string]any)
	if int64(manualItem["id"].(float64)) != manualID || manualItem["source"] != "manual" || manualItem["createdByName"] != "op1" {
		t.Fatalf("手动记录列表字段异常: %v", manualItem)
	}
	// 非法 status 返回 400（列表与导出）。
	e.adminJSON(t, http.MethodGet, base+"/submissions?status=invalid", nil, http.StatusBadRequest)
	resp, _ = fetchRaw(t, e, base+"/submissions/export.xlsx?status=invalid")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法导出状态=%d 期望 400", resp.StatusCode)
	}
	// 导出按状态过滤（解析 XLSX 行数验证）。
	exportNames := func(status string) []string {
		resp, data := fetchRaw(t, e, base+"/submissions/export.xlsx"+status)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("导出 status=%s 状态=%d body=%s", status, resp.StatusCode, data)
		}
		book, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		defer book.Close()
		rows, err := book.GetRows("提交记录")
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, 0, len(rows))
		for _, row := range rows[1:] {
			if len(row) > 3 {
				names = append(names, row[3])
			}
		}
		return names
	}
	if names := exportNames(""); len(names) != 2 || strings.Contains(strings.Join(names, ","), "公开乙") {
		t.Fatalf("默认导出应仅含正常记录: %v", names)
	}
	if names := exportNames("?status=deleted"); len(names) != 1 || names[0] != "公开乙" {
		t.Fatalf("deleted 导出异常: %v", names)
	}
	if names := exportNames("?status=all"); len(names) != 3 {
		t.Fatalf("all 导出异常: %v", names)
	}

	// 日志完整序列：公开创建 -> 公开修改 -> 删除 -> 恢复 -> 再删除 -> 再恢复。
	e.logout(t)
	e.login(t, "op1", "operatorpass123")
	e.adminJSON(t, http.MethodDelete, base+"/submissions/"+itoa64(pub1ID), nil, http.StatusForbidden)
	// 运营无删除权限，改由管理员删除后再由创建者恢复，验证跨角色日志操作人。
	e.logout(t)
	e.login(t, "admin2", "adminpass123")
	e.adminJSON(t, http.MethodDelete, base+"/submissions/"+itoa64(pub1ID), nil, http.StatusOK)
	e.logout(t)
	e.login(t, "op1", "operatorpass123")
	e.adminJSON(t, http.MethodPost, base+"/submissions/"+itoa64(pub1ID)+"/restore", nil, http.StatusOK)
	e.logout(t)
	e.login(t, "admin2", "adminpass123")
	e.adminJSON(t, http.MethodDelete, base+"/submissions/"+itoa64(pub1ID), nil, http.StatusOK)
	e.logout(t)
	e.login(t, "op1", "operatorpass123")
	e.adminJSON(t, http.MethodPost, base+"/submissions/"+itoa64(pub1ID)+"/restore", nil, http.StatusOK)
	_, logsRes, _ := e.adminCall(t, http.MethodGet, base+"/submissions/"+itoa64(pub1ID)+"/logs", nil, false, http.StatusOK)
	items := logsRes["items"].([]any)
	wantActions := []string{"create", "delete", "restore", "update", "delete", "restore", "delete", "restore"}
	if len(items) != len(wantActions) {
		t.Fatalf("HTTP 日志数量=%d 期望=%d: %v", len(items), len(wantActions), items)
	}
	for i, action := range wantActions {
		entry := items[i].(map[string]any)
		if entry["action"] != action {
			t.Fatalf("第 %d 条日志动作=%v 期望=%s: %v", i, entry["action"], action, entry)
		}
	}
	createLog := items[0].(map[string]any)
	if createLog["actorType"] != "public" || createLog["actorName"] != "公开填写" {
		t.Fatalf("公开创建日志操作人异常: %v", createLog)
	}
	updateLog := items[3].(map[string]any)
	if !strings.Contains(updateLog["summary"].(string), "修改字段") || updateLog["detail"] == nil {
		t.Fatalf("公开修改日志摘要/明细异常: %v", updateLog)
	}
	detailMap := updateLog["detail"].(map[string]any)
	changed := detailMap["changed"].([]any)
	if len(changed) != 2 {
		t.Fatalf("公开修改日志变更字段数量异常: %v", changed)
	}
	if changed[0].(map[string]any)["field"] != "name" || changed[0].(map[string]any)["before"] != "公开甲" ||
		changed[0].(map[string]any)["after"] != "公开甲改" {
		t.Fatalf("公开修改日志前后值异常: %v", changed[0])
	}
	deleteLog := items[1].(map[string]any)
	if deleteLog["actorType"] != "admin" || deleteLog["actorName"] != "admin2" || deleteLog["summary"] != "删除提交记录" {
		t.Fatalf("删除日志异常: %v", deleteLog)
	}
	restoreLog := items[2].(map[string]any)
	if restoreLog["actorType"] != "admin" || restoreLog["actorName"] != "op1" || restoreLog["summary"] != "恢复提交记录" {
		t.Fatalf("恢复日志异常: %v", restoreLog)
	}
	// 日志接口鉴权：匿名 401，viewer 403。
	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	e.adminJSON(t, http.MethodGet, base+"/submissions/"+itoa64(pub1ID)+"/logs", nil, http.StatusForbidden)
	e.logout(t)
	resp, err = anon.Do(e.req(http.MethodGet, base+"/submissions/"+itoa64(pub1ID)+"/logs", nil, true))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("匿名日志状态=%d 期望 401", resp.StatusCode)
	}
	// 不存在记录日志返回 404。
	e.login(t, "admin2", "adminpass123")
	e.adminJSON(t, http.MethodGet, base+"/submissions/999999/logs", nil, http.StatusNotFound)
	// 确认已删除记录管理端详情仍可查（pub2 仍为已删除）。
	_, stillDeleted, _ := e.adminCall(t, http.MethodGet, base+"/submissions/"+itoa64(pub2ID), nil, false, http.StatusOK)
	if stillDeleted["submission"].(map[string]any)["deletedAt"].(float64) <= 0 {
		t.Fatalf("已删除记录详情应仍可查: %v", stillDeleted)
	}
}
