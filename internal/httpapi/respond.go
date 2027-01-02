package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/cobight/CobShortLink/internal/model"
)

type errorBody struct {
	Error   string         `json:"error"`
	Code    string         `json:"code,omitempty"`
	Current any            `json:"current,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
	// AllowedClients 仅在客户端限制拦截（client_restricted）时返回，方便调用方直接读取。
	AllowedClients []string `json:"allowedClients,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	var tplConflict *model.FormTemplateVersionConflictError
	if errors.As(err, &tplConflict) {
		writeJSON(w, http.StatusConflict, errorBody{
			Error: tplConflict.Message, Code: tplConflict.Code, Current: tplConflict.Current,
		})
		return
	}
	status := http.StatusInternalServerError
	code := model.ErrorCode(err)
	switch code {
	case "not_found":
		status = http.StatusNotFound
	case "conflict", "template_version_conflict", "in_use", "code_conflict":
		status = http.StatusConflict
	case "invalid_argument", "invalid_url", "invalid_code", "invalid_country", "invalid_image", "weak_password":
		status = http.StatusBadRequest
	case "unauthorized", "invalid_credentials":
		status = http.StatusUnauthorized
	case "forbidden", "form_password_required", "location_verification_required", "client_restricted":
		status = http.StatusForbidden
	case "form_unavailable":
		status = http.StatusGone
	case "password_change_required":
		status = http.StatusForbidden
	case "rate_limited":
		status = http.StatusTooManyRequests
	case "location_accuracy_too_low", "location_out_of_range":
		status = http.StatusUnprocessableEntity
	case "disabled":
		status = http.StatusUnauthorized
	}
	if status >= 500 {
		code = "internal_error"
	}
	var data map[string]any
	var appErr *model.AppError
	if errors.As(err, &appErr) {
		data = appErr.Data
	}
	body := errorBody{Error: model.ErrorMessage(err), Code: code, Data: data}
	if code == "client_restricted" && data != nil {
		if clients, ok := data["allowedClients"].([]string); ok {
			body.AllowedClients = clients
		}
	}
	writeJSON(w, status, body)
}

func badRequest(msg string) error { return model.NewError("invalid_argument", msg) }

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return badRequest("请求体不是合法 JSON")
	}
	return nil
}

func isJSONError(err error, appErr *model.AppError) bool {
	return errors.Is(err, appErr)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
