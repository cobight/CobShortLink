package httpapi

import (
	"fmt"
	"net/http"
	"time"

	"github.com/cobight/CobShortLink/internal/model"
)

func (a *API) listMedia(w http.ResponseWriter, r *http.Request) {
	page := queryInt(r, "page", 1)
	size := queryInt(r, "pageSize", 40)
	items, total, err := a.Media.List(r.Context(), page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "pageSize": size})
}

func (a *API) uploadMedia(w http.ResponseWriter, r *http.Request) {
	maxBytes := int64(a.Cfg.MaxUploadMB)*1024*1024 + 1024*1024
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := r.ParseMultipartForm(maxBytes); err != nil {
		writeError(w, model.NewError("invalid_image", "上传内容超过限制或格式不正确"))
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, badRequest("缺少 file 文件字段"))
		return
	}
	defer file.Close()
	actor := currentUser(r)
	m, reused, err := a.Media.Import(r.Context(), file, actor.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"media": m, "reused": reused})
}

func (a *API) deleteMedia(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Media.Delete(r.Context(), id); err != nil {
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
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		name := fmt.Sprintf("%s-%d", m.PublicID, m.Width)
		http.ServeContent(w, r, name, time.Unix(m.CreatedAt, 0), file)
	}
}
