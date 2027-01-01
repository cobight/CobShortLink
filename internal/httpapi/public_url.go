package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/cobight/CobShortLink/internal/form"
	"github.com/cobight/CobShortLink/internal/model"
)

// publicRequestHost 返回公开访问使用的主机名。
// 仅在 trustProxy 开启时采用 X-Forwarded-Host，与 existing 同源校验策略一致。
func (a *API) publicRequestHost(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if a.Cfg != nil && a.Cfg.TrustProxy {
		if raw := r.Header.Get("X-Forwarded-Host"); raw != "" {
			if first := strings.TrimSpace(strings.Split(raw, ",")[0]); first != "" {
				host = first
			}
		}
	}
	if host == "" || strings.ContainsAny(host, "/\\ \t\r\n") {
		return ""
	}
	return host
}

// publicBaseURL 返回生成表单公开链接/二维码使用的基础地址。
// 优先配置 publicBaseURL；未配置时按请求协议与 Host 推断（受信任代理策略生效）。
func (a *API) publicBaseURL(r *http.Request) string {
	if a.Cfg != nil && a.Cfg.PublicBaseURL != "" {
		return a.Cfg.PublicBaseURL
	}
	if a.Cfg == nil {
		return "http://" + a.publicRequestHost(r)
	}
	host := a.publicRequestHost(r)
	if host == "" {
		return ""
	}
	return a.requestScheme(r) + "://" + host
}

// publicFormURL 返回表单公开页完整地址。
func (a *API) publicFormURL(r *http.Request, publicID string) string {
	return form.PublicFormURL(a.publicBaseURL(r), publicID)
}

// decorateForm 填充表单公开链接、关联短链与密码状态等展示字段。
func (a *API) decorateForm(ctx context.Context, r *http.Request, f *model.Form) {
	if f == nil {
		return
	}
	f.PasswordEnabled = f.HasPassword
	f.PublicURL = a.publicFormURL(r, f.PublicID)
	if a.Store == nil {
		return
	}
	if f.LinkID != nil && *f.LinkID > 0 {
		if link, err := a.Store.GetLink(ctx, *f.LinkID); err == nil && link != nil && form.FormOwnsLink(f, link) {
			f.ShortURL = link.ShortURL
			if link.Domain != nil {
				f.Domain = link.Domain
			}
		}
	}
	if f.Domain == nil && f.DomainID != nil && *f.DomainID > 0 {
		if domain, err := a.Store.GetDomain(ctx, *f.DomainID); err == nil {
			f.Domain = domain
		}
	}
}

// decorateForms 批量填充表单列表展示字段。
func (a *API) decorateForms(ctx context.Context, r *http.Request, forms ...*model.Form) {
	for _, f := range forms {
		a.decorateForm(ctx, r, f)
	}
}

// formQRContent 返回表单二维码内容：优先有效关联短链，否则使用公开页地址。
func (a *API) formQRContent(ctx context.Context, r *http.Request, f *model.Form) string {
	if f == nil {
		return ""
	}
	if f.LinkID != nil && *f.LinkID > 0 && a.Store != nil {
		if link, err := a.Store.GetLink(ctx, *f.LinkID); err == nil && link != nil &&
			form.FormOwnsLink(f, link) && link.Status == 1 &&
			link.Mode == model.LinkModeRedirect && strings.TrimSpace(link.ShortURL) != "" {
			return link.ShortURL
		}
	}
	return a.publicFormURL(r, f.PublicID)
}
