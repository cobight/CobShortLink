package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/domain"
	"github.com/cobight/CobShortLink/internal/geo"
	"github.com/cobight/CobShortLink/internal/httpapi"
	"github.com/cobight/CobShortLink/internal/media"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/redirect"
	"github.com/cobight/CobShortLink/internal/shortlink"
	"github.com/cobight/CobShortLink/internal/store"
	"github.com/cobight/CobShortLink/internal/visit"
)

type env struct {
	cfg     *config.Config
	store   *store.Store
	auth    *auth.Service
	domain  *domain.Service
	links   *shortlink.Service
	media   *media.Service
	rec     *visit.Recorder
	cancel  context.CancelFunc
	admin   *httptest.Server
	short   *httptest.Server
	client  *http.Client
	baseURL string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "devpassword123")
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = dir
	cfg.AdminBaseURL = "http://example.invalid"
	cfg.SessionTTLHours = 1
	cfg.MediaDir = "pic"
	cfg.MaxUploadMB = 5
	cfg.ThumbWidth = 64
	cfg.AllowLAN = true
	st, err := store.Open(filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Seed(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	// 用于权限测试的只读账号。
	viewerRole, _ := st.GetRoleByCode(context.Background(), "viewer")
	hash, _ := auth.HashPassword("viewerpassword")
	_ = st.CreateUser(context.Background(), &model.User{
		Username: "viewer", PasswordHash: hash, DisplayName: "只读", RoleID: viewerRole.ID, Status: 1,
	})

	authSvc := auth.NewService(st, 1, 5, 5)
	domainSvc := domain.New(st, cfg)
	linkSvc := shortlink.New(st, cfg)
	mediaSvc := media.New(st, cfg)
	extractor := visit.NewExtractor(cfg)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rec := visit.NewRecorder(st, log)
	ctx, cancel := context.WithCancel(context.Background())
	rec.Start(ctx)

	api := &httpapi.API{
		Cfg: cfg, Store: st, Auth: authSvc, Domains: domainSvc, Links: linkSvc, Media: mediaSvc,
		Extractor: extractor, Log: log, Version: "test", StartedAt: time.Now(),
	}
	admin := httptest.NewServer(api.Handler())
	cfg.AdminBaseURL = admin.URL

	shortSrv := &redirect.Server{
		Cfg: cfg, Domains: domainSvc, Links: linkSvc, Media: mediaSvc, Geo: geo.Open("", ""),
		Recorder: rec, Extractor: extractor, Log: log, Store: st,
	}
	short := httptest.NewServer(shortSrv.Handler())

	jar, _ := cookiejar.New(nil)
	e := &env{
		cfg: cfg, store: st, auth: authSvc, domain: domainSvc, links: linkSvc, media: mediaSvc,
		rec: rec, cancel: cancel, admin: admin, short: short, baseURL: admin.URL,
		client: &http.Client{Jar: jar},
	}
	t.Cleanup(func() {
		short.Close()
		admin.Close()
		cancel()
		rec.Close()
		st.Close()
	})
	// 通过公开 API 初始化第一个域名与链接。
	e.login(t, "admin", "devpassword123")
	e.postJSON(t, "/api/v1/domains", map[string]any{"host": "s1.test", "baseUrl": "https://s1.test", "name": "test"}, http.StatusCreated)
	e.postJSON(t, "/api/v1/links", map[string]any{"domainId": 1, "code": "abc", "mode": "redirect", "targetUrl": "https://a.example/1"}, http.StatusCreated)
	return e
}

func (e *env) req(method, path string, body any, csrf bool) *http.Request {
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, e.baseURL+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "fetch")
		req.Header.Set("Origin", e.baseURL)
	}
	return req
}

func (e *env) do(t *testing.T, req *http.Request) *http.Response {
	t.Helper()
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func (e *env) postJSON(t *testing.T, path string, body any, want int) map[string]any {
	t.Helper()
	resp := e.do(t, e.req(http.MethodPost, path, body, true))
	defer resp.Body.Close()
	if resp.StatusCode != want {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("%s: status=%d want=%d body=%s", path, resp.StatusCode, want, b)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out
}

func (e *env) login(t *testing.T, username, password string) {
	t.Helper()
	resp := e.do(t, e.req(http.MethodPost, "/auth/login", map[string]string{"username": username, "password": password}, true))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("login %s failed: %d %s", username, resp.StatusCode, b)
	}
}

func (e *env) logout(t *testing.T) {
	t.Helper()
	resp := e.do(t, e.req(http.MethodPost, "/auth/logout", nil, true))
	resp.Body.Close()
	jar, _ := cookiejar.New(nil)
	e.client.Jar = jar
}

func (e *env) shortGet(t *testing.T, host, path string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.short.URL+path, nil)
	req.Host = host
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestLoginMeAndLogout(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, e.req(http.MethodGet, "/auth/me", nil, false))
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("me=%d", resp.StatusCode)
	}
	var me map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&me)
	if me["permissions"].([]any)[0] != "*" {
		t.Fatalf("super permissions: %v", me["permissions"])
	}
	e.logout(t)
	resp2 := e.do(t, e.req(http.MethodGet, "/auth/me", nil, false))
	if resp2.StatusCode != 401 {
		t.Fatalf("after logout me=%d", resp2.StatusCode)
	}
	resp2.Body.Close()
}

