package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/form"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

type formTemplateRequest struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Status      *int            `json:"status"`
	ChangeNote  *string         `json:"changeNote"`
}

type formTemplateRestoreRequest struct {
	Note string `json:"note"`
}

type formCreateRequest struct {
	TemplateID      *int64          `json:"templateId"`
	Name            *string         `json:"name"`
	Description     *string         `json:"description"`
	Schema          json.RawMessage `json:"schema"`
	Password        string          `json:"password"`
	AllowEdit       *bool           `json:"allowEdit"`
	Status          *int            `json:"status"`
	DomainID        *int64          `json:"domainId"`
	LinkID          *int64          `json:"linkId"`
	CreateShortLink bool            `json:"createShortLink"`
}

type formUpdateRequest struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Status      *int            `json:"status"`
	AllowEdit   *bool           `json:"allowEdit"`
	DomainID    *int64          `json:"domainId"`
	LinkID      *int64          `json:"linkId"`
}

type formPasswordRequest struct {
	Password string `json:"password"`
}

func hasRawJSON(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func parseSchemaRaw(raw json.RawMessage) (model.FormSchema, error) {
	if !hasRawJSON(raw) {
		return model.FormSchema{}, badRequest("schema 不能为空")
	}
	return form.ParseSchema(raw)
}

func (a *API) listFormTemplates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page := queryInt(r, "page", 1)
	size := queryInt(r, "pageSize", 20)
	items, total, err := a.Forms.ListTemplates(r.Context(), store.FormTemplateFilter{
		Keyword: q.Get("keyword"), Status: q.Get("status"), Page: page, PageSize: size,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "pageSize": size})
}

func (a *API) createFormTemplate(w http.ResponseWriter, r *http.Request) {
	var req formTemplateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	schema, err := parseSchemaRaw(req.Schema)
	if err != nil {
		writeError(w, err)
		return
	}
	in := form.TemplateInput{Schema: schema, Status: req.Status}
	if req.Name != nil {
		in.Name = *req.Name
	}
	if req.Description != nil {
		in.Description = *req.Description
	}
	if req.ChangeNote != nil {
		in.ChangeNote = *req.ChangeNote
	}
	tpl, err := a.Forms.CreateTemplate(r.Context(), in, currentUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"template": tpl})
}

func (a *API) getFormTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	tpl, err := a.Forms.GetTemplate(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": tpl})
}

