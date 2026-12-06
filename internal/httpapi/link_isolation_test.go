package httpapi_test

import (
	"net/http"
	"testing"
)

// TestLinkIsolation 验证链接列表、详情、统计和二维码都按创建人隔离。
func TestLinkIsolation(t *testing.T) {
	e := newEnv(t)

	// 超管能看到自己创建的链接。
	list := e.getJSON(t, "/api/v1/links", http.StatusOK)
	if list["total"].(float64) != 1 {
		t.Fatalf("超管链接列表 total=%v", list["total"])
	}

	e.logout(t)
	e.login(t, "viewer", "viewerpassword")

	// 只读角色没有创建过链接，列表为空。
	list = e.getJSON(t, "/api/v1/links", http.StatusOK)
	if list["total"].(float64) != 0 {
		t.Fatalf("只读不应看到其他用户的链接: %v", list["total"])
	}

	for _, path := range []string{
		"/api/v1/links/1",
		"/api/v1/links/1/stats",
		"/api/v1/links/1/qrcode",
	} {
		resp := e.do(t, e.req(http.MethodGet, path, nil, false))
		if resp.StatusCode != http.StatusNotFound {
			resp.Body.Close()
			t.Fatalf("%s=%d，期望 404", path, resp.StatusCode)
		}
		resp.Body.Close()
	}

	// 访问日志也按链接创建人隔离。
	visits := e.getJSON(t, "/api/v1/visits", http.StatusOK)
	if visits["total"].(float64) != 0 {
		t.Fatalf("只读不应看到其他用户链接的访问日志: %v", visits["total"])
	}
}
