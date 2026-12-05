package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

// Service 实现登录、会话查询与密码修改。
type Service struct {
	Store       *store.Store
	TTL         time.Duration
	MaxAttempts int
	Window      time.Duration

	mu        sync.Mutex
	failures  map[string][]int64
	lastTouch map[string]int64
	lastClean time.Time
}

const maxFailureKeys = 20000

var (
	dummyHashOnce sync.Once
	dummyHash     string
)

// compareDummyHash 消耗与真实比较相同的 bcrypt 成本，
// 避免通过响应时间区分用户不存在或已停用。
func compareDummyHash(password string) {
	dummyHashOnce.Do(func() {
		dummyHash, _ = HashPassword("cob-short-link-timing-placeholder")
	})
	if dummyHash != "" {
		_ = CheckPassword(dummyHash, password)
	}
}

func NewService(st *store.Store, ttlHours, maxAttempts, windowMinutes int) *Service {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	if windowMinutes <= 0 {
		windowMinutes = 5
	}
	return &Service{
		Store:       st,
		TTL:         time.Duration(ttlHours) * time.Hour,
		MaxAttempts: maxAttempts,
		Window:      time.Duration(windowMinutes) * time.Minute,
		failures:    map[string][]int64{},
		lastTouch:   map[string]int64{},
	}
}

// HashToken 返回会话主键使用的十六进制 SHA-256。
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// Login 校验凭据并创建会话。错误信息刻意
// 保持通用，调用方无法区分用户不存在与密码错误。
func (s *Service) Login(ctx context.Context, username, password, ip, ua string) (*model.User, string, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	now := time.Now()
	// 在进入限流 map 或 bcrypt 之前限制凭据长度。
	// bcrypt 只处理前 72 字节，超长输入会被廉价地拒绝。
	if len(username) == 0 || len(username) > 64 || len(password) > 72 {
		// 畸形输入会被廉价拒绝；它不是有效的凭据
		// 探测，因此这里不需要做 bcrypt 级别的耗时对齐。
		return nil, "", model.NewError("invalid_credentials", "用户名或密码错误")
	}
	keys := []string{"ip:" + ip, "user:" + username}
	s.mu.Lock()
	for _, k := range keys {
		if s.tooManyLocked(k, now) {
			s.mu.Unlock()
			return nil, "", model.ErrRateLimited
		}
	}
	s.mu.Unlock()

	user, err := s.Store.GetUserByUsername(ctx, username)
	if err != nil || user.Status != 1 {
		compareDummyHash(password)
		s.recordFailure(keys, now)
		return nil, "", model.NewError("invalid_credentials", "用户名或密码错误")
	}
	if !CheckPassword(user.PasswordHash, password) {
		s.recordFailure(keys, now)
		return nil, "", model.NewError("invalid_credentials", "用户名或密码错误")
	}

	token, err := newToken()
	if err != nil {
		return nil, "", err
	}
	sess := &model.Session{
		TokenHash:  HashToken(token),
		UserID:     user.ID,
		IP:         ip,
		UA:         ua,
		CreatedAt:  now.Unix(),
		LastSeenAt: now.Unix(),
		ExpiresAt:  now.Add(s.TTL).Unix(),
	}
	if err := s.Store.CreateSession(ctx, sess); err != nil {
		return nil, "", err
	}
	_ = s.Store.TouchLastLogin(ctx, user.ID)
	s.clearFailures(keys)
	return user, token, nil
}

// Principal 将明文 Cookie token 解析为用户和会话。
func (s *Service) Principal(ctx context.Context, token string) (*Principal, error) {
	if strings.TrimSpace(token) == "" {
		return nil, model.ErrUnauthorized
	}
	hash := HashToken(token)
	now := time.Now().Unix()
	sess, user, err := s.Store.GetSessionUser(ctx, hash, now)
	if err != nil {
		return nil, model.ErrUnauthorized
	}
	if user.Status != 1 {
		return nil, model.ErrUnauthorized
	}
	// 将 last_seen_at 的写入节流为每分钟最多一次。
	s.mu.Lock()
	last := s.lastTouch[hash]
	if now-last >= 60 {
		s.lastTouch[hash] = now
		s.mu.Unlock()
		_ = s.Store.TouchSession(ctx, hash, now)
	} else {
		s.mu.Unlock()
	}
	return &Principal{User: user, Session: sess}, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	return s.Store.DeleteSession(ctx, HashToken(token))
}

// ChangePassword 校验当前密码、执行密码策略，
// 并使该用户的其他会话全部失效。
func (s *Service) ChangePassword(ctx context.Context, p *Principal, oldPassword, newPassword string) error {
	if p == nil || p.User == nil {
		return model.ErrUnauthorized
	}
	if !CheckPassword(p.User.PasswordHash, oldPassword) {
		return model.NewError("invalid_credentials", "当前密码不正确")
	}
	if oldPassword == newPassword {
		return model.NewError("weak_password", "新密码不能与当前密码相同")
	}
	if err := ValidatePassword(p.User.Username, newPassword); err != nil {
		return err
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := s.Store.SetUserPassword(ctx, p.User.ID, hash, false); err != nil {
		return err
	}
	return s.Store.DeleteOtherSessions(ctx, p.User.ID, p.Session.TokenHash)
}

// CleanupExpired 删除过期会话，并清理内存中的限流 map。
func (s *Service) CleanupExpired(ctx context.Context) (int64, error) {
	n, err := s.Store.DeleteExpiredSessions(ctx, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-s.Window).Unix()
	for k, list := range s.failures {
		kept := list[:0]
		for _, t := range list {
			if t >= cutoff {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(s.failures, k)
		} else {
			s.failures[k] = kept
		}
	}
	for k, t := range s.lastTouch {
		if time.Since(time.Unix(t, 0)) > 24*time.Hour {
			delete(s.lastTouch, k)
		}
	}
	return n, nil
}

// SuperUser 返回可用的超级管理员，用于本地不安全模式。
func (s *Service) SuperUser(ctx context.Context) (*model.User, error) {
	u, err := s.Store.GetFirstSuperAdmin(ctx)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, model.NewError("no_admin", "没有可用的超级管理员，请先初始化账号")
		}
		return nil, err
	}
	return u, nil
}

func (s *Service) tooManyLocked(key string, now time.Time) bool {
	cutoff := now.Add(-s.Window).Unix()
	list := s.failures[key]
	count := 0
	for _, t := range list {
		if t >= cutoff {
			count++
		}
	}
	return count >= s.MaxAttempts
}

func (s *Service) recordFailure(keys []string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := now.Add(-s.Window).Unix()
	if len(s.failures) >= maxFailureKeys {
		for k, list := range s.failures {
			kept := list[:0]
			for _, t := range list {
				if t >= cutoff {
					kept = append(kept, t)
				}
			}
			if len(kept) == 0 {
				delete(s.failures, k)
			} else {
				s.failures[k] = kept
			}
		}
		// 清理后仍然过多：随机驱逐部分条目。这样可以在
		// 用户名/IP 喷洒下保持内存有界，代价是部分限流会暂时失效。
		for k := range s.failures {
			if len(s.failures) < maxFailureKeys/2 {
				break
			}
			delete(s.failures, k)
		}
	}
	for _, k := range keys {
		list := s.failures[k]
		kept := list[:0]
		for _, t := range list {
			if t >= cutoff {
				kept = append(kept, t)
			}
		}
		s.failures[k] = append(kept, now.Unix())
	}
}

func (s *Service) clearFailures(keys []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range keys {
		delete(s.failures, k)
	}
}
