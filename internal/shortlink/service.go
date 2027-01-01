package shortlink

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

const (
	// MinCodeLength 是自动生成短码允许的最小长度。
	MinCodeLength = 4
	// MaxCodeLength 是自动生成短码允许的最大长度。
	MaxCodeLength = 32
	// MaxBatchCreate 是单次批量创建链接的数量上限。
	MaxBatchCreate = 100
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
	// CodeLength 仅在自动生成短码时生效；0 表示使用系统默认值。
	CodeLength int `json:"codeLength"`
	// Count 是一次创建的数量；0 或 1 表示单条创建。
	Count int `json:"count"`
}

// BatchResult 是创建链接的返回结果；单条创建时 Links 长度为 1。
type BatchResult struct {
	BatchID string        `json:"batchId,omitempty"`
	Links   []*model.Link `json:"links"`
}

// Create 支持一次创建一条或多条链接。批量创建合并为一条操作记录，
// 链接与操作记录在同一事务内写入，避免部分成功。
func (s *Service) Create(ctx context.Context, in Input, actor *model.User) (*BatchResult, error) {
	count := in.Count
	if count <= 0 {
		count = 1
	}
	if count > MaxBatchCreate {
		return nil, model.NewError("invalid_argument", fmt.Sprintf("一次最多创建 %d 条链接", MaxBatchCreate))
	}
	length := in.CodeLength
	if length == 0 {
		length = s.Cfg.CodeLength
	}
	if length < MinCodeLength || length > MaxCodeLength {
		return nil, model.NewError("invalid_argument", fmt.Sprintf("短码长度必须在 %d 到 %d 之间", MinCodeLength, MaxCodeLength))
	}
	if in.DomainID <= 0 {
		return nil, model.NewError("invalid_argument", "请选择短链域名")
	}
	domain, err := s.Store.GetDomain(ctx, in.DomainID)
	if err != nil {
		return nil, model.NewError("invalid_argument", "短链域名不存在")
	}
	custom := strings.TrimSpace(in.Code)
	if count > 1 && custom != "" {
		return nil, model.NewError("invalid_argument", "批量创建不能指定自定义短码")
	}
	base, err := s.build(ctx, in, "")
	if err != nil {
		return nil, err
	}
	if base.MediaID != nil {
		if actor == nil {
			return nil, model.NewError("forbidden", "无法确认图片归属")
		}
		if _, err := s.Store.GetMediaForUser(ctx, actor.ID, *base.MediaID); err != nil {
			return nil, model.NewError("invalid_argument", "所选图片不存在或不属于当前账号")
		}
	}
	op := newOperation(model.LinkOpCreate, actor)
	op.DomainID = domain.ID
	op.DomainHost = domain.Host
	op.Mode = base.Mode
	op.Title = base.Title
	op.TargetURL = base.TargetURL
	op.Status = base.Status
	if count > 1 {
		op.BatchID = newBatchID()
	}

	var created []*model.Link
	for attempt := 0; attempt < 3; attempt++ {
		codes, err := s.prepareCodes(ctx, domain.ID, custom, length, count)
		if err != nil {
			return nil, err
		}
		links := make([]*model.Link, 0, count)
		for _, code := range codes {
			l := *base
			l.DomainID = domain.ID
			l.Domain = domain
			l.Code = code
			l.ShortURL = strings.TrimRight(domain.BaseURL, "/") + "/" + code
			l.CreatedBy = actorID(actor)
			l.UpdatedBy = actorID(actor)
			links = append(links, &l)
		}
		opCopy := *op
		err = s.Store.CreateLinksWithOperation(ctx, links, &opCopy)
		if err == nil {
			*op = opCopy
			created = links
			break
		}
		// 仅自动生成的短码可能因并发唯一约束冲突，重试整批即可。
		code := model.ErrorCode(err)
		if custom != "" || (code != "conflict" && code != "code_conflict") {
			return nil, err
		}
	}
	if created == nil {
		return nil, model.NewError("code_conflict", "生成短码失败，请重试")
	}
	s.cache.flush()
	return &BatchResult{BatchID: op.BatchID, Links: created}, nil
}

