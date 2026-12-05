package httpapi

import (
	"net/http"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

func errNotFound(msg string) error { return model.NewError("not_found", msg) }

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeError(w, badRequest("请输入用户名和密码"))
		return
	}
	ip := a.Extractor.Extract(r.RemoteAddr, r.Header)
	if ip.IP == "" {
		ip.IP = "unknown"
	}
	user, token, err := a.Auth.Login(r.Context(), req.Username, req.Password, ip.IP, truncate(r.UserAgent(), 512))
	if err != nil {
		writeError(w, err)
		return
	}
	a.setSessionCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":               user,
		"permissions":        user.Permissions(),
		"mustChangePassword": user.MustChangePassword,
	})
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		_ = a.Auth.Logout(r.Context(), c.Value)
	}
	a.clearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":               p.User,
		"permissions":        p.Permissions(),
		"mustChangePassword": p.User.MustChangePassword,
	})
}

type passwordRequest struct {
	OldPassword string `json:"oldPassword"`
	NewPassword string `json:"newPassword"`
}

func (a *API) changePassword(w http.ResponseWriter, r *http.Request) {
	var req passwordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	p := principalFrom(r)
	if err := a.Auth.ChangePassword(r.Context(), p, req.OldPassword, req.NewPassword); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// currentUser 是供处理函数获取当前操作者 ID 的辅助函数。
func currentUser(r *http.Request) *model.User {
	if p := principalFrom(r); p != nil {
		return p.User
	}
	return nil
}

var errSelfOperation = model.NewError("forbidden", "不能修改自己的角色或停用自己")
