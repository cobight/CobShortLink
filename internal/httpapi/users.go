package httpapi

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/model"
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)

func (a *API) listUsers(w http.ResponseWriter, r *http.Request) {
	page := queryInt(r, "page", 1)
	size := queryInt(r, "pageSize", 20)
	roleID := queryInt64(r, "roleId", 0)
	status := queryInt64(r, "status", -1)
	users, total, err := a.Store.ListUsers(r.Context(), r.URL.Query().Get("keyword"), roleID, status, page, size)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": users, "total": total, "page": page, "pageSize": size})
}

type createUserRequest struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	RoleID      int64  `json:"roleId"`
	Password    string `json:"password"`
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	username := strings.ToLower(strings.TrimSpace(req.Username))
	if !usernameRe.MatchString(username) {
		writeError(w, badRequest("用户名需为 3-32 位字母、数字、下划线、点或连字符"))
		return
	}
	role, err := a.Store.GetRole(r.Context(), req.RoleID)
	if err != nil {
		writeError(w, badRequest("角色不存在"))
		return
	}
	password := req.Password
	temp := ""
	if strings.TrimSpace(password) == "" {
		temp, err = auth.GenerateTempPassword()
		if err != nil {
			writeError(w, err)
			return
		}
		password = temp
	}
	if err := auth.ValidatePassword(username, password); err != nil {
		writeError(w, err)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		writeError(w, err)
		return
	}
	actor := currentUser(r)
	u := &model.User{
		Username:           username,
		PasswordHash:       hash,
		DisplayName:        strings.TrimSpace(req.DisplayName),
		RoleID:             role.ID,
		Status:             1,
		MustChangePassword: true,
		CreatedBy:          &actor.ID,
	}
	if u.DisplayName == "" {
		u.DisplayName = username
	}
	if err := a.Store.CreateUser(r.Context(), u); err != nil {
		writeError(w, err)
		return
	}
	created, _ := a.Store.GetUserByID(r.Context(), u.ID)
	resp := map[string]any{"user": created}
	if temp != "" {
		resp["temporaryPassword"] = temp
	}
	writeJSON(w, http.StatusCreated, resp)
}

type updateUserRequest struct {
	DisplayName *string `json:"displayName"`
	RoleID      *int64  `json:"roleId"`
	Status      *int    `json:"status"`
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req updateUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	user, err := a.Store.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	actor := currentUser(r)
	if user.ID == actor.ID && (req.RoleID != nil && *req.RoleID != user.RoleID || req.Status != nil && *req.Status != user.Status) {
		writeError(w, errSelfOperation)
		return
	}
	if req.RoleID != nil && *req.RoleID != user.RoleID {
		role, err := a.Store.GetRole(r.Context(), *req.RoleID)
		if err != nil {
			writeError(w, badRequest("角色不存在"))
			return
		}
		if user.IsSuper() && role.Code != auth.RoleSuperAdmin {
			if err := a.ensureNotLastSuper(r, user); err != nil {
				writeError(w, err)
				return
			}
		}
		user.RoleID = role.ID
	}
	if req.DisplayName != nil {
		user.DisplayName = strings.TrimSpace(*req.DisplayName)
	}
	disabling := false
	if req.Status != nil {
		if *req.Status == 0 {
			if user.IsSuper() {
				if err := a.ensureNotLastSuper(r, user); err != nil {
					writeError(w, err)
					return
				}
			}
			user.Status = 0
			disabling = true
		} else {
			user.Status = 1
		}
	}
	if err := a.Store.UpdateUser(r.Context(), user); err != nil {
		writeError(w, err)
		return
	}
	if disabling {
		_ = a.Store.DeleteSessionsForUser(r.Context(), user.ID)
	}
	updated, _ := a.Store.GetUserByID(r.Context(), user.ID)
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (a *API) resetPassword(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	user, err := a.Store.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	temp, err := auth.GenerateTempPassword()
	if err != nil {
		writeError(w, err)
		return
	}
	hash, err := auth.HashPassword(temp)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Store.SetUserPassword(r.Context(), user.ID, hash, true); err != nil {
		writeError(w, err)
		return
	}
	_ = a.Store.DeleteSessionsForUser(r.Context(), user.ID)
	writeJSON(w, http.StatusOK, map[string]any{"temporaryPassword": temp})
}

func (a *API) ensureNotLastSuper(r *http.Request, user *model.User) error {
	if !user.IsSuper() {
		return nil
	}
	n, err := a.Store.CountActiveSuperAdmins(r.Context())
	if err != nil {
		return err
	}
	if n <= 1 {
		return model.NewError("forbidden", "不能停用或降级最后一个超级管理员")
	}
	return nil
}
