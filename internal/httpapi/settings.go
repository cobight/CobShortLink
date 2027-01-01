package httpapi

import (
	"net/http"
	"time"
)

func (a *API) settings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"config":   a.Cfg.AsMap(),
		"readOnly": true,
		"note":     "系统配置只读；修改请编辑 config.json 或环境变量后重启。",
	})
}

func (a *API) serverStatus(w http.ResponseWriter, r *http.Request) {
	dbOK := a.Store.Ping(r.Context()) == nil
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"version":   a.appVersion(),
		"buildId":   a.appBuildID(),
		"buildTime": a.BuildTime,
		"startedAt": a.StartedAt.Unix(),
		"uptimeSec": int64(time.Since(a.StartedAt).Seconds()),
		"dbReady":   dbOK,
		"geoReady":  a.Geo != nil && a.Geo.Ready(),
		"geoError":  geoError(a.Geo),
		"adminAddr": a.Cfg.AdminAddr,
		"shortAddr": a.Cfg.ShortAddr,
	})
}

func geoError(g interface{ Err() error }) string {
	if g == nil {
		return ""
	}
	if err := g.Err(); err != nil {
		return err.Error()
	}
	return ""
}
