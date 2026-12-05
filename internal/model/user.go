package model

// User 是超管创建的账号。用户永不硬删除，因为
// created_by 引用必须保留；停用请修改 Status。
type User struct {
	ID                 int64  `json:"id"`
	Username           string `json:"username"`
	PasswordHash       string `json:"-"`
	DisplayName        string `json:"displayName"`
	RoleID             int64  `json:"roleId"`
	Role               *Role  `json:"role,omitempty"`
	Status             int    `json:"status"`
	MustChangePassword bool   `json:"mustChangePassword"`
	LastLoginAt        *int64 `json:"lastLoginAt,omitempty"`
	CreatedBy          *int64 `json:"createdBy,omitempty"`
	CreatedAt          int64  `json:"createdAt"`
	UpdatedAt          int64  `json:"updatedAt"`
}

func (u *User) IsSuper() bool {
	return u != nil && u.Role != nil && u.Role.Code == "super_admin"
}

func (u *User) Permissions() []string {
	if u == nil || u.Role == nil {
		return []string{}
	}
	if u.IsSuper() {
		return []string{"*"}
	}
	return u.Role.Permissions
}

func (u *User) Has(perm string) bool {
	return u.IsSuper() || (u.Role != nil && u.Role.Has(perm))
}
