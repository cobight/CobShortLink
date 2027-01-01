package httpapi_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestPublicFormSPAPaths 验证公开表单根路径 /form/* 在配置 adminPath 与根路径模式下
// 都能返回 SPA 入口，且静态资源仍通过管理端前缀正常加载。
func TestPublicFormSPAPaths(t *testing.T) {
	cases := []struct {
		name      string
		adminPath string
		baseHref  string
		assetBase string
	}{
		{name: "根路径", adminPath: "", baseHref: `<base href="/">`, assetBase: ""},
		{name: "管理端前缀", adminPath: "/manage", baseHref: `<base href="/manage/">`, assetBase: "/manage"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnvWithPath(t, tc.adminPath)
			for _, p := range []string{"/form/demo123", "/form/demo123/result"} {
				resp, err := http.Get(e.baseURL + p)
				if err != nil {
					t.Fatal(err)
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("%s status=%d want=200", p, resp.StatusCode)
				}
				if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
					t.Fatalf("%s cache-control=%q want=no-store", p, cc)
				}
				text := string(body)
				if !strings.Contains(text, tc.baseHref) {
					t.Fatalf("%s 缺少注入的 base: %s", p, text)
				}
				if !strings.Contains(text, "window.__COB_SHORT_LINK_BASE_PATH__") {
					t.Fatalf("%s 缺少前端 basePath 注入", p)
				}
				asset := spaAssetRe.FindString(text)
				if asset == "" {
					t.Fatalf("%s 入口页缺少脚本资源: %s", p, text)
				}
				resp, err = http.Get(e.baseURL + tc.assetBase + "/" + asset)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("%s 资源 %s status=%d", p, asset, resp.StatusCode)
				}
				if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
					t.Fatalf("%s 资源缓存策略异常: %q", p, cc)
				}
			}

			if tc.adminPath != "" {
				// 管理端页面 history 刷新仍由同一个 SPA 处理。
				resp, err := http.Get(e.baseURL + tc.adminPath + "/forms/templates")
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("管理端刷新 status=%d want=200", resp.StatusCode)
				}
				// 非管理端前缀、非公开表单路径仍然不能落到 SPA。
				resp, err = http.Get(e.baseURL + "/not-managed")
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusNotFound {
					t.Fatalf("未知前缀 status=%d want=404", resp.StatusCode)
				}
			}
		})
	}
}

// TestPublicFormP3SmokeWithAdminPath 用真实管理接口创建模板与密码表单，
// 串联 `/form/{publicId}` 页面路径、密码校验、提交/修改以及停用后的 410。
func TestPublicFormP3SmokeWithAdminPath(t *testing.T) {
	e := newEnvWithPath(t, "/admin")
	tpl := e.createHTTPTemplate(t, "公开页模板", httpFormSchema())
	tplID := int64(tpl["id"].(float64))
	form, _ := e.createHTTPForm(t, map[string]any{
		"templateId": tplID, "name": "公开页表单", "description": "公开页说明",
		"status": 1, "password": "secret123",
	})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)

	// 页面路径不带 adminPath 前缀，仍返回 SPA 入口。
	resp, err := http.Get(e.baseURL + "/form/" + publicID)
	if err != nil {
		t.Fatal(err)
	}
	index, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(index), `<base href="/admin/">`) {
		t.Fatalf("公开页入口异常: status=%d body=%s", resp.StatusCode, index)
	}

	client := e.publicClient()
	publicPath := "/api/v1/public/forms/" + publicID

	// 未验证密码：只返回标题与 passwordRequired，不泄露规则。
	_, locked, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if locked["passwordRequired"] != true || locked["name"] != "公开页表单" || locked["rules"] != nil {
		t.Fatalf("未验证密码响应异常: %v", locked)
	}
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-password",
		map[string]any{"password": "wrongpass"}, true, nil, http.StatusUnauthorized)
	e.publicCall(t, client, http.MethodPost, publicPath+"/verify-password",
		map[string]any{"password": "secret123"}, true, nil, http.StatusOK)

	// 验证成功后可以读到规则并提交。
	_, unlocked, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusOK)
	if unlocked["passwordRequired"] != true || unlocked["rules"] == nil {
		t.Fatalf("验证后公开表单响应异常: %v", unlocked)
	}
	_, created, _ := e.publicCall(t, client, http.MethodPost, publicPath+"/submissions",
		map[string]any{"data": map[string]any{"name": "张三", "phone": "13800138000"}}, true, nil, http.StatusCreated)
	sub := created["submission"].(map[string]any)
	subID := int64(sub["id"].(float64))
	editToken, _ := created["editToken"].(string)
	if editToken == "" {
		t.Fatal("提交未返回 editToken")
	}

	subPath := publicPath + "/submissions/" + itoa64(subID)
	_, got, _ := e.publicCall(t, client, http.MethodGet, subPath, nil, false,
		map[string]string{"X-Edit-Token": editToken}, http.StatusOK)
	if got["submission"].(map[string]any)["data"].(map[string]any)["name"] != "张三" {
		t.Fatalf("读取提交记录异常: %v", got)
	}
	_, patched, _ := e.publicCall(t, client, http.MethodPatch, subPath,
		map[string]any{"data": map[string]any{"name": "李四", "phone": "13900139000"}},
		true, map[string]string{"X-Edit-Token": editToken}, http.StatusOK)
	if patched["submission"].(map[string]any)["revision"].(float64) != 2 {
		t.Fatalf("修改提交记录异常: %v", patched)
	}

	// 停用表单后公开接口返回 410，页面入口本身仍返回 SPA（由前端展示停用提示）。
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{"status": 0}, http.StatusOK)
	_, unavailable, _ := e.publicCall(t, client, http.MethodGet, publicPath, nil, false, nil, http.StatusGone)
	if unavailable["code"] != "form_unavailable" {
		t.Fatalf("停用后错误码异常: %v", unavailable)
	}
	resp, err = http.Get(e.baseURL + "/form/" + publicID)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("停用后公开页入口 status=%d want=200", resp.StatusCode)
	}
}
