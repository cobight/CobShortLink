package httpapi

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

func (a *API) listLinkOperations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.LinkOperationFilter{
		Action:   q.Get("action"),
		Keyword:  q.Get("keyword"),
		ActorID:  queryInt64(r, "actorId", 0),
		DomainID: queryInt64(r, "domainId", 0),
		From:     queryInt64(r, "from", 0),
		To:       queryInt64(r, "to", 0),
		Page:     queryInt(r, "page", 1),
		PageSize: queryInt(r, "pageSize", 20),
	}
	items, total, err := a.Links.ListOperations(r.Context(), f)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": f.Page, "pageSize": f.PageSize})
}

func (a *API) getLinkOperation(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	op, err := a.Links.GetOperation(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"operation": op})
}

func (a *API) restoreLinkOperation(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	link, err := a.Links.Restore(r.Context(), id, currentUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateLinkMedia(link)
	writeJSON(w, http.StatusOK, map[string]any{"link": link})
}

func (a *API) exportLinkOperationCSV(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	op, err := a.Links.GetOperation(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	if op.Action != model.LinkOpCreate {
		writeError(w, badRequest("只有创建操作可以导出 CSV"))
		return
	}
	if len(op.Items) == 0 {
		writeError(w, badRequest("该操作没有可导出的链接"))
		return
	}
	name := "links-" + time.Unix(op.CreatedAt, 0).Format("20060102-150405") + "-" + strconv.FormatInt(op.ID, 10) + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // 写入 BOM，确保 Excel 正确识别 UTF-8
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"短码", "短链", "域名", "类型", "目标地址", "标题", "状态", "创建时间"})
	for _, item := range op.Items {
		target := item.TargetURL
		if item.Mode == model.LinkModeImage {
			if item.MediaID != nil {
				target = fmt.Sprintf("图片(ID:%d)", *item.MediaID)
			} else {
				target = "图片"
			}
		}
		status := "启用"
		if item.Status != 1 {
			status = "停用"
		}
		_ = cw.Write([]string{
			csvSafe(item.Code), csvSafe(item.ShortURL), csvSafe(item.DomainHost), csvSafe(item.Mode),
			csvSafe(target), csvSafe(item.Title), status,
			time.Unix(op.CreatedAt, 0).Format("2006-01-02 15:04:05"),
		})
	}
	cw.Flush()
}