func (a *API) updateFormTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req formTemplateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	existing, err := a.Forms.GetTemplate(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	status := existing.Status
	in := form.TemplateInput{
		Name: existing.Name, Description: existing.Description, Schema: existing.Schema, Status: &status,
	}
	if req.Name != nil {
		in.Name = *req.Name
	}
	if req.Description != nil {
		in.Description = *req.Description
	}
	if hasRawJSON(req.Schema) {
		schema, err := form.ParseSchema(req.Schema)
		if err != nil {
			writeError(w, err)
			return
		}
		in.Schema = schema
	}
	if req.Status != nil {
		in.Status = req.Status
	}
	if req.ChangeNote != nil {
		in.ChangeNote = *req.ChangeNote
	}
	tpl, err := a.Forms.UpdateTemplate(r.Context(), id, in, currentUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	// changed 标明本次 PATCH 是否产生实质内容变化并生成新版本。
	changed := tpl.Version != existing.Version
	writeJSON(w, http.StatusOK, map[string]any{"template": tpl, "changed": changed})
}

// listFormTemplateVersions 返回模板历史版本摘要，按版本号倒序。
func (a *API) listFormTemplateVersions(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	tpl, err := a.Forms.GetTemplate(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	items, err := a.Forms.ListTemplateVersions(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": len(items), "currentVersion": tpl.Version,
	})
}

// getFormTemplateVersion 返回模板指定版本的完整快照。
func (a *API) getFormTemplateVersion(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	versionID, err := parseID(r, "version")
	if err != nil {
		writeError(w, badRequest("版本号不合法"))
		return
	}
	version, err := a.Forms.GetTemplateVersion(r.Context(), id, int(versionID))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": version})
}

// restoreFormTemplateVersion 恢复历史版本：写回模板内容并追加新版本记录，旧历史全部保留。
func (a *API) restoreFormTemplateVersion(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	versionID, err := parseID(r, "version")
	if err != nil {
		writeError(w, badRequest("版本号不合法"))
		return
	}
	var req formTemplateRestoreRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
	}
	tpl, err := a.Forms.RestoreTemplateVersion(r.Context(), id, int(versionID), req.Note, currentUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": tpl})
}

func (a *API) deleteFormTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Forms.DeleteTemplate(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) listForms(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page := queryInt(r, "page", 1)
	size := queryInt(r, "pageSize", 20)
	templateID := queryInt64(r, "templateId", 0)
	items, total, err := a.Forms.ListForms(r.Context(), store.FormFilter{
		Keyword: q.Get("keyword"), Status: q.Get("status"), TemplateID: templateID, Page: page, PageSize: size,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateForms(r.Context(), r, items...)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "pageSize": size})
}

func (a *API) createForm(w http.ResponseWriter, r *http.Request) {
	var req formCreateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.CreateShortLink {
		if p := principalFrom(r); p == nil || !p.Can(auth.PermLinkWrite) {
			writeError(w, model.NewError("forbidden", "生成表单短链需要 link:write 权限"))
			return
		}
	}
	var schemaPtr *model.FormSchema
	if hasRawJSON(req.Schema) {
		if req.TemplateID != nil {
			writeError(w, badRequest("使用模板创建表单时不能同时传入 schema"))
			return
		}
		schema, err := form.ParseSchema(req.Schema)
		if err != nil {
			writeError(w, err)
			return
		}
		schemaPtr = &schema
	}
	in := form.CreateFormInput{
		TemplateID: req.TemplateID, Schema: schemaPtr, Password: req.Password,
		AllowEdit: req.AllowEdit, Status: req.Status, DomainID: req.DomainID, LinkID: req.LinkID,
		CreateShortLink: req.CreateShortLink, PublicBaseURL: a.publicBaseURL(r),
	}
	if req.Name != nil {
		in.Name = *req.Name
	}
	if req.Description != nil {
		in.Description = *req.Description
	}
	f, err := a.Forms.CreateForm(r.Context(), in, currentUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateForm(r.Context(), r, f)
	writeJSON(w, http.StatusCreated, map[string]any{"form": f})
}

func (a *API) getForm(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	f, err := a.Forms.GetForm(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateForm(r.Context(), r, f)
	writeJSON(w, http.StatusOK, map[string]any{"form": f})
}

// formQRCode 返回表单二维码 PNG：优先使用有效短链 URL，否则使用公开页 URL。
func (a *API) formQRCode(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	f, err := a.Forms.GetForm(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	content := a.formQRContent(r.Context(), r, f)
	if err := writeQRCodePNG(w, content, fmt.Sprintf("qrcode-form-%d.png", f.ID), queryInt(r, "size", 512)); err != nil {
		writeError(w, err)
		return
	}
}

func (a *API) updateForm(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req formUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	in := form.UpdateFormInput{
		Name: req.Name, Description: req.Description, Status: req.Status,
		AllowEdit: req.AllowEdit, DomainID: req.DomainID, LinkID: req.LinkID,
	}
	if hasRawJSON(req.Schema) {
		schema, err := form.ParseSchema(req.Schema)
		if err != nil {
			writeError(w, err)
			return
		}
		in.Schema = &schema
	}
	f, err := a.Forms.UpdateForm(r.Context(), id, in, currentUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateForm(r.Context(), r, f)
	writeJSON(w, http.StatusOK, map[string]any{"form": f})
}

func (a *API) deleteForm(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Forms.DeleteFormWithActor(r.Context(), id, currentUser(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) setFormPassword(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req formPasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	f, err := a.Forms.SetFormPassword(r.Context(), id, req.Password, currentUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateForm(r.Context(), r, f)
	writeJSON(w, http.StatusOK, map[string]any{"form": f})
}

func (a *API) clearFormPassword(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	f, err := a.Forms.ClearFormPassword(r.Context(), id, currentUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	a.decorateForm(r.Context(), r, f)
	writeJSON(w, http.StatusOK, map[string]any{"form": f})
}

func (a *API) listFormSubmissions(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := a.Forms.GetForm(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	q := r.URL.Query()
	page := queryInt(r, "page", 1)
	size := queryInt(r, "pageSize", 20)
	items, total, err := a.Forms.ListSubmissions(r.Context(), store.FormSubmissionFilter{
		FormID: id, Keyword: q.Get("keyword"),
		From: queryInt64(r, "from", 0), To: queryInt64(r, "to", 0),
		Page: page, PageSize: size,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "pageSize": size})
}

func (a *API) getFormSubmission(w http.ResponseWriter, r *http.Request) {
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
	if _, err := a.Forms.GetForm(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	sub, err := a.Store.GetFormSubmission(r.Context(), id, sid)
	if err != nil {
		writeError(w, err)
		return
	}
	delivery, err := a.Forms.GetSubmissionNotification(r.Context(), id, sid)
	if err != nil {
		writeError(w, err)
		return
	}
	var notification any
	if delivery != nil {
		notification = delivery
	}
	writeJSON(w, http.StatusOK, map[string]any{"submission": sub, "notification": notification})
}

func (a *API) deleteFormSubmission(w http.ResponseWriter, r *http.Request) {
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
	if err := a.Forms.DeleteSubmission(r.Context(), id, sid); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
