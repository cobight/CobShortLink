package auth

import (
	"github.com/cobight/CobShortLink/internal/model"
)

// Permission 表示一项细粒度业务权限。权限注册表是
// 前后端共用的唯一真源，写操作时会再次校验。
type Permission struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

const (
	PermLinkRead     = "link:read"
	PermLinkWrite    = "link:write"
	PermLinkDelete   = "link:delete"
	PermLinkAudit    = "link:audit"
	PermLinkRestore  = "link:restore"
	PermMediaRead    = "media:read"
	PermMediaWrite   = "media:write"
	PermMediaDelete  = "media:delete"
	PermVisitRead    = "visit:read"
	PermVisitExport  = "visit:export"
	PermVisitDelete  = "visit:delete"
	PermDomainRead   = "domain:read"
	PermDomainWrite  = "domain:write"
	PermSettingsRead = "settings:read"
	// PermSettingsWrite 允许修改全局集成配置（高德 Key 与 S3 桶配置），仅内置 admin/super_admin 拥有。
	PermSettingsWrite = "settings:write"

	PermFormTemplateRead     = "form:template:read"
	PermFormTemplateWrite    = "form:template:write"
	PermFormRead             = "form:read"
	PermFormWrite            = "form:write"
	PermFormSubmissionRead   = "form:submission:read"
	PermFormSubmissionDelete = "form:submission:delete"

	RoleSuperAdmin = "super_admin"
)

var registry = []Permission{
	{PermLinkRead, "查看链接", "链接"},
	{PermLinkWrite, "创建/编辑/启停链接", "链接"},
	{PermLinkDelete, "删除链接", "链接"},
	{PermLinkAudit, "查看链接操作记录", "链接"},
	{PermLinkRestore, "恢复已删除链接", "链接"},
	{PermMediaRead, "查看媒体库", "媒体库"},
	{PermMediaWrite, "上传媒体", "媒体库"},
	{PermMediaDelete, "删除/清理媒体", "媒体库"},
	{PermVisitRead, "查看访问日志", "访问日志"},
	{PermVisitExport, "导出访问日志", "访问日志"},
	{PermVisitDelete, "清空访问日志", "访问日志"},
	{PermDomainRead, "查看短链域名", "短链域名"},
	{PermDomainWrite, "管理短链域名", "短链域名"},
	{PermSettingsRead, "查看系统设置", "系统设置"},
	{PermSettingsWrite, "修改全局集成配置", "系统设置"},
	{PermFormTemplateRead, "查看表单模板", "表单"},
	{PermFormTemplateWrite, "设计/管理表单模板", "表单"},
	{PermFormRead, "查看表单", "表单"},
	{PermFormWrite, "管理表单", "表单"},
	{PermFormSubmissionRead, "查看表单提交", "表单"},
	{PermFormSubmissionDelete, "删除表单提交", "表单"},
}

// Permissions 返回权限注册表的副本。
func Permissions() []Permission {
	out := make([]Permission, len(registry))
	copy(out, registry)
	return out
}

// ValidPermission 报告 code 是否存在于权限注册表中。
func ValidPermission(code string) bool {
	for _, p := range registry {
		if p.Code == code {
			return true
		}
	}
	return false
}

// NormalizePermissions 校验并去重权限列表。
func NormalizePermissions(codes []string) ([]string, error) {
	out := make([]string, 0, len(codes))
	seen := map[string]bool{}
	for _, c := range codes {
		if c == "*" {
			return nil, model.NewError("invalid_argument", "通配权限仅限内置超级管理员")
		}
		if !ValidPermission(c) {
			return nil, model.NewError("invalid_argument", "未知权限: "+c)
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out, nil
}

// BuiltinRoles 按展示顺序返回四个内置角色。
func BuiltinRoles() []*model.Role {
	return []*model.Role{
		{Code: RoleSuperAdmin, Name: "超级管理员", Description: "拥有全部权限，可管理用户与角色", Permissions: []string{"*"}},
		{Code: "admin", Name: "管理员", Description: "拥有全部业务权限", Permissions: []string{
			PermLinkRead, PermLinkWrite, PermLinkDelete, PermLinkAudit, PermLinkRestore,
			PermMediaRead, PermMediaWrite, PermMediaDelete,
			PermVisitRead, PermVisitExport, PermVisitDelete,
			PermDomainRead, PermDomainWrite, PermSettingsRead, PermSettingsWrite,
			PermFormTemplateRead, PermFormTemplateWrite, PermFormRead, PermFormWrite,
			PermFormSubmissionRead, PermFormSubmissionDelete,
		}},
		{Code: "operator", Name: "运营", Description: "可创建与禁用链接，不可删除", Permissions: []string{
			PermLinkRead, PermLinkWrite, PermMediaRead, PermMediaWrite, PermVisitRead, PermDomainRead,
			PermFormTemplateRead, PermFormRead, PermFormWrite, PermFormSubmissionRead,
		}},
		{Code: "viewer", Name: "只读", Description: "只读访问业务数据", Permissions: []string{
			PermLinkRead, PermMediaRead, PermVisitRead, PermDomainRead,
			PermFormTemplateRead, PermFormRead,
		}},
	}
}

// Principal 是挂载在请求上的已认证身份。
type Principal struct {
	User    *model.User
	Session *model.Session
}

func (p *Principal) IsSuper() bool { return p != nil && p.User.IsSuper() }

func (p *Principal) Can(perm string) bool {
	return p != nil && p.User.Has(perm)
}

func (p *Principal) Permissions() []string {
	if p == nil || p.User == nil {
		return []string{}
	}
	return p.User.Permissions()
}
