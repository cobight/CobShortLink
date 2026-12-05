package domain

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

type cacheEntry struct {
	domain  *model.Domain
	expires time.Time
}

// Cache 是进程内的小型 TTL 缓存。写操作会使全部缓存失效；域名
// 变更很少，因此整体清空比跟踪 key 更简单、更安全。
type Cache struct {
	mu      sync.RWMutex
	entries map[string]cacheEntry
	ttl     time.Duration
}

func NewCache(ttl time.Duration) *Cache {
	return &Cache{entries: map[string]cacheEntry{}, ttl: ttl}
}

func (c *Cache) Get(key string) (*model.Domain, bool) {
	c.mu.RLock()
	e, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(e.expires) {
		return nil, false
	}
	cp := *e.domain
	return &cp, true
}

func (c *Cache) Set(key string, d *model.Domain) {
	cp := *d
	c.mu.Lock()
	c.entries[key] = cacheEntry{domain: &cp, expires: time.Now().Add(c.ttl)}
	c.mu.Unlock()
}

func (c *Cache) Flush() {
	c.mu.Lock()
	c.entries = map[string]cacheEntry{}
	c.mu.Unlock()
}

// Service 实现域名 CRUD 与 Host 路由。
type Service struct {
	Store *store.Store
	Cfg   *config.Config
	Cache *Cache
}

func New(st *store.Store, cfg *config.Config) *Service {
	return &Service{Store: st, Cfg: cfg, Cache: NewCache(60 * time.Second)}
}

func (s *Service) List(ctx context.Context) ([]*model.Domain, error) {
	return s.Store.ListDomains(ctx)
}

func (s *Service) Get(ctx context.Context, id int64) (*model.Domain, error) {
	return s.Store.GetDomain(ctx, id)
}

type DomainInput struct {
	Host    string `json:"host"`
	BaseURL string `json:"baseUrl"`
	Name    string `json:"name"`
	Status  *int   `json:"status,omitempty"`
}

func (s *Service) Create(ctx context.Context, in DomainInput, actor int64) (*model.Domain, error) {
	host, baseURL, err := normalizeDomain(in.Host, in.BaseURL)
	if err != nil {
		return nil, err
	}
	status := 1
	if in.Status != nil && *in.Status == 0 {
		status = 0
	}
	d := &model.Domain{Host: host, BaseURL: baseURL, Name: strings.TrimSpace(in.Name), Status: status, CreatedBy: &actor}
	if err := s.Store.CreateDomain(ctx, d); err != nil {
		return nil, err
	}
	s.Cache.Flush()
	return d, nil
}

func (s *Service) Update(ctx context.Context, id int64, in DomainInput) (*model.Domain, error) {
	current, err := s.Store.GetDomain(ctx, id)
	if err != nil {
		return nil, err
	}
	host, baseURL, err := normalizeDomain(in.Host, in.BaseURL)
	if err != nil {
		return nil, err
	}
	current.Host = host
	current.BaseURL = baseURL
	current.Name = strings.TrimSpace(in.Name)
	if in.Status != nil {
		if *in.Status != 0 {
			current.Status = 1
		} else {
			current.Status = 0
		}
	}
	if err := s.Store.UpdateDomain(ctx, current); err != nil {
		return nil, err
	}
	s.Cache.Flush()
	return current, nil
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	d, err := s.Store.GetDomain(ctx, id)
	if err != nil {
		return err
	}
	if d.IsDefault {
		return model.NewError("in_use", "默认域名不能删除，请先设置其他域名为默认")
	}
	n, err := s.Store.CountLinksForDomain(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return model.NewError("in_use", "该域名下仍有链接，无法删除")
	}
	if err := s.Store.DeleteDomain(ctx, id); err != nil {
		return err
	}
	s.Cache.Flush()
	return nil
}

func (s *Service) SetDefault(ctx context.Context, id int64) error {
	if err := s.Store.SetDefaultDomain(ctx, id); err != nil {
		return err
	}
	s.Cache.Flush()
	return nil
}

// ResolveHost 将请求 Host 头映射到已启用的域名。仅当
// allowUnknownHost 开启时，未知 Host 才回退到默认域名。
func (s *Service) ResolveHost(ctx context.Context, rawHost string) (*model.Domain, error) {
	host := normalizeHost(rawHost)
	if host == "" {
		return nil, model.ErrNotFound
	}
	if d, ok := s.Cache.Get("host:" + host); ok {
		if d.Status != 1 {
			return nil, model.ErrNotFound
		}
		return d, nil
	}
	d, err := s.Store.GetDomainByHost(ctx, host)
	if err != nil {
		if s.Cfg.AllowUnknownHost {
			def, derr := s.Store.GetDefaultDomain(ctx)
			if derr != nil {
				return nil, model.ErrNotFound
			}
			return def, nil
		}
		return nil, model.ErrNotFound
	}
	s.Cache.Set("host:"+host, d)
	if d.Status != 1 {
		return nil, model.ErrNotFound
	}
	return d, nil
}

// SeedDefault 在域名表为空且部署提供了
// COB_SHORT_LINK_DEFAULT_DOMAIN 时创建初始短链域名。
func (s *Service) SeedDefault(ctx context.Context) (bool, error) {
	host := strings.TrimSpace(strings.ToLower(getenv("COB_SHORT_LINK_DEFAULT_DOMAIN")))
	if host == "" {
		return false, nil
	}
	baseURL := strings.TrimSpace(getenv("COB_SHORT_LINK_DEFAULT_DOMAIN_BASE_URL"))
	if baseURL == "" {
		baseURL = "https://" + host
	}
	if err := s.Store.SeedDomain(ctx, normalizeHost(host), strings.TrimRight(baseURL, "/")); err != nil {
		return false, err
	}
	s.Cache.Flush()
	return true, nil
}

func normalizeHost(raw string) string {
	host := strings.ToLower(strings.TrimSpace(raw))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return host
}
