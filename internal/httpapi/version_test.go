package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestVersionPingAndServerStatus(t *testing.T) {
	e := newEnv(t)

	resp, err := http.Get(e.baseURL + "/api/v1/ping")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ping status=%d body=%s", resp.StatusCode, data)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("ping Cache-Control=%q want no-store", cc)
	}
	var ping map[string]any
	if err := json.Unmarshal(data, &ping); err != nil {
		t.Fatalf("ping JSON 异常: %v", err)
	}
	if ping["status"] != "ok" || ping["version"] != "test" || ping["buildId"] != "test-build" {
		t.Fatalf("ping 版本信息异常: %v", ping)
	}
	if _, ok := ping["startedAt"]; ok {
		t.Fatalf("匿名 ping 不应暴露额外运行信息: %v", ping)
	}

	status := e.getJSON(t, "/api/v1/server/status", http.StatusOK)
	if status["version"] != "test" || status["buildId"] != "test-build" {
		t.Fatalf("server status 版本信息异常: %v", status)
	}
}

func TestSPAInjectsVersionAndDirectIndexNotCached(t *testing.T) {
	e := newEnvWithPath(t, "/manage")
	for _, path := range []string{"/manage/", "/manage/index.html", "/manage/forms/templates"} {
		resp, err := http.Get(e.baseURL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s status=%d", path, resp.StatusCode)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("%s Cache-Control=%q want no-store", path, cc)
		}
		if resp.Header.Get("Pragma") != "no-cache" || resp.Header.Get("Expires") != "0" {
			t.Fatalf("%s 缺少入口页禁缓存头: Pragma=%q Expires=%q", path, resp.Header.Get("Pragma"), resp.Header.Get("Expires"))
		}
		text := string(body)
		for _, want := range []string{
			`<base href="/manage/">`,
			`window.__COB_SHORT_LINK_BASE_PATH__ = "/manage"`,
			`window.__COB_SHORT_LINK_VERSION__ = "test"`,
			`window.__COB_SHORT_LINK_BUILD_ID__ = "test-build"`,
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s 缺少注入 %s", path, want)
			}
		}
	}
}
