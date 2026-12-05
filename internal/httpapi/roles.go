package httpapi

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/model"
)

var roleCodeRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

func (a *API) listRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := a.Store.ListRoles(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": roles, "permissions": auth.Permissions()})
}

type roleRequest struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

func (a *API) createRole(w http.ResponseWriter, r *http.Request) {
	var req roleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	code := strings.TrimSpace(req.Code)
	if !roleCodeRe.MatchString(code) {
		writeError(w, badRequest("角色编码需为 2-32 位小写字母、数字或下划线，且以字母开头"))
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, badRequest("角色名称不能为空"))
		return
	}
	perms, err := auth.NormalizePermissions(req.Permissions)
	if err != nil {
		writeError(w, err)
		return
	}
	role := &model.Role{Code: code, Name: name, Description: strings.TrimSpace(req.Description), Permissions: perms}
	if err := a.Store.CreateRole(r.Context(), role); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"role": role})
}

type roleUpdateRequest struct {
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Permissions *[]string `json:"permissions"`
}

func (a *API) updateRole(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req roleUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	role, err := a.Store.GetRole(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	if req.Name != nil {
		if strings.TrimSpace(*req.Name) == "" {
			writeError(w, badRequest("角色名称不能为空"))
			return
		}
		role.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		role.Description = strings.TrimSpace(*req.Description)
	}
	if req.Permissions != nil {
		if role.Code == auth.RoleSuperAdmin {
			writeError(w, model.NewError("forbidden", "超级管理员的权限不可修改"))
			return
		}
		perms, err := auth.NormalizePermissions(*req.Permissions)
		if err != nil {
			writeError(w, err)
			return
		}
		role.Permissions = perms
	}
	if err := a.Store.UpdateRole(r.Context(), role); err != nil {
		writeError(w, err)
		return
	}
	updated, _ := a.Store.GetRole(r.Context(), role.ID)
	writeJSON(w, http.StatusOK, map[string]any{"role": updated})
}

func (a *API) deleteRole(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	role, err := a.Store.GetRole(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	if role.IsSystem {
		writeError(w, model.NewError("forbidden", "内置角色不能删除"))
		return
	}
	n, err := a.Store.CountUsersWithRole(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	if n > 0 {
		writeError(w, model.NewError("in_use", "仍有用户使用该角色，不能删除"))
		return
	}
	if err := a.Store.DeleteRole(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
