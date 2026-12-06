package httpapi

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/internal/geo"
	"github.com/cobight/CobShortLink/internal/store"
)

func visitFilter(r *http.Request) store.VisitFilter {
	q := r.URL.Query()
	return store.VisitFilter{
		OwnerID:  currentUser(r).ID,
		DomainID: queryInt64(r, "domainId", 0),
		LinkID:   queryInt64(r, "linkId", 0),
		IP:       q.Get("ip"),
		Country:  q.Get("country"),
		Result:   q.Get("result"),
		From:     queryInt64(r, "from", 0),
		To:       queryInt64(r, "to", 0),
		Page:     queryInt(r, "page", 1),
		PageSize: queryInt(r, "pageSize", 20),
	}
}

func (a *API) listVisits(w http.ResponseWriter, r *http.Request) {
	f := visitFilter(r)
	items, total, err := a.Store.ListVisits(r.Context(), f)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": f.Page, "pageSize": f.PageSize})
}

func (a *API) clearVisits(w http.ResponseWriter, r *http.Request) {
	f := visitFilter(r)
	n, err := a.Store.ClearVisits(r.Context(), f)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": n})
}

func (a *API) exportVisits(w http.ResponseWriter, r *http.Request) {
	f := visitFilter(r)
	items, err := a.Store.ExportVisits(r.Context(), f, 100000)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\"visits-"+time.Now().Format("20060102-150405")+".csv\"")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // 写入 BOM，确保 Excel 正确识别 UTF-8
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"访问时间", "域名", "短码", "IP", "IP来源", "国家", "国家代码", "结果", "返回码", "User-Agent", "Referer"})
	for _, v := range items {
		_ = cw.Write([]string{
			time.Unix(v.VisitedAt, 0).Format("2006-01-02 15:04:05"),
			csvSafe(v.DomainHost), csvSafe(v.LinkCode), csvSafe(v.IP), csvSafe(v.IPSource),
			csvSafe(v.Country), v.CountryCode, v.Result, strconv.Itoa(v.StatusCode),
			csvSafe(v.UA), csvSafe(v.Referer),
		})
	}
	cw.Flush()
}

func csvSafe(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if s != "" {
		switch s[0] {
		case '=', '+', '-', '@':
			return "'" + s
		}
	}
	return s
}

func (a *API) countries(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": geo.Countries, "presets": geo.Presets})
}
