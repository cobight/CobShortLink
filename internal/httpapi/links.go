package httpapi

import (
	"net/http"
	"strconv"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/shortlink"
	qrcode "github.com/skip2/go-qrcode"
)

func (a *API) listLinks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page := queryInt(r, "page", 1)
	size := queryInt(r, "pageSize", 20)
	domainID := queryInt64(r, "domainId", 0)
	actor := currentUser(r)
	items, total, err := a.Links.List(r.Context(), actor.ID, domainID, q.Get("keyword"), q.Get("status"), q.Get("mode"), page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateLinkMedia(items...)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "pageSize": size})
}

func (a *API) createLink(w http.ResponseWriter, r *http.Request) {
	var in shortlink.Input
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	actor := currentUser(r)
	res, err := a.Links.Create(r.Context(), in, actor)
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateLinkMedia(res.Links...)
	var first *model.Link
	if len(res.Links) > 0 {
		first = res.Links[0]
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"link":    first,
		"links":   res.Links,
		"batchId": res.BatchID,
		"created": len(res.Links),
	})
}

func (a *API) getLink(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	link, err := a.Links.GetForUser(r.Context(), id, currentUser(r).ID)
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateLinkMedia(link)
	writeJSON(w, http.StatusOK, map[string]any{"link": link})
}

func (a *API) updateLink(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var in shortlink.Input
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	actor := currentUser(r)
	link, err := a.Links.Update(r.Context(), id, in, actor)
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateLinkMedia(link)
	writeJSON(w, http.StatusOK, map[string]any{"link": link})
}

func (a *API) deleteLink(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Links.Delete(r.Context(), id, currentUser(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type statusRequest struct {
	Status int `json:"status"`
}

func (a *API) setLinkStatus(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req statusRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	actor := currentUser(r)
	link, err := a.Links.SetStatus(r.Context(), id, req.Status, actor)
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateLinkMedia(link)
	writeJSON(w, http.StatusOK, map[string]any{"link": link})
}

func (a *API) checkLinkCode(w http.ResponseWriter, r *http.Request) {
	domainID := queryInt64(r, "domainId", 0)
	code := r.URL.Query().Get("code")
	excludeID := queryInt64(r, "excludeId", 0)
	available, err := a.Links.CheckCode(r.Context(), domainID, code, excludeID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": available})
}

func (a *API) linkStats(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	stats, err := a.Links.Stats(r.Context(), id, currentUser(r).ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stats": stats})
}

func (a *API) linkQRCode(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	link, err := a.Links.GetForUser(r.Context(), id, currentUser(r).ID)
	if err != nil {
		writeError(w, err)
		return
	}
	size := queryInt(r, "size", 512)
	if size < 128 {
		size = 128
	}
	if size > 1024 {
		size = 1024
	}
	png, err := qrcode.Encode(link.ShortURL, qrcode.Medium, size)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Disposition", "inline; filename=\"qrcode-"+strconv.FormatInt(link.ID, 10)+".png\"")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}

// decorateLinkMedia 为链接内嵌的媒体补上带签名和过期时间的预览地址。
func (a *API) decorateLinkMedia(links ...*model.Link) {
	for _, l := range links {
		if l != nil && l.Media != nil {
			a.Media.Decorate(l.Media)
		}
	}
}
