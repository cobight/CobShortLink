package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/internal/form"
	"github.com/cobight/CobShortLink/internal/geo"
	"github.com/cobight/CobShortLink/internal/model"
)

const (
	// maxPublicVerifyBodyBytes 限制密码校验请求体大小。
	maxPublicVerifyBodyBytes = 16 * 1024
	// maxPublicSubmissionBodyBytes 限制公开提交请求体大小（含 JSON 包装）。
	maxPublicSubmissionBodyBytes = 256 * 1024
)

// loadPublicForm 按路径参数 publicId 加载可公开访问的表单。
// 未知表单返回 404，停用/未发布表单返回 410。
func (a *API) loadPublicForm(ctx context.Context, r *http.Request) (*model.Form, error) {
	publicID := strings.TrimSpace(r.PathValue("publicId"))
	if publicID == "" {
		return nil, model.ErrNotFound
	}
	f, err := a.Forms.GetFormByPublicID(ctx, publicID)
	if err != nil {
		return nil, err
	}
	if f.Status != model.FormStatusEnabled {
		return nil, model.NewError("form_unavailable", "表单未发布或已停用")
	}
	// 客户端限制优先于密码、位置等门禁校验；UA 不匹配时统一返回 403 client_restricted，
	// 且不返回任何字段规则、设置或提交数据。UA 可被伪造，仅作为使用范围限制而非强安全认证。
	if cfg, enabled := form.FormClientRestriction(f); enabled && !form.ClientRestrictionAllowsUA(cfg, r.UserAgent()) {
		return nil, form.ClientRestrictedError(f, cfg)
	}
	return f, nil
}

func (a *API) hasFormAccess(r *http.Request, f *model.Form) bool {
	if f == nil {
		return false
	}
	if f.PasswordHash == "" {
		return true
	}
	cookie, err := r.Cookie(formAccessCookieName)
	if err != nil || cookie == nil || a.FormSecurity == nil {
		return false
	}
	return a.FormSecurity.VerifyAccessToken(f, cookie.Value)
}

// locationClaimFromRequest 校验请求携带的位置验证 Cookie，返回通过门禁的声明。
func (a *API) locationClaimFromRequest(r *http.Request, f *model.Form) (*LocationClaim, bool) {
	if f == nil || a.FormSecurity == nil {
		return nil, false
	}
	if _, enabled := form.FormGeofence(f); !enabled {
		return nil, true
	}
	cookie, err := r.Cookie(formLocationCookieName)
	if err != nil || cookie == nil {
		return nil, false
	}
	return a.FormSecurity.VerifyLocationToken(f, cookie.Value)
}

// locationVerificationForRequest 把位置凭证转换为提交记录审计信息。
func (a *API) locationVerificationForRequest(r *http.Request, f *model.Form) (*model.LocationVerification, bool) {
	claim, ok := a.locationClaimFromRequest(r, f)
	if !ok {
		return nil, false
	}
	if claim == nil {
		return nil, true
	}
	return &model.LocationVerification{
		Verified: true, Lat: claim.Lat, Lng: claim.Lng,
		AccuracyMeters: claim.AccuracyMeters, DistanceMeters: claim.DistanceMeters,
		VerifiedAt: claim.VerifiedAt, ExpiresAt: claim.ExpiresAt,
	}, true
}

// publicLocationInfo 返回位置门禁所需的非敏感提示信息（不包含中心精确坐标）。
func publicLocationInfo(cfg form.GeofenceConfig) map[string]any {
	return map[string]any{
		"centerName":        cfg.CenterName,
		"centerAddress":     cfg.CenterAddress,
		"radiusMeters":      cfg.RadiusMeters,
		"maxAccuracyMeters": cfg.MaxAccuracyMeters,
	}
}

func roundMeters(v float64) float64 {
	return math.Round(v*100) / 100
}

func roundCoord(v float64) float64 {
	return math.Round(v*1e6) / 1e6
}

func (a *API) formAccessCookiePath(publicID string) string {
	base := ""
	if a.Cfg != nil {
		base = strings.TrimRight(a.Cfg.AdminPath, "/")
	}
	return base + "/api/v1/public/forms/" + publicID
}

