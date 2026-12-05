package redirect

import (
	"bytes"
	"context"
	_ "embed"
	"html/template"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/domain"
	"github.com/cobight/CobShortLink/internal/geo"
	"github.com/cobight/CobShortLink/internal/media"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/shortlink"
	"github.com/cobight/CobShortLink/internal/visit"
)

//go:embed gone.html
var goneHTML string

//go:embed gone-image.svg
var goneImageSVG string

var goneTemplate = template.Must(template.New("gone").Parse(goneHTML))

// Server 是隔离的短链监听器。按设计它不包含任何管理、
// API 或媒体预览路由。
type Server struct {
	Cfg       *config.Config
	Domains   *domain.Service
	Links     *shortlink.Service
	Media     *media.Service
	Geo       *geo.Locator
	Recorder  *visit.Recorder
	Extractor *visit.Extractor
	Log       *slog.Logger
	Store     interface {
		Ping(ctx context.Context) error
	}
}

// Handler 构建短链 mux。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if s.Store != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := s.Store.Ping(ctx); err != nil {
				http.Error(w, "not ready", http.StatusServiceUnavailable)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/", s.handleShort)
	return mux
}

func (s *Server) handleShort(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	code := path.Base(p)
	if code == "" || code == "." || code == "/" || strings.Contains(p, "/") {
		http.NotFound(w, r)
		return
	}

	dom, err := s.Domains.ResolveHost(r.Context(), r.Host)
	if err != nil {
		if s.Log != nil {
			s.Log.Debug("短链域名未匹配", "service", "shortlink", "host", r.Host, "code", code)
		}
		http.NotFound(w, r)
		return
	}
	link, err := s.Links.Resolve(r.Context(), dom.ID, code)
	if err != nil {
		if s.Log != nil {
			s.Log.Debug("短链短码不存在", "service", "shortlink", "host", dom.Host, "domain_id", dom.ID, "code", code)
		}
		http.NotFound(w, r)
		return
	}

	ip := s.Extractor.Extract(r.RemoteAddr, r.Header)
	info := &model.Visit{
		LinkID:    link.ID,
		DomainID:  dom.ID,
		VisitedAt: time.Now().Unix(),
		IP:        ip.IP,
		IPSource:  ip.Source,
		UA:        truncate(r.UserAgent(), 512),
		Referer:   truncate(r.Referer(), 1024),
	}

	if link.Status != 1 {
		title, msg := "链接已消失", "该链接已被停用。"
		if link.Mode == model.LinkModeImage {
			title, msg = "图片已消失", "该图片已被停用。"
		}
		s.writeGone(w, r, link, model.VisitResultDisabled, title, msg, info)
		return
	}
	if link.ExpiresAt != nil && *link.ExpiresAt > 0 && *link.ExpiresAt <= time.Now().Unix() {
		title, msg := "链接已过期", "该链接已超过有效期。"
		if link.Mode == model.LinkModeImage {
			title, msg = "图片已过期", "该图片已超过有效期。"
		}
		s.writeGone(w, r, link, model.VisitResultExpired, title, msg, info)
		return
	}

	decision := geo.Evaluate(link.CountryAllow, ip.Parsed, s.Cfg.AllowLAN, s.Cfg.UnknownCountryPolicy, s.Geo)
	info.Country = decision.Country
	info.CountryCode = decision.Code
	if !decision.Allowed {
		if s.Log != nil {
			s.Log.Info("短链请求被国家/地区策略拦截",
				"service", "shortlink",
				"host", dom.Host,
				"code", code,
				"country", decision.Country,
				"country_code", decision.Code,
				"reason", decision.Reason,
				"ip", ip.IP,
			)
		}
		info.Result = model.VisitResultBlocked
		info.StatusCode = s.Cfg.BlockedStatus
		s.Recorder.Record(info)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.Error(w, http.StatusText(s.Cfg.BlockedStatus), s.Cfg.BlockedStatus)
		return
	}

	if link.Mode == model.LinkModeImage {
		s.serveImage(w, r, link, info)
		return
	}
	info.Result = model.VisitResultHit
	info.StatusCode = s.Cfg.RedirectStatus
	s.Recorder.Record(info)
	_ = s.Links.Store.IncrementLinkHit(r.Context(), link.ID, time.Now().Unix())
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, link.TargetURL, s.Cfg.RedirectStatus)
}

func (s *Server) serveImage(w http.ResponseWriter, r *http.Request, link *model.Link, info *model.Visit) {
	if link.MediaID == nil {
		s.writeGone(w, r, link, model.VisitResultError, "图片已消失", "图片记录不存在。", info)
		return
	}
	m, err := s.Media.Get(r.Context(), *link.MediaID)
	if err != nil {
		if s.Log != nil {
			s.Log.Warn("图片短链的媒体记录不存在", "service", "shortlink", "code", link.Code, "media_id", *link.MediaID, "error", err)
		}
		s.writeGone(w, r, link, model.VisitResultError, "图片已消失", "图片文件不存在。", info)
		return
	}
	f, err := s.Media.Open(m, false)
	if err != nil {
		if s.Log != nil {
			s.Log.Warn("图片短链的图片文件不存在",
				"service", "shortlink",
				"code", link.Code,
				"media_id", m.ID,
				"public_id", m.PublicID,
				"rel_path", m.RelPath,
				"error", err,
			)
		}
		s.writeGone(w, r, link, model.VisitResultError, "图片已消失", "图片文件不存在。", info)
		return
	}
	defer f.Close()

	info.Result = model.VisitResultHit
	info.StatusCode = http.StatusOK
	s.Recorder.Record(info)
	_ = s.Links.Store.IncrementLinkHit(r.Context(), link.ID, time.Now().Unix())

	w.Header().Set("Content-Type", m.Mime)
	w.Header().Set("ETag", `"`+m.SHA256+`"`)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	http.ServeContent(w, r, m.PublicID, time.Unix(m.CreatedAt, 0), f)
}

func (s *Server) writeGone(w http.ResponseWriter, r *http.Request, link *model.Link, result, title, message string, info *model.Visit) {
	info.Result = result
	info.StatusCode = http.StatusGone
	s.Recorder.Record(info)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if link.Mode == model.LinkModeImage {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.WriteHeader(http.StatusGone)
		if r.Method != http.MethodHead {
			svg := strings.ReplaceAll(goneImageSVG, "{{TITLE}}", template.HTMLEscapeString(title))
			svg = strings.ReplaceAll(svg, "{{MESSAGE}}", template.HTMLEscapeString(message))
			_, _ = w.Write([]byte(svg))
		}
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusGone)
	if r.Method == http.MethodHead {
		return
	}
	var buf bytes.Buffer
	_ = goneTemplate.Execute(&buf, map[string]string{
		"Title":   title,
		"Message": message,
		"Code":    strconv.Itoa(http.StatusGone),
	})
	_, _ = w.Write(buf.Bytes())
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
