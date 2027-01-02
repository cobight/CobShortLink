package httpapi

import (
	"encoding/json"
	"html"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/internal/buildinfo"
	webassets "github.com/cobight/CobShortLink/web"
)

// SPABuildInfo 是注入到 SPA 入口页的构建版本信息，供前端首屏显示与更新检测使用。
type SPABuildInfo struct {
	Version string
	BuildID string
}

// NewSPA 提供内嵌的管理端前端，并支持 history 回退。
// adminPath 非空时，会在 index.html 注入 <base> 与前端 basePath 全局变量；
// 传入 build 时同时注入规范化版本号与构建标识。
func NewSPA(adminPath string, build ...SPABuildInfo) http.Handler {
	sub := webassets.FS()
	info := SPABuildInfo{Version: buildinfo.NormalizeVersion("")}
	if len(build) > 0 {
		info.Version = buildinfo.NormalizeVersion(build[0].Version)
		info.BuildID = strings.TrimSpace(build[0].BuildID)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		if hasPrefixPath(r.URL.Path, "/api") || hasPrefixPath(r.URL.Path, "/auth") || hasPrefixPath(r.URL.Path, "/_media") {
			http.NotFound(w, r)
			return
		}
		clean := path.Clean(r.URL.Path)
		name := strings.TrimPrefix(clean, "/")
		if name == "" || name == "." || name == "index.html" {
			serveIndex(w, r, sub, adminPath, info)
			return
		}
		if fi, err := fs.Stat(sub, name); err == nil && !fi.IsDir() {
			data, err := fs.ReadFile(sub, name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			if name == "favicon.ico" {
				// favicon 显式声明 MIME 与缓存时间，避免不同平台注册表推断的 Content-Type 不一致。
				w.Header().Set("Content-Type", "image/x-icon")
				w.Header().Set("Cache-Control", "public, max-age=86400")
			}
			http.ServeContent(w, r, name, fi.ModTime(), strings.NewReader(string(data)))
			return
		}
		if strings.Contains(path.Base(name), ".") {
			// 发版后旧页面可能仍在请求上一版本已删除的哈希资源。
			// 这类 404 绝不能被浏览器或中间代理缓存，否则刷新后仍会持续 404。
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "no-store")
			}
			http.NotFound(w, r)
			return
		}
		serveIndex(w, r, sub, adminPath, info)
	})
}

func hasPrefixPath(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func serveIndex(w http.ResponseWriter, r *http.Request, sub fs.FS, adminPath string, info SPABuildInfo) {
	data, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("前端尚未构建，请先执行 npm run build"))
		return
	}
	baseHref := "/"
	jsBase := ""
	if adminPath != "" {
		baseHref = adminPath + "/"
		jsBase = adminPath
	}
	quotedBase, _ := json.Marshal(jsBase)
	quotedVersion, _ := json.Marshal(info.Version)
	quotedBuildID, _ := json.Marshal(info.BuildID)
	injection := `<base href="` + html.EscapeString(baseHref) + `">` + "\n    " +
		`<script>window.__COB_SHORT_LINK_BASE_PATH__ = ` + string(quotedBase) +
		`; window.__COB_SHORT_LINK_VERSION__ = ` + string(quotedVersion) +
		`; window.__COB_SHORT_LINK_BUILD_ID__ = ` + string(quotedBuildID) + `;</script>`
	index := strings.Replace(string(data), "<head>", "<head>\n    "+injection, 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// index.html 引用带内容哈希的静态资源，任何缓存都可能让旧页面在发版后
	// 继续请求已删除的 chunk。入口页必须每次向服务端重新获取。
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(index))
}
