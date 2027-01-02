package auth

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

// ErrInitUsernameMissing 表示未注入 COB_SHORT_LINK_INIT_ADMIN_USERNAME 时返回的错误。
var ErrInitUsernameMissing = errors.New("缺少 COB_SHORT_LINK_INIT_ADMIN_USERNAME，请通过环境变量或 Secret 注入初始超级管理员用户名后重启")

// ErrInitPasswordMissing 表示未注入 COB_SHORT_LINK_INIT_ADMIN_PASSWORD 时返回的错误。
var ErrInitPasswordMissing = errors.New("缺少 COB_SHORT_LINK_INIT_ADMIN_PASSWORD，请通过环境变量或 Secret 注入强密码后重启")

var initAdminUsernameRe = regexp.MustCompile(`^[a-z0-9_.-]{3,32}$`)

// Seed 创建四个内置角色，并在没有任何用户时
// 根据环境变量创建初始超级管理员。它是幂等的，且
// 不会覆盖已有账号。无论是否已有账号，启动前均要求
// 初始管理员用户名与密码环境变量存在且合法。
func Seed(ctx context.Context, st *store.Store) (created bool, err error) {
	for _, r := range BuiltinRoles() {
		if err := st.SeedRole(ctx, r); err != nil {
			return false, err
		}
	}
	// 启动必填校验：即使管理员已存在也要求变量存在且合法，但不重置已有密码。
	username := strings.ToLower(strings.TrimSpace(os.Getenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME")))
	if username == "" {
		return false, ErrInitUsernameMissing
	}
	if !initAdminUsernameRe.MatchString(username) {
		return false, model.NewError("invalid_username", "COB_SHORT_LINK_INIT_ADMIN_USERNAME 格式非法：需为 3-32 位字母、数字、下划线、点或连字符")
	}
	password := os.Getenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD")
	if strings.TrimSpace(password) == "" {
		return false, ErrInitPasswordMissing
	}
	if err := ValidatePassword(username, password); err != nil {
		return false, model.NewError("weak_password", "COB_SHORT_LINK_INIT_ADMIN_PASSWORD 不符合密码策略: "+model.ErrorMessage(err))
	}
	count, err := st.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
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