func TestCSRFRequired(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, e.req(http.MethodPost, "/api/v1/domains", map[string]any{"host": "x.test", "baseUrl": "https://x.test"}, false))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing CSRF should be 403, got %d", resp.StatusCode)
	}
}

func TestPermissionMatrix(t *testing.T) {
	e := newEnv(t)
	e.logout(t)
	e.login(t, "viewer", "viewerpassword")

	resp := e.do(t, e.req(http.MethodGet, "/api/v1/links", nil, false))
	if resp.StatusCode != 200 {
		t.Fatalf("viewer read links=%d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = e.do(t, e.req(http.MethodPost, "/api/v1/links", map[string]any{"domainId": 1, "code": "nope", "targetUrl": "https://x.example"}, true))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer create link=%d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = e.do(t, e.req(http.MethodDelete, "/api/v1/links/1", nil, true))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer delete link=%d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = e.do(t, e.req(http.MethodGet, "/api/v1/users", nil, false))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer users=%d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestNoSettingsWrite(t *testing.T) {
	e := newEnv(t)
	for _, method := range []string{http.MethodPut, http.MethodPost, http.MethodPatch} {
		resp := e.do(t, e.req(method, "/api/v1/settings", map[string]any{"adminAddr": ":1"}, true))
		if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s /settings = %d", method, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestShortRedirectAndGone(t *testing.T) {
	e := newEnv(t)
	resp := e.shortGet(t, "s1.test", "/abc")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("redirect=%d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "https://a.example/1" {
		t.Fatalf("location=%s", loc)
	}
	resp.Body.Close()

	e.postJSON(t, "/api/v1/links/1/status", map[string]any{"status": 0}, 200)
	resp = e.shortGet(t, "s1.test", "/abc")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("disabled=%d", resp.StatusCode)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("cache-control=%q", resp.Header.Get("Cache-Control"))
	}
	if !strings.Contains(string(body), "链接已消失") {
		t.Fatal("missing gone page text")
	}

	e.postJSON(t, "/api/v1/links/1/status", map[string]any{"status": 1}, 200)
	resp = e.shortGet(t, "s1.test", "/abc")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("re-enabled=%d", resp.StatusCode)
	}
	resp.Body.Close()

	unknown := e.shortGet(t, "unknown.test", "/abc")
	if unknown.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown host=%d", unknown.StatusCode)
	}
	unknown.Body.Close()
}

func TestShortImageAndImageGone(t *testing.T) {
	e := newEnv(t)
	data := testPNG(t)
	var uploadBody bytes.Buffer
	mw := multipart.NewWriter(&uploadBody)
	part, _ := mw.CreateFormFile("file", "test.png")
	_, _ = part.Write(data)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, e.baseURL+"/api/v1/media", &uploadBody)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Requested-With", "fetch")
	req.Header.Set("Origin", e.baseURL)
	resp := e.do(t, req)
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("upload=%d %s", resp.StatusCode, b)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	mediaID := int64(out["media"].(map[string]any)["id"].(float64))

	e.postJSON(t, "/api/v1/links", map[string]any{"domainId": 1, "code": "pic", "mode": "image", "mediaId": mediaID}, http.StatusCreated)
	img := e.shortGet(t, "s1.test", "/pic")
	body, _ := io.ReadAll(img.Body)
	img.Body.Close()
	if img.StatusCode != 200 || !strings.HasPrefix(img.Header.Get("Content-Type"), "image/png") {
		t.Fatalf("image=%d %s", img.StatusCode, img.Header.Get("Content-Type"))
	}
	if len(body) == 0 || img.Header.Get("ETag") == "" {
		t.Fatal("missing image body or etag")
	}
	// 停用图片链接 -> 返回 410 和 no-store 的 SVG 占位图。
	e.postJSON(t, "/api/v1/links/2/status", map[string]any{"status": 0}, 200)
	gone := e.shortGet(t, "s1.test", "/pic")
	goneBody, _ := io.ReadAll(gone.Body)
	gone.Body.Close()
	if gone.StatusCode != http.StatusGone || !strings.Contains(gone.Header.Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("image gone=%d %s", gone.StatusCode, gone.Header.Get("Content-Type"))
	}
	if !strings.Contains(string(goneBody), "图片已消失") || gone.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("image gone body/header mismatch: status=%d ct=%s cc=%s body=%s", gone.StatusCode, gone.Header.Get("Content-Type"), gone.Header.Get("Cache-Control"), goneBody)
	}
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for x := 0; x < 10; x++ {
		for y := 0; y < 10; y++ {
			img.Set(x, y, color.RGBA{R: 30, G: 60, B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
