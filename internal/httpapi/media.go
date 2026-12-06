package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/model"
)

func (a *API) listMedia(w http.ResponseWriter, r *http.Request) {
	page := queryInt(r, "page", 1)
	size := queryInt(r, "pageSize", 40)
	actor := currentUser(r)
	items, total, err := a.Media.List(r.Context(), actor.ID, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "pageSize": size})
}

func (a *API) uploadMedia(w http.ResponseWriter, r *http.Request) {
	// 路由层已声明 media:write；处理器再校验一次，防止未来改路由时漏掉权限。
	p := principalFrom(r)
	if p == nil {
		writeError(w, model.ErrUnauthorized)
		return
	}
	if !p.Can(auth.PermMediaWrite) {
		writeError(w, model.ErrForbidden)
		return
	}
	actor := p.User
	if !a.Media.AllowUpload(actor.ID) {
		writeError(w, model.NewError("rate_limited",
			fmt.Sprintf("每小时最多上传 %d 张图片，请稍后再试", a.Media.UploadLimit())))
		return
	}
	// 只有成功上传才消耗配额；解析/校验失败时归还。
	refund := true
	defer func() {
		if refund {
			a.Media.RefundUpload(actor.ID)
		}
	}()
	maxBytes := int64(a.Cfg.MaxUploadMB)*1024*1024 + 1024*1024
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	// 只把 1MB 放内存，其余落临时文件；MaxBytesReader 仍限制总大小。
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
		writeError(w, model.NewError("invalid_image", "上传内容超过限制或格式不正确"))
		return
	}
	if r.MultipartForm != nil {
		// 请求结束后清理临时文件，避免 /tmp 被未清理的上传占满。
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, badRequest("缺少 file 文件字段"))
		return
	}
	defer file.Close()
	m, reused, err := a.Media.Import(r.Context(), file, actor.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	refund = false
	writeJSON(w, http.StatusOK, map[string]any{"media": m, "reused": reused})
}

func (a *API) deleteMedia(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Media.Delete(r.Context(), id, currentUser(r).ID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) cleanupMedia(w http.ResponseWriter, r *http.Request) {
	n, err := a.Media.CleanupOrphan(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": n})
}

func (a *API) mediaPreview(thumb bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		publicID := r.PathValue("publicID")
		exp, err := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
		if err != nil || !a.Media.VerifyMediaURL(publicID, thumb, exp, r.URL.Query().Get("sig")) {
			http.NotFound(w, r)
			return
		}
		m, err := a.Store.GetMediaByPublicID(r.Context(), publicID)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		file, err := a.Media.Open(m, thumb)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		etag := `"` + m.SHA256
		contentType := m.Mime
		if thumb {
			etag += "-thumb"
			contentType = "image/jpeg"
		}
		w.Header().Set("ETag", etag+`"`)
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "private, max-age=300")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		name := fmt.Sprintf("%s-%d", m.PublicID, m.Width)
		http.ServeContent(w, r, name, time.Unix(m.CreatedAt, 0), file)
	}
}
