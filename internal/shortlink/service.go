package shortlink

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

type cacheEntry struct {
	link    *model.Link
	expires time.Time
}

type linkCache struct {
	mu      sync.RWMutex
	entries map[string]cacheEntry
	ttl     time.Duration
}

func (c *linkCache) get(key string) (*model.Link, bool) {
	c.mu.RLock()
	e, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(e.expires) {
		return nil, false
	}
	cp := *e.link
	return &cp, true
}

func (c *linkCache) set(key string, l *model.Link) {
	cp := *l
	c.mu.Lock()
	c.entries[key] = cacheEntry{link: &cp, expires: time.Now().Add(c.ttl)}
	c.mu.Unlock()
}

func (c *linkCache) flush() {
	c.mu.Lock()
	c.entries = map[string]cacheEntry{}
	c.mu.Unlock()
}

// Service 实现链接 CRUD 与短链解析。
type Service struct {
	Store *store.Store
	Cfg   *config.Config
	cache *linkCache
}

func New(st *store.Store, cfg *config.Config) *Service {
	return &Service{Store: st, Cfg: cfg, cache: &linkCache{entries: map[string]cacheEntry{}, ttl: 5 * time.Minute}}
}

type Input struct {
	DomainID     int64    `json:"domainId"`
	Code         string   `json:"code"`
	Mode         string   `json:"mode"`
	TargetURL    string   `json:"targetUrl"`
	MediaID      *int64   `json:"mediaId"`
	Title        string   `json:"title"`
	Status       *int     `json:"status"`
	ExpiresAt    *int64   `json:"expiresAt"`
	CountryAllow []string `json:"countryAllow"`
}

func (s *Service) Create(ctx context.Context, in Input, actor int64) (*model.Link, error) {
	if in.DomainID <= 0 {
		return nil, model.NewError("invalid_argument", "请选择短链域名")
	}
	if _, err := s.Store.GetDomain(ctx, in.DomainID); err != nil {
		return nil, model.NewError("invalid_argument", "短链域名不存在")
	}
	code, err := s.pickCode(ctx, in.DomainID, in.Code, 0)
	if err != nil {
		return nil, err
	}
	link, err := s.build(ctx, in, code)
	if err != nil {
		return nil, err
	}
	link.DomainID = in.DomainID
	link.CreatedBy = &actor
	link.UpdatedBy = &actor
	if link.Status == 1 {
		link.Status = 1
	}
	if err := s.Store.CreateLink(ctx, link); err != nil {
		return nil, err
	}
	s.cache.flush()
	return s.Store.GetLink(ctx, link.ID)
}

func (s *Service) Update(ctx context.Context, id int64, in Input, actor int64) (*model.Link, error) {
	current, err := s.Store.GetLink(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.DomainID <= 0 {
		in.DomainID = current.DomainID
	}
	if in.DomainID != current.DomainID {
		if _, err := s.Store.GetDomain(ctx, in.DomainID); err != nil {
			return nil, model.NewError("invalid_argument", "短链域名不存在")
		}
	}
	code := strings.TrimSpace(in.Code)
	if code == "" {
		code = current.Code
	}
	if code != current.Code {
		if err := ValidateCustomCode(code); err != nil {
			return nil, err
		}
		if s.conflictsAdminPath(code) {
			return nil, model.NewError("invalid_code", "短码不能与管理端一级路径相同")
		}
	}
	link, err := s.build(ctx, in, code)
	if err != nil {
		return nil, err
	}
	link.ID = current.ID
	link.DomainID = in.DomainID
	link.UpdatedBy = &actor
	if in.Status == nil {
		link.Status = current.Status
	}
	if err := s.Store.UpdateLink(ctx, link); err != nil {
		return nil, err
	}
	s.cache.flush()
	return s.Store.GetLink(ctx, id)
}

func (s *Service) build(ctx context.Context, in Input, code string) (*model.Link, error) {
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = model.LinkModeRedirect
	}
	if mode != model.LinkModeRedirect && mode != model.LinkModeImage {
		return nil, model.NewError("invalid_argument", "链接类型只能是 redirect 或 image")
	}
	countries, err := NormalizeCountries(in.CountryAllow)
	if err != nil {
		return nil, err
	}
	link := &model.Link{
		Code:         code,
		Mode:         mode,
		Title:        strings.TrimSpace(in.Title),
		Status:       1,
		ExpiresAt:    in.ExpiresAt,
		CountryAllow: countries,
	}
	if in.Status != nil {
		if *in.Status != 0 {
			link.Status = 1
		} else {
			link.Status = 0
		}
	}
	if link.ExpiresAt == nil && s.Cfg.DefaultExpireDays > 0 {
		v := time.Now().AddDate(0, 0, s.Cfg.DefaultExpireDays).Unix()
		link.ExpiresAt = &v
	}
	if mode == model.LinkModeRedirect {
		target, err := ValidateTargetURL(in.TargetURL)
		if err != nil {
			return nil, err
		}
		link.TargetURL = target
		link.MediaID = nil
	} else {
		if in.MediaID == nil || *in.MediaID <= 0 {
			return nil, model.NewError("invalid_argument", "图片链接必须选择一张图片")
		}
		if _, err := s.Store.GetMedia(ctx, *in.MediaID); err != nil {
			return nil, model.NewError("invalid_argument", "所选图片不存在")
		}
		link.MediaID = in.MediaID
		link.TargetURL = ""
	}
	return link, nil
}