func (s *Service) Update(ctx context.Context, id int64, in Input, actor *model.User) (*model.Link, error) {
	current, err := s.Store.GetLinkForUser(ctx, id, actorIDValue(actor))
	if err != nil {
		return nil, err
	}
	if in.DomainID <= 0 {
		in.DomainID = current.DomainID
	}
	domain := current.Domain
	if in.DomainID != current.DomainID {
		domain, err = s.Store.GetDomain(ctx, in.DomainID)
		if err != nil {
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
	// 修改短码或跨域名迁移时，先确认目标域名下短码未被占用。
	if code != current.Code || in.DomainID != current.DomainID {
		exists, err := s.Store.LinkCodeExists(ctx, in.DomainID, code, current.ID)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, model.NewError("code_conflict", "该域名下短码已被占用")
		}
	}
	link, err := s.build(ctx, in, code)
	if err != nil {
		return nil, err
	}
	// 图片未变化时允许保留原图（兼容历史链接/共享图）；变更图片必须属于当前账号。
	if link.MediaID != nil {
		keepExisting := current.MediaID != nil && *current.MediaID == *link.MediaID
		if !keepExisting {
			if actor == nil {
				return nil, model.NewError("forbidden", "无法确认图片归属")
			}
			if _, err := s.Store.GetMediaForUser(ctx, actor.ID, *link.MediaID); err != nil {
				return nil, model.NewError("invalid_argument", "所选图片不存在或不属于当前账号")
			}
		}
	}
	link.ID = current.ID
	link.DomainID = in.DomainID
	link.Domain = domain
	link.CreatedBy = current.CreatedBy
	link.UpdatedBy = actorID(actor)
	if in.Status == nil {
		link.Status = current.Status
	}
	before := current.Snapshot()
	after := link.Snapshot()
	if snapshotsEqual(before, after) {
		return current, nil
	}
	op := newOperation(model.LinkOpUpdate, actor)
	op.LinkID = &link.ID
	op.DomainID = link.DomainID
	op.DomainHost = domain.Host
	op.Code = link.Code
	op.Mode = link.Mode
	op.Title = link.Title
	op.TargetURL = link.TargetURL
	op.Status = link.Status
	op.Before = before
	op.After = after
	if err := s.Store.UpdateLinkWithOperation(ctx, link, op); err != nil {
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

// prepareCodes 返回创建所需的短码：自定义短码只允许单条；
// 否则按指定长度生成互不重复的短码。
func (s *Service) prepareCodes(ctx context.Context, domainID int64, custom string, length, count int) ([]string, error) {
	custom = strings.TrimSpace(custom)
	if custom != "" {
		if err := ValidateCustomCode(custom); err != nil {
			return nil, err
		}
		if s.conflictsAdminPath(custom) {
			return nil, model.NewError("invalid_code", "短码不能与管理端一级路径相同")
		}
		exists, err := s.Store.LinkCodeExists(ctx, domainID, custom, 0)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, model.NewError("code_conflict", "该域名下短码已被占用")
		}
		return []string{custom}, nil
	}
	codes := make([]string, 0, count)
	seen := make(map[string]bool, count)
	for len(codes) < count {
		code, err := s.generateCode(ctx, domainID, length, seen)
		if err != nil {
			return nil, err
		}
		codes = append(codes, code)
		seen[code] = true
	}
	return codes, nil
}

func (s *Service) generateCode(ctx context.Context, domainID int64, length int, seen map[string]bool) (string, error) {
	for i := 0; i < 10; i++ {
		code, err := GenerateCode(length)
		if err != nil {
			return "", err
		}
		if seen[code] || s.conflictsAdminPath(code) {
			continue
		}
		exists, err := s.Store.LinkCodeExists(ctx, domainID, code, 0)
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

// GetForUser 只返回当前账号创建的链接。
func (s *Service) GetForUser(ctx context.Context, id, ownerID int64) (*model.Link, error) {
	return s.Store.GetLinkForUser(ctx, id, ownerID)
}

func (s *Service) List(ctx context.Context, ownerID, domainID int64, keyword, status, mode string, page, pageSize int) ([]*model.Link, int64, error) {
	return s.Store.ListLinks(ctx, ownerID, domainID, keyword, status, mode, page, pageSize)
}

func (s *Service) SetStatus(ctx context.Context, id int64, status int, actor *model.User) (*model.Link, error) {
	if status != 0 {
		status = 1
	}
	current, err := s.Store.GetLinkForUser(ctx, id, actorIDValue(actor))
	if err != nil {
		return nil, err
	}
	if current.Status == status {
		return current, nil
	}
	link := *current
	link.Status = status
	link.UpdatedBy = actorID(actor)
	before := current.Snapshot()
	after := link.Snapshot()
	op := newOperation(model.LinkOpUpdate, actor)
	op.LinkID = &link.ID
	op.DomainID = link.DomainID
	op.DomainHost = after.DomainHost
	op.Code = link.Code
	op.Mode = link.Mode
	op.Title = link.Title
	op.TargetURL = link.TargetURL
	op.Status = link.Status
	op.Before = before
	op.After = after
	if err := s.Store.UpdateLinkWithOperation(ctx, &link, op); err != nil {
		return nil, err
	}
	s.cache.flush()
	return s.Store.GetLink(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id int64, actor *model.User) error {
	current, err := s.Store.GetLinkForUser(ctx, id, actorIDValue(actor))
	if err != nil {
		return err
	}
	return s.deleteCurrentLink(ctx, current, actor)
}

// DeleteByID 删除指定链接并写入操作日志，不校验链接归属。
// 供表单等内部级联清理使用，HTTP 删除接口仍使用带归属校验的 Delete。
func (s *Service) DeleteByID(ctx context.Context, id int64, actor *model.User) error {
	current, err := s.Store.GetLink(ctx, id)
	if err != nil {
		return err
	}
	return s.deleteCurrentLink(ctx, current, actor)
}

func (s *Service) deleteCurrentLink(ctx context.Context, current *model.Link, actor *model.User) error {
	before := current.Snapshot()
	op := newOperation(model.LinkOpDelete, actor)
	op.LinkID = &current.ID
	op.DomainID = current.DomainID
	op.DomainHost = before.DomainHost
	op.Code = current.Code
	op.Mode = current.Mode
	op.Title = current.Title
	op.TargetURL = current.TargetURL
	op.Status = current.Status
	op.Before = before
	if err := s.Store.DeleteLinkWithOperation(ctx, current.ID, op); err != nil {
		return err
	}
	s.cache.flush()
	return nil
}

// Restore 尝试从一条单条删除记录恢复链接。
// 域名、图片或短码任一已不可用都会返回明确错误，不做覆盖写入。
func (s *Service) Restore(ctx context.Context, operationID int64, actor *model.User) (*model.Link, error) {
	op, err := s.Store.GetLinkOperation(ctx, operationID)
	if err != nil {
		return nil, err
	}
	if op.Action != model.LinkOpDelete {
		return nil, model.NewError("invalid_argument", "只有删除操作可以恢复")
	}
	if op.ItemCount != 1 || op.Before == nil {
		return nil, model.NewError("invalid_argument", "该操作不支持恢复")
	}
	if op.RestoredAt != nil {
		return nil, model.NewError("conflict", "该链接已恢复过，不能重复恢复")
	}
	snap := op.Before
	domain, err := s.Store.GetDomain(ctx, snap.DomainID)
	if err != nil {
		return nil, model.NewError("invalid_argument", "原短链域名已不存在，无法恢复")
	}
	if snap.Mode == model.LinkModeImage {
		if snap.MediaID == nil {
			return nil, model.NewError("invalid_argument", "原图片信息不完整，无法恢复")
		}
		if _, err := s.Store.GetMedia(ctx, *snap.MediaID); err != nil {
			return nil, model.NewError("invalid_argument", "原图片已被删除，无法恢复")
		}
	}
	link := &model.Link{
		DomainID:     snap.DomainID,
		Domain:       domain,
		Code:         snap.Code,
		Mode:         snap.Mode,
		TargetURL:    snap.TargetURL,
		MediaID:      snap.MediaID,
		Title:        snap.Title,
		Status:       snap.Status,
		ExpiresAt:    snap.ExpiresAt,
		CountryAllow: snap.CountryAllow,
		ShortURL:     strings.TrimRight(domain.BaseURL, "/") + "/" + snap.Code,
		CreatedBy:    actorID(actor),
		UpdatedBy:    actorID(actor),
	}
	restoreOp := newOperation(model.LinkOpRestore, actor)
	restoreOp.DomainID = snap.DomainID
	restoreOp.DomainHost = domain.Host
	restoreOp.Code = snap.Code
	restoreOp.Mode = snap.Mode
	restoreOp.Title = snap.Title
	restoreOp.TargetURL = snap.TargetURL
	restoreOp.Status = snap.Status
	restoreOp.Before = snap
	restoreOp.After = link.Snapshot()
	if err := s.Store.RestoreLinkWithOperation(ctx, operationID, link, restoreOp); err != nil {
		return nil, err
	}
	s.cache.flush()
	return s.Store.GetLink(ctx, link.ID)
}

// ListOperations 分页查询链接操作记录。
func (s *Service) ListOperations(ctx context.Context, f store.LinkOperationFilter) ([]*model.LinkOperation, int64, error) {
	return s.Store.ListLinkOperations(ctx, f)
}

// GetOperation 读取单条操作记录。
func (s *Service) GetOperation(ctx context.Context, id int64) (*model.LinkOperation, error) {
	return s.Store.GetLinkOperation(ctx, id)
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

func (s *Service) Stats(ctx context.Context, id, ownerID int64) (*store.LinkStats, error) {
	if _, err := s.Store.GetLinkForUser(ctx, id, ownerID); err != nil {
		return nil, err
	}
	return s.Store.LinkStats(ctx, id)
}

// actorIDValue 返回操作者 ID；缺失时返回 0，用于查询不到任何归属数据。
func actorIDValue(u *model.User) int64 {
	if u == nil {
		return 0
	}
	return u.ID
}

func newOperation(action string, actor *model.User) *model.LinkOperation {
	op := &model.LinkOperation{Action: action, ActorName: actorName(actor), ActorID: actorID(actor)}
	return op
}

func actorID(u *model.User) *int64 {
	if u == nil {
		return nil
	}
	id := u.ID
	return &id
}

func actorName(u *model.User) string {
	if u == nil {
		return ""
	}
	if name := strings.TrimSpace(u.DisplayName); name != "" {
		return name
	}
	return u.Username
}

func newBatchID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

// snapshotsEqual 比较会影响链接行为的字段，忽略时间戳与访问量。
func snapshotsEqual(a, b *model.LinkSnapshot) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.DomainID != b.DomainID || a.Code != b.Code || a.Mode != b.Mode ||
		a.TargetURL != b.TargetURL || a.Title != b.Title || a.Status != b.Status {
		return false
	}
	if (a.MediaID == nil) != (b.MediaID == nil) {
		return false
	}
	if a.MediaID != nil && *a.MediaID != *b.MediaID {
		return false
	}
	if (a.ExpiresAt == nil) != (b.ExpiresAt == nil) {
		return false
	}
	if a.ExpiresAt != nil && *a.ExpiresAt != *b.ExpiresAt {
		return false
	}
	if len(a.CountryAllow) != len(b.CountryAllow) {
		return false
	}
	for i := range a.CountryAllow {
		if a.CountryAllow[i] != b.CountryAllow[i] {
			return false
		}
	}
	return true
}
