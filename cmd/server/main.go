package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/bootstrap"
	"github.com/cobight/CobShortLink/internal/buildinfo"
	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/domain"
	"github.com/cobight/CobShortLink/internal/form"
	"github.com/cobight/CobShortLink/internal/geo"
	"github.com/cobight/CobShortLink/internal/httpapi"
	"github.com/cobight/CobShortLink/internal/media"
	"github.com/cobight/CobShortLink/internal/redirect"
	"github.com/cobight/CobShortLink/internal/shortlink"
	"github.com/cobight/CobShortLink/internal/store"
	"github.com/cobight/CobShortLink/internal/visit"
)

var version = "dev"
var commit = ""
var buildTime = ""

func main() {
	started := time.Now()
	build := buildinfo.Resolve(version, commit, buildTime)
	cfg, err := config.Load(os.Args)
	if err != nil {
		slog.Error("加载配置失败", "error", err)
		os.Exit(1)
	}
	log := newLogger(cfg)
	slog.SetDefault(log)

	if err := bootstrap.Ensure(cfg, log); err != nil {
		log.Error("启动引导失败", "error", err)
		os.Exit(1)
	}

	st, err := store.OpenWithKeyringVersioned(cfg.DBPath(), cfg.Keyring, store.OpenOptions{
		SchemaVersion: cfg.SchemaVersion,
		OnSchemaVersionUpdate: func(u store.SchemaVersionUpdate) error {
			if _, err := config.SetConfigField(cfg.ConfigPath, config.SchemaVersionField, u.Version); err != nil {
				return fmt.Errorf("写回配置 %s 的 schemaVersion 失败: %w（请检查配置文件权限与卷挂载）", cfg.ConfigPath, err)
			}
			cfg.SchemaVersion = u.Version
			switch u.Reason {
			case "aligned":
				log.Warn("配置 schemaVersion 落后于数据库已应用版本，已对齐并写回 config.json",
					"path", cfg.ConfigPath, "from", u.Previous, "to", u.Version)
			case "migrated":
				log.Info("已应用数据库迁移", "migration", u.Migration, "schemaVersion", u.Version)
			}
			return nil
		},
	})
	if err != nil {
		log.Error("初始化数据库、SQL 迁移或字段加密迁移失败", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	created, err := auth.Seed(context.Background(), st)
	if err != nil {
		log.Error("初始化超级管理员失败", "error", err)
		if errors.Is(err, auth.ErrInitUsernameMissing) {
			log.Error("请通过环境变量 COB_SHORT_LINK_INIT_ADMIN_USERNAME 注入初始超级管理员用户名后重启")
		}
		if errors.Is(err, auth.ErrInitPasswordMissing) {
			log.Error("请通过环境变量 COB_SHORT_LINK_INIT_ADMIN_PASSWORD 注入强密码后重启")
		}
		os.Exit(1)
	}
	if created {
		log.Info("已创建初始超级管理员")
	}

	domainSvc := domain.New(st, cfg)
	if seeded, err := domainSvc.SeedDefault(context.Background()); err != nil {
		log.Warn("初始化默认短链域名失败", "error", err)
	} else if seeded {
		log.Info("已创建默认短链域名", "host", os.Getenv("COB_SHORT_LINK_DEFAULT_DOMAIN"))
	}

	loc := geo.Open(cfg.GeoV4Abs(), cfg.GeoV6Abs())
	defer loc.Close()
	if !loc.Ready() {
		log.Warn("IP 地址库未就绪，国家识别将降级", "error", loc.Err())
	}

	authSvc := auth.NewService(st, cfg.SessionTTLHours, cfg.LoginMaxAttempts, cfg.LoginWindowMinutes)
	linkSvc := shortlink.New(st, cfg)
	if cfg.MediaSigningKey == "" {
		log.Warn("未配置 COB_SHORT_LINK_MEDIA_SIGNING_KEY，将在本次启动生成随机媒体预览签名密钥；重启后旧预览 URL 会失效")
	}
	mediaSvc := media.New(st, cfg)
	formSvc := form.New(st)
	notifSvc := form.NewNotificationService(st, nil)
	formSvc.SetNotificationService(notifSvc)
	extractor := visit.NewExtractor(cfg)
	recorder := visit.NewRecorder(st, log)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	recorder.Start(ctx)
	defer recorder.Close()
	visit.RunRetention(ctx, st, cfg.VisitRetentionDays, log)

	insecure := envBool("COB_SHORT_LINK_INSECURE_NO_AUTH")
	if insecure {
		log.Warn("COB_SHORT_LINK_INSECURE_NO_AUTH 已启用：跳过登录校验并伪造超级管理员，仅限本地开发")
	}

	api := &httpapi.API{
		Cfg:            cfg,
		Store:          st,
		Auth:           authSvc,
		Domains:        domainSvc,
		Links:          linkSvc,
		Media:          mediaSvc,
		Forms:          formSvc,
		FormSecurity:   httpapi.NewFormSecurity(cfg, log),
		Geo:            loc,
		Extractor:      extractor,
		Log:            log,
		Version:        build.Version,
		BuildID:        build.BuildID,
		BuildTime:      build.BuildTime,
		StartedAt:      started,
		InsecureNoAuth: insecure,
		SPA: httpapi.NewSPA(cfg.AdminPath, httpapi.SPABuildInfo{
			Version: build.Version,
			BuildID: build.BuildID,
		}),
	}

	shortSrv := &redirect.Server{
		Cfg:       cfg,
		Domains:   domainSvc,
		Links:     linkSvc,
		Media:     mediaSvc,
		Geo:       loc,
		Recorder:  recorder,
		Extractor: extractor,
		Log:       log,
		Store:     st,
	}

	adminHandler := withRecovery(withSecurityHeaders(withAccessLog(log, serviceAdminWeb, api.Handler(), extractor)))
	shortHandler := withRecovery(withSecurityHeaders(withAccessLog(log, serviceShortLink, shortSrv.Handler(), extractor)))

	adminServer := &http.Server{
		Addr:              cfg.AdminAddr,
		Handler:           adminHandler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	shortServer := &http.Server{
		Addr:              cfg.ShortAddr,
		Handler:           shortHandler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go cleanupLoop(ctx, authSvc, log)
	go logDomains(ctx, domainSvc, log)

	errCh := make(chan error, 2)
	go func() {
		log.Info("管理后台已启动", "addr", cfg.AdminAddr, "version", build.Version, "buildId", build.BuildID)
		if err := adminServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	go func() {
		log.Info("短链服务已启动", "addr", cfg.ShortAddr, "version", build.Version, "buildId", build.BuildID)
		if err := shortServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		log.Error("监听服务异常退出", "error", err)
	case sig := <-sigCh:
		log.Info("收到退出信号，开始优雅关闭", "signal", sig.String())
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	var wg sync.WaitGroup
	for _, srv := range []*http.Server{adminServer, shortServer} {
		wg.Add(1)
		go func(s *http.Server) {
			defer wg.Done()
			if err := s.Shutdown(shutdownCtx); err != nil {
				log.Warn("HTTP 服务关闭超时", "addr", s.Addr, "error", err)
			}
		}(srv)
	}
	wg.Wait()
	// HTTP 入口停止后关闭通知队列并等待已入队消息发送完成，避免丢失提交通知。
	notifCtx, notifCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := notifSvc.Shutdown(notifCtx); err != nil {
		log.Warn("等待企业微信通知队列关闭超时", "error", err)
	}
	notifCancel()
	cancel()
	recorder.Close()
	log.Info("服务已退出")
}

func cleanupLoop(ctx context.Context, svc *auth.Service, log *slog.Logger) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := svc.CleanupExpired(ctx); err != nil {
				log.Warn("清理过期会话失败", "error", err)
			} else if n > 0 {
				log.Info("已清理过期会话", "count", n)
			}
		}
	}
}

func logDomains(ctx context.Context, svc *domain.Service, log *slog.Logger) {
	items, err := svc.List(ctx)
	if err != nil {
		return
	}
	for _, d := range items {
		log.Info("已加载短链域名", "host", d.Host, "baseURL", d.BaseURL, "default", d.IsDefault, "status", d.Status)
	}
}

func newLogger(cfg *config.Config) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	if cfg.LogFormat == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
