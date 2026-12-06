package httpapi_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"testing"
)

func doUpload(t *testing.T, e *env, csrf bool) *http.Response {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "test.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(testPNG(t)); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, e.baseURL+"/api/v1/media", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if csrf {
		req.Header.Set("X-Requested-With", "fetch")
		req.Header.Set("Origin", e.baseURL)
	}
	return e.do(t, req)
}

// TestMediaUploadPermission 验证图片上传只对 media:write 开放，
// 且匿名、只读角色、缺少 CSRF 标记都会被拒绝。
func TestMediaUploadPermission(t *testing.T) {
	e := newEnv(t)

	// 超级管理员上传成功。
	resp := doUpload(t, e, true)
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		t.Fatalf("超管上传=%d", resp.StatusCode)
	}
	resp.Body.Close()

	// 只读角色没有 media:write。
	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	resp = doUpload(t, e, true)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("只读上传=%d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = e.do(t, e.req(http.MethodPost, "/api/v1/media/cleanup", nil, true))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("只读清理媒体=%d", resp.StatusCode)
	}
	resp.Body.Close()

	// 缺少 CSRF 标记时，即使已登录也必须拒绝。
	resp = doUpload(t, e, false)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("缺少 CSRF 的上传=%d", resp.StatusCode)
	}
	resp.Body.Close()

	// 未登录上传返回 401。
	e.logout(t)
	resp = doUpload(t, e, true)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("匿名上传=%d", resp.StatusCode)
	}
	resp.Body.Close()
}
