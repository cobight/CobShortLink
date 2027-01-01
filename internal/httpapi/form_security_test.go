package httpapi

import (
	"strings"
	"testing"
	"time"

	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/model"
)

func TestFormLimiterWindowAndClock(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	lim := newFormLimiter(2, time.Minute, clock)
	if !lim.allow("a") || !lim.allow("a") {
		t.Fatal("窗口内前两次应通过")
	}
	if lim.allow("a") {
		t.Fatal("超过上限应拒绝")
	}
	if !lim.allow("b") {
		t.Fatal("不同 key 应独立计数")
	}
	now = now.Add(61 * time.Second)
	if !lim.allow("a") {
		t.Fatal("窗口滑过后应重新允许")
	}
	// blocked/fail/reset 用于密码失败计数。
	failLim := newFormLimiter(2, time.Minute, clock)
	if failLim.blocked("k") {
		t.Fatal("无失败记录不应被限流")
	}
	failLim.fail("k")
	failLim.fail("k")
	if !failLim.blocked("k") {
		t.Fatal("达到失败上限应被限流")
	}
	failLim.fail("k") // 已满时保持上限内记录数，不无限增长
	now = now.Add(61 * time.Second)
	if failLim.blocked("k") {
		t.Fatal("失败窗口过期后应解除限流")
	}
	failLim.fail("k")
	failLim.reset("k")
	if failLim.blocked("k") {
		t.Fatal("reset 后不应被限流")
	}
	if got := len(failLim.hits["k"]); got != 0 {
		t.Fatalf("reset 后内部记录未清理: %d", got)
	}
}

func TestFormSecurityAccessTokenAndClock(t *testing.T) {
	cfg := config.Default()
	cfg.FormSigningKey = "0123456789abcdef0123456789abcdef"
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	sec := NewFormSecurity(cfg, nil)
	sec.now = func() time.Time { return now }

	form := &model.Form{ID: 1, PublicID: "abcdefgh12345678", PasswordVersion: 1, PasswordHash: "hash"}
	token, maxAge := sec.IssueAccessToken(form)
	if maxAge != 120*60 || token == "" || strings.Count(token, "|") != 3 {
		t.Fatalf("访问令牌生成异常: maxAge=%d token=%q", maxAge, token)
	}
	if !sec.VerifyAccessToken(form, token) {
		t.Fatal("有效访问令牌应通过")
	}
	if sec.VerifyAccessToken(&model.Form{PublicID: "other12345678", PasswordVersion: 1}, token) {
		t.Fatal("publicId 不匹配应失败")
	}
	changedVersion := *form
	changedVersion.PasswordVersion = 2
	if sec.VerifyAccessToken(&changedVersion, token) {
		t.Fatal("password_version 变化应使旧令牌失效")
	}
	if sec.VerifyAccessToken(form, token+"x") {
		t.Fatal("篡改签名应失败")
	}
	// 同密钥的新实例可校验；不同密钥拒绝。
	secSameKey := NewFormSecurity(cfg, nil)
	secSameKey.now = func() time.Time { return now }
	if !secSameKey.VerifyAccessToken(form, token) {
		t.Fatal("相同签名密钥实例应可校验令牌")
	}
	otherCfg := config.Default()
	otherCfg.FormSigningKey = "ffffffffffffffffffffffffffffffff"
	secOther := NewFormSecurity(otherCfg, nil)
	if secOther.VerifyAccessToken(form, token) {
		t.Fatal("不同签名密钥不应校验通过")
	}
	// 过期后失效。
	now = now.Add(121 * time.Minute)
	if sec.VerifyAccessToken(form, token) {
		t.Fatal("过期访问令牌应失败")
	}
	// 复用 MediaSigningKey 作为回退密钥时行为稳定。
	mediaCfg := config.Default()
	mediaCfg.MediaSigningKey = "media-signing-key-0123456789"
	a := NewFormSecurity(mediaCfg, nil)
	b := NewFormSecurity(mediaCfg, nil)
	tok, _ := a.IssueAccessToken(form)
	if !b.VerifyAccessToken(form, tok) {
		t.Fatal("回退复用媒体签名密钥时，同配置实例应可互相校验")
	}
}

func TestFormSecurityLimitMethodsAndClock(t *testing.T) {
	cfg := config.Default()
	cfg.FormSigningKey = "0123456789abcdef0123456789abcdef"
	cfg.FormVerifyMaxAttempts = 2
	cfg.FormVerifyWindowMinutes = 5
	cfg.FormSubmitMaxAttempts = 1
	cfg.FormSubmitWindowMinutes = 1
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	sec := NewFormSecurity(cfg, nil)
	sec.now = func() time.Time { return now }

	if sec.VerifyBlocked(1, "1.2.3.4") {
		t.Fatal("初始不应被限流")
	}
	sec.VerifyFail(1, "1.2.3.4")
	sec.VerifyFail(1, "1.2.3.4")
	if !sec.VerifyBlocked(1, "1.2.3.4") {
		t.Fatal("达到密码失败上限应被限流")
	}
	if sec.VerifyBlocked(1, "5.6.7.8") || sec.VerifyBlocked(2, "1.2.3.4") {
		t.Fatal("限流应按 IP+表单隔离")
	}
	now = now.Add(6 * time.Minute)
	if sec.VerifyBlocked(1, "1.2.3.4") {
		t.Fatal("窗口过期后密码限流应解除")
	}
	sec.VerifyFail(1, "1.2.3.4")
	sec.VerifyReset(1, "1.2.3.4")
	if sec.VerifyBlocked(1, "1.2.3.4") {
		t.Fatal("reset 后密码限流应解除")
	}

	if !sec.AllowSubmission(1, "1.2.3.4") {
		t.Fatal("首次提交应允许")
	}
	if sec.AllowSubmission(1, "1.2.3.4") {
		t.Fatal("超过提交上限应拒绝")
	}
	if !sec.AllowSubmission(2, "1.2.3.4") || !sec.AllowSubmission(1, "5.6.7.8") {
		t.Fatal("提交限流应按 IP+表单隔离")
	}
	now = now.Add(61 * time.Second)
	if !sec.AllowSubmission(1, "1.2.3.4") {
		t.Fatal("提交限流窗口过期后应恢复")
	}
}
