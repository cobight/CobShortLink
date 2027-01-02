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

// TestSPAFavicon 验证根路径与 adminPath 前缀下 favicon 均可访问，
// 且返回有效的 ICO 文件头与正确的 Content-Type，不被 SPA 回退吞掉。
func TestSPAFavicon(t *testing.T) {
	for _, adminPath := range []string{"", "/manage"} {
		t.Run("adminPath="+adminPath, func(t *testing.T) {
			e := newEnvWithPath(t, adminPath)
			paths := []string{"/favicon.ico"}
			if adminPath != "" {
				paths = append(paths, adminPath+"/favicon.ico")
			}
			for _, p := range paths {
				resp, err := http.Get(e.baseURL + p)
				if err != nil {
					t.Fatal(err)
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("%s status=%d want=200", p, resp.StatusCode)
				}
				if ct := resp.Header.Get("Content-Type"); ct != "image/x-icon" {
					t.Fatalf("%s content-type=%q want=image/x-icon", p, ct)
				}
				if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "max-age=") {
					t.Fatalf("%s cache-control=%q 缺少缓存时间", p, cc)
				}
				if len(body) < 6 || string(body[:4]) != "\x00\x00\x01\x00" {
					t.Fatalf("%s 响应不是有效 ICO 文件头: %x", p, body[:min(len(body), 8)])
				}
			}

			indexPath := "/"
			if adminPath != "" {
				indexPath = adminPath + "/"
			}
			resp, err := http.Get(e.baseURL + indexPath)
			if err != nil {
				t.Fatal(err)
			}
			index, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("入口页 %s status=%d want=200", indexPath, resp.StatusCode)
			}
			if !strings.Contains(string(index), `rel="icon"`) || !strings.Contains(string(index), `favicon.ico`) {
				t.Fatalf("入口页缺少 favicon link 声明: %s", index)
			}
		})
	}
}
