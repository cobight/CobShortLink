package httpapi

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/model"
)

const (
	// formAccessCookieName 是公开表单密码验证通过后的访问令牌 Cookie 名称。
	formAccessCookieName = "cob_form_access"
	formAccessHMACPrefix = "form-access-v1|"
)

// FormSecurity 提供公开表单访问 Cookie 的签名/校验与公开接口限流。
type FormSecurity struct {
	key           []byte
	accessTTL     time.Duration
	verifyLimiter *formLimiter
	submitLimiter *formLimiter
	now           func() time.Time
}

// NewFormSecurity 根据配置构建公开表单安全组件。
// 签名密钥优先取 COB_SHORT_LINK_FORM_SIGNING_KEY，其次复用
// COB_SHORT_LINK_MEDIA_SIGNING_KEY，都未配置时启动随机生成并在日志告警
// （此时重启后旧表单访问 Cookie 失效，需要重新输入表单密码）。
func NewFormSecurity(cfg *config.Config, log *slog.Logger) *FormSecurity {
	ttlMinutes := 120
	verifyMax := 10
	verifyWindowMinutes := 5
	submitMax := 30
	submitWindowMinutes := 1
	if cfg != nil {
		if cfg.FormAccessTTLMinutes > 0 {
			ttlMinutes = cfg.FormAccessTTLMinutes
		}
		if cfg.FormVerifyMaxAttempts > 0 {
			verifyMax = cfg.FormVerifyMaxAttempts
		}
		if cfg.FormVerifyWindowMinutes > 0 {
			verifyWindowMinutes = cfg.FormVerifyWindowMinutes
		}
		if cfg.FormSubmitMaxAttempts > 0 {
			submitMax = cfg.FormSubmitMaxAttempts
		}
		if cfg.FormSubmitWindowMinutes > 0 {
			submitWindowMinutes = cfg.FormSubmitWindowMinutes
		}
	}
	var key []byte
	switch {
	case cfg != nil && cfg.FormSigningKey != "":
		key = []byte(cfg.FormSigningKey)
	case cfg != nil && cfg.MediaSigningKey != "":
		key = []byte(cfg.MediaSigningKey)
	default:
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			key = []byte(strconv.FormatInt(time.Now().UnixNano(), 10))
		}
		if log != nil {
			log.Warn("未配置 COB_SHORT_LINK_FORM_SIGNING_KEY，将在本次启动生成随机表单访问签名密钥；重启后旧表单访问 Cookie 失效，需要重新输入表单密码")
		}
	}
	sec := &FormSecurity{
		key:       key,
		accessTTL: time.Duration(ttlMinutes) * time.Minute,
		now:       time.Now,
	}
	sec.verifyLimiter = newFormLimiter(verifyMax, time.Duration(verifyWindowMinutes)*time.Minute, func() time.Time { return sec.currentTime() })
	sec.submitLimiter = newFormLimiter(submitMax, time.Duration(submitWindowMinutes)*time.Minute, func() time.Time { return sec.currentTime() })
	return sec
}

func (s *FormSecurity) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

// AccessTTL 返回公开表单访问 Cookie 的有效期。
func (s *FormSecurity) AccessTTL() time.Duration {
	if s == nil || s.accessTTL <= 0 {
		return 120 * time.Minute
	}
	return s.accessTTL
}

// IssueAccessToken 生成绑定 publicId、password_version 与过期时间的访问令牌。
func (s *FormSecurity) IssueAccessToken(f *model.Form) (string, int) {
	exp := s.currentTime().Add(s.AccessTTL()).Unix()
	payload := fmt.Sprintf("%s|%d|%d", f.PublicID, f.PasswordVersion, exp)
	sig := s.sign(payload)
	return payload + "|" + sig, int(s.AccessTTL().Seconds())
}

func (s *FormSecurity) sign(payload string) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte(formAccessHMACPrefix))
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyAccessToken 校验访问令牌签名、publicId、password_version 与过期时间。
func (s *FormSecurity) VerifyAccessToken(f *model.Form, token string) bool {
	if s == nil || f == nil || token == "" {
		return false
	}
	parts := strings.Split(token, "|")
	if len(parts) != 4 {
		return false
	}
	publicID, versionRaw, expRaw, sig := parts[0], parts[1], parts[2], parts[3]
	if publicID != f.PublicID {
		return false
	}
	version, err := strconv.Atoi(versionRaw)
	if err != nil || version != f.PasswordVersion {
		return false
	}
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil || exp <= s.currentTime().Unix() {
		return false
	}
	expected := s.sign(publicID + "|" + versionRaw + "|" + expRaw)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(sig)) == 1
}

// VerifyBlocked 报告指定 IP+表单的密码校验是否已被限流。
func (s *FormSecurity) VerifyBlocked(formID int64, ip string) bool {
	if s == nil || s.verifyLimiter == nil {
		return false
	}
	return s.verifyLimiter.blocked(formRateKey(formID, ip))
}

// VerifyFail 记录一次密码校验失败。
func (s *FormSecurity) VerifyFail(formID int64, ip string) {
	if s != nil && s.verifyLimiter != nil {
		s.verifyLimiter.fail(formRateKey(formID, ip))
	}
}

// VerifyReset 在密码校验成功后清除失败计数。
func (s *FormSecurity) VerifyReset(formID int64, ip string) {
	if s != nil && s.verifyLimiter != nil {
		s.verifyLimiter.reset(formRateKey(formID, ip))
	}
}

// AllowSubmission 按 IP+表单执行公开提交限流；每次调用尝试占用一次配额。
func (s *FormSecurity) AllowSubmission(formID int64, ip string) bool {
	if s == nil || s.submitLimiter == nil {
		return true
	}
	return s.submitLimiter.allow(formRateKey(formID, ip))
}

func formRateKey(formID int64, ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		ip = "unknown"
	}
	return strconv.FormatInt(formID, 10) + "|" + ip
}

// formLimiter 是可按注入时钟工作的滑动窗口计数限流器。
type formLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	now    func() time.Time
	hits   map[string][]time.Time
}

func newFormLimiter(limit int, window time.Duration, now func() time.Time) *formLimiter {
	if limit <= 0 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	if now == nil {
		now = time.Now
	}
	return &formLimiter{
		limit:  limit,
		window: window,
		now:    now,
		hits:   map[string][]time.Time{},
	}
}

func (l *formLimiter) pruneLocked(key string, now time.Time) []time.Time {
	cutoff := now.Add(-l.window)
	list := l.hits[key]
	kept := list[:0]
	for _, t := range list {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = kept
	}
	return kept
}

func (l *formLimiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.pruneLocked(key, l.now())
	return len(kept) >= l.limit
}

func (l *formLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	kept := l.pruneLocked(key, now)
	if len(kept) >= l.limit {
		return
	}
	l.hits[key] = append(kept, now)
}

func (l *formLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, key)
}

func (l *formLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	kept := l.pruneLocked(key, now)
	if len(kept) >= l.limit {
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}
