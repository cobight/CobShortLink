package auth

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

// ErrInitPasswordMissing 表示 users 表为空且
// 未注入 COB_SHORT_LINK_INIT_ADMIN_PASSWORD 时返回的错误。
var ErrInitPasswordMissing = errors.New("首次启动缺少 COB_SHORT_LINK_INIT_ADMIN_PASSWORD，请通过环境变量或 Secret 注入强密码后重启")

// Seed 创建四个内置角色，并在没有任何用户时
// 根据环境变量创建初始超级管理员。它是幂等的，且
// 不会覆盖已有账号。
func Seed(ctx context.Context, st *store.Store) (created bool, err error) {
	for _, r := range BuiltinRoles() {
		if err := st.SeedRole(ctx, r); err != nil {
			return false, err
		}
	}
	count, err := st.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	password := os.Getenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD")
	if strings.TrimSpace(password) == "" {
		return false, ErrInitPasswordMissing
	}
	username := strings.ToLower(strings.TrimSpace(os.Getenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME")))
	if username == "" {
		username = "admin"
	}
	if err := ValidatePassword(username, password); err != nil {
		return false, model.NewError("weak_password", "COB_SHORT_LINK_INIT_ADMIN_PASSWORD 不符合密码策略: "+model.ErrorMessage(err))
	}
	role, err := st.GetRoleByCode(ctx, RoleSuperAdmin)
	if err != nil {
		return false, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return false, err
	}
	force := false
	switch strings.ToLower(strings.TrimSpace(os.Getenv("COB_SHORT_LINK_INIT_ADMIN_FORCE_CHANGE"))) {
	case "1", "true", "yes":
		force = true
	}
	display := "超级管理员"
	u := &model.User{
		Username:           username,
		PasswordHash:       hash,
		DisplayName:        display,
		RoleID:             role.ID,
		Status:             1,
		MustChangePassword: force,
	}
	if err := st.CreateUser(ctx, u); err != nil {
		return false, err
	}
	return true, nil
}
