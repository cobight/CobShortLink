package httpapi

import (
	"encoding/json"
	"html"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	webassets "github.com/cobight/CobShortLink/web"
)

// NewSPA 提供内嵌的管理端前端，并支持 history 回退。
// adminPath 非空时，会在 index.html 注入 <base> 与前端 basePath 全局变量。
func NewSPA(adminPath string) http.Handler {
	sub := webassets.FS()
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
		if name == "" || name == "." {
			serveIndex(w, r, sub, adminPath)
			return
		}
		if info, err := fs.Stat(sub, name); err == nil && !info.IsDir() {
			data, err := fs.ReadFile(sub, name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeContent(w, r, name, info.ModTime(), strings.NewReader(string(data)))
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
		serveIndex(w, r, sub, adminPath)
	})
}

func hasPrefixPath(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func serveIndex(w http.ResponseWriter, r *http.Request, sub fs.FS, adminPath string) {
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
	injection := `<base href="` + html.EscapeString(baseHref) + `">` + "\n    " +
		`<script>window.__COB_SHORT_LINK_BASE_PATH__ = ` + string(quotedBase) + `;</script>`
	index := strings.Replace(string(data), "<head>", "<head>\n    "+injection, 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// index.html 引用带内容哈希的静态资源，任何缓存都可能让旧页面在发版后
	// 继续请求已删除的 chunk。入口页必须每次向服务端重新获取。
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(index))
}
