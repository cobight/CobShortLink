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
	// 位置验证限流：每分钟最多 12 次，按 IP+表单隔离，窗口过期后恢复。
	for i := 0; i < 12; i++ {
		if !sec.AllowLocationVerify(3, "9.9.9.9") {
			t.Fatalf("位置验证第 %d 次应允许", i+1)
		}
	}
	if sec.AllowLocationVerify(3, "9.9.9.9") {
		t.Fatal("位置验证超过 12 次应限流")
	}
	if !sec.AllowLocationVerify(4, "9.9.9.9") || !sec.AllowLocationVerify(3, "8.8.8.8") {
		t.Fatal("位置验证限流应按 IP+表单隔离")
	}
	now = now.Add(61 * time.Second)
	if !sec.AllowLocationVerify(3, "9.9.9.9") {
		t.Fatal("位置验证限流窗口过期后应恢复")
	}
}

func geofenceTestForm() *model.Form {
	return &model.Form{
		ID: 1, PublicID: "geofence12345678", GeofenceRevision: 3,
		Schema: model.FormSchema{Version: 1, Rules: []map[string]any{}, Settings: map[string]any{
			"geofence": map[string]any{
				"enabled": true, "centerLat": 31.228546, "centerLng": 121.478011,
				"centerName": "人民广场", "radiusMeters": 500.0, "maxAccuracyMeters": 100.0,
			},
		}},
	}
}

func TestFormSecurityLocationTokenAndExpiry(t *testing.T) {
	cfg := config.Default()
	cfg.FormSigningKey = "0123456789abcdef0123456789abcdef"
	now := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	sec := NewFormSecurity(cfg, nil)
	sec.now = func() time.Time { return now }
	form := geofenceTestForm()
	token, maxAge, expiresAt := sec.IssueLocationToken(form, LocationClaim{
		Lat: 31.228546, Lng: 121.478011, AccuracyMeters: 15.5, DistanceMeters: 8.2,
	})
	if token == "" || maxAge != 30*60 || expiresAt != now.Unix()+1800 {
		t.Fatalf("定位凭证签发异常: token=%q maxAge=%d expiresAt=%d", token, maxAge, expiresAt)
	}
	if strings.Contains(token, "|") || !strings.Contains(token, ".") {
		t.Fatalf("定位凭证格式异常: %q", token)
	}
	claim, ok := sec.VerifyLocationToken(form, token)
	if !ok || claim.Lat != 31.228546 || claim.AccuracyMeters != 15.5 || claim.DistanceMeters != 8.2 ||
		claim.VerifiedAt != now.Unix() || claim.ExpiresAt != expiresAt || claim.Fingerprint == "" {
		t.Fatalf("定位凭证校验结果异常: %+v ok=%v", claim, ok)
	}
	// 篡改签名或 payload 失败；不同用途域（表单访问令牌）也不能通过。
	if _, ok := sec.VerifyLocationToken(form, token+"x"); ok {
		t.Fatal("篡改签名应失败")
	}
	accessToken, _ := sec.IssueAccessToken(form)
	if _, ok := sec.VerifyLocationToken(form, accessToken); ok {
		t.Fatal("表单访问令牌不应通过位置凭证校验")
	}
	// publicId 不匹配。
	otherForm := geofenceTestForm()
	otherForm.PublicID = "otherform1234567"
	if _, ok := sec.VerifyLocationToken(otherForm, token); ok {
		t.Fatal("publicId 不匹配应失败")
	}
	// geofence 配置变更（revision 递增或半径修改）使旧凭证失效。
	revised := geofenceTestForm()
	revised.GeofenceRevision = 4
	if _, ok := sec.VerifyLocationToken(revised, token); ok {
		t.Fatal("重存表单后旧定位凭证应失效")
	}
	changed := geofenceTestForm()
	changed.Schema.Settings["geofence"] = map[string]any{
		"enabled": true, "centerLat": 31.228546, "centerLng": 121.478011,
		"centerName": "人民广场", "radiusMeters": 800.0, "maxAccuracyMeters": 100.0,
	}
	if _, ok := sec.VerifyLocationToken(changed, token); ok {
		t.Fatal("geofence 配置变更后旧定位凭证应失效")
	}
	// 过期失效（30 分钟）。
	now = now.Add(30*time.Minute + time.Second)
	if _, ok := sec.VerifyLocationToken(form, token); ok {
		t.Fatal("过期定位凭证应失效")
	}
	// 同密钥新实例可校验；不同密钥拒绝。
	now = time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	token2, _, _ := sec.IssueLocationToken(form, LocationClaim{Lat: 31.228546, Lng: 121.478011, AccuracyMeters: 10})
	same := NewFormSecurity(cfg, nil)
	same.now = func() time.Time { return now }
	if _, ok := same.VerifyLocationToken(form, token2); !ok {
		t.Fatal("相同密钥实例应通过")
	}
	otherCfg := config.Default()
	otherCfg.FormSigningKey = "ffffffffffffffffffffffffffffffff"
	other := NewFormSecurity(otherCfg, nil)
	other.now = func() time.Time { return now }
	if _, ok := other.VerifyLocationToken(form, token2); ok {
		t.Fatal("不同密钥实例不应通过")
	}
}