func (s *Service) pickCode(ctx context.Context, domainID int64, custom string, excludeID int64) (string, error) {
	custom = strings.TrimSpace(custom)
	if custom != "" {
		if err := ValidateCustomCode(custom); err != nil {
			return "", err
		}
		if s.conflictsAdminPath(custom) {
			return "", model.NewError("invalid_code", "短码不能与管理端一级路径相同")
		}
		exists, err := s.Store.LinkCodeExists(ctx, domainID, custom, excludeID)
		if err != nil {
			return "", err
		}
		if exists {
			return "", model.NewError("code_conflict", "该域名下短码已被占用")
		}
		return custom, nil
	}
	for i := 0; i < 5; i++ {
		code, err := GenerateCode(s.Cfg.CodeLength)
		if err != nil {
			return "", err
		}
		if s.conflictsAdminPath(code) {
			continue
		}
		exists, err := s.Store.LinkCodeExists(ctx, domainID, code, excludeID)
		if err != nil {
			return "", err
		}
		if !exists {
			return code, nil
		}
	}
	return "", model.NewError("code_conflict", "生成短码失败，请重试")
}

// CheckCode 报告短码在指定域名下是否可用。
func (s *Service) CheckCode(ctx context.Context, domainID int64, code string, excludeID int64) (bool, error) {
	if domainID <= 0 || strings.TrimSpace(code) == "" {
		return false, nil
	}
	code = strings.TrimSpace(code)
	if err := ValidateCustomCode(code); err != nil {
		return false, err
	}
	if s.conflictsAdminPath(code) {
		return false, nil
	}
	exists, err := s.Store.LinkCodeExists(ctx, domainID, code, excludeID)
	return !exists, err
}

func (s *Service) conflictsAdminPath(code string) bool {
	admin := strings.TrimPrefix(s.Cfg.AdminPath, "/")
	return admin != "" && strings.EqualFold(code, admin)
}

func (s *Service) Get(ctx context.Context, id int64) (*model.Link, error) {
	return s.Store.GetLink(ctx, id)
}

func (s *Service) List(ctx context.Context, domainID int64, keyword, status, mode string, page, pageSize int) ([]*model.Link, int64, error) {
	return s.Store.ListLinks(ctx, domainID, keyword, status, mode, page, pageSize)
}

func (s *Service) SetStatus(ctx context.Context, id int64, status int, actor int64) error {
	if status != 0 {
		status = 1
	}
	if err := s.Store.SetLinkStatus(ctx, id, status, &actor); err != nil {
		return err
	}
	s.cache.flush()
	return nil
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	if err := s.Store.DeleteLink(ctx, id); err != nil {
		return err
	}
	s.cache.flush()
	return nil
}

// Resolve 为短链端口加载链接，并使用小型 TTL 缓存。
func (s *Service) Resolve(ctx context.Context, domainID int64, code string) (*model.Link, error) {
	key := strconv.FormatInt(domainID, 10) + ":" + code
	if l, ok := s.cache.get(key); ok {
		return l, nil
	}
	l, err := s.Store.GetLinkByCode(ctx, domainID, code)
	if err != nil {
		return nil, err
	}
	s.cache.set(key, l)
	return l, nil
}

func (s *Service) Stats(ctx context.Context, id int64) (*store.LinkStats, error) {
	if _, err := s.Store.GetLink(ctx, id); err != nil {
		return nil, err
	}
	return s.Store.LinkStats(ctx, id)
}
