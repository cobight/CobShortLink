package httpapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func decodeResponse(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	return out
}

func (e *env) getJSON(t *testing.T, path string, want int) map[string]any {
	t.Helper()
	resp := e.do(t, e.req(http.MethodGet, path, nil, false))
	if resp.StatusCode != want {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("%s: status=%d want=%d body=%s", path, resp.StatusCode, want, b)
	}
	return decodeResponse(t, resp)
}

func TestLinkOperationBatchCreateCSV(t *testing.T) {
	e := newEnv(t)
	res := e.postJSON(t, "/api/v1/links", map[string]any{
		"domainId": 1, "mode": "redirect", "targetUrl": "https://batch.example/x",
		"title": "批量创建", "count": 3, "codeLength": 9,
	}, http.StatusCreated)
	links, _ := res["links"].([]any)
	if len(links) != 3 || res["created"].(float64) != 3 || res["batchId"] == "" {
		t.Fatalf("批量创建结果异常: %v", res)
	}
	first := links[0].(map[string]any)
	code := first["code"].(string)
	if len(code) != 9 {
		t.Fatalf("短码长度=%d code=%s", len(code), code)
	}

	list := e.getJSON(t, "/api/v1/link-operations?action=create&page=1&pageSize=10", http.StatusOK)
	items, _ := list["items"].([]any)
	var op map[string]any
	for _, it := range items {
		m := it.(map[string]any)
		if m["batchId"] != "" && int(m["itemCount"].(float64)) == 3 {
			op = m
			break
		}
	}
	if op == nil {
		t.Fatalf("未找到批量创建记录: %v", items)
	}
	opItems, _ := op["items"].([]any)
	if len(opItems) != 3 {
		t.Fatalf("操作记录链接明细=%d", len(opItems))
	}
	if op["canRestore"].(bool) {
		t.Fatal("创建记录不应可恢复")
	}

	opID := int64(op["id"].(float64))
	resp := e.do(t, e.req(http.MethodGet, fmt.Sprintf("/api/v1/link-operations/%d/csv", opID), nil, false))
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("CSV 下载=%d %s", resp.StatusCode, b)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("CSV Content-Type=%q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, ".csv") {
		t.Fatalf("CSV Content-Disposition=%q", cd)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.HasPrefix(string(body), "\xEF\xBB\xBF") {
		t.Fatal("CSV 缺少 UTF-8 BOM")
	}
	if !strings.Contains(string(body), code) {
		t.Fatalf("CSV 缺少短码 %s", code)
	}
}

func TestLinkOperationDeleteAndRestore(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, e.req(http.MethodDelete, "/api/v1/links/1", nil, true))
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("删除链接=%d %s", resp.StatusCode, b)
	}
	resp.Body.Close()

	list := e.getJSON(t, "/api/v1/link-operations?action=delete", http.StatusOK)
	items, _ := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("删除记录数=%d", len(items))
	}
	op := items[0].(map[string]any)
	if !op["canRestore"].(bool) {
		t.Fatalf("删除记录应可恢复: %v", op)
	}
	opID := int64(op["id"].(float64))

	restore := e.postJSON(t, fmt.Sprintf("/api/v1/link-operations/%d/restore", opID), nil, http.StatusOK)
	link, _ := restore["link"].(map[string]any)
	if link == nil || link["code"] != "abc" || link["status"].(float64) != 1 {
		t.Fatalf("恢复结果异常: %v", restore)
	}

	// 重复恢复必须冲突。
	e.postJSON(t, fmt.Sprintf("/api/v1/link-operations/%d/restore", opID), nil, http.StatusConflict)

	// 原删除记录标记为已恢复。
	list = e.getJSON(t, "/api/v1/link-operations?action=delete", http.StatusOK)
	items, _ = list["items"].([]any)
	op = items[0].(map[string]any)
	if op["canRestore"].(bool) || op["restoredAt"] == nil {
		t.Fatalf("删除记录应标记已恢复: %v", op)
	}
}

func TestLinkOperationPermissions(t *testing.T) {
	e := newEnv(t)
	// 超级管理员可访问。
	e.getJSON(t, "/api/v1/link-operations", http.StatusOK)

	e.logout(t)
	// 只读角色缺少 link:audit / link:restore。
	e.login(t, "viewer", "viewerpassword")
	resp := e.do(t, e.req(http.MethodGet, "/api/v1/link-operations", nil, false))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("只读访问操作记录=%d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = e.do(t, e.req(http.MethodGet, "/api/v1/link-operations/1/csv", nil, false))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("只读下载 CSV=%d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = e.do(t, e.req(http.MethodPost, "/api/v1/link-operations/1/restore", nil, true))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("只读恢复链接=%d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestBatchCreateValidationAPI(t *testing.T) {
	e := newEnv(t)
	cases := []map[string]any{
		{"domainId": 1, "mode": "redirect", "targetUrl": "https://x.example", "count": 101},
		{"domainId": 1, "mode": "redirect", "targetUrl": "https://x.example", "codeLength": 3},
		{"domainId": 1, "mode": "redirect", "targetUrl": "https://x.example", "count": 2, "code": "abc"},
	}
	for _, body := range cases {
		e.postJSON(t, "/api/v1/links", body, http.StatusBadRequest)
	}
}
