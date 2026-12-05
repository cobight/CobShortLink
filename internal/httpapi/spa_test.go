package httpapi_test

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

var spaAssetRe = regexp.MustCompile(`assets/[A-Za-z0-9._-]+\.js`)

// TestSPAAssetsUnderAdminPath 验证管理端一级路径下的入口页与哈希资源
// 缓存策略：入口页禁止缓存，哈希资源长期缓存，缺失资源的 404 禁止缓存。
func TestSPAAssetsUnderAdminPath(t *testing.T) {
	e := newEnvWithPath(t, "/manage")

	resp, err := http.Get(e.baseURL + "/manage/")
	if err != nil {
		t.Fatal(err)
	}
	index, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("index status=%d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("index cache-control=%q, want no-store", cc)
	}
	if !strings.Contains(string(index), `<base href="/manage/">`) {
		t.Fatalf("index missing base injection: %s", index)
	}

	asset := spaAssetRe.FindString(string(index))
	if asset == "" {
		t.Fatalf("index has no asset reference: %s", index)
	}

	resp, err = http.Get(e.baseURL + "/manage/" + asset)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("asset %s status=%d", asset, resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("asset cache-control=%q, want immutable", cc)
	}

	// 旧页面请求已删除的哈希资源时必须返回不可缓存的 404。
	resp, err = http.Get(e.baseURL + "/manage/assets/AppLayout-C5lRGRD4.js")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing asset status=%d, want 404", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("missing asset cache-control=%q, want no-store", cc)
	}
}