func (a *API) clientIP(r *http.Request) string {
	if a.Extractor != nil {
		if ip := strings.TrimSpace(a.Extractor.Extract(r.RemoteAddr, r.Header).IP); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func decodePublicJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return badRequest("请求体过大")
		}
		return badRequest("请求体不是合法 JSON")
	}
	return nil
}

func publicFormPayload(f *model.Form, unlocked, locationVerified bool) map[string]any {
	payload := map[string]any{
		"publicId":         f.PublicID,
		"name":             f.Name,
		"title":            f.Name,
		"description":      f.Description,
		"passwordRequired": f.HasPassword,
	}
	// 主题仅影响视觉样式，不属于敏感字段规则；密码门未解锁前也返回以便主题一致。
	if theme, ok := f.Schema.Settings["theme"].(string); ok && theme != "" {
		payload["theme"] = theme
	}
	if !f.HasPassword || unlocked {
		if cfg, enabled := form.FormGeofence(f); enabled {
			payload["location"] = publicLocationInfo(cfg)
			if !locationVerified {
				// 位置门禁必须先于字段规则：未验证位置时不返回 rules/settings/schema。
				payload["locationRequired"] = true
				payload["message"] = "请先完成位置范围验证"
				return payload
			}
		}
		payload["locationRequired"] = false
		payload["version"] = f.Version
		payload["formVersion"] = f.Version
		payload["schemaVersion"] = f.Schema.Version
		payload["allowEdit"] = f.AllowEdit
		payload["rules"] = f.Schema.Rules
		payload["settings"] = f.Schema.Settings
		payload["schema"] = f.Schema
	} else {
		payload["message"] = "请输入访问密码"
	}
	return payload
}

func publicSubmissionPayload(sub *model.FormSubmission) map[string]any {
	return map[string]any{
		"id":          sub.ID,
		"formId":      sub.FormID,
		"formVersion": sub.FormVersion,
		"schema":      sub.Schema,
		"data":        sub.Data,
		"revision":    sub.Revision,
		"createdAt":   sub.CreatedAt,
		"updatedAt":   sub.UpdatedAt,
	}
}

// publicGetForm 返回公开表单元数据；门禁顺序为密码 -> 位置范围限制 -> 字段规则。
func (a *API) publicGetForm(w http.ResponseWriter, r *http.Request) {
	f, err := a.loadPublicForm(r.Context(), r)
	if err != nil {
		writeError(w, err)
		return
	}
	unlocked := !f.HasPassword || a.hasFormAccess(r, f)
	locationVerified := false
	if unlocked {
		if _, enabled := form.FormGeofence(f); enabled {
			_, locationVerified = a.locationClaimFromRequest(r, f)
		}
	}
	writeJSON(w, http.StatusOK, publicFormPayload(f, unlocked, locationVerified))
}

