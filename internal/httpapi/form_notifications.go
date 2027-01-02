package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/cobight/CobShortLink/internal/form"
)

type formNotificationUpdateRequest struct {
	Enabled       *bool  `json:"enabled"`
	WebhookURL    string `json:"webhookUrl"`
	Secret        string `json:"secret"`
	ClearWebhook  bool   `json:"clearWebhook"`
	ClearSecret   bool   `json:"clearSecret"`
	MaskSensitive *bool  `json:"maskSensitive"`
	HideLocation  *bool  `json:"hideLocation"`
}

func (a *API) getFormNotification(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	view, err := a.Forms.GetFormNotification(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notification": view})
}

func (a *API) updateFormNotification(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req formNotificationUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	view, err := a.Forms.SaveFormNotification(r.Context(), id, form.NotificationUpdate{
		Enabled:       req.Enabled,
		WebhookURL:    req.WebhookURL,
		Secret:        req.Secret,
		ClearWebhook:  req.ClearWebhook,
		ClearSecret:   req.ClearSecret,
		MaskSensitive: req.MaskSensitive,
		HideLocation:  req.HideLocation,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notification": view})
}

func (a *API) testFormNotification(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	result, err := a.Forms.TestFormNotification(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) retryFormSubmissionNotification(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	sid, err := parseID(r, "sid")
	if err != nil {
		writeError(w, err)
		return
	}
	delivery, err := a.Forms.RetrySubmissionNotification(r.Context(), id, sid)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notification": delivery})
}

func (a *API) exportFormSubmissionsXLSX(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	status, err := form.NormalizeSubmissionStatus(r.URL.Query().Get("status"))
	if err != nil {
		writeError(w, err)
		return
	}
	file, fileName, err := a.Forms.BuildSubmissionsWorkbookWithStatus(r.Context(), id, status, time.Now())
	if err != nil {
		writeError(w, err)
		return
	}
	defer file.Close()
	disposition := fmt.Sprintf(`attachment; filename="form-%d-submissions.xlsx"; filename*=UTF-8''%s`, id, url.PathEscape(fileName))
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if err := file.Write(w); err != nil {
		return
	}
}
