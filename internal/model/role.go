package model

// Role 是一组命名权限。内置角色不可删除，且
// super_admin 的权限集固定为 ["*"]。
type Role struct {
	ID          int64    `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	IsSystem    bool     `json:"isSystem"`
	UserCount   int64    `json:"userCount"`
	CreatedAt   int64    `json:"createdAt"`
	UpdatedAt   int64    `json:"updatedAt"`
}

// Has 报告角色是否授予 perm（或通配符）。
func (r *Role) Has(perm string) bool {
	if r == nil {
		return false
	}
	for _, p := range r.Permissions {
		if p == "*" || p == perm {
			return true
		}
	}
	return false
}
