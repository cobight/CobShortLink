package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/cobight/CobShortLink/internal/form"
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

func publicFormPayload(f *model.Form, unlocked bool) map[string]any {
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

// publicGetForm 返回公开表单元数据；未验证密码时不返回字段规则。
func (a *API) publicGetForm(w http.ResponseWriter, r *http.Request) {
	f, err := a.loadPublicForm(r.Context(), r)
	if err != nil {
		writeError(w, err)
		return
	}
	unlocked := !f.HasPassword || a.hasFormAccess(r, f)
	writeJSON(w, http.StatusOK, publicFormPayload(f, unlocked))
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
	sub, err := a.Forms.UpdateSubmission(r.Context(), f.ID, sid, token, req.Data)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"submission": publicSubmissionPayload(sub)})
}