// publicVerifyLocation 校验收到的浏览器 WGS84 定位是否在表单允许的 GCJ-02 圆形范围内，
// 通过后下发绑定 publicId、geofence 配置指纹与过期时间的 HttpOnly 定位凭证 Cookie。
func (a *API) publicVerifyLocation(w http.ResponseWriter, r *http.Request) {
	f, err := a.loadPublicForm(r.Context(), r)
	if err != nil {
		writeError(w, err)
		return
	}
	if f.HasPassword && !a.hasFormAccess(r, f) {
		writeError(w, model.NewError("form_password_required", "请先验证表单访问密码"))
		return
	}
	cfg, enabled := form.FormGeofence(f)
	if !enabled {
		writeError(w, badRequest("该表单未启用位置范围限制"))
		return
	}
	sec := a.FormSecurity
	ip := a.clientIP(r)
	if sec == nil {
		writeError(w, model.NewError("internal_error", "位置验证服务未配置"))
		return
	}
	if !sec.AllowLocationVerify(f.ID, ip) {
		writeError(w, model.ErrRateLimited)
		return
	}
	var req struct {
		Latitude   *float64 `json:"latitude"`
		Longitude  *float64 `json:"longitude"`
		Accuracy   *float64 `json:"accuracy"`
		CapturedAt *int64   `json:"capturedAt"`
	}
	if err := decodePublicJSON(w, r, &req, maxPublicVerifyBodyBytes); err != nil {
		writeError(w, err)
		return
	}
	if req.Latitude == nil || req.Longitude == nil || req.Accuracy == nil {
		writeError(w, badRequest("定位信息不完整，缺少 latitude、longitude 或 accuracy"))
		return
	}
	lat, lng, accuracy := *req.Latitude, *req.Longitude, *req.Accuracy
	if math.IsNaN(lat) || math.IsInf(lat, 0) || lat < -90 || lat > 90 {
		writeError(w, badRequest("纬度必须为 -90 到 90 之间的有效数字"))
		return
	}
	if math.IsNaN(lng) || math.IsInf(lng, 0) || lng < -180 || lng > 180 {
		writeError(w, badRequest("经度必须为 -180 到 180 之间的有效数字"))
		return
	}
	if math.IsNaN(accuracy) || math.IsInf(accuracy, 0) || accuracy <= 0 {
		writeError(w, badRequest("定位精度 accuracy 必须为大于 0 的有效数字"))
		return
	}
	if req.CapturedAt != nil && (*req.CapturedAt < 0 || *req.CapturedAt > (int64(1)<<40)) {
		writeError(w, badRequest("定位采集时间 capturedAt 不合法"))
		return
	}
	if accuracy > cfg.MaxAccuracyMeters {
		err := model.NewError("location_accuracy_too_low",
			fmt.Sprintf("定位精度不足（当前约 ±%.0f 米，要求不超过 %.0f 米），请到开阔处或开启系统高精度定位后重试",
				accuracy, cfg.MaxAccuracyMeters))
		err.Data = map[string]any{
			"accuracyMeters":    roundMeters(accuracy),
			"maxAccuracyMeters": cfg.MaxAccuracyMeters,
		}
		writeError(w, err)
		return
	}
	gcjLat, gcjLng := geo.WGS84ToGCJ02(lat, lng)
	distance := geo.HaversineMeters(gcjLat, gcjLng, cfg.CenterLat, cfg.CenterLng)
	if distance > cfg.RadiusMeters {
		err := model.NewError("location_out_of_range",
			fmt.Sprintf("当前位置不在允许范围内（距离约 %.0f 米，允许半径 %.0f 米），请靠近允许区域后重试",
				distance, cfg.RadiusMeters))
		err.Data = map[string]any{
			"distanceMeters": roundMeters(distance),
			"radiusMeters":   cfg.RadiusMeters,
		}
		writeError(w, err)
		return
	}
	now := time.Now()
	if sec.now != nil {
		now = sec.currentTime()
	}
	token, maxAge, expiresAt := sec.IssueLocationToken(f, LocationClaim{
		Lat:            roundCoord(gcjLat),
		Lng:            roundCoord(gcjLng),
		AccuracyMeters: roundMeters(accuracy),
		DistanceMeters: roundMeters(distance),
		VerifiedAt:     now.Unix(),
	})
	http.SetCookie(w, &http.Cookie{
		Name:     formLocationCookieName,
		Value:    token,
		Path:     a.formAccessCookiePath(f.PublicID),
		HttpOnly: true,
		Secure:   a.secureCookie(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"verified":          true,
		"locationRequired":  false,
		"distanceMeters":    roundMeters(distance),
		"radiusMeters":      cfg.RadiusMeters,
		"accuracyMeters":    roundMeters(accuracy),
		"maxAccuracyMeters": cfg.MaxAccuracyMeters,
		"verifiedAt":        now.Unix(),
		"expiresAt":         expiresAt,
		"centerName":        cfg.CenterName,
	})
}

// publicVerifyPassword 校验表单访问密码并下发签名 HttpOnly Cookie。
func (a *API) publicVerifyPassword(w http.ResponseWriter, r *http.Request) {
	f, err := a.loadPublicForm(r.Context(), r)
	if err != nil {
		writeError(w, err)
		return
	}
	if f.PasswordHash == "" {
		writeError(w, badRequest("该表单不需要访问密码"))
		return
	}
	sec := a.FormSecurity
	ip := a.clientIP(r)
	if sec.VerifyBlocked(f.ID, ip) {
		writeError(w, model.ErrRateLimited)
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := decodePublicJSON(w, r, &req, maxPublicVerifyBodyBytes); err != nil {
		writeError(w, err)
		return
	}
	if req.Password == "" {
		sec.VerifyFail(f.ID, ip)
		writeError(w, badRequest("请输入访问密码"))
		return
	}
	if !form.CheckFormPassword(f.PasswordHash, req.Password) {
		sec.VerifyFail(f.ID, ip)
		writeError(w, model.NewError("invalid_credentials", "密码错误"))
		return
	}
	sec.VerifyReset(f.ID, ip)
	token, maxAge := sec.IssueAccessToken(f)
	http.SetCookie(w, &http.Cookie{
		Name:     formAccessCookieName,
		Value:    token,
		Path:     a.formAccessCookiePath(f.PublicID),
		HttpOnly: true,
		Secure:   a.secureCookie(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// publicCreateSubmission 匿名提交表单，返回提交记录与仅一次明文 editToken。
func (a *API) publicCreateSubmission(w http.ResponseWriter, r *http.Request) {
	f, err := a.loadPublicForm(r.Context(), r)
	if err != nil {
		writeError(w, err)
		return
	}
	if f.HasPassword && !a.hasFormAccess(r, f) {
		writeError(w, model.NewError("form_password_required", "请先验证表单访问密码"))
		return
	}
	verification, locationOK := a.locationVerificationForRequest(r, f)
	if !locationOK {
		writeError(w, model.NewError("location_verification_required", "请先完成位置范围验证"))
		return
	}
	ip := a.clientIP(r)
	if !a.FormSecurity.AllowSubmission(f.ID, ip) {
		writeError(w, model.ErrRateLimited)
		return
	}
	var req struct {
		Data map[string]any `json:"data"`
	}
	if err := decodePublicJSON(w, r, &req, maxPublicSubmissionBodyBytes); err != nil {
		writeError(w, err)
		return
	}
	if req.Data == nil {
		req.Data = map[string]any{}
	}
	res, err := a.Forms.CreateSubmission(r.Context(), form.CreateSubmissionInput{
		FormID: f.ID, Data: req.Data, IP: ip, UA: truncate(r.UserAgent(), 512),
		LocationVerification: verification,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"submission": publicSubmissionPayload(res.Submission),
		"editToken":  res.EditToken,
	})
}

// publicGetSubmission 通过 X-Edit-Token 返回提交记录快照。
func (a *API) publicGetSubmission(w http.ResponseWriter, r *http.Request) {
	f, err := a.loadPublicForm(r.Context(), r)
	if err != nil {
		writeError(w, err)
		return
	}
	if f.HasPassword && !a.hasFormAccess(r, f) {
		writeError(w, model.NewError("form_password_required", "请先验证表单访问密码"))
		return
	}
	sid, err := parseID(r, "sid")
	if err != nil {
		writeError(w, err)
		return
	}
	token := strings.TrimSpace(r.Header.Get("X-Edit-Token"))
	if token == "" {
		writeError(w, model.ErrNotFound)
		return
	}
	sub, err := a.Forms.GetSubmission(r.Context(), f.ID, sid, token)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"submission": publicSubmissionPayload(sub)})
}

// publicUpdateSubmission 通过 X-Edit-Token 修改提交记录并递增 revision。
func (a *API) publicUpdateSubmission(w http.ResponseWriter, r *http.Request) {
	f, err := a.loadPublicForm(r.Context(), r)
	if err != nil {
		writeError(w, err)
		return
	}
	if f.HasPassword && !a.hasFormAccess(r, f) {
		writeError(w, model.NewError("form_password_required", "请先验证表单访问密码"))
		return
	}
	verification, locationOK := a.locationVerificationForRequest(r, f)
	if !locationOK {
		writeError(w, model.NewError("location_verification_required", "请先完成位置范围验证"))
		return
	}
	sid, err := parseID(r, "sid")
	if err != nil {
		writeError(w, err)
		return
	}
	token := strings.TrimSpace(r.Header.Get("X-Edit-Token"))
	if token == "" {
		writeError(w, model.ErrNotFound)
		return
	}
	var req struct {
		Data map[string]any `json:"data"`
	}
	if err := decodePublicJSON(w, r, &req, maxPublicSubmissionBodyBytes); err != nil {
		writeError(w, err)
		return
	}
	if req.Data == nil {
		req.Data = map[string]any{}
	}
	sub, err := a.Forms.UpdateSubmission(r.Context(), f.ID, sid, token, req.Data, verification)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"submission": publicSubmissionPayload(sub)})
}
