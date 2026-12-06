package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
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
	list := e.getJSON(t, "/api/v1/media", http.StatusOK)
	if list["total"].(float64) != 1 {
		t.Fatalf("超管媒体列表 total=%v", list["total"])
	}

	// 只读角色没有 media:write。
	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	list = e.getJSON(t, "/api/v1/media", http.StatusOK)
	if list["total"].(float64) != 0 {
		t.Fatalf("只读不应看到其他用户的图片: %v", list["total"])
	}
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

// TestMediaPreviewSignature 验证预览地址必须带有效签名，并且链接响应里的媒体地址也带签名。
func TestMediaPreviewSignature(t *testing.T) {
	e := newEnv(t)
	resp := doUpload(t, e, true)
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		t.Fatalf("上传=%d", resp.StatusCode)
	}
	var up struct {
		Media struct {
			ID         int64  `json:"id"`
			PublicID   string `json:"publicId"`
			PreviewURL string `json:"previewUrl"`
		} `json:"media"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&up); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if up.Media.PreviewURL == "" || !strings.Contains(up.Media.PreviewURL, "sig=") {
		t.Fatalf("上传响应缺少签名预览地址: %q", up.Media.PreviewURL)
	}

	// 带签名可访问。
	req, _ := http.NewRequest(http.MethodGet, e.baseURL+up.Media.PreviewURL, nil)
	signed := e.do(t, req)
	body, _ := io.ReadAll(signed.Body)
	signed.Body.Close()
	if signed.StatusCode != http.StatusOK || len(body) == 0 {
		t.Fatalf("签名访问=%d len=%d", signed.StatusCode, len(body))
	}

	// 无签名、篡改签名均返回 404。
	unsigned, err := http.Get(e.baseURL + "/_media/" + up.Media.PublicID)
	if err != nil {
		t.Fatal(err)
	}
	unsigned.Body.Close()
	if unsigned.StatusCode != http.StatusNotFound {
		t.Fatalf("无签名访问=%d", unsigned.StatusCode)
	}
	tamperedURL := e.baseURL + strings.Replace(up.Media.PreviewURL, "sig=", "sig=0", 1)
	tampered, err := http.Get(tamperedURL)
	if err != nil {
		t.Fatal(err)
	}
	tampered.Body.Close()
	if tampered.StatusCode != http.StatusNotFound {
		t.Fatalf("篡改签名访问=%d", tampered.StatusCode)
	}

	// 链接列表里的 media.previewUrl 也必须带签名。
	e.postJSON(t, "/api/v1/links", map[string]any{
		"domainId": 1, "mode": "image", "mediaId": up.Media.ID, "code": "sigimg",
	}, http.StatusCreated)
	list := e.getJSON(t, "/api/v1/links?keyword=sigimg", http.StatusOK)
	items, _ := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("链接列表=%d", len(items))
	}
	media, _ := items[0].(map[string]any)["media"].(map[string]any)
	preview, _ := media["previewUrl"].(string)
	if !strings.Contains(preview, "sig=") || !strings.Contains(preview, "exp=") {
		t.Fatalf("链接媒体地址缺少签名: %q", preview)
	}
}

// TestMediaUploadRateLimit 验证每个账号每小时最多成功上传 5 张。
func TestMediaUploadRateLimit(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 5; i++ {
		resp := doUpload(t, e, true)
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			t.Fatalf("第 %d 次上传=%d", i+1, resp.StatusCode)
		}
		resp.Body.Close()
	}
	resp := doUpload(t, e, true)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("超过上限上传=%d", resp.StatusCode)
	}
}
